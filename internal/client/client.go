package client

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"go.otherlode.dev/cli/internal/text"
)

// Exit codes of the CLI.
const (
	ExitOK      = 0
	ExitFailure = 1
	ExitUsage   = 2
	ExitAuth    = 3
	ExitRetry   = 4
	ExitScope   = 5
	ExitMissing = 6
	// ExitInterrupted is the exit code after Ctrl-C.
	ExitInterrupted = 130
	// ExitTerminated is the exit code after SIGTERM.
	ExitTerminated = 143
)

var exitByStatus = map[int]int{
	http.StatusBadRequest:          ExitUsage,
	http.StatusNotFound:            ExitMissing,
	http.StatusUnauthorized:        ExitAuth,
	http.StatusForbidden:           ExitAuth,
	http.StatusAccepted:            ExitRetry,
	http.StatusTooManyRequests:     ExitRetry,
	http.StatusServiceUnavailable:  ExitRetry,
	http.StatusUnprocessableEntity: ExitScope,
	http.StatusGatewayTimeout:      ExitScope,
}

// Names of the places a key can come from.
const (
	KeyEnv   = "OTHERLODE_READ_KEY"
	KeyStdin = "stdin"
)

const (
	msgNoAnswer    = "no answer from the server in time"
	msgInvalid     = "the server sent an invalid HTTP response"
	requestTimeout = 90 * time.Second
	maxWait        = 10 * time.Minute
	defaultWait    = 5 * time.Second
	maxBody        = 64 << 20
	maxErrorBody   = 1 << 20
	maxRetryAfter  = 1 << 20
	maxTimestamp   = 64
)

// Client makes GET requests to one server with one read key.
type Client struct {
	// Now and Sleep drive --wait. Sleep returns early with the context's
	// error when the context ends.
	Now   func() time.Time
	Sleep func(context.Context, time.Duration) error
	// Log receives one line for each wait.
	Log io.Writer
	// KeySource names where the key came from, for the hint on a 401.
	KeySource string

	base, key, userAgent string
	http                 *http.Client
	dialer               *net.Dialer
	maxBody              int64
	maxWait              time.Duration
}

// New returns a client for the server at base, a URL from ParseServer.
func New(base, key, userAgent string) *Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, resp *http.Response) error {
		if resp.StatusCode != http.StatusOK {
			return proxyRefusal(resp.StatusCode)
		}
		return nil
	}
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: loopbackOnly}
	if strings.HasPrefix(base, "http://") {
		t.Proxy = nil
		t.DialContext = dialer.DialContext
	}
	return &Client{dialer: dialer,
		Now: time.Now, Sleep: sleep, Log: io.Discard,
		base: base, key: key, userAgent: userAgent, maxBody: maxBody, maxWait: maxWait,
		http: &http.Client{
			Transport:     t,
			Timeout:       requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Error is a failed request. Status is 0 when the server did not answer.
type Error struct {
	Status     int
	Message    string
	RetryAfter *int
	// LastFailedAt is the time of the last failed refresh from a 202 answer, or nil.
	LastFailedAt *string
	// Hint is a sentence on what to do next. Text prints it and JSON leaves it out.
	Hint string
	Exit int
	key  string
}

// Text returns the error for a terminal, without a line ending: one line,
// and a second line when there is a hint.
func (e Error) Text() string {
	line := "otherlode: " + e.Message
	if e.Status != 0 {
		line += " (HTTP " + strconv.Itoa(e.Status) + ")"
	}
	if e.RetryAfter != nil {
		line += "; retry in " + strconv.Itoa(*e.RetryAfter) + " s"
	}
	if e.LastFailedAt != nil {
		line += lastFailed(*e.LastFailedAt)
	}
	s := e.scrub(line)
	if e.Hint != "" {
		s += "\n" + e.scrub(e.Hint)
	}
	return s
}

// WithKey returns the error with key set, so Text and JSON remove it from
// every string they print, ignoring letter case.
func (e Error) WithKey(key string) Error {
	e.key = key
	return e
}

func lastFailed(at string) string { return "; the last refresh failed at " + at }

func (e Error) printable() string { return e.scrub(e.Message) }

// scrub turns each space-like character into a space, removes the characters
// that text.Strip removes, and then removes the key.
func (e Error) scrub(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, s)
	return Redactor(e.key)(text.Strip(s))
}

// Redactor returns a function that removes key from a string, ignoring letter
// case. An empty key removes nothing.
func Redactor(key string) func(string) string {
	if key == "" {
		return func(s string) string { return s }
	}
	pattern := keyPattern(key)
	return func(s string) string { return pattern.ReplaceAllLiteralString(s, "[key removed]") }
}

// JSON returns the error as a JSON object, without a line ending and without
// the hint. Its strings hold the same text that Text prints.
func (e Error) JSON() []byte {
	var lastFailedAt *string
	if e.LastFailedAt != nil {
		at := e.scrub(*e.LastFailedAt)
		lastFailedAt = &at
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(struct {
		Status       int     `json:"status"`
		Error        string  `json:"error"`
		RetryAfter   *int    `json:"retry_after_seconds"`
		LastFailedAt *string `json:"last_failed_at"`
	}{e.Status, e.scrub(e.Message), e.RetryAfter, lastFailedAt})
	return text.EscapeJSON(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
}

// Get requests the path and query on the server and returns the body as
// compact JSON that is safe to print. With wait, it asks again while the server
// answers 202, 429 or 503, for up to 10 minutes in total. It sleeps only when
// the sleep ends before that limit, and otherwise returns the last answer.
func (c *Client) Get(ctx context.Context, target string, wait bool) ([]byte, *Error) {
	body, err := c.fetch(ctx, target, wait)
	if err != nil {
		err.Hint = c.hint(err, wait)
	}
	return body, err
}

func (c *Client) fetch(ctx context.Context, target string, wait bool) ([]byte, *Error) {
	if !wait {
		return c.get(ctx, target)
	}
	deadline := c.Now().Add(c.maxWait)
	waitCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	var last *Error
	for {
		body, err := c.get(waitCtx, target)
		if err == nil {
			return body, nil
		}
		if last != nil && err.Status == 0 && ctx.Err() == nil && waitCtx.Err() != nil {
			return nil, last
		}
		if !retryable(err.Status) {
			return nil, err
		}
		last = err
		d := defaultWait
		if err.RetryAfter != nil {
			d = max(time.Duration(*err.RetryAfter)*time.Second, time.Second)
		}
		if d >= deadline.Sub(c.Now()) {
			return nil, err
		}
		line := err.Message
		if err.LastFailedAt != nil {
			line += lastFailed(*err.LastFailedAt)
		}
		fmt.Fprintf(c.Log, "otherlode: %s; retrying in %d s\n", Error{Message: line, key: c.key}.printable(), int(d/time.Second))
		if serr := c.Sleep(waitCtx, d); serr != nil {
			if ctx.Err() == nil {
				return nil, last
			}
			return nil, c.transportError(serr)
		}
	}
}

func (c *Client) hint(err *Error, wait bool) string {
	status := err.Status
	switch {
	case status == http.StatusNotFound && err.Message == "service not tracked":
		return `The name is right, but Otherlode does not track this service. Run "otherlode list-services" to see the ones it tracks.`
	case status == http.StatusNotFound && err.Message == "environment not tracked":
		return `The name is right, but Otherlode does not track this environment. Run "otherlode list-services" to see the ones it tracks.`
	case status == http.StatusNotFound && err.Message == "environment not found":
		return `Run "otherlode list-services" to check the environment's name.`
	case status == http.StatusNotFound && err.Message == "version not found":
		return `Run "otherlode list-instances" to see the latest version each instance ran.`
	case status == http.StatusNotFound:
		return `Run "otherlode list-services" to check the name; a service with a namespace needs --namespace.`
	case status == http.StatusUnauthorized && c.KeySource == KeyStdin:
		return "Check the read key on stdin."
	case status == http.StatusUnauthorized && c.KeySource != "":
		return "Check the read key in " + c.KeySource + "."
	case retryable(status) && !wait:
		if err.RetryAfter != nil && time.Duration(*err.RetryAfter)*time.Second >= c.maxWait {
			return ""
		}
		return "Add --wait to retry."
	case status == http.StatusUnprocessableEntity || status == http.StatusGatewayTimeout:
		return "Read a scope that a snapshot serves."
	}
	return ""
}

func retryable(status int) bool {
	return status == http.StatusAccepted || status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable
}

func (c *Client) get(ctx context.Context, target string) ([]byte, *Error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+target, nil)
	if err != nil {
		return nil, &Error{Message: "cannot build the request", Exit: ExitFailure}
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	seen := &statusRecorder{next: c.http.Transport}
	if seen.next == nil {
		seen.next = http.DefaultTransport
	}
	hc := *c.http
	hc.Transport = seen
	resp, err := hc.Do(req)
	if err != nil {
		if status := int(seen.status.Load()); isRedirect(status) {
			return nil, c.redirect(status)
		}
		return nil, c.transportError(err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode < http.StatusOK:
		return nil, &Error{Status: resp.StatusCode, Message: "unexpected status", Exit: ExitFailure}
	case resp.StatusCode == http.StatusOK:
		return c.success(ctx, resp)
	case isRedirect(resp.StatusCode):
		return nil, c.redirect(resp.StatusCode)
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return nil, &Error{Status: resp.StatusCode, Message: "unexpected status", Exit: ExitFailure}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	if err != nil {
		if e := c.bodyError(resp, err); e.Status == 0 {
			return nil, e
		}
		body = nil
	}
	return nil, c.failure(resp, body)
}

type statusRecorder struct {
	next   http.RoundTripper
	status atomic.Int32
}

func (s *statusRecorder) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := s.next.RoundTrip(r)
	if resp != nil {
		s.status.Store(int32(resp.StatusCode))
	}
	return resp, err
}

func isRedirect(status int) bool { return slices.Contains([]int{301, 302, 303, 307, 308}, status) }

func (c *Client) redirect(status int) *Error {
	return &Error{Status: status, Message: "server answered with a redirect", Exit: ExitFailure, key: c.key}
}

func (c *Client) bodyError(resp *http.Response, err error) *Error {
	e := c.transportError(err)
	if e.Exit == ExitInterrupted || e.Message == msgNoAnswer {
		return e
	}
	return &Error{Status: resp.StatusCode, Message: "the answer was cut off", Exit: ExitFailure, key: c.key}
}

func (c *Client) success(ctx context.Context, resp *http.Response) ([]byte, *Error) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBody+1))
	if err != nil {
		return nil, c.bodyError(resp, err)
	}
	type scrubbed struct {
		out []byte
		err *Error
	}
	s, ok := unlessDone(ctx, func() scrubbed {
		out, err := c.scrub(ctx, resp.StatusCode, body)
		return scrubbed{out, err}
	})
	if !ok {
		return nil, c.transportError(ctx.Err())
	}
	return s.out, s.err
}

func unlessDone[T any](ctx context.Context, f func() T) (T, bool) {
	done := make(chan T, 1)
	go func() { done <- f() }()
	select {
	case v := <-done:
		return v, ctx.Err() == nil
	case <-ctx.Done():
		var zero T
		return zero, false
	}
}

func (c *Client) scrub(ctx context.Context, status int, body []byte) ([]byte, *Error) {
	if int64(len(body)) > c.maxBody {
		return nil, &Error{Status: status, Message: fmt.Sprintf("response is too large: over %d MiB", c.maxBody>>20), Exit: ExitFailure}
	}
	var compact bytes.Buffer
	if json.Compact(&compact, body) != nil {
		return nil, &Error{Status: status, Message: "server answered with a body that is not JSON", Exit: ExitFailure}
	}
	if ctx.Err() != nil {
		return nil, nil
	}
	out := text.EscapeJSON(compact.Bytes())
	unprintable := &Error{Status: status, Message: "response held the read key and could not be printed", Exit: ExitFailure}
	pattern := keyPattern(c.key)
	if ctx.Err() == nil && c.key != "" && pattern.Match(out) {
		out = pattern.ReplaceAllLiteral(out, []byte("[key removed]"))
		if pattern.Match(out) || !json.Valid(out) {
			return nil, unprintable
		}
	}
	if ctx.Err() == nil && c.key != "" && bytes.IndexByte(out, '\\') >= 0 && holdsKey(ctx, out, pattern) {
		return nil, unprintable
	}
	return out, nil
}

func holdsKey(ctx context.Context, doc []byte, key *regexp.Regexp) bool {
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	for n := 1; ; n++ {
		tok, err := dec.Token()
		if err != nil || n%1024 == 0 && ctx.Err() != nil {
			return false
		}
		if s, ok := tok.(string); ok && key.MatchString(s) {
			return true
		}
	}
}

func (c *Client) failure(resp *http.Response, body []byte) *Error {
	var parsed struct {
		Error        string
		LastFailedAt any `json:"last_failed_at"`
	}
	_ = json.Unmarshal(body, &parsed)
	message := parsed.Error
	if resp.StatusCode == http.StatusAccepted {
		message = "the scope's snapshot is still computing"
	}
	if strings.TrimSpace(text.Strip(message)) == "" {
		message = statusMessage(resp.StatusCode)
	}
	exit, ok := exitByStatus[resp.StatusCode]
	if !ok {
		exit = ExitFailure
	}
	e := &Error{
		Status:     resp.StatusCode,
		Message:    message,
		key:        c.key,
		RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), c.reference(resp)),
		Exit:       exit,
	}
	if at, ok := parsed.LastFailedAt.(string); ok && resp.StatusCode == http.StatusAccepted && len(at) <= maxTimestamp {
		if _, err := time.Parse(time.RFC3339, at); err == nil {
			e.LastFailedAt = &at
		}
	}
	return e
}

func (c *Client) reference(resp *http.Response) time.Time {
	if date, err := http.ParseTime(resp.Header.Get("Date")); err == nil {
		return date
	}
	return c.Now()
}

func statusMessage(status int) string {
	if m := strings.ToLower(http.StatusText(status)); m != "" {
		return m
	}
	return "unexpected status"
}

func parseRetryAfter(v string, now time.Time) *int {
	n, err := strconv.Atoi(v)
	switch {
	case err == nil && n >= 0:
	case errors.Is(err, strconv.ErrRange) && v != "" && strings.Trim(v, "0123456789") == "":
		n = maxRetryAfter
	default:
		at, perr := http.ParseTime(v)
		if perr != nil {
			return nil
		}
		n = int(min(max(math.Ceil(at.Sub(now).Seconds()), 0), maxRetryAfter))
	}
	n = min(n, maxRetryAfter)
	return &n
}

func (c *Client) transportError(err error) *Error {
	var netErr net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return &Error{Message: "request cancelled", Exit: ExitInterrupted, key: c.key}
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return &Error{Message: msgNoAnswer, Exit: ExitFailure, key: c.key}
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	if !ownsItsText(err) {
		return &Error{Message: msgInvalid, Exit: ExitFailure, key: c.key}
	}
	return &Error{Message: "could not reach the server: " + err.Error(), Exit: ExitFailure, key: c.key}
}

// ownsItsText reports whether the text of err comes from the local network
// stack or TLS, and not from the bytes the server sent.
func ownsItsText(err error) bool {
	var (
		op       *net.OpError
		dns      *net.DNSError
		alert    tls.AlertError
		record   tls.RecordHeaderError
		verify   *tls.CertificateVerificationError
		unknown  x509.UnknownAuthorityError
		hostname x509.HostnameError
		invalid  x509.CertificateInvalidError
		proxy    proxyRefusal
	)
	switch {
	case errors.As(err, &proxy), errors.Is(err, http.ErrSchemeMismatch):
		return true
	case errors.As(err, &op), errors.As(err, &dns), errors.As(err, &alert), errors.As(err, &record),
		errors.As(err, &verify), errors.As(err, &unknown), errors.As(err, &hostname), errors.As(err, &invalid),
		errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed):
		return true
	}
	msg := err.Error()
	return strings.HasPrefix(msg, "tls: ") || strings.HasPrefix(msg, "x509: ")
}

type proxyRefusal int

func (p proxyRefusal) Error() string {
	return "the proxy refused the connection with status " + strconv.Itoa(int(p))
}

func loopbackOnly(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || ap.Addr().Is4In6() || !ap.Addr().IsLoopback() {
		return fmt.Errorf("refusing %s: not a loopback address", address)
	}
	return nil
}

func keyPattern(key string) *regexp.Regexp { return regexp.MustCompile("(?i)" + regexp.QuoteMeta(key)) }

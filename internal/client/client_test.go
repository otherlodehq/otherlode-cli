package client

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.otherlode.dev/cli/internal/text"
)

const testKey = "otl_distinctive-test-key-0123456789-8c1f"

type fakeTime struct {
	now     time.Time
	slept   []time.Duration
	fail    error
	onSleep func()
}

func (f *fakeTime) Now() time.Time { return f.now }

func (f *fakeTime) Sleep(_ context.Context, d time.Duration) error {
	if f.onSleep != nil {
		f.onSleep()
	}
	if f.fail != nil {
		return f.fail
	}
	f.slept = append(f.slept, d)
	f.now = f.now.Add(d)
	return nil
}

func (f *fakeTime) total() time.Duration {
	var sum time.Duration
	for _, d := range f.slept {
		sum += d
	}
	return sum
}

func newTest(t *testing.T, h http.HandlerFunc) (*Client, *fakeTime, *bytes.Buffer, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New(srv.URL, testKey, "otherlode-cli/test")
	ft := &fakeTime{now: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}
	var log bytes.Buffer
	c.Now, c.Sleep, c.Log = ft.Now, ft.Sleep, &log
	return c, ft, &log, srv
}

func reply(status int, body string, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i+1 < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func get(t *testing.T, c *Client, wait bool) ([]byte, *Error) {
	t.Helper()
	return c.Get(context.Background(), "/api/v1/me", wait)
}

func TestGetSendsAReadOnlyAuthenticatedRequestWithTheEscapedPath(t *testing.T) {
	var got *http.Request
	c, _, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(context.Background())
		_, _ = w.Write([]byte(`{}`))
	})
	if _, err := c.Get(context.Background(), "/api/v1/services/a%2Fb/never-hit?limit=50&x=a+b", false); err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodGet {
		t.Errorf("method = %s", got.Method)
	}
	if want := "/api/v1/services/a%2Fb/never-hit?limit=50&x=a+b"; got.RequestURI != want {
		t.Errorf("RequestURI = %s, want %s", got.RequestURI, want)
	}
	if got.URL.RawPath != "/api/v1/services/a%2Fb/never-hit" || got.URL.Path != "/api/v1/services/a/b/never-hit" {
		t.Errorf("path = %q, raw = %q", got.URL.Path, got.URL.RawPath)
	}
	for k, want := range map[string]string{
		"Authorization": "Bearer " + testKey,
		"Accept":        "application/json",
		"User-Agent":    "otherlode-cli/test",
	} {
		if v := got.Header.Get(k); v != want {
			t.Errorf("%s = %q, want %q", k, v, want)
		}
	}
}

func TestGetReturnsCompactEscapedJSON(t *testing.T) {
	body := "{ \"b\" : [1, 2.50, \"x\u202ey\\u0041\"],\n \"a\": {\"k\": \"v\u009b\"} }"
	c, _, _, _ := newTest(t, reply(200, body))
	out, err := get(t, c, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"b":[1,2.50,"x\u202ey\u0041"],"a":{"k":"v\u009b"}}`; string(out) != want {
		t.Errorf("got  %s\nwant %s", out, want)
	}
}

func TestGetRefusesABodyThatIsNotOneJSONValue(t *testing.T) {
	for name, body := range map[string]string{"empty": "", "html": "<html>hi</html>", "truncated": `{"a":`, "two values": `{} {}`, "trailing text": `{}x`} {
		c, _, _, _ := newTest(t, reply(200, body))
		out, err := get(t, c, false)
		if err == nil || out != nil || err.Exit != 1 || err.Status != 200 {
			t.Errorf("%s: out=%q err=%+v", name, out, err)
		} else if strings.Contains(err.Text(), body) && body != "" {
			t.Errorf("%s: error echoes the body: %s", name, err.Text())
		}
	}
}

func TestExitCodeByStatus(t *testing.T) {
	for status, want := range map[int]int{
		400: 2, 404: 6,
		401: 3, 403: 3,
		202: 4, 429: 4, 503: 4,
		422: 5, 504: 5,
		500: 1, 502: 1, 409: 1, 405: 1, 418: 1, 201: 1, 204: 1,
		301: 1, 302: 1, 303: 1, 307: 1, 308: 1,
	} {
		c, _, _, _ := newTest(t, reply(status, `{"error":"x"}`))
		_, err := get(t, c, false)
		if err == nil {
			t.Errorf("%d: no error", status)
		} else if err.Exit != want || err.Status != status {
			t.Errorf("%d: exit %d status %d, want exit %d", status, err.Exit, err.Status, want)
		}
	}
}

func TestErrorMessages(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		headers []string
		want    string
		retry   *int
	}{
		{"error field", 400, `{"error":"limit must be 1 to 5000"}`, nil, "limit must be 1 to 5000", nil},
		{"status text when empty", 403, `{"error":""}`, nil, "forbidden", nil},
		{"status text when absent", 401, `{}`, nil, "unauthorized", nil},
		{"plain text 404", 404, "404 page not found\nsecret detail", nil, "not found", nil},
		{"html 500", 500, "<html>stack trace</html>", nil, "internal server error", nil},
		{"error is not a string", 500, `{"error":{"a":1}}`, nil, "internal server error", nil},
		{"202", 202, `{"status":"computing"}`, []string{"Retry-After", "60"}, "the scope's snapshot is still computing", ptr(60)},
		{"422 keeps the message", 422, `{"error":"too many classes."}`, nil, "too many classes.", nil},
		{"422 without a message", 422, ``, nil, "unprocessable entity", nil},
		{"status with no standard text", 299, ``, nil, "unexpected status", nil},
		{"status 599 with no standard text", 599, `{}`, nil, "unexpected status", nil},
		{"message that strips to nothing", 400, `{"error":"\u200b\u202e"}`, nil, "bad request", nil},
		{"message of spaces", 403, `{"error":"   "}`, nil, "forbidden", nil},
		{"504", 504, `{"error":"the read ran out of time"}`, nil, "the read ran out of time", nil},
		{"429 with Retry-After", 429, `{"error":"rate limit exceeded"}`, []string{"Retry-After", "7"}, "rate limit exceeded", ptr(7)},
		{"Retry-After not a number", 503, `{"error":"busy"}`, []string{"Retry-After", "soon"}, "busy", nil},
		{"Retry-After negative", 503, `{"error":"busy"}`, []string{"Retry-After", "-4"}, "busy", nil},
		{"Retry-After above the cap", 503, `{"error":"busy"}`, []string{"Retry-After", "2000000"}, "busy", ptr(maxRetryAfter)},
		{"Retry-After zero", 503, `{"error":"busy"}`, []string{"Retry-After", "0"}, "busy", ptr(0)},
		{"302", 302, ``, []string{"Location", "http://127.0.0.1:1/"}, "server answered with a redirect", nil},
		{"300", 300, ``, nil, "unexpected status", nil},
		{"304", 304, ``, nil, "unexpected status", nil},
		{"305", 305, ``, nil, "unexpected status", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _, _, _ := newTest(t, reply(tt.status, tt.body, tt.headers...))
			_, err := get(t, c, false)
			if err == nil {
				t.Fatal("no error")
			}
			if err.Message != tt.want {
				t.Errorf("message = %q, want %q", err.Message, tt.want)
			}
			if (err.RetryAfter == nil) != (tt.retry == nil) || (tt.retry != nil && *err.RetryAfter != *tt.retry) {
				t.Errorf("retry after = %v, want %v", err.RetryAfter, tt.retry)
			}
		})
	}
}

func ptr(n int) *int { return &n }

func TestErrorTextAndJSON(t *testing.T) {
	err := &Error{Status: 429, Message: "slow\x1b[31m down\u202e", RetryAfter: ptr(7), Exit: 4}
	if got, want := err.Text(), "otherlode: slow[31m down (HTTP 429); retry in 7 s"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if got, want := (&Error{Status: 500, Message: "boom", Exit: 1}).Text(), "otherlode: boom (HTTP 500)"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if got, want := (&Error{Message: "could not reach the server", Exit: 1}).Text(), "otherlode: could not reach the server"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if got, want := string(err.JSON()), `{"status":429,"error":"slow[31m down","retry_after_seconds":7,"last_failed_at":null}`; got != want {
		t.Errorf("json = %s, want %s", got, want)
	}
	if got, want := string(Error{Status: 0, Message: "a<b>&c\u2028", Exit: 1}.JSON()), `{"status":0,"error":"a<b>&c ","retry_after_seconds":null,"last_failed_at":null}`; got != want {
		t.Errorf("json = %s, want %s", got, want)
	}
	var obj map[string]any
	if json.Unmarshal(err.JSON(), &obj) != nil || len(obj) != 4 {
		t.Errorf("json = %s", err.JSON())
	}
}

func TestGetFollowsNoRedirect(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	t.Cleanup(other.Close)
	for _, status := range []int{301, 302, 307, 308} {
		c, _, _, _ := newTest(t, reply(status, "", "Location", other.URL+"/steal"))
		_, err := get(t, c, true)
		if err == nil || err.Exit != 1 || err.Message != "server answered with a redirect" || err.Status != status {
			t.Errorf("%d: %+v", status, err)
		}
	}
	if hits.Load() != 0 {
		t.Errorf("the redirect target received %d requests", hits.Load())
	}
}

func TestGetTimesOut(t *testing.T) {
	c, _, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	c.http.Timeout = 50 * time.Millisecond
	_, err := get(t, c, false)
	if err == nil || err.Exit != 1 || err.Status != 0 || !strings.Contains(err.Message, "no answer") {
		t.Errorf("err = %+v", err)
	}
}

func TestDefaultTimeoutIsNinetySeconds(t *testing.T) {
	if c := New("https://x.example", testKey, "ua"); c.http.Timeout != 90*time.Second {
		t.Errorf("timeout = %s", c.http.Timeout)
	}
}

func TestHTTPTransportNeverUsesAProxyAndHTTPSKeepsTheDefault(t *testing.T) {
	if tr, ok := New("https://x.example", testKey, "ua").http.Transport.(*http.Transport); !ok || tr.Proxy == nil {
		t.Errorf("https transport = %+v, want one that reads the proxy settings", tr)
	}
	tr, ok := New("http://localhost:1", testKey, "ua").http.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil || tr.DialContext == nil {
		t.Errorf("http transport = %+v", tr)
	}
}

func TestLoopbackOnlyDialControl(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1:80": true, "127.8.8.8:1": true, "[::1]:443": true,
		"10.0.0.1:80": false, "93.184.216.34:80": false, "[2001:db8::1]:80": false,
		"[::ffff:127.0.0.1]:80": false, "0.0.0.0:80": false, "nonsense": false,
	} {
		err := loopbackOnly("tcp", addr, nil)
		if (err == nil) != ok {
			t.Errorf("%s: err = %v, want ok=%v", addr, err, ok)
		}
	}
}

func TestHTTPClientRefusesARemoteAddress(t *testing.T) {
	c := New("http://192.0.2.1:9", testKey, "ua")
	_, err := c.Get(context.Background(), "/api/v1/me", false)
	if err == nil || err.Exit != 1 || !strings.Contains(err.Message, "not a loopback address") {
		t.Errorf("err = %+v", err)
	}
}

func TestTransportErrorHoldsNoKey(t *testing.T) {
	c := New("https://x.example", testKey, "ua")
	for _, cause := range []error{
		errors.New("dial " + testKey),
		&url.Error{Op: "Get", URL: "https://x.example/", Err: errors.New("proxy said " + testKey)},
		&net.OpError{Op: "dial", Net: "tcp", Err: errors.New(testKey)},
	} {
		err := c.transportError(cause)
		if strings.Contains(err.Text(), testKey) || strings.Contains(string(err.JSON()), testKey) {
			t.Errorf("err = %+v", err)
		}
	}
}

func TestTransportErrorRemovesTheKeyInAnyLetterCase(t *testing.T) {
	c := New("https://x.example", testKey, "ua")
	for _, cause := range []error{
		&net.OpError{Op: "dial", Err: errors.New("invalid header " + strings.ToUpper(testKey))},
		&net.OpError{Op: "dial", Err: errors.New("invalid header Otl_Distinctive-Test-Key-0123456789-8c1f")},
		&url.Error{Op: "Get", URL: "https://x.example/", Err: &net.OpError{Op: "dial", Err: errors.New(strings.ToUpper(testKey))}},
	} {
		err := c.transportError(cause)
		for _, s := range []string{err.Text(), string(err.JSON())} {
			if strings.Contains(strings.ToLower(s), strings.ToLower(testKey)) || !strings.Contains(s, "[key removed]") {
				t.Errorf("%v: %s", cause, s)
			}
		}
	}
}

func TestTextAndJSONRemoveTheKeyAfterStripping(t *testing.T) {
	for name, msg := range map[string]string{
		"plain":      "key " + testKey + " refused",
		"zero width": "key otl_distinctive\u200b-test-key-0123456789-8c1f refused",
		"bidi":       "key otl_dist\u202einctive-test-key-0123456789-8c1f refused",
	} {
		e := Error{Status: 401, Message: msg, Exit: 3, key: testKey}
		if got := e.Text(); strings.Contains(got, testKey) || !strings.Contains(got, "[key removed]") {
			t.Errorf("%s: text = %q", name, got)
		}
		var obj struct{ Error string }
		raw := e.JSON()
		if err := json.Unmarshal(raw, &obj); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), testKey) || strings.Contains(text.Strip(obj.Error), testKey) {
			t.Errorf("%s: json = %s", name, raw)
		}
	}
}

func TestWaitLineAndErrorRemoveAKeyHiddenByStripping(t *testing.T) {
	var n atomic.Int32
	c, _, log, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(429)
		if n.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"error":"key otl_distinctive\u200b-test-key-0123456789-8c1f refused"}`))
			return
		}
		_, _ = w.Write([]byte(`{"error":"key otl_dist\u202einctive-test-key-0123456789-8c1f refused"}`))
	})
	_, err := get(t, c, true)
	if err == nil {
		t.Fatal("no error")
	}
	for _, s := range []string{log.String(), err.Text(), string(err.JSON())} {
		if strings.Contains(s, testKey) {
			t.Errorf("the key reached %q", s)
		}
	}
	if strings.Count(log.String(), "[key removed]") == 0 {
		t.Errorf("log = %q", log)
	}
}

func TestSuccessBodyHasTheKeyRemoved(t *testing.T) {
	body := `{"echo":"Bearer ` + testKey + `","` + testKey + `":["` + testKey + `x"],"n":1}`
	c, _, _, _ := newTest(t, reply(200, body))
	out, err := get(t, c, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), testKey) || !json.Valid(out) {
		t.Errorf("out = %s", out)
	}
	if want := `{"echo":"Bearer [key removed]","[key removed]":["[key removed]x"],"n":1}`; string(out) != want {
		t.Errorf("out = %s, want %s", out, want)
	}
}

func TestSuccessBodyThatHidesTheKeyInAnEscapeIsAnError(t *testing.T) {
	for name, body := range map[string]string{
		"escaped underscore":   `{"a":"otl\u005fdistinctive-test-key-0123456789-8c1f"}`,
		"escaped last digit":   `{"a":["x",{"b":"otl_distinctive-test-key-0123456789-8c1\u0066"}]}`,
		"escaped object name":  `{"otl\u005fdistinctive-test-key-0123456789-8c1f":1}`,
		"after a plain match":  `{"a":"` + testKey + `","b":"otl\u005fdistinctive-test-key-0123456789-8c1f"}`,
		"escaped everything":   `{"a":"\u006f\u0074\u006c_distinctive-test-key-0123456789-8c1f"}`,
		"inside a longer text": `{"a":"before otl\u005fdistinctive-test-key-0123456789-8c1f after"}`,
	} {
		c, _, _, _ := newTest(t, reply(200, body))
		out, err := get(t, c, false)
		if err == nil || out != nil || err.Exit != 1 || err.Message != "response held the read key and could not be printed" {
			t.Errorf("%s: out=%q err=%+v", name, out, err)
		}
	}
}

func TestSuccessBodyWithEscapesAndNoKeyIsPrinted(t *testing.T) {
	c, _, _, _ := newTest(t, reply(200, `{"a":"line\nbreak \u00e9 otl\u005fother","b":{"c\"d":1}}`))
	out, err := get(t, c, false)
	if err != nil || string(out) != `{"a":"line\nbreak \u00e9 otl\u005fother","b":{"c\"d":1}}` {
		t.Errorf("out=%q err=%+v", out, err)
	}
}

func TestSuccessBodyThatCannotBeScrubbedIsAnError(t *testing.T) {
	c := New("https://x.example", "1", "ua")
	srv := httptest.NewServer(reply(200, `{"a":1}`))
	t.Cleanup(srv.Close)
	c.base = srv.URL
	out, err := get(t, c, false)
	if err == nil || out != nil || err.Exit != 1 || strings.Contains(err.Text(), "1}") {
		t.Errorf("out=%q err=%+v", out, err)
	}
}

func TestFailedSleepReturnsTheLastError(t *testing.T) {
	h, calls := sequence(429, 200)
	c, ft, _, _ := newTest(t, h)
	ft.fail = errors.New("boom")
	_, err := get(t, c, true)
	if err == nil || err.Exit != 4 || err.Status != 429 || calls.Load() != 1 {
		t.Errorf("err = %+v, calls = %d", err, calls.Load())
	}
}

func TestHugeRetryAfterIsTheCapAndNeverRetries(t *testing.T) {
	var n atomic.Int32
	c, ft, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Retry-After", "99999999999999999999")
		w.WriteHeader(429)
	})
	_, err := get(t, c, true)
	if err == nil || err.Exit != 4 || err.RetryAfter == nil || *err.RetryAfter != maxRetryAfter || n.Load() != 1 || len(ft.slept) != 0 {
		t.Errorf("err = %+v, calls = %d, slept = %v", err, n.Load(), ft.slept)
	}
}

func TestUnexpectedStatusIsPrintedOnce(t *testing.T) {
	c, _, _, _ := newTest(t, reply(305, ``))
	_, err := get(t, c, false)
	if err == nil || err.Text() != "otherlode: unexpected status (HTTP 305)" {
		t.Errorf("err = %+v", err)
	}
}

func TestGetStopsOnCancel(t *testing.T) {
	c, _, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	_, err := c.Get(ctx, "/api/v1/me", false)
	if err == nil || err.Exit != 130 || err.Status != 0 || !strings.Contains(err.Message, "cancelled") {
		t.Errorf("err = %+v", err)
	}
}

func TestGetReportsAnUnreachableServer(t *testing.T) {
	c, _, _, srv := newTest(t, reply(200, `{}`))
	srv.Close()
	_, err := get(t, c, true)
	if err == nil || err.Exit != 1 || err.Status != 0 || !strings.HasPrefix(err.Message, "could not reach the server") {
		t.Errorf("err = %+v", err)
	}
}

func TestGetLimitsTheBody(t *testing.T) {
	body := `{"a":"` + strings.Repeat("x", 100) + `"}`
	c, _, _, _ := newTest(t, reply(200, body))
	c.maxBody = int64(len(body))
	if _, err := get(t, c, false); err != nil {
		t.Errorf("a body at the limit: %v", err)
	}
	c.maxBody--
	out, err := get(t, c, false)
	if err == nil || out != nil || err.Exit != 1 || !strings.Contains(err.Message, "too large") {
		t.Errorf("err = %+v", err)
	}
}

func TestDefaultBodyLimitIs64MiB(t *testing.T) {
	if got := New("https://x.example", testKey, "ua").maxBody; got != 64<<20 {
		t.Errorf("limit = %d", got)
	}
}

func TestErrorMessageNeverHoldsTheKey(t *testing.T) {
	c, _, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprintf(w, `{"error":"bad header %s"}`, r.Header.Get("Authorization"))
	})
	_, err := get(t, c, false)
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Text(), testKey) || strings.Contains(string(err.JSON()), testKey) {
		t.Errorf("the key reached an error: %s", err.Text())
	}
}

func sequence(statuses ...int) (http.HandlerFunc, *atomic.Int32) {
	var n atomic.Int32
	return func(w http.ResponseWriter, r *http.Request) {
		i := int(n.Add(1)) - 1
		status := statuses[min(i, len(statuses)-1)]
		switch status {
		case 200:
			_, _ = w.Write([]byte(`{"ok":true}`))
		case 202:
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(202)
			_, _ = w.Write([]byte(`{"status":"computing"}`))
		case 429:
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(429)
			_, _ = w.Write([]byte(`{"error":"rate limit exceeded"}`))
		case 503:
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"error":"busy"}`))
		default:
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"no"}`))
		}
	}, &n
}

func TestWaitRetriesAfterRetryAfter(t *testing.T) {
	h, calls := sequence(202, 429, 503, 200)
	c, ft, log, _ := newTest(t, h)
	out, err := get(t, c, true)
	if err != nil || string(out) != `{"ok":true}` {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if calls.Load() != 4 {
		t.Errorf("calls = %d", calls.Load())
	}
	if want := []time.Duration{60 * time.Second, 7 * time.Second, 5 * time.Second}; fmt.Sprint(ft.slept) != fmt.Sprint(want) {
		t.Errorf("slept %v, want %v", ft.slept, want)
	}
	want := "otherlode: the scope's snapshot is still computing; retrying in 60 s\n" +
		"otherlode: rate limit exceeded; retrying in 7 s\n" +
		"otherlode: busy; retrying in 5 s\n"
	if log.String() != want {
		t.Errorf("log = %q\nwant  %q", log.String(), want)
	}
}

func TestWaitUsesFiveSecondsForABadRetryAfter(t *testing.T) {
	for _, header := range []string{"", "soon", "-3", "1.5", "Wed, 99 Oct 2030 07:28:00 GMT", "tomorrow", "2030-01-01T00:00:30Z"} {
		var n atomic.Int32
		c, ft, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			if n.Add(1) == 1 {
				if header != "" {
					w.Header().Set("Retry-After", header)
				}
				w.WriteHeader(429)
				return
			}
			_, _ = w.Write([]byte(`{}`))
		})
		if _, err := get(t, c, true); err != nil {
			t.Errorf("%q: %v", header, err)
		}
		if len(ft.slept) != 1 || ft.slept[0] != 5*time.Second {
			t.Errorf("%q: slept %v", header, ft.slept)
		}
	}
}

func TestWaitNeverRetriesWithoutTheFlag(t *testing.T) {
	for _, status := range []int{202, 429, 503} {
		h, calls := sequence(status, 200)
		c, ft, log, _ := newTest(t, h)
		if _, err := get(t, c, false); err == nil || err.Status != status {
			t.Errorf("%d: err = %v", status, err)
		}
		if calls.Load() != 1 || len(ft.slept) != 0 || log.Len() != 0 {
			t.Errorf("%d: calls=%d slept=%v log=%q", status, calls.Load(), ft.slept, log)
		}
	}
}

func TestWaitNeverRetries504And422AndTheRest(t *testing.T) {
	for _, status := range []int{504, 422, 400, 401, 403, 404, 500, 502} {
		h, calls := sequence(status, 200)
		c, ft, _, _ := newTest(t, h)
		if _, err := get(t, c, true); err == nil || err.Status != status {
			t.Errorf("%d: err = %v", status, err)
		}
		if calls.Load() != 1 || len(ft.slept) != 0 {
			t.Errorf("%d: calls=%d slept=%v", status, calls.Load(), ft.slept)
		}
	}
}

func TestWaitSleepsForEachRetryAndGivesUpWithinTenMinutes(t *testing.T) {
	h, calls := sequence(202)
	c, ft, log, _ := newTest(t, h)
	_, err := get(t, c, true)
	if err == nil || err.Status != 202 || err.Exit != 4 {
		t.Fatalf("err = %+v", err)
	}
	if ft.total() != 9*time.Minute {
		t.Errorf("slept %v in total", ft.total())
	}
	if len(ft.slept) != 9 {
		t.Errorf("slept %v", ft.slept)
	}
	if calls.Load() != 10 {
		t.Errorf("calls = %d", calls.Load())
	}
	if n := strings.Count(log.String(), "\n"); n != 9 {
		t.Errorf("log has %d lines: %q", n, log)
	}
}

func TestWaitReturnsAtOnceWhenRetryAfterExceedsTheTimeLeft(t *testing.T) {
	var n atomic.Int32
	c, ft, log, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Retry-After", "400")
		w.WriteHeader(429)
		_, _ = w.Write([]byte(`{"error":"slow"}`))
	})
	_, err := get(t, c, true)
	if err == nil || err.Status != 429 || err.Exit != 4 {
		t.Fatalf("err = %+v", err)
	}
	if want := []time.Duration{400 * time.Second}; fmt.Sprint(ft.slept) != fmt.Sprint(want) {
		t.Errorf("slept %v, want %v", ft.slept, want)
	}
	if log.String() != "otherlode: slow; retrying in 400 s\n" || n.Load() != 2 {
		t.Errorf("log = %q, calls = %d", log, n.Load())
	}
}

func TestWaitDoesNotSleepWhenTheFirstRetryAfterExceedsTheBudget(t *testing.T) {
	for _, ra := range []string{"601", "9300000000", strconv.FormatInt(math.MaxInt64, 10)} {
		var n atomic.Int32
		c, ft, log, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			n.Add(1)
			w.Header().Set("Retry-After", ra)
			w.WriteHeader(429)
		})
		_, err := get(t, c, true)
		if err == nil || err.Status != 429 || err.Exit != 4 {
			t.Errorf("%s: err = %+v", ra, err)
		}
		if n.Load() != 1 || len(ft.slept) != 0 || log.Len() != 0 {
			t.Errorf("%s: calls=%d slept=%v log=%q", ra, n.Load(), ft.slept, log)
		}
	}
}

func TestWaitDeadlineCutsOffARequestAndReportsTheLastRetryableError(t *testing.T) {
	var n atomic.Int32
	c, _, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			_, _ = w.Write([]byte(`{"error":"slow"}`))
			return
		}
		select {
		case <-r.Context().Done():
		case <-time.After(8 * time.Second):
		}
	})
	c.Now, c.Sleep, c.maxWait = time.Now, sleep, 1500*time.Millisecond
	c.http.Timeout = time.Hour
	start := time.Now()
	_, err := get(t, c, true)
	if time.Since(start) > 4*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
	if err == nil || err.Status != 429 || err.Exit != 4 || err.Message != "slow" {
		t.Errorf("err = %+v", err)
	}
}

func TestWaitDeadlineWithoutAnEarlierErrorReportsNoAnswer(t *testing.T) {
	c, _, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(8 * time.Second):
		}
	})
	c.Now, c.maxWait = time.Now, 100*time.Millisecond
	c.http.Timeout = time.Hour
	start := time.Now()
	_, err := get(t, c, true)
	if time.Since(start) > 4*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
	if err == nil || err.Status != 0 || err.Exit != 1 || !strings.Contains(err.Message, "no answer") {
		t.Errorf("err = %+v", err)
	}
}

func TestWaitCountsRequestTimeAgainstTheBudget(t *testing.T) {
	var ft *fakeTime
	var c *Client
	c, ft, _, _ = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		ft.now = ft.now.Add(30 * time.Second)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(429)
	})
	_, err := get(t, c, true)
	if err == nil || err.Status != 429 {
		t.Fatalf("err = %+v", err)
	}
	if want := []time.Duration{120 * time.Second, 120 * time.Second, 120 * time.Second}; fmt.Sprint(ft.slept) != fmt.Sprint(want) {
		t.Errorf("slept %v, want %v", ft.slept, want)
	}
}

func TestWaitReachesAnAnswerThatArrivesAfterFiveMinutesOfRequestTime(t *testing.T) {
	var ft *fakeTime
	var start time.Time
	var calls int
	c, ft, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		ft.now = ft.now.Add(2 * time.Second)
		if start.IsZero() {
			start = ft.now
		}
		if ft.now.Sub(start) < 5*time.Minute {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(202)
			_, _ = w.Write([]byte(`{"status":"computing","last_failed_at":null}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	out, err := get(t, c, true)
	if err != nil || string(out) != `{"ok":true}` {
		t.Fatalf("out=%q err=%+v after %d calls and %v of sleep", out, err, calls, ft.slept)
	}
	if ft.total() < 5*time.Minute || ft.total() > 10*time.Minute {
		t.Errorf("slept %v in total", ft.total())
	}
}

func TestWaitStopsWhenTheSleepIsInterrupted(t *testing.T) {
	h, calls := sequence(429, 200)
	c, ft, _, _ := newTest(t, h)
	ft.fail = context.Canceled
	ctx, cancel := context.WithCancel(context.Background())
	ft.onSleep = cancel
	_, err := c.Get(ctx, "/api/v1/me", true)
	if err == nil || err.Exit != 130 || err.Status != 0 || !strings.Contains(err.Message, "cancelled") {
		t.Errorf("err = %+v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d", calls.Load())
	}
}

func TestSleepHonoursTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if err := sleep(context.Background(), time.Millisecond); err != nil {
		t.Errorf("err = %v", err)
	}
}

func TestRetryAfterHeaderParsing(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	for in, want := range map[string]*int{
		"": nil, "5": ptr(5), "0": ptr(0), "600": ptr(600), "-1": nil, "x": nil, "1.5": nil, " 7": nil,
		"99999999999999999999": ptr(maxRetryAfter), "-99999999999999999999": nil, "9223372036854775808": ptr(maxRetryAfter),
		"2000000": ptr(maxRetryAfter), strconv.Itoa(maxRetryAfter + 1): ptr(maxRetryAfter), strconv.Itoa(maxRetryAfter): ptr(maxRetryAfter),
		now.Add(30 * time.Second).Format(http.TimeFormat):                      ptr(30),
		now.Add(30*time.Second + 400*time.Millisecond).Format(http.TimeFormat): ptr(30),
		now.Format(http.TimeFormat):                                            ptr(0),
		now.Add(-time.Hour).Format(http.TimeFormat):                            ptr(0),
		now.Add(100 * 365 * 24 * time.Hour).Format(http.TimeFormat):            ptr(maxRetryAfter),
		now.Add(90 * time.Second).Format(time.RFC850):                          ptr(90),
		now.Add(90 * time.Second).Format(time.ANSIC):                           ptr(90),
		"Mon, 01 Jan 2030 00:01:30 GMT garbage":                                nil,
	} {
		got := parseRetryAfter(in, now)
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
}

func TestWaitSleepsAtLeastOneSecondForARetryAfterOfZero(t *testing.T) {
	var n atomic.Int32
	c, ft, log, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	if _, err := get(t, c, true); err != nil {
		t.Fatal(err)
	}
	if len(ft.slept) != 1 || ft.slept[0] != time.Second || log.String() != "otherlode: service unavailable; retrying in 1 s\n" {
		t.Errorf("slept %v, log %q", ft.slept, log)
	}
}

func TestWaitHonoursAnHTTPDateRetryAfter(t *testing.T) {
	var ft *fakeTime
	var n atomic.Int32
	var c *Client
	c, ft, log, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Date", ft.now.Format(http.TimeFormat))
			w.Header().Set("Retry-After", ft.now.Add(30*time.Second).Format(http.TimeFormat))
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	if _, err := get(t, c, true); err != nil {
		t.Fatal(err)
	}
	if len(ft.slept) != 1 || ft.slept[0] != 30*time.Second || log.String() != "otherlode: too many requests; retrying in 30 s\n" {
		t.Errorf("slept %v, log %q", ft.slept, log)
	}
}

func TestWaitSleepsOneSecondForAnHTTPDateInThePast(t *testing.T) {
	var ft *fakeTime
	var n atomic.Int32
	var c *Client
	c, ft, _, _ = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Date", ft.now.Format(http.TimeFormat))
			w.Header().Set("Retry-After", ft.now.Add(-time.Hour).Format(http.TimeFormat))
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	if _, err := get(t, c, true); err != nil || len(ft.slept) != 1 || ft.slept[0] != time.Second {
		t.Errorf("err = %v, slept %v", err, ft.slept)
	}
}

func TestErrorReportsAnHTTPDateRetryAfterAsSeconds(t *testing.T) {
	var ft *fakeTime
	var c *Client
	c, ft, _, _ = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Date"] = nil
		w.Header().Set("Retry-After", ft.now.Add(45*time.Second).Format(http.TimeFormat))
		w.WriteHeader(429)
	})
	_, err := get(t, c, false)
	if err == nil || err.RetryAfter == nil || *err.RetryAfter != 45 {
		t.Errorf("err = %+v", err)
	}
}

func TestHTTPDateRetryAfterIsMeasuredFromTheDateHeader(t *testing.T) {
	skew := time.Date(2031, 6, 1, 12, 0, 0, 0, time.UTC)
	c, _, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", skew.Format(http.TimeFormat))
		w.Header().Set("Retry-After", skew.Add(20*time.Second).Format(http.TimeFormat))
		w.WriteHeader(429)
	})
	_, err := get(t, c, false)
	if err == nil || err.RetryAfter == nil || *err.RetryAfter != 20 {
		t.Errorf("err = %+v", err)
	}
	c, _, _, _ = newTest(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", "not a date")
		w.Header().Set("Retry-After", c.Now().Add(20*time.Second).Format(http.TimeFormat))
		w.WriteHeader(429)
	})
	if _, err := get(t, c, false); err == nil || err.RetryAfter == nil || *err.RetryAfter != 20 {
		t.Errorf("a bad Date header: err = %+v", err)
	}
}

func TestHTTPDateRetryAfterRoundsUp(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	for offset, want := range map[time.Duration]int{
		0: 30, 400 * time.Millisecond: 30, 600 * time.Millisecond: 30, 999 * time.Millisecond: 30, -time.Millisecond: 31,
	} {
		date := now.Add(30 * time.Second).Format(http.TimeFormat)
		got := parseRetryAfter(date, now.Add(offset))
		if got == nil {
			t.Fatalf("offset %v: nil", offset)
		}
		if *got != want {
			t.Errorf("offset %v: got %d, want %d", offset, *got, want)
		}
	}
}

func TestRetryAfterIsNeverAboveOneCap(t *testing.T) {
	for _, header := range []string{"1048577", "2000000", "99999999999999999999", time.Date(2400, 1, 1, 0, 0, 0, 0, time.UTC).Format(http.TimeFormat)} {
		c, _, _, _ := newTest(t, reply(429, ``, "Retry-After", header))
		_, err := get(t, c, false)
		if err == nil || err.RetryAfter == nil || *err.RetryAfter != maxRetryAfter {
			t.Errorf("%s: err = %+v", header, err)
		}
	}
}

const failedAt = "2030-01-02T03:04:05Z"

func TestAcceptedAnswerCarriesLastFailedAt(t *testing.T) {
	c, _, _, _ := newTest(t, reply(202, `{"status":"computing","last_failed_at":"`+failedAt+`"}`, "Retry-After", "60"))
	_, err := get(t, c, false)
	if err == nil || err.LastFailedAt == nil || *err.LastFailedAt != failedAt {
		t.Fatalf("err = %+v", err)
	}
	if want := "otherlode: the scope's snapshot is still computing (HTTP 202); retry in 60 s; the last refresh failed at " + failedAt; !strings.HasPrefix(err.Text(), want) {
		t.Errorf("text = %q", err.Text())
	}
	var obj map[string]any
	if json.Unmarshal(err.JSON(), &obj) != nil || obj["last_failed_at"] != failedAt {
		t.Errorf("json = %s", err.JSON())
	}
}

func TestLastFailedAtIsNullWhenAbsentOrNotRFC3339(t *testing.T) {
	for name, body := range map[string]string{
		"null":           `{"status":"computing","last_failed_at":null}`,
		"absent":         `{"status":"computing"}`,
		"not a string":   `{"last_failed_at":12}`,
		"not a time":     `{"last_failed_at":"yesterday"}`,
		"date only":      `{"last_failed_at":"2030-01-02"}`,
		"with a control": `{"last_failed_at":"2030-01-02T03:04:05Z\u001b[31m"}`,
		"padded":         `{"last_failed_at":" 2030-01-02T03:04:05Z"}`,
		"too long":       `{"last_failed_at":"2030-01-02T03:04:05.` + strings.Repeat("1", 200) + `Z"}`,
		"not JSON":       `computing`,
	} {
		c, _, _, _ := newTest(t, reply(202, body, "Retry-After", "60"))
		_, err := get(t, c, false)
		if err == nil || err.LastFailedAt != nil {
			t.Errorf("%s: err = %+v", name, err)
			continue
		}
		if strings.Contains(err.Text(), "last refresh") || !strings.Contains(string(err.JSON()), `"last_failed_at":null`) {
			t.Errorf("%s: text = %q, json = %s", name, err.Text(), err.JSON())
		}
	}
}

func TestLastFailedAtIsReadOnlyFromAnAcceptedAnswer(t *testing.T) {
	c, _, _, _ := newTest(t, reply(503, `{"error":"busy","last_failed_at":"`+failedAt+`"}`))
	if _, err := get(t, c, false); err == nil || err.LastFailedAt != nil {
		t.Errorf("err = %+v", err)
	}
}

func TestWaitLineNamesTheLastFailureAndWaitContinues(t *testing.T) {
	var n atomic.Int32
	c, ft, log, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) <= 2 {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(202)
			_, _ = w.Write([]byte(`{"status":"computing","last_failed_at":"` + failedAt + `"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	out, err := get(t, c, true)
	if err != nil || string(out) != `{"ok":true}` || len(ft.slept) != 2 {
		t.Fatalf("out=%q err=%+v slept=%v", out, err, ft.slept)
	}
	want := "otherlode: the scope's snapshot is still computing; the last refresh failed at " + failedAt + "; retrying in 60 s\n"
	if log.String() != want+want {
		t.Errorf("log = %q", log)
	}
}

func TestHints(t *testing.T) {
	const snapshot = "Read a scope that a snapshot serves."
	for _, tt := range []struct {
		status int
		source string
		wait   bool
		want   string
	}{
		{404, "", false, `list-services`},
		{404, "", false, `--namespace`},
		{401, KeyEnv, false, `OTHERLODE_READ_KEY`},
		{401, KeyStdin, false, `stdin`},
		{202, "", false, `--wait`},
		{429, "", false, `--wait`},
		{503, "", false, `--wait`},
		{422, "", false, snapshot},
		{504, "", false, snapshot},
		{422, "", true, snapshot},
		{404, "", true, `list-services`},
		{401, KeyEnv, true, `OTHERLODE_READ_KEY`},
		{500, "", false, ``},
		{400, "", false, ``},
		{403, "", false, ``},
		{202, "", true, ``},
		{429, "", true, ``},
		{503, "", true, ``},
	} {
		h, _ := sequence(tt.status)
		c, _, _, _ := newTest(t, h)
		c.KeySource = tt.source
		_, err := get(t, c, tt.wait)
		if err == nil {
			t.Fatalf("%d: no error", tt.status)
		}
		text := err.Text()
		switch {
		case tt.want == "":
			if err.Hint != "" || strings.Contains(text, "\n") {
				t.Errorf("%d wait=%v: hint %q", tt.status, tt.wait, err.Hint)
			}
		case !strings.Contains(err.Hint, tt.want) || !strings.HasSuffix(text, "\n"+err.Hint) || strings.Count(text, "\n") != 1:
			t.Errorf("%d wait=%v: hint %q, text %q, want %q", tt.status, tt.wait, err.Hint, text, tt.want)
		}
		if strings.Contains(string(err.JSON()), err.Hint) && err.Hint != "" {
			t.Errorf("%d: json holds the hint: %s", tt.status, err.JSON())
		}
	}
}

func TestSnapshotHintClaimsOnlyWhatHoldsForEveryLiveReadFailure(t *testing.T) {
	h, _ := sequence(422)
	c, _, _, _ := newTest(t, h)
	_, err := get(t, c, false)
	if err == nil {
		t.Fatal("no error")
	}
	for _, claim := range []string{"narrow", "smaller", "retry", "again"} {
		if strings.Contains(strings.ToLower(err.Hint), claim) {
			t.Errorf("hint %q makes a claim about %q", err.Hint, claim)
		}
	}
}

func TestErrorTextHasOneLinePlusTheHint(t *testing.T) {
	e := Error{Status: 404, Message: "service not found", Hint: "Try this.", Exit: 6}
	if got, want := e.Text(), "otherlode: service not found (HTTP 404)\nTry this."; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if got := string(e.JSON()); strings.Contains(got, "Try this") {
		t.Errorf("json = %s", got)
	}
}

func TestCtrlCDuringARetriedRequestExitsAs130(t *testing.T) {
	var n atomic.Int32
	arrived := make(chan struct{})
	c, _, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			return
		}
		close(arrived)
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-arrived; cancel() }()
	_, err := c.Get(ctx, "/api/v1/me", true)
	if err == nil || err.Exit != ExitInterrupted || err.Status != 0 || !strings.Contains(err.Message, "cancelled") {
		t.Errorf("err = %+v", err)
	}
}

func TestErrorBodyIsReadUpToOneMiB(t *testing.T) {
	if maxErrorBody != 1<<20 {
		t.Fatalf("maxErrorBody = %d", maxErrorBody)
	}
	pad := func(n int) string { return strings.Repeat(" ", n) }
	within := `{"error":"inside"}`
	c, _, _, _ := newTest(t, reply(400, pad(maxErrorBody-len(within))+within))
	if _, err := get(t, c, false); err == nil || err.Message != "inside" {
		t.Errorf("a body of exactly the limit: err = %+v", err)
	}
	c, _, _, _ = newTest(t, reply(400, pad(maxErrorBody-len(within)+1)+within))
	if _, err := get(t, c, false); err == nil || err.Message != "bad request" {
		t.Errorf("a body one byte over the limit: err = %+v", err)
	}
}

func TestHTTPDialTimeoutIsThirtySeconds(t *testing.T) {
	c := New("http://localhost:1", testKey, "ua")
	if c.dialer == nil || c.dialer.Timeout != 30*time.Second {
		t.Fatalf("dialer = %+v", c.dialer)
	}
	tr := c.http.Transport.(*http.Transport)
	if tr.DialContext == nil {
		t.Error("the transport does not dial through the dialer")
	}
}

func TestTooLargeMessageNamesTheLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("sends 64 MiB")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := []byte(strings.Repeat("x", 1<<20))
		for i := 0; i < 65; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	_, err := New(srv.URL, testKey, "ua").Get(context.Background(), "/api/v1/me", false)
	if err == nil || err.Status != 200 || err.Exit != 1 || err.Message != "response is too large: over 64 MiB" {
		t.Errorf("err = %+v", err)
	}
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestTransportErrorReportsANetworkTimeoutAsNoAnswer(t *testing.T) {
	c := New("https://x.example", testKey, "ua")
	for _, cause := range []error{timeoutError{}, &url.Error{Op: "Get", URL: "https://x.example/api/v1/me", Err: timeoutError{}}} {
		if err := c.transportError(cause); err.Message != "no answer from the server in time" || err.Exit != 1 {
			t.Errorf("%v: %+v", cause, err)
		}
	}
}

func TestTransportErrorDropsTheURL(t *testing.T) {
	c := New("https://x.example", testKey, "ua")
	err := c.transportError(&url.Error{Op: "Get", URL: "https://x.example/api/v1/services/secret-name/never-hit", Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}})
	if err.Message != "could not reach the server: dial tcp: connection refused" {
		t.Errorf("message = %q", err.Message)
	}
	c, _, _, srv := newTest(t, reply(200, `{}`))
	srv.Close()
	_, gerr := c.Get(context.Background(), "/api/v1/services/secret-name/never-hit", false)
	if gerr == nil || strings.Contains(gerr.Message, "secret-name") || strings.Contains(gerr.Message, "/api/v1") || strings.Contains(gerr.Message, "Get ") {
		t.Errorf("err = %+v", gerr)
	}
}

func TestNetworkFailureOnARetryIsReportedAsItself(t *testing.T) {
	var n atomic.Int32
	c, _, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			_, _ = w.Write([]byte(`{"error":"slow"}`))
			return
		}
		panic(http.ErrAbortHandler)
	})
	_, err := get(t, c, true)
	if err == nil || err.Status != 0 || err.Exit != 1 || !strings.HasPrefix(err.Message, "could not reach the server") {
		t.Errorf("err = %+v", err)
	}
}

type gotHeaders struct {
	next http.RoundTripper
	got  chan struct{}
}

func (g gotHeaders) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := g.next.RoundTrip(r)
	if err == nil {
		close(g.got)
	}
	return resp, err
}

func TestCancelWhileReadingAnErrorBodyIsInterruptedNotTheStatus(t *testing.T) {
	c, _, _, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "1")
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(429)
		_, _ = w.Write([]byte(`{"error":`))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	got := make(chan struct{})
	c.http.Transport = gotHeaders{c.http.Transport, got}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-got; time.Sleep(20 * time.Millisecond); cancel() }()
	_, err := c.Get(ctx, "/api/v1/me", false)
	if err == nil || err.Exit != ExitInterrupted || err.Status != 0 {
		t.Errorf("err = %+v", err)
	}
}

func TestHintIsStrippedBeforeItIsPrinted(t *testing.T) {
	e := Error{Message: "m", Hint: "do \x1b[31mthis\u202e now", Exit: 1}
	if got := e.Text(); strings.ContainsAny(got, "\x1b\u202e") || !strings.HasSuffix(got, "\ndo [31mthis now") {
		t.Errorf("text = %q", got)
	}
}

func TestNoWaitHintWhenRetryAfterIsLongerThanWaitWillWait(t *testing.T) {
	for ra, wantHint := range map[string]bool{"60": true, "599": true, "600": false, "601": false, "99999": false} {
		c, _, _, _ := newTest(t, reply(429, `{}`, "Retry-After", ra))
		_, err := get(t, c, false)
		if err == nil || (err.Hint != "") != wantHint {
			t.Errorf("Retry-After %s: err = %+v", ra, err)
		}
	}
	c, _, _, _ := newTest(t, reply(429, `{}`))
	if _, err := get(t, c, false); err == nil || err.Hint == "" {
		t.Errorf("without Retry-After: %+v", err)
	}
}

func TestSuccessBodyRemovesTheKeyInAnyLetterCase(t *testing.T) {
	body := `{"a":"` + strings.ToUpper(testKey) + `","b":"Bearer Otl_Distinctive-Test-Key-0123456789-8c1f"}`
	c, _, _, _ := newTest(t, reply(200, body))
	out, err := get(t, c, false)
	if err != nil || strings.Contains(strings.ToLower(string(out)), strings.ToLower(testKey)) || strings.Count(string(out), "[key removed]") != 2 {
		t.Errorf("out=%s err=%+v", out, err)
	}
	c, _, _, _ = newTest(t, reply(200, `{"a":"OTL\u005fdistinctive-test-key-0123456789-8C1F"}`))
	if out, err := get(t, c, false); err == nil || out != nil {
		t.Errorf("an escaped key in capitals: out=%s err=%+v", out, err)
	}
}

func TestErrorFromAnotherPlaceRemovesTheKeyFromEveryField(t *testing.T) {
	at := "2030-01-02T03:04:05Z"
	e := Error{Status: 202, Message: "m " + strings.ToUpper(testKey), Hint: "h " + testKey, LastFailedAt: &at, Exit: 4}.WithKey(testKey)
	e.LastFailedAt = ptrStr(at + testKey)
	for _, s := range []string{e.Text(), string(e.JSON())} {
		if strings.Contains(strings.ToLower(s), strings.ToLower(testKey)) {
			t.Errorf("the key shows in %q", s)
		}
	}
	if !strings.Contains(string(e.JSON()), `"last_failed_at":"2030-01-02T03:04:05Z[key removed]"`) {
		t.Errorf("json = %s", e.JSON())
	}
}

func ptrStr(s string) *string { return &s }

func rawTCP(t *testing.T, serve func(conn net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				r := bufio.NewReader(conn)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if line == "\r\n" {
						break
					}
				}
				serve(conn)
			}()
		}
	}()
	return "http://" + ln.Addr().String()
}

func rawClient(t *testing.T, raw string) *Client {
	t.Helper()
	c := New(rawTCP(t, func(conn net.Conn) { _, _ = io.WriteString(conn, raw) }), testKey, "ua")
	c.Log = io.Discard
	return c
}

func TestAnUpgradeAnswerIsRefusedAndItsConnectionClosed(t *testing.T) {
	for _, wait := range []bool{false, true} {
		release := make(chan struct{})
		c := New(rawTCP(t, func(conn net.Conn) {
			_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: x\r\nConnection: Upgrade\r\n\r\n")
			<-release
		}), testKey, "ua")
		t.Cleanup(func() { close(release) })
		done := make(chan *Error, 1)
		go func() { _, err := get(t, c, wait); done <- err }()
		select {
		case err := <-done:
			if err == nil || err.Status != 101 || err.Exit != ExitFailure || err.Text() != "otherlode: unexpected status (HTTP 101)" {
				t.Errorf("wait=%v: err = %+v", wait, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("wait=%v: Get hangs on a 101 answer", wait)
		}
	}
}

type cancelAtEOF struct {
	cancel func()
	r      io.Reader
}

func (c cancelAtEOF) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if err == io.EOF {
		c.cancel()
	}
	return n, err
}

func (cancelAtEOF) Close() error { return nil }

type bodyRoundTripper func(*http.Request) *http.Response

func (f bodyRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func TestACancelAfterTheWholeBodyIsReadIsInterruptedNotOutput(t *testing.T) {
	for name, body := range map[string]string{
		"plain":       `{"a":[1,2,3]}`,
		"holds a key": `{"a":"` + testKey + `"}`,
		"escapes":     `{"a":"x\u0041"}`,
	} {
		ctx, cancel := context.WithCancel(context.Background())
		c := New("https://x.example", testKey, "ua")
		c.http.Transport = bodyRoundTripper(func(r *http.Request) *http.Response {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: cancelAtEOF{cancel, strings.NewReader(body)}, Request: r}
		})
		out, err := c.Get(ctx, "/api/v1/me", false)
		if err == nil || out != nil || err.Exit != ExitInterrupted || err.Status != 0 {
			t.Errorf("%s: out=%q err=%+v", name, out, err)
		}
	}
}

func TestARedirectWithALocationThatDoesNotParseIsReportedAsARedirect(t *testing.T) {
	for _, status := range []int{301, 302, 303, 307, 308} {
		for _, loc := range []string{"http://%zz", "http://[::1", "http://a b/", ":x"} {
			c := rawClient(t, fmt.Sprintf("HTTP/1.1 %d Found\r\nLocation: %s\r\nContent-Length: 0\r\n\r\n", status, loc))
			_, err := get(t, c, true)
			if err == nil || err.Status != status || err.Exit != ExitFailure || err.Message != "server answered with a redirect" {
				t.Errorf("%d %q: err = %+v", status, loc, err)
			}
		}
	}
}

func TestABodyThatIsCutOffIsReportedWithTheStatus(t *testing.T) {
	for name, tt := range map[string]struct {
		raw    string
		status int
		exit   int
		msg    string
	}{
		"success, short":         {"HTTP/1.1 200 OK\r\nContent-Length: 200\r\n\r\n{\"a\":", 200, ExitFailure, "the answer was cut off"},
		"success, chunked":       {"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n5\r\n{\"a\":", 200, ExitFailure, "the answer was cut off"},
		"failure, short":         {"HTTP/1.1 401 Bad\r\nContent-Length: 200\r\n\r\n{\"error\":", 401, 3, "unauthorized"},
		"other status, short":    {"HTTP/1.1 500 Bad\r\nContent-Length: 200\r\n\r\n{", 500, ExitFailure, "internal server error"},
		"failure, bad chunk len": {"HTTP/1.1 404 Bad\r\nTransfer-Encoding: chunked\r\n\r\nzz\r\n", 404, 6, "not found"},
	} {
		_, err := get(t, rawClient(t, tt.raw), false)
		if err == nil || err.Status != tt.status || err.Exit != tt.exit || err.Message != tt.msg {
			t.Errorf("%s: err = %+v", name, err)
		}
	}
	_, err := get(t, rawClient(t, "HTTP/1.1 503 Bad\r\nRetry-After: 7\r\nContent-Length: 200\r\n\r\n{"), false)
	if err == nil || err.Exit != 4 || err.RetryAfter == nil || *err.RetryAfter != 7 {
		t.Errorf("cut-off 503: err = %+v, want exit 4 and its Retry-After", err)
	}
}

func TestAProxyThatRefusesIsNamedAndNotTheServer(t *testing.T) {
	for _, status := range []int{302, 403, 407, 502} {
		proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "proxy text", status)
		}))
		u, _ := url.Parse(proxy.URL)
		c := New("https://x.example", testKey, "ua")
		c.http.Transport.(*http.Transport).Proxy = http.ProxyURL(u)
		_, err := get(t, c, false)
		proxy.Close()
		want := "could not reach the server: the proxy refused the connection with status " + strconv.Itoa(status)
		if err == nil || err.Status != 0 || err.Exit != ExitFailure || err.Message != want {
			t.Errorf("%d: err = %+v, want %q", status, err, want)
		}
	}
}

func TestHTTPSToAPlainHTTPServerSaysSo(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	_, err := get(t, New(strings.Replace(srv.URL, "http://", "https://", 1), testKey, "ua"), false)
	if err == nil || !strings.Contains(err.Message, "HTTP response to HTTPS client") {
		t.Errorf("err = %+v", err)
	}
}

func TestUnlessDoneLeavesWorkThatOutlivesTheContext(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan struct{})
	go func() { <-started; cancel() }()
	returned := make(chan bool, 1)
	go func() {
		_, ok := unlessDone(ctx, func() int { close(started); <-release; return 1 })
		returned <- ok
	}()
	select {
	case ok := <-returned:
		if ok {
			t.Error("unlessDone reported a result from work that had not ended")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("unlessDone waited for the work after the context ended")
	}
	if v, ok := unlessDone(t.Context(), func() int { return 7 }); v != 7 || !ok {
		t.Errorf("unlessDone = %d, %v, want 7, true", v, ok)
	}
}

func TestATransportErrorFromTheServersBytesPrintsNoServerText(t *testing.T) {
	zw := "otl_distinctive\u200b-test-key-0123456789-8c1f"
	for name, raw := range map[string]string{
		"bad status line":    "HTTP/1.1 " + zw + " x\r\n\r\n",
		"bad version":        zw + " 200 OK\r\n\r\n",
		"bad header":         "HTTP/1.1 200 OK\r\n" + zw + "\r\n\r\n",
		"bad content length": "HTTP/1.1 200 OK\r\nContent-Length: " + zw + "\r\n\r\n",
	} {
		_, err := get(t, rawClient(t, raw), false)
		if err == nil || err.Status != 0 || err.Exit != ExitFailure || err.Message != "the server sent an invalid HTTP response" {
			t.Errorf("%s: err = %+v", name, err)
		}
	}
	c := New("https://x.example", testKey, "ua")
	for _, cause := range []error{
		errors.New(`http2: server sent GOAWAY and closed the connection; LastStreamID=1, ErrCode=PROTOCOL_ERROR, debug="` + zw + `"`),
		errors.New(`stream error: stream ID 1; INTERNAL_ERROR; received from peer ` + zw),
		&url.Error{Op: "Get", URL: "https://x.example/", Err: fmt.Errorf("net/http: HTTP/1.x transport connection broken: malformed HTTP response %q", zw)},
	} {
		if err := c.transportError(cause); err.Message != "the server sent an invalid HTTP response" {
			t.Errorf("%v: %+v", cause, err)
		}
	}
}

func TestDialDNSTLSAndTimeoutErrorsKeepTheirDetail(t *testing.T) {
	c := New("https://x.example", testKey, "ua")
	for cause, want := range map[error]string{
		&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}:                                                                "could not reach the server: dial tcp: connection refused",
		&net.DNSError{Err: "no such host", Name: "x.example", IsNotFound: true}:                                                                    "could not reach the server: lookup x.example: no such host",
		&url.Error{Op: "Get", URL: "https://x.example/", Err: &tls.CertificateVerificationError{Err: errors.New("x509: certificate has expired")}}: "could not reach the server: tls: failed to verify certificate: x509: certificate has expired",
		tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"}:                                                              "could not reach the server: tls: first record does not look like a TLS handshake",
		io.ErrUnexpectedEOF: "could not reach the server: unexpected EOF",
		io.EOF:              "could not reach the server: EOF",
	} {
		if err := c.transportError(cause); err.Message != want {
			t.Errorf("%v: message = %q, want %q", cause, err.Message, want)
		}
	}
	if err := c.transportError(timeoutError{}); err.Message != "no answer from the server in time" {
		t.Errorf("timeout: %+v", err)
	}
}

func TestErrorStringsAreTheStrippedTextEvenWhenAnEscapeSitsBesideLetters(t *testing.T) {
	e := Error{Status: 400, Message: "a\x1bb\nc\td\u2028e\r\nf\u200bg", Exit: 2}
	var obj struct{ Error string }
	if err := json.Unmarshal(e.JSON(), &obj); err != nil {
		t.Fatal(err)
	}
	if want := "ab c d e  fg"; obj.Error != want || e.Text() != "otherlode: "+want+" (HTTP 400)" {
		t.Errorf("json error = %q, text = %q, want %q", obj.Error, e.Text(), want)
	}
	if strings.Contains(string(e.JSON()), `\u`) || strings.Contains(string(e.JSON()), `\n`) {
		t.Errorf("json = %s", e.JSON())
	}
	at := "2030-01-02T03:04:05Z"
	e = Error{Status: 202, Message: "m", LastFailedAt: &at, Exit: 4}
	e.LastFailedAt = ptrStr("x\x1b\ny")
	var o2 struct {
		LastFailedAt string `json:"last_failed_at"`
	}
	if err := json.Unmarshal(e.JSON(), &o2); err != nil || o2.LastFailedAt != "x y" {
		t.Errorf("last_failed_at = %q, %v", o2.LastFailedAt, err)
	}
	for name, msg := range map[string]string{
		"newline between letters":   "otl_distinctive-test-key-0123456789-\n8c1f",
		"escape inside":             "otl_distinctive-test-key-0123\x1b456789-8c1f",
		"escape and zero width mix": "otl_distinctive\u200b-test-key-0123456789-8c1f",
	} {
		e := Error{Status: 400, Message: msg, Exit: 2}.WithKey(testKey)
		for _, s := range []string{e.Text(), string(e.JSON())} {
			if strings.Contains(strings.ToLower(text.Strip(s)), strings.ToLower(testKey)) {
				t.Errorf("%s: %q", name, s)
			}
		}
	}
}

func TestTheFinishedLineIsRedactedNotItsParts(t *testing.T) {
	e := Error{Status: 429, Message: "x", Hint: "y", Exit: 4}.WithKey("x (HTTP 429)")
	if got := e.Text(); strings.Contains(got, "x (HTTP 429)") {
		t.Errorf("text = %q", got)
	}
	e = Error{Message: "ab", Hint: "cd", Exit: 1}.WithKey("otherlode: ab")
	if got := e.Text(); strings.Contains(got, "otherlode: ab") {
		t.Errorf("text = %q", got)
	}
}

func TestSuccessBodyThatStillHoldsTheKeyAfterTheReplacementIsAnError(t *testing.T) {
	for _, key := range []string{"[key removed]", "[KEY REMOVED]"} {
		for _, body := range []string{`{"a":"[key removed]"}`, `{"a":"[KEY Removed]"}`, `{"a":"y [key removed]"}`} {
			c := New("https://x.example", key, "ua")
			srv := httptest.NewServer(reply(200, body))
			t.Cleanup(srv.Close)
			c.base = srv.URL
			out, err := get(t, c, false)
			if err == nil || out != nil || err.Exit != 1 || err.Message != "response held the read key and could not be printed" {
				t.Errorf("key %q body %s: out=%q err=%+v", key, body, out, err)
			}
		}
	}
}

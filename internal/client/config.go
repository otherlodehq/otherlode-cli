// Package client makes the CLI's read-only requests to the server.
package client

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// DefaultServer is the server URL used when OTHERLODE_SERVER_URL is unset.
const DefaultServer = "https://app.otherlode.dev"

const maxKeyLine = 4096

// Errors from ReadKey. Their messages never hold the key.
var (
	ErrNoKey      = errors.New("no read key: pass it on stdin with --key-stdin or set OTHERLODE_READ_KEY")
	ErrNoStdinKey = errors.New("stdin held no read key")
	ErrBadKey     = errors.New("the read key holds a refused character")
	ErrShortKey   = errors.New("the read key is too short")
	ErrKeyTooLong = errors.New("the first line of stdin is longer than 4 KiB")
)

// ParseServer checks the value of OTHERLODE_SERVER_URL and returns the base
// URL without a trailing slash. It accepts https, and http only to a loopback
// host. The error never holds the value.
func ParseServer(raw string) (string, error) {
	refuse := func(why string) (string, error) {
		return "", fmt.Errorf("OTHERLODE_SERVER_URL is not valid: %s", why)
	}
	u, err := url.Parse(raw)
	switch {
	case strings.ContainsFunc(raw, func(r rune) bool { return r < 0x21 || r > 0x7e }):
		return refuse("it must hold only printable ASCII characters")
	case err != nil:
		return refuse("it is not a URL")
	case u.Opaque != "" || u.Host == "" || u.Hostname() == "":
		return refuse("it needs a scheme and a host, such as https://app.otherlode.dev")
	case u.User != nil:
		return refuse("it must not hold a user name or password")
	case u.RawQuery != "" || u.ForceQuery:
		return refuse("it must not hold a query")
	case u.Fragment != "" || strings.Contains(raw, "#"):
		return refuse("it must not hold a fragment")
	case u.Path != "" && u.Path != "/" || u.RawPath != "":
		return refuse("it must not hold a path")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !loopback(u.Hostname()) {
			return refuse("http is allowed only to localhost, 127.0.0.0/8 or ::1")
		}
	default:
		return refuse("the scheme must be https")
	}
	return u.Scheme + "://" + u.Host, nil
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Zone() == "" && !ip.Is4In6() && ip.IsLoopback()
}

type badKey struct{ source string }

func (e badKey) Error() string {
	return "the read key from " + e.source + " holds a character the CLI refuses: it takes letters, digits and the characters - _ + / = and the full stop"
}

func (badKey) Unwrap() error { return ErrBadKey }

// MinKeyLength is the length in bytes of the shortest read key.
const MinKeyLength = 32

type shortKey struct{ source string }

func (e shortKey) Error() string {
	return "the read key from " + e.source + " is shorter than the minimum of 32 bytes"
}

func (shortKey) Unwrap() error { return ErrShortKey }

// ReadKey returns the read key. With fromStdin it reads the first line of
// stdin, up to 4 KiB, and ignores env. Otherwise it returns env. It trims
// trailing spaces and line breaks from either source.
func ReadKey(env string, stdin io.Reader, fromStdin bool) (string, error) {
	key, source := strings.TrimRight(env, "\r\n "), KeyEnv
	if fromStdin {
		source = KeyStdin
		line, err := bufio.NewReaderSize(stdin, maxKeyLine+2).ReadSlice('\n')
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			return "", ErrKeyTooLong
		case err != nil && !errors.Is(err, io.EOF):
			return "", fmt.Errorf("cannot read the key from stdin: %w", err)
		}
		key = strings.TrimRight(string(line), "\r\n ")
		if key == "" {
			return "", ErrNoStdinKey
		}
		if len(key) > maxKeyLine {
			return "", ErrKeyTooLong
		}
	}
	if key == "" {
		return "", ErrNoKey
	}
	for i := 0; i < len(key); i++ {
		if !keyByte(key[i]) {
			return "", badKey{source}
		}
	}
	if len(key) < MinKeyLength {
		return "", shortKey{source}
	}
	return key, nil
}

func keyByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.IndexByte("-_+/=.", b) >= 0
}

var signalGrace = 100 * time.Millisecond

// ReadKeyContext is ReadKey that returns the context's error as soon as the
// context ends, even while stdin blocks. When the read fails, it waits up to
// 100 ms for the context before it reports the failure.
func ReadKeyContext(ctx context.Context, env string, stdin io.Reader, fromStdin bool) (string, error) {
	if !fromStdin {
		return ReadKey(env, stdin, false)
	}
	type result struct {
		key string
		err error
	}
	done := make(chan result, 1)
	go func() {
		key, err := ReadKey(env, stdin, true)
		done <- result{key, err}
	}()
	var r result
	select {
	case r = <-done:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if r.err != nil && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(signalGrace):
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return r.key, r.err
}

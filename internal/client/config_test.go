package client

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestParseServerAccepts(t *testing.T) {
	for _, raw := range []string{
		"https://app.otherlode.dev", "https://app.otherlode.dev/", "https://example.com:8443",
		"http://localhost:4320", "http://LOCALHOST", "http://127.0.0.1:4320", "http://127.9.9.9/", "http://[::1]:4320",
		"https://[2001:db8::1]:443", "https://127.0.0.1",
	} {
		u, err := ParseServer(raw)
		if err != nil {
			t.Errorf("%q: %v", raw, err)
			continue
		}
		if strings.HasSuffix(u, "/") || !strings.HasPrefix(u, "http") {
			t.Errorf("%q: base = %q", raw, u)
		}
	}
	if u, _ := ParseServer("https://app.otherlode.dev/"); u != "https://app.otherlode.dev" {
		t.Errorf("base = %q", u)
	}
}

func TestParseServerRefuses(t *testing.T) {
	for name, raw := range map[string]string{
		"empty host":          "https://",
		"no scheme":           "app.otherlode.dev",
		"plain http":          "http://app.otherlode.dev",
		"plain http, private": "http://192.168.0.1",
		"http, lookalike":     "http://localhost.evil.example",
		"http, ipv4 mapped":   "http://[::ffff:127.0.0.1]",
		"http, zoned":         "http://[::1%25eth0]",
		"ftp":                 "ftp://localhost",
		"userinfo":            "https://user:pass@app.otherlode.dev",
		"user only":           "https://user@app.otherlode.dev",
		"query":               "https://app.otherlode.dev?x=1",
		"empty query":         "https://app.otherlode.dev/?",
		"fragment":            "https://app.otherlode.dev#x",
		"empty fragment":      "https://app.otherlode.dev/#",
		"path":                "https://app.otherlode.dev/api",
		"double slash":        "https://app.otherlode.dev//",
		"leading space":       " https://app.otherlode.dev",
		"control character":   "https://app.otherlode.dev\x1b[31m",
		"bidi":                "https://app.otherlode.dev\u202e",
		"opaque":              "https:app.otherlode.dev",
		"bad port":            "https://app.otherlode.dev:port",
	} {
		_, err := ParseServer(raw)
		if err == nil {
			t.Errorf("%s: %q accepted", name, raw)
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, "OTHERLODE_SERVER_URL") {
			t.Errorf("%s: error %q does not name the variable", name, msg)
		}
		for _, r := range msg {
			if r < 0x20 || r == 0x7f || r == 0x202e {
				t.Errorf("%s: error %q holds a raw control character", name, msg)
			}
		}
	}
}

func TestParseServerErrorNeverHoldsTheValue(t *testing.T) {
	for _, raw := range []string{"https://user:otl_secret-key@x.example", "otl_secret-key", "http://otl_secret-key.example", "https://x.example/otl_secret-key", "https://x.example/?k=otl_secret-key", "https://x.example/#otl_secret-key"} {
		_, err := ParseServer(raw)
		if err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "OTHERLODE_SERVER_URL") {
			t.Errorf("%q: err = %v", raw, err)
		}
	}
}

func keyFrom(t *testing.T, env, stdin string, useStdin bool) (string, error) {
	t.Helper()
	return ReadKey(env, strings.NewReader(stdin), useStdin)
}

func TestReadKeyFromTheVariable(t *testing.T) {
	got, err := keyFrom(t, "otl_abcdefghijklmnopqrstuvwxyz0123", "ignored\n", false)
	if err != nil || got != "otl_abcdefghijklmnopqrstuvwxyz0123" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestReadKeyTrimsTrailingSpacesAndLineBreaksFromBothSources(t *testing.T) {
	for _, in := range []string{"otl_abcdefghijklmnopqrstuvwxyz0123\n", "otl_abcdefghijklmnopqrstuvwxyz0123\r\n", "otl_abcdefghijklmnopqrstuvwxyz0123  ", "otl_abcdefghijklmnopqrstuvwxyz0123 \r\n \n"} {
		if got, err := ReadKey(in, nil, false); err != nil || got != "otl_abcdefghijklmnopqrstuvwxyz0123" {
			t.Errorf("variable %q: got %q, %v", in, got, err)
		}
		if got, err := ReadKey("", strings.NewReader(in), true); err != nil || got != "otl_abcdefghijklmnopqrstuvwxyz0123" {
			t.Errorf("stdin %q: got %q, %v", in, got, err)
		}
	}
	for _, in := range []string{" ", "\n", " \r\n"} {
		if _, err := ReadKey(in, nil, false); !errors.Is(err, ErrNoKey) {
			t.Errorf("variable %q: err = %v", in, err)
		}
	}
	if _, err := ReadKey(" otl_abcdefghijklmnopqrstuvwxyz0123", nil, false); !errors.Is(err, ErrBadKey) {
		t.Errorf("a leading space: err = %v", err)
	}
}

func TestBadKeyMessageNamesTheSourceAndTheRefusedCharacters(t *testing.T) {
	_, err := ReadKey("otl_a\"b-0123456789abcdefghijklmnopqrs", nil, false)
	_, errStdin := ReadKey("", strings.NewReader("otl_a\\b-0123456789abcdefghijklmnopqrs\n"), true)
	for source, e := range map[string]error{KeyEnv: err, KeyStdin: errStdin} {
		if !errors.Is(e, ErrBadKey) {
			t.Fatalf("%s: err = %v", source, e)
		}
		msg := e.Error()
		for _, want := range []string{source, "letters", "digits", "- _ + / =", "full stop"} {
			if !strings.Contains(msg, want) {
				t.Errorf("%s: %q lacks %q", source, msg, want)
			}
		}
		if strings.Contains(msg, "otl_") || strings.Contains(msg, " quotes") && !strings.Contains(msg, "double quotes") {
			t.Errorf("%s: %q", source, msg)
		}
	}
	if strings.Contains(errStdin.Error(), KeyEnv) || strings.Contains(err.Error(), "stdin") {
		t.Errorf("a message names the other source: %q, %q", err, errStdin)
	}
}

func TestReadKeyFromStdinWinsOverTheVariable(t *testing.T) {
	for in, want := range map[string]string{
		"otl_stdin-0123456789abcdefghijklmnop\n":              "otl_stdin-0123456789abcdefghijklmnop",
		"otl_stdin-0123456789abcdefghijklmnop\r\n":            "otl_stdin-0123456789abcdefghijklmnop",
		"otl_stdin-0123456789abcdefghijklmnop":                "otl_stdin-0123456789abcdefghijklmnop",
		"otl_stdin-0123456789abcdefghijklmnop  \r\n":          "otl_stdin-0123456789abcdefghijklmnop",
		"otl_stdin-0123456789abcdefghijklmnop\nsecond line\n": "otl_stdin-0123456789abcdefghijklmnop",
	} {
		got, err := keyFrom(t, "otl_env-0123456789abcdefghijklmnopqr", in, true)
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v", in, got, err)
		}
	}
}

func TestReadKeyStdinDoesNotWaitForEOF(t *testing.T) {
	pr, pw := io.Pipe()
	go func() { _, _ = pw.Write([]byte("otl_k-0123456789abcdefghijklmnopqrstu\n")) }()
	got, err := ReadKey("", pr, true)
	if err != nil || got != "otl_k-0123456789abcdefghijklmnopqrstu" {
		t.Errorf("got %q, %v", got, err)
	}
	pw.Close()
}

func TestReadKeyStdinLimit(t *testing.T) {
	ok := strings.Repeat("k", 4096)
	if got, err := keyFrom(t, "", ok+"\r\n", true); err != nil || got != ok {
		t.Errorf("4096 bytes: len %d, %v", len(got), err)
	}
	if _, err := keyFrom(t, "", ok+"k\n", true); !errors.Is(err, ErrKeyTooLong) {
		t.Errorf("4097 bytes: err = %v", err)
	}
	if _, err := keyFrom(t, "", strings.Repeat("k", 10000), true); !errors.Is(err, ErrKeyTooLong) {
		t.Errorf("10000 bytes without a newline: err = %v", err)
	}
}

func TestReadKeyMissing(t *testing.T) {
	for name, tt := range map[string]struct {
		env, stdin string
		useStdin   bool
	}{
		"nothing":         {"", "", false},
		"stdin not asked": {"", "otl_x\n", false},
	} {
		_, err := keyFrom(t, tt.env, tt.stdin, tt.useStdin)
		if !errors.Is(err, ErrNoKey) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	for name, stdin := range map[string]string{"empty": "", "blank line": "\n", "only spaces": "   \r\n", "only a line ending": "\r\n"} {
		_, err := keyFrom(t, "otl_env-0123456789abcdefghijklmnopqr", stdin, true)
		if !errors.Is(err, ErrNoStdinKey) || err.Error() != "stdin held no read key" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	msg := ErrNoKey.Error()
	if !strings.Contains(msg, "OTHERLODE_READ_KEY") || !strings.Contains(msg, "--key-stdin") {
		t.Errorf("message %q does not name both sources", msg)
	}
}

func TestReadKeyTakesOnlyHexBase64AndBase64URLCharacters(t *testing.T) {
	for _, ok := range []string{"otl_AZaz09-_+/=.AZaz09-_+/=.AZaz09", strings.Repeat("a", 32), strings.Repeat("A1+/", 8) + "==", strings.Repeat("a.b-", 8)} {
		if got, err := ReadKey(ok, nil, false); err != nil || got != ok {
			t.Errorf("%q: got %q, %v", ok, got, err)
		}
	}
}

func TestReadKeyRefusesWhitespaceAndControlCharacters(t *testing.T) {
	for _, bad := range []string{"otl a", "otl\tb", "otl\x00a", "otl\x1ba", "otl\x7fa", "otl\u00a0a", "otl\u2028a", "otl\u202ea", "otl\u200ba", "otl\xffa", " otl_a", "otl\ra", "\totl", "otl\"a", "otl\\a", "otl\u00e9", "otl\u00ff", "\u00e9", "otl!a", "otl@a", "otl#a", "otl$a", "otl%a", "otl&a", "otl*a", "otl[a", "otl]a", "otl:a", "otl;a", "otl,a", "otl~a", "otl'a", "otl<a", "otl>a", "otl?a", "otl|a", "otl^a", "otl`a", "otl{a", "otl}a", "otl(a", "otl)a"} {
		for _, viaStdin := range []bool{false, true} {
			env, stdin := bad, ""
			if viaStdin {
				env, stdin = "", bad+"\n"
			}
			got, err := ReadKey(env, strings.NewReader(stdin), viaStdin)
			if !errors.Is(err, ErrBadKey) {
				t.Errorf("%q stdin=%v: got %q, %v", bad, viaStdin, got, err)
			} else if strings.Contains(err.Error(), "otl") {
				t.Errorf("%q: error %q echoes the key", bad, err)
			}
		}
	}
}

func TestReadKeyStdinFailure(t *testing.T) {
	_, err := ReadKey("", iotest.ErrReader(errors.New("boom")), true)
	if err == nil || errors.Is(err, ErrNoKey) || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

func TestReadKeyContextReturnsWhenTheContextEnds(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	start := time.Now()
	_, err := ReadKeyContext(ctx, "", pr, true)
	if !errors.Is(err, context.Canceled) || time.Since(start) > 2*time.Second {
		t.Errorf("err = %v after %s", err, time.Since(start))
	}
}

func TestReadKeyContextReadsAKey(t *testing.T) {
	if got, err := ReadKeyContext(context.Background(), "", strings.NewReader("otl_k-0123456789abcdefghijklmnopqrstu\n"), true); err != nil || got != "otl_k-0123456789abcdefghijklmnopqrstu" {
		t.Errorf("got %q, %v", got, err)
	}
	if got, err := ReadKeyContext(context.Background(), "otl_e-0123456789abcdefghijklmnopqrstu", nil, false); err != nil || got != "otl_e-0123456789abcdefghijklmnopqrstu" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestReadKeyRefusesAKeyShorterThan32Bytes(t *testing.T) {
	for _, viaStdin := range []bool{false, true} {
		short, ok := strings.Repeat("k", 31), strings.Repeat("k", 32)
		env, stdin := short, ""
		if viaStdin {
			env, stdin = "", short+"\n"
		}
		_, err := ReadKey(env, strings.NewReader(stdin), viaStdin)
		if !errors.Is(err, ErrShortKey) {
			t.Fatalf("stdin=%v: err = %v", viaStdin, err)
		}
		msg := err.Error()
		if !strings.Contains(msg, "32 bytes") || strings.Contains(msg, "kkk") || strings.Contains(msg, "31") {
			t.Errorf("message = %q", msg)
		}
		if viaStdin != strings.Contains(msg, "stdin") || viaStdin == strings.Contains(msg, KeyEnv) {
			t.Errorf("message names the wrong source: %q", msg)
		}
		env, stdin = ok, ""
		if viaStdin {
			env, stdin = "", ok+"\n"
		}
		if got, err := ReadKey(env, strings.NewReader(stdin), viaStdin); err != nil || got != ok {
			t.Errorf("32 bytes: %q, %v", got, err)
		}
	}
	if _, err := ReadKey("short key", nil, false); !errors.Is(err, ErrBadKey) {
		t.Errorf("a bad character wins over the length: %v", err)
	}
}

type cancelOnRead struct {
	cancel func()
	r      io.Reader
}

func (c cancelOnRead) Read(p []byte) (int, error) {
	c.cancel()
	return c.r.Read(p)
}

func TestReadKeyContextPrefersTheContextWhenTheReadEndsAtTheSameTime(t *testing.T) {
	for i := 0; i < 300; i++ {
		for _, stdin := range []string{"", "\n", "bad key\n", "short\n", good + "\n"} {
			ctx, cancel := context.WithCancel(context.Background())
			in := cancelOnRead{cancel, strings.NewReader(stdin)}
			if _, err := ReadKeyContext(ctx, "", in, true); !errors.Is(err, context.Canceled) {
				t.Fatalf("round %d, stdin %q: err = %v", i, stdin, err)
			}
		}
	}
}

func TestReadKeyContextWaitsBrieflyForTheContextBeforeReportingAFailedRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	_, err := ReadKeyContext(ctx, "", strings.NewReader(""), true)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	start := time.Now()
	_, err = ReadKeyContext(context.Background(), "", strings.NewReader(""), true)
	if !errors.Is(err, ErrNoStdinKey) || time.Since(start) > 2*time.Second {
		t.Errorf("err = %v after %s", err, time.Since(start))
	}
}

const good = "otl_good-0123456789abcdefghijklmnopqrstu"

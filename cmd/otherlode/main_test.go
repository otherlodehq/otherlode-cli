package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"go.otherlode.dev/cli/internal/commands"
	"go.otherlode.dev/cli/internal/text"
)

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func usage() string {
	table, err := commands.Load()
	if err != nil {
		panic(err)
	}
	return usageText(table)
}

func runArgs(args ...string) (int, string, string) {
	return runIn(testEnv{}, args...)
}

type testEnv struct {
	vars    map[string]string
	stdin   string
	sleeps  *[]time.Duration
	tty     bool
	outTTY  bool
	context context.Context
}

func runIn(e testEnv, args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	ctx := e.context
	if ctx == nil {
		ctx = context.Background()
	}
	clock := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	env := environment{
		getenv:    func(k string) string { return e.vars[k] },
		stdin:     strings.NewReader(e.stdin),
		stdinTTY:  e.tty,
		stdoutTTY: e.outTTY,
		now:       func() time.Time { return clock },
		sleep: func(_ context.Context, d time.Duration) error {
			clock = clock.Add(d)
			if e.sleeps != nil {
				*e.sleeps = append(*e.sleeps, d)
			}
			return nil
		},
	}
	code := run(ctx, env, args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestVersion(t *testing.T) {
	for _, arg := range []string{"version", "--version"} {
		code, out, errOut := runArgs(arg)
		if code != 0 || out != "otherlode "+version+"\n" || errOut != "" {
			t.Errorf("%s: code=%d stdout=%q stderr=%q", arg, code, out, errOut)
		}
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{}, {"help"}, {"-h"}, {"--help"}} {
		code, out, errOut := runArgs(args...)
		if code != 0 || out != usage() || errOut != "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, out, errOut)
		}
	}
}

func TestHelpFlagAfterVersionOrHelpCommandPrintsHelp(t *testing.T) {
	table, _ := commands.Load()
	whoami, _ := table.Lookup("whoami")
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"version", "--help"}, usage()},
		{[]string{"version", "-h"}, usage()},
		{[]string{"help", "whoami", "--help"}, whoami.Help()},
		{[]string{"help", "whoami", "-h"}, whoami.Help()},
	} {
		code, out, errOut := runArgs(tt.args...)
		if code != 0 || out != tt.want || errOut != "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", tt.args, code, out, errOut)
		}
	}
	for _, args := range [][]string{{"help", "nope", "--help"}, {"version", "--help", "x"}, {"help", "whoami", "--help", "x"}} {
		if code, _, _ := runArgs(args...); code != 2 {
			t.Errorf("%v: code=%d, want 2", args, code)
		}
	}
}

func TestUnknownCommandFailsWithOneLineAndAHint(t *testing.T) {
	code, out, errOut := runArgs("frobnicate")
	if code != 2 || out != "" {
		t.Fatalf("code=%d stdout=%q", code, out)
	}
	if want := "otherlode: unknown command \"frobnicate\"\n" + helpHint + "\n"; errOut != want {
		t.Fatalf("stderr = %q, want %q", errOut, want)
	}
}

func TestExtraArgumentFails(t *testing.T) {
	for _, args := range [][]string{{"version", "extra"}, {"--version", "extra"}, {"-h", "extra"}, {"help", "whoami", "extra"}} {
		code, out, errOut := runArgs(args...)
		if code != 2 || out != "" {
			t.Errorf("%v: code=%d stdout=%q", args, code, out)
		}
		if want := "otherlode: unexpected argument \"extra\"\n" + helpHint + "\n"; errOut != want {
			t.Errorf("%v: stderr = %q, want %q", args, errOut, want)
		}
	}
}

func TestOnlyPlainOtherlodePrintsTheUsage(t *testing.T) {
	for _, args := range [][]string{{"nope"}, {"help", "nope"}, {"--json", "whoami"}, {"version", "x"}, {"whoami", "--nope"}} {
		_, out, errOut := runArgs(args...)
		if out != "" || strings.Contains(errOut, "Commands:") || strings.Count(errOut, "\n") > 2 {
			t.Errorf("%v: stdout=%q stderr=%q", args, out, errOut)
		}
	}
}

func TestFlagBeforeTheCommandSaysFlagsGoAfter(t *testing.T) {
	for _, args := range [][]string{{"--json", "whoami"}, {"--wait", "list-services"}, {"--key-stdin", "whoami"}, {"-x"}, {"-v"}, {"-help"}} {
		code, out, errOut := runArgs(args...)
		want := "otherlode: the flag \"" + args[0] + "\" comes before the command; flags go after the command\n" + helpHint + "\n"
		if args[0] == "--json" {
			want = `{"status":0,"error":"the flag \"--json\" comes before the command; flags go after the command","retry_after_seconds":null,"last_failed_at":null}` + "\n"
		}
		if code != 2 || out != "" || errOut != want {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, out, errOut)
		}
	}
}

func TestUsageNamesTheUnderscoreRule(t *testing.T) {
	if n := strings.Count(usage(), "underscore"); n != 1 || !strings.Contains(usage(), "An underscore in a command or flag name reads as a hyphen") {
		t.Errorf("usage mentions the underscore %d times:\n%s", n, usage())
	}
	table, _ := commands.Load()
	for _, c := range table.Commands() {
		if strings.Contains(c.Help(), "underscore") {
			t.Errorf("%s help mentions the underscore rule", c.Name)
		}
	}
}

func TestEveryErrorIsOneJSONObjectWhenJSONIsAsked(t *testing.T) {
	for _, args := range [][]string{
		{"frobnicate", "--json"}, {"--json", "frobnicate"}, {"help", "nope", "--json"}, {"help", "whoami", "extra", "--json"},
		{"version", "extra", "--json"}, {"--version", "extra", "--json"}, {"-h", "extra", "--json"}, {"--json", "whoami"},
		{"help", "--json"}, {"whoami", "--nope", "--json"}, {"list-never-hit", "--json"},
	} {
		code, out, errOut := runArgs(args...)
		var obj map[string]any
		if code != 2 || out != "" || strings.Count(errOut, "\n") != 1 || json.Unmarshal([]byte(errOut), &obj) != nil {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, out, errOut)
			continue
		}
		if obj["status"] != 0.0 || obj["retry_after_seconds"] != nil || obj["last_failed_at"] != nil || strings.Contains(errOut, "Run \"otherlode help") || len(obj) != 4 {
			t.Errorf("%v: stderr = %q", args, errOut)
		}
	}
	code, _, errOut := runArgs("frobnicate", "--json=false")
	if code != 2 || !strings.HasPrefix(errOut, "otherlode: unknown command") {
		t.Errorf("--json=false: code=%d stderr=%q", code, errOut)
	}
}

func TestFailedStdoutWriteReturnsOne(t *testing.T) {
	for _, args := range [][]string{{}, {"help"}, {"version"}} {
		var errOut bytes.Buffer
		if code := run(context.Background(), environment{getenv: func(string) string { return "" }}, args, failWriter{}, &errOut); code != 1 || errOut.String() != "otherlode: cannot write the output: write failed\n" {
			t.Errorf("%v: code = %d, stderr = %q", args, code, errOut.String())
		}
	}
}

func TestCommandWithoutServiceIsAUsageError(t *testing.T) {
	code, out, errOut := runArgs("list-never-hit")
	if code != 2 || out != "" || !strings.Contains(errOut, "--service is required") {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func TestUnknownFlagAndPositionalAreUsageErrors(t *testing.T) {
	for _, args := range [][]string{{"whoami", "--nope"}, {"whoami", "extra"}, {"list-never-hit", "--service", "s", "--limit", "0"}} {
		code, out, _ := runArgs(args...)
		if code != 2 || out != "" {
			t.Errorf("%v: code=%d stdout=%q", args, code, out)
		}
	}
}

func TestCommandHelp(t *testing.T) {
	code, viaFlag, errOut := runArgs("list-never-hit", "--help")
	if code != 0 || errOut != "" || !strings.Contains(viaFlag, "--class-prefix") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, viaFlag, errOut)
	}
	code, viaHelp, errOut := runArgs("help", "list-never-hit")
	if code != 0 || errOut != "" || viaHelp != viaFlag {
		t.Errorf("code=%d stderr=%q, help text differs", code, errOut)
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	_, out, _ := runArgs("help")
	for _, name := range []string{"whoami", "list-never-hit", "get-graph-closure", "version", "help"} {
		if !strings.Contains(out, "\n  "+name+" ") {
			t.Errorf("help does not list %s", name)
		}
	}
}

func TestHelpForUnknownCommandFails(t *testing.T) {
	code, out, errOut := runArgs("help", "nope")
	if code != 2 || out != "" || !strings.Contains(errOut, `"nope"`) {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	code, _, errOut = runArgs("help", "whoami", "extra")
	if code != 2 || !strings.Contains(errOut, `"extra"`) {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
}

func TestHelpOfAReservedWordPrintsUsage(t *testing.T) {
	for _, args := range [][]string{{"help", "version"}, {"help", "help"}, {"help", "--help"}, {"help", "-h"}, {"help", "--version"}} {
		code, out, errOut := runArgs(args...)
		if code != 0 || out != usage() || errOut != "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, out, errOut)
		}
	}
	code, _, errOut := runArgs("help", "help", "extra")
	if code != 2 || !strings.Contains(errOut, `"extra"`) {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
	for _, arg := range []string{"-v", "-help"} {
		if code, out, _ := runArgs("help", arg); code != 2 || out != "" {
			t.Errorf("help %s: code=%d stdout=%q", arg, code, out)
		}
		if code, out, _ := runArgs(arg); code != 2 || out != "" {
			t.Errorf("%s: code=%d stdout=%q", arg, code, out)
		}
	}
}

func TestHelpFlagWinsOverABadFlag(t *testing.T) {
	code, out, errOut := runArgs("list-never-hit", "--limit", "0", "--help")
	if code != 0 || errOut != "" || !strings.Contains(out, "Usage: otherlode list-never-hit") {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

const key = "otl_distinctive-main-key-0123456789-77d2"

func stack(t *testing.T, h http.HandlerFunc) (testEnv, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return testEnv{vars: map[string]string{"OTHERLODE_SERVER_URL": srv.URL, "OTHERLODE_READ_KEY": key}}, srv
}

func answer(status int, body string, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i+1 < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func TestCommandPrintsTheServersJSONOnStdout(t *testing.T) {
	var got *http.Request
	env, _ := stack(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(context.Background())
		_, _ = io.WriteString(w, "{ \"b\": 1,\n \"a\": \"x\u202ey\" }")
	})
	code, out, errOut := runIn(env, "list_never_hit", "--service", "a/b", "--class-prefix", "x y")
	if code != 0 || errOut != "" || out != "{\"b\":1,\"a\":\"x\\u202ey\"}\n" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if want := "/api/v1/services/a%2Fb/never-hit?class_prefix=x+y&limit=50"; got.RequestURI != want {
		t.Errorf("RequestURI = %s, want %s", got.RequestURI, want)
	}
	if got.Header.Get("Authorization") != "Bearer "+key || got.Header.Get("User-Agent") != "otherlode-cli/"+version {
		t.Errorf("headers = %v", got.Header)
	}
}

const unclassified = `{"classes":[{"class_name":"com.acme.Checkout","bucket":"unprobed","reason":"interface with\u202e no code"}],"total":3,"as_of":"2026-12-22T09:30:00Z","from_snapshot":true}`

const unclassifiedTable = `BUCKET    CLASS              REASON
unprobed  com.acme.Checkout  interface with no code

As of 2026-12-22 09:30 UTC.
`

const unclassifiedLine = "otherlode: 1 of 3 rows shown; for the next page, use --offset 1\n"

func TestATerminalGetsATableAndEverythingElseTheServersJSON(t *testing.T) {
	for _, tt := range []struct {
		tty         bool
		extra       []string
		out, errOut string
	}{
		{true, nil, unclassifiedTable, unclassifiedLine},
		{true, []string{"--json=false"}, unclassifiedTable, unclassifiedLine},
		{true, []string{"--json"}, unclassified + "\n", ""},
		{false, nil, unclassified + "\n", unclassifiedLine},
		{false, []string{"--json"}, unclassified + "\n", ""},
	} {
		env, _ := stack(t, answer(200, unclassified))
		env.outTTY = tt.tty
		code, out, errOut := runIn(env, append([]string{"list-unclassified", "--service", "s"}, tt.extra...)...)
		if code != 0 || out != tt.out || errOut != tt.errOut {
			t.Errorf("tty=%v %v: code=%d stdout=%q stderr=%q", tt.tty, tt.extra, code, out, errOut)
		}
	}
}

func TestABodyWithoutTheExpectedShapePrintsAsJSONInATerminal(t *testing.T) {
	for _, body := range []string{`{}`, `[1]`, `{"classes":"x","total":3}`, `{"classes":null,"total":3}`, `7`} {
		for _, tty := range []bool{true, false} {
			env, _ := stack(t, answer(200, body))
			env.outTTY = tty
			if code, out, errOut := runIn(env, "list-unclassified", "--service", "s"); code != 0 || out != body+"\n" || errOut != "" {
				t.Errorf("%s tty=%v: code=%d stdout=%q stderr=%q", body, tty, code, out, errOut)
			}
		}
	}
}

func TestTheRequestDecidesTheAdviceForMissingRows(t *testing.T) {
	const closure = `{"roots":[{}],"roots_total":4,"methods":[{}],"methods_total":9,"cut":true}`
	for _, tt := range []struct {
		body string
		args []string
		want string
	}{
		{unclassified, []string{"list-unclassified", "--offset", "1"}, "otherlode: 1 of 3 rows shown; for the next page, use --offset 2\n"},
		{unclassified, []string{"list-unclassified", "--offset", "2"}, "otherlode: row 3 of 3 shown\n"},
		{closure, []string{"get-graph-closure"}, "otherlode: 1 of 9 methods shown; for more, raise --budget\notherlode: the graph starts from 1 of 4 roots; for the next roots, use --offset 1\n"},
		{closure, []string{"get-graph-closure", "--root", "{}"}, "otherlode: 1 of 9 methods shown; for more, raise --budget\notherlode: the graph starts from 1 of 4 roots; for more, raise --budget\n"},
		{closure, []string{"get-graph-closure", "--cluster", "{}", "--budget", "2000"}, "otherlode: 1 of 9 methods shown\notherlode: the graph starts from 1 of 4 roots\n"},
	} {
		env, _ := stack(t, answer(200, tt.body))
		if code, out, errOut := runIn(env, append(tt.args, "--service", "s")...); code != 0 || out != tt.body+"\n" || errOut != tt.want {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", tt.args, code, out, errOut)
		}
	}
}

func TestAFailedWriteOfATablePrintsNoLineAboutMissingRows(t *testing.T) {
	env, _ := stack(t, answer(200, unclassified))
	for _, tty := range []bool{true, false} {
		var errOut bytes.Buffer
		e := environment{getenv: func(k string) string { return env.vars[k] }, stdin: strings.NewReader(""), stdoutTTY: tty}
		if code := run(context.Background(), e, []string{"list-unclassified", "--service", "s"}, failWriter{}, &errOut); code != 1 || errOut.String() != "otherlode: cannot write the output: write failed\n" {
			t.Errorf("tty=%v: code=%d stderr=%q", tty, code, errOut.String())
		}
	}
}

func TestTheKeyNeverReachesATable(t *testing.T) {
	split := func(s string) string {
		return `{"kind":"code","text":"` + s[:20] + `"},{"kind":"code","text":"` + s[20:] + `"}`
	}
	row := func(fields string) string { return `{"rows":[{"kind":"branch",` + fields + `}],"total":2}` }
	for name, tt := range map[string]struct {
		body    string
		removed bool
	}{
		"whole":             {row(`"class_name":"` + key + `"`), true},
		"upper case":        {row(`"class_name":"` + strings.ToUpper(key) + `"`), true},
		"zero width":        {row(`"class_name":"` + key[:9] + `\u200b` + key[9:] + `"`), true},
		"in two parts":      {row(`"condition":[` + split(key) + `]`), true},
		"two upper parts":   {row(`"condition":[` + split(strings.ToUpper(key)) + `]`), true},
		"in the footer":     {`{"rows":[],"as_of":"` + key[:9] + `\u202e` + key[9:] + `"}`, true},
		"across two fields": {row(`"class_name":"` + key[:9] + `","method_name":"` + key[9:] + `"`), false},
	} {
		env, _ := stack(t, answer(200, tt.body))
		env.outTTY = true
		code, out, errOut := runIn(env, "list-never-hit", "--service", "s")
		if code != 0 || strings.Contains(strings.ToLower(out+errOut), key) || strings.Contains(out, "[key removed]") != tt.removed || strings.HasPrefix(out, "{") {
			t.Errorf("%s: code=%d stdout=%q stderr=%q", name, code, out, errOut)
		}
	}
}

func TestGlobalFlagsAreAcceptedOnEveryCommand(t *testing.T) {
	env, _ := stack(t, answer(200, `{}`))
	for _, args := range [][]string{{"whoami", "--json", "--wait", "--key-stdin"}, {"list-services", "--wait=true", "--json=false"}} {
		env.stdin = key + "\n"
		if code, out, errOut := runIn(env, args...); code != 0 || out != "{}\n" || errOut != "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, out, errOut)
		}
	}
}

func TestKeyFromStdinWinsOverTheVariable(t *testing.T) {
	var auth string
	env, _ := stack(t, func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, "{}")
	})
	env.stdin = "otl_from-stdin-0123456789abcdefghijklmnop\r\nmore\n"
	if code, _, errOut := runIn(env, "whoami", "--key-stdin"); code != 0 || errOut != "" || auth != "Bearer otl_from-stdin-0123456789abcdefghijklmnop" {
		t.Errorf("code=%d stderr=%q auth=%q", code, errOut, auth)
	}
}

type noRead struct{ t *testing.T }

func (n noRead) Read([]byte) (int, error) {
	n.t.Error("stdin was read without --key-stdin")
	return 0, io.EOF
}

func TestStdinIsNotReadWithoutTheFlag(t *testing.T) {
	env, _ := stack(t, answer(200, `{}`))
	var out, errOut bytes.Buffer
	e := environment{getenv: func(k string) string { return env.vars[k] }, stdin: noRead{t}}
	if code := run(context.Background(), e, []string{"whoami"}, &out, &errOut); code != 0 {
		t.Errorf("code=%d stderr=%q", code, errOut.String())
	}
}

func TestAnInterruptAfterTheBodyIsReadIsNotAnExitOfZero(t *testing.T) {
	for _, tt := range []struct {
		cause error
		code  int
	}{{errInterrupted, 130}, {errTerminated, 143}} {
		env, _ := stack(t, answer(200, `{"a":1}`))
		ctx, cancel := context.WithCancelCause(context.Background())
		var out, errOut bytes.Buffer
		e := environment{getenv: func(k string) string { return env.vars[k] }, stdin: strings.NewReader(""), fetched: func() { cancel(tt.cause) }}
		if code := run(ctx, e, []string{"whoami"}, &out, &errOut); code != tt.code || out.Len() != 0 {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", tt.cause, code, out.String(), errOut.String())
		}
	}
}

func TestAnUpgradeAnswerIsRefusedAtOnceWithOrWithoutWait(t *testing.T) {
	for _, args := range [][]string{{"whoami"}, {"whoami", "--wait"}} {
		release := make(chan struct{})
		url := rawServer(t, func(_ int, conn net.Conn) {
			_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: x\r\nConnection: Upgrade\r\n\r\n")
			<-release
		})
		t.Cleanup(func() { close(release) })
		type result struct {
			code        int
			out, errOut string
		}
		done := make(chan result, 1)
		go func() {
			code, out, errOut := runIn(testEnv{vars: map[string]string{"OTHERLODE_SERVER_URL": url, "OTHERLODE_READ_KEY": key}}, args...)
			done <- result{code, out, errOut}
		}()
		select {
		case r := <-done:
			if r.code != 1 || r.out != "" || r.errOut != "otherlode: unexpected status (HTTP 101)\n" {
				t.Errorf("%v: %+v", args, r)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%v: the command hangs on a 101 answer", args)
		}
	}
}

func TestKeyProblemsAreUsageErrors(t *testing.T) {
	env, _ := stack(t, answer(200, `{}`))
	tests := []struct {
		name  string
		vars  map[string]string
		stdin string
		args  []string
		want  []string
	}{
		{"no key", map[string]string{"OTHERLODE_SERVER_URL": env.vars["OTHERLODE_SERVER_URL"]}, "", []string{"whoami"}, []string{"OTHERLODE_READ_KEY", "--key-stdin"}},
		{"empty stdin", env.vars, "", []string{"whoami", "--key-stdin"}, []string{"stdin held no read key"}},
		{"blank stdin line", env.vars, "\r\n", []string{"whoami", "--key-stdin"}, []string{"stdin held no read key"}},
		{"key with a space in the variable", map[string]string{"OTHERLODE_SERVER_URL": env.vars["OTHERLODE_SERVER_URL"], "OTHERLODE_READ_KEY": "otl_secret part"}, "", []string{"whoami"}, []string{"letters", "digits", "full stop", "from OTHERLODE_READ_KEY"}},
		{"key with a control character on stdin", env.vars, "otl_secret\x1bpart\n", []string{"whoami", "--key-stdin"}, []string{"letters", "digits", "full stop", "from stdin"}},
		{"key shorter than 32 bytes in the variable", map[string]string{"OTHERLODE_SERVER_URL": env.vars["OTHERLODE_SERVER_URL"], "OTHERLODE_READ_KEY": "otl_short"}, "", []string{"whoami"}, []string{"from OTHERLODE_READ_KEY", "minimum of 32 bytes"}},
		{"key shorter than 32 bytes on stdin", env.vars, "otl_short\n", []string{"whoami", "--key-stdin"}, []string{"from stdin", "minimum of 32 bytes"}},
		{"key with a quote in the variable", map[string]string{"OTHERLODE_SERVER_URL": env.vars["OTHERLODE_SERVER_URL"], "OTHERLODE_READ_KEY": "otl_secret\"part"}, "", []string{"whoami"}, []string{"from OTHERLODE_READ_KEY"}},
		{"key too long on stdin", env.vars, strings.Repeat("secret", 1000), []string{"whoami", "--key-stdin"}, []string{"4 KiB"}},
	}
	for _, tt := range tests {
		for _, asJSON := range []bool{false, true} {
			args := tt.args
			if asJSON {
				args = append(append([]string{}, args...), "--json")
			}
			code, out, errOut := runIn(testEnv{vars: tt.vars, stdin: tt.stdin}, args...)
			if code != 2 || out != "" {
				t.Errorf("%s: code=%d stdout=%q", tt.name, code, out)
			}
			for _, w := range tt.want {
				if !strings.Contains(errOut, w) {
					t.Errorf("%s: stderr %q lacks %q", tt.name, errOut, w)
				}
			}
			if strings.Contains(errOut, "secret") || strings.Contains(errOut, key) {
				t.Errorf("%s: stderr echoes the key: %q", tt.name, errOut)
			}
		}
	}
}

func TestTrailingSpacesAndLineBreaksAreTrimmedFromTheVariable(t *testing.T) {
	var auth string
	env, _ := stack(t, func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, "{}")
	})
	env.vars["OTHERLODE_READ_KEY"] = key + " \r\n"
	if code, _, errOut := runIn(env, "whoami"); code != 0 || errOut != "" || auth != "Bearer "+key {
		t.Errorf("code=%d stderr=%q auth=%q", code, errOut, auth)
	}
	env.vars["OTHERLODE_READ_KEY"] = "  \n"
	if code, _, errOut := runIn(env, "whoami"); code != 2 || !strings.Contains(errOut, "no read key") {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
}

func TestServerURLProblemsAreUsageErrors(t *testing.T) {
	for _, raw := range []string{"https://u:" + key + "@example.com", key, "https://example.com/" + key, "http://example.com", "https://example.com/api", "https://u:p@example.com", "https://example.com?x=1", "https://example.com#f", "ftp://localhost", "nonsense", "https://example.com/\x1b[31m\u202e"} {
		for _, args := range [][]string{{"whoami"}, {"whoami", "--json"}} {
			code, out, errOut := runIn(testEnv{vars: map[string]string{"OTHERLODE_SERVER_URL": raw, "OTHERLODE_READ_KEY": key}}, args...)
			if code != 2 || out != "" || !strings.Contains(errOut, "OTHERLODE_SERVER_URL") {
				t.Errorf("%q: code=%d stdout=%q stderr=%q", raw, code, out, errOut)
			}
			if strings.ContainsAny(errOut, "\x1b\u202e") || strings.Contains(errOut, key) || strings.Contains(errOut, "example.com") {
				t.Errorf("%q: stderr holds a control character, the key or the value: %q", raw, errOut)
			}
		}
	}
}

func TestUsageErrorsComeBeforeKeyAndServerChecks(t *testing.T) {
	code, _, errOut := runIn(testEnv{vars: map[string]string{"OTHERLODE_SERVER_URL": "nonsense"}}, "list-never-hit")
	if code != 2 || !strings.Contains(errOut, "--service is required") {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
	code, _, errOut = runIn(testEnv{vars: map[string]string{"OTHERLODE_SERVER_URL": "nonsense"}}, "whoami")
	if code != 2 || !strings.Contains(errOut, "OTHERLODE_SERVER_URL") {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
}

func TestEmptyServerURLMeansTheDefault(t *testing.T) {
	code, _, errOut := runIn(testEnv{vars: map[string]string{"OTHERLODE_SERVER_URL": ""}}, "whoami")
	if code != 2 || strings.Contains(errOut, "OTHERLODE_SERVER_URL") || !strings.Contains(errOut, "OTHERLODE_READ_KEY") {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
}

func TestErrorExitCodesAndFormats(t *testing.T) {
	const (
		missing = "Run \"otherlode list-services\" to check the name; a service with a namespace needs --namespace."
		badKey  = "Check the read key in OTHERLODE_READ_KEY."
		wait    = "Add --wait to retry."
		snap    = "Read a scope that a snapshot serves."
	)
	tests := []struct {
		status   int
		body     string
		headers  []string
		exit     int
		text     string
		hint     string
		jsonLine string
	}{
		{400, `{"error":"bad limit"}`, nil, 2, "otherlode: bad limit (HTTP 400)", "", `{"status":400,"error":"bad limit","retry_after_seconds":null,"last_failed_at":null}`},
		{404, `{"error":"service not found"}`, nil, 6, "otherlode: service not found (HTTP 404)", missing, `{"status":404,"error":"service not found","retry_after_seconds":null,"last_failed_at":null}`},
		{404, `{"error":"service not tracked"}`, nil, 6, "otherlode: service not tracked (HTTP 404)", "The name is right, but Otherlode does not track this service. Run \"otherlode list-services\" to see the ones it tracks.", `{"status":404,"error":"service not tracked","retry_after_seconds":null,"last_failed_at":null}`},
		{404, `{"error":"environment not tracked"}`, nil, 6, "otherlode: environment not tracked (HTTP 404)", "The name is right, but Otherlode does not track this environment. Run \"otherlode list-services\" to see the ones it tracks.", `{"status":404,"error":"environment not tracked","retry_after_seconds":null,"last_failed_at":null}`},
		{404, `{"error":"environment not found"}`, nil, 6, "otherlode: environment not found (HTTP 404)", "Run \"otherlode list-services\" to check the environment's name.", `{"status":404,"error":"environment not found","retry_after_seconds":null,"last_failed_at":null}`},
		{404, `{"error":"version not found"}`, nil, 6, "otherlode: version not found (HTTP 404)", "Run \"otherlode list-instances\" to see the latest version each instance ran.", `{"status":404,"error":"version not found","retry_after_seconds":null,"last_failed_at":null}`},
		{404, `404 page not found`, nil, 6, "otherlode: not found (HTTP 404)", missing, `{"status":404,"error":"not found","retry_after_seconds":null,"last_failed_at":null}`},
		{401, `{"error":"invalid key"}`, nil, 3, "otherlode: invalid key (HTTP 401)", badKey, `{"status":401,"error":"invalid key","retry_after_seconds":null,"last_failed_at":null}`},
		{403, `{"error":"wrong scope"}`, nil, 3, "otherlode: wrong scope (HTTP 403)", "", `{"status":403,"error":"wrong scope","retry_after_seconds":null,"last_failed_at":null}`},
		{202, `{"status":"computing","last_failed_at":null}`, []string{"Retry-After", "60"}, 4, "otherlode: the scope's snapshot is still computing (HTTP 202); retry in 60 s", wait, `{"status":202,"error":"the scope's snapshot is still computing","retry_after_seconds":60,"last_failed_at":null}`},
		{202, `{"status":"computing","last_failed_at":"2030-01-02T03:04:05Z"}`, []string{"Retry-After", "60"}, 4, "otherlode: the scope's snapshot is still computing (HTTP 202); retry in 60 s; the last refresh failed at 2030-01-02T03:04:05Z", wait, `{"status":202,"error":"the scope's snapshot is still computing","retry_after_seconds":60,"last_failed_at":"2030-01-02T03:04:05Z"}`},
		{429, `{"error":"rate limit exceeded"}`, []string{"Retry-After", "3"}, 4, "otherlode: rate limit exceeded (HTTP 429); retry in 3 s", wait, `{"status":429,"error":"rate limit exceeded","retry_after_seconds":3,"last_failed_at":null}`},
		{503, `{"error":"busy"}`, []string{"Retry-After", "5"}, 4, "otherlode: busy (HTTP 503); retry in 5 s", wait, `{"status":503,"error":"busy","retry_after_seconds":5,"last_failed_at":null}`},
		{422, `{"error":"the scope is too large to read live"}`, nil, 5, "otherlode: the scope is too large to read live (HTTP 422)", snap, `{"status":422,"error":"the scope is too large to read live","retry_after_seconds":null,"last_failed_at":null}`},
		{504, `{"error":"timed out"}`, nil, 5, "otherlode: timed out (HTTP 504)", snap, `{"status":504,"error":"timed out","retry_after_seconds":null,"last_failed_at":null}`},
		{500, `<html>oops</html>`, nil, 1, "otherlode: internal server error (HTTP 500)", "", `{"status":500,"error":"internal server error","retry_after_seconds":null,"last_failed_at":null}`},
		{299, `{}`, nil, 1, "otherlode: unexpected status (HTTP 299)", "", `{"status":299,"error":"unexpected status","retry_after_seconds":null,"last_failed_at":null}`},
		{599, ``, nil, 1, "otherlode: unexpected status (HTTP 599)", "", `{"status":599,"error":"unexpected status","retry_after_seconds":null,"last_failed_at":null}`},
		{302, ``, []string{"Location", "http://127.0.0.1:1/"}, 1, "otherlode: server answered with a redirect (HTTP 302)", "", `{"status":302,"error":"server answered with a redirect","retry_after_seconds":null,"last_failed_at":null}`},
		{200, `not json`, nil, 1, "otherlode: server answered with a body that is not JSON (HTTP 200)", "", `{"status":200,"error":"server answered with a body that is not JSON","retry_after_seconds":null,"last_failed_at":null}`},
	}
	for _, tt := range tests {
		env, _ := stack(t, answer(tt.status, tt.body, tt.headers...))
		want := tt.text + "\n"
		if tt.hint != "" {
			want += tt.hint + "\n"
		}
		code, out, errOut := runIn(env, "whoami")
		if code != tt.exit || out != "" || errOut != want {
			t.Errorf("%d: code=%d stdout=%q stderr=%q", tt.status, code, out, errOut)
		}
		code, out, errOut = runIn(env, "whoami", "--json")
		if code != tt.exit || out != "" || errOut != tt.jsonLine+"\n" {
			t.Errorf("%d --json: code=%d stdout=%q stderr=%q", tt.status, code, out, errOut)
		}
	}
}

func TestUnauthorizedHintNamesStdinWhenTheKeyCameFromThere(t *testing.T) {
	env, _ := stack(t, answer(401, `{"error":"unauthorized"}`))
	env.stdin = key + "\n"
	code, _, errOut := runIn(env, "whoami", "--key-stdin")
	if code != 3 || errOut != "otherlode: unauthorized (HTTP 401)\nCheck the read key on stdin.\n" {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
}

func TestErrorTextAndJSONAreSafeToPrint(t *testing.T) {
	env, _ := stack(t, answer(400, "{\"error\":\"bad \\u001b[31m\\u202e name\\u009b\"}"))
	_, _, errOut := runIn(env, "whoami")
	if strings.ContainsAny(strings.TrimSuffix(errOut, "\n"), "\x1b\u202e\u009b\n") {
		t.Errorf("text error holds a control character: %q", errOut)
	}
	_, _, errOut = runIn(env, "whoami", "--json")
	if !strings.Contains(errOut, `"error":"bad [31m name"`) || strings.ContainsAny(strings.TrimSuffix(errOut, "\n"), "\x1b\u202e\u009b\n") {
		t.Errorf("json error = %q", errOut)
	}
}

func TestNetworkErrorUsesStatusZero(t *testing.T) {
	env, srv := stack(t, answer(200, `{}`))
	srv.Close()
	code, out, errOut := runIn(env, "whoami", "--json")
	if code != 1 || out != "" || !strings.HasPrefix(errOut, `{"status":0,"error":"could not reach the server`) || !strings.HasSuffix(errOut, `,"retry_after_seconds":null,"last_failed_at":null}`+"\n") {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	code, _, errOut = runIn(env, "whoami")
	if code != 1 || !strings.HasPrefix(errOut, "otherlode: could not reach the server") || strings.Contains(errOut, "HTTP") {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
}

func TestWaitRetriesAndPrintsOneLineEach(t *testing.T) {
	calls := 0
	env, _ := stack(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "9")
			w.WriteHeader(429)
			_, _ = io.WriteString(w, `{"error":"rate limit exceeded"}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	var slept []time.Duration
	env.sleeps = &slept
	code, out, errOut := runIn(env, "whoami", "--wait")
	if code != 0 || out != "{\"ok\":true}\n" || errOut != "otherlode: rate limit exceeded; retrying in 9 s\n" {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if len(slept) != 1 || slept[0] != 9*time.Second {
		t.Errorf("slept %v", slept)
	}
}

func TestJSONMeansMachineOutputOnBothStreams(t *testing.T) {
	calls := 0
	h := func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls%2 == 1 {
			w.Header().Set("Retry-After", "9")
			w.WriteHeader(429)
			_, _ = io.WriteString(w, `{"error":"rate limit exceeded"}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	}
	env, _ := stack(t, h)
	code, out, errOut := runIn(env, "whoami", "--wait", "--json")
	if code != 0 || out != "{\"ok\":true}\n" || errOut != "" {
		t.Errorf("success: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	env, _ = stack(t, answer(202, `{"status":"computing","last_failed_at":null}`, "Retry-After", "400"))
	code, out, errOut = runIn(env, "whoami", "--wait", "--json")
	var obj map[string]any
	if code != 4 || out != "" || strings.Count(errOut, "\n") != 1 || json.Unmarshal([]byte(errOut), &obj) != nil || obj["status"] != 202.0 {
		t.Errorf("failure: code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	env, _ = stack(t, answer(202, `{"status":"computing","last_failed_at":null}`, "Retry-After", "60"))
	var slept []time.Duration
	env.sleeps = &slept
	code, out, errOut = runIn(env, "whoami", "--wait", "--json")
	if code != 4 || out != "" || strings.Count(errOut, "\n") != 1 || json.Unmarshal([]byte(errOut), &obj) != nil || len(slept) == 0 {
		t.Errorf("failure after waits: code=%d stdout=%q stderr=%q slept=%v", code, out, errOut, slept)
	}
	code, _, errOut = runIn(env, "whoami", "--wait")
	if code != 4 || !strings.Contains(errOut, "retrying in 60 s\n") || strings.HasPrefix(errOut, "{") {
		t.Errorf("text: code=%d stderr=%q", code, errOut)
	}
}

func TestWaitOffDoesNotRetry(t *testing.T) {
	calls := 0
	env, _ := stack(t, func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(503) })
	if code, _, _ := runIn(env, "whoami"); code != 4 || calls != 1 {
		t.Errorf("code=%d calls=%d", code, calls)
	}
}

func TestCancelledContextEndsTheRequest(t *testing.T) {
	env, _ := stack(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	env.context = ctx
	code, out, errOut := runIn(env, "whoami")
	if code != 130 || out != "" || !strings.Contains(errOut, "cancelled") {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func TestSIGTERMEndsTheRequestAs143(t *testing.T) {
	env, _ := stack(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithCancelCause(context.Background())
	time.AfterFunc(30*time.Millisecond, func() { cancel(errTerminated) })
	env.context = ctx
	code, out, errOut := runIn(env, "whoami")
	if code != 143 || out != "" || errOut != "otherlode: terminated\n" {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	ctx, cancel = context.WithCancelCause(context.Background())
	time.AfterFunc(30*time.Millisecond, func() { cancel(errInterrupted) })
	env.context = ctx
	code, _, errOut = runIn(env, "whoami", "--json")
	if code != 130 || !strings.Contains(errOut, `"error":"request cancelled"`) {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
}

func TestSIGTERMEndsAReadFromStdinAs143(t *testing.T) {
	env, _ := stack(t, answer(200, `{}`))
	pr, pw := io.Pipe()
	defer pw.Close()
	ctx, cancel := context.WithCancelCause(context.Background())
	time.AfterFunc(30*time.Millisecond, func() { cancel(errTerminated) })
	var out, errOut bytes.Buffer
	e := environment{getenv: func(k string) string { return env.vars[k] }, stdin: pr}
	if code := run(ctx, e, []string{"whoami", "--key-stdin"}, &out, &errOut); code != 143 || errOut.String() != "otherlode: terminated\n" {
		t.Errorf("code=%d stderr=%q", code, errOut.String())
	}
}

func TestOutputWriteFailureIsExitOne(t *testing.T) {
	env, _ := stack(t, answer(200, `{}`))
	var errOut bytes.Buffer
	e := environment{getenv: func(k string) string { return env.vars[k] }, stdin: strings.NewReader("")}
	if code := run(context.Background(), e, []string{"whoami"}, failWriter{}, &errOut); code != 1 || errOut.String() != "otherlode: cannot write the output: write failed\n" {
		t.Errorf("code = %d, stderr = %q", code, errOut.String())
	}
	if code := run(context.Background(), e, []string{"whoami", "--json"}, failWriter{}, &errOut); code != 1 || !strings.HasSuffix(errOut.String(), `{"status":0,"error":"cannot write the output: write failed","retry_after_seconds":null,"last_failed_at":null}`+"\n") {
		t.Errorf("code = %d, stderr = %q", code, errOut.String())
	}
}

func TestTheKeyNeverReachesAnyOutput(t *testing.T) {
	handlers := map[string]http.HandlerFunc{
		"ok":       answer(200, `{"a":1}`),
		"not json": answer(200, `nope`),
		"400":      answer(400, `{"error":"bad"}`),
		"401":      answer(401, `{"error":"invalid key"}`),
		"403":      answer(403, `{"error":"wrong scope"}`),
		"404":      answer(404, `404 page not found`),
		"202":      answer(202, `{"status":"computing"}`, "Retry-After", "60"),
		"429":      answer(429, `{"error":"slow"}`, "Retry-After", "1"),
		"503":      answer(503, `{"error":"busy"}`),
		"422":      answer(422, `{"error":"big"}`),
		"504":      answer(504, `{"error":"slow"}`),
		"500":      answer(500, `oops`),
		"redirect": answer(302, ``, "Location", "https://elsewhere.example/?k="+key),
		"echoes header": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"error":%q}`, r.Header.Get("Authorization"))
		},
		"zero width":     answer(401, `{"error":"key otl_dist\u200binctive-main-key-0123456789-77d2 refused"}`),
		"bidi":           answer(403, `{"error":"key otl_distinctive-main\u202e-key-77d2 refused"}`),
		"zero width 429": answer(429, `{"error":"key otl_dist\u200binctive-main-key-0123456789-77d2 refused"}`, "Retry-After", "1"),
		"200 echo":       answer(200, `{"k":"`+key+`","list":["Bearer `+key+`"]}`),
		"echoes in 401": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(401)
			fmt.Fprintf(w, `{"error":"key %s refused"}`, key)
		},
	}
	for name, h := range handlers {
		for i, extra := range [][]string{nil, {"--json"}, {"--wait"}, {"--wait", "--json"}, nil, {"--wait"}} {
			env, _ := stack(t, h)
			env.outTTY = i >= 4
			var slept []time.Duration
			env.sleeps = &slept
			code, out, errOut := runIn(env, append([]string{"list-never-hit", "--service", "s"}, extra...)...)
			if asJSON := slices.Contains(extra, "--json"); asJSON && errOut != "" {
				var obj struct{ Error string }
				if json.Unmarshal([]byte(errOut), &obj) == nil && strings.Contains(text.Strip(obj.Error), key) {
					t.Errorf("%s %v: the key shows once stripped: %q", name, extra, errOut)
				}
			}
			if strings.Contains(out, key) || strings.Contains(errOut, key) {
				t.Errorf("%s %v: the key was printed (code %d): stdout=%q stderr=%q", name, extra, code, out, errOut)
			}
		}
	}
	env, srv := stack(t, answer(200, `{}`))
	srv.Close()
	for _, args := range [][]string{{"whoami"}, {"whoami", "--json"}, {"whoami", "--bogus"}, {"whoami", "--key-stdin"}} {
		_, out, errOut := runIn(env, args...)
		if strings.Contains(out, key) || strings.Contains(errOut, key) {
			t.Errorf("%v: the key was printed: %q %q", args, out, errOut)
		}
	}
	env.stdin = key + " x\n"
	if _, out, errOut := runIn(env, "whoami", "--key-stdin"); strings.Contains(out+errOut, "distinctive") {
		t.Errorf("a refused key was printed: %q %q", out, errOut)
	}
}

const echoKey = "s3cr=et/abc==0123456789abcdefghijkl"

func leaks(s, secret string) string {
	for i := 0; i+8 <= len(secret); i++ {
		if strings.Contains(strings.ToLower(s), strings.ToLower(secret[i:i+8])) {
			return secret[i : i+8]
		}
	}
	return ""
}

func TestUsageErrorsNeverEchoAValueThatCouldBeAKey(t *testing.T) {
	withKey := map[string]string{"OTHERLODE_READ_KEY": echoKey}
	for _, tt := range []struct {
		vars map[string]string
		args []string
	}{
		{withKey, []string{"whoami", "--key-stdin=" + echoKey}},
		{withKey, []string{"list-never-hit", "--service", "s", "--limit=" + echoKey, "--json"}},
		{withKey, []string{"list-never-hit", "--service", "s", "--limit=" + echoKey}},
		{withKey, []string{"whoami", "--" + echoKey}},
		{withKey, []string{"whoami", echoKey}},
		{withKey, []string{echoKey}},
		{withKey, []string{"help", echoKey}},
		{withKey, []string{"--" + echoKey, "whoami"}},
		{withKey, []string{"--=" + echoKey}},
		{withKey, []string{"list-never-hit", "--service", "s", "--kind", echoKey}},
		{withKey, []string{"list-never-hit", "--service", "s", "--limit", echoKey}},
		{withKey, []string{"list-probes", "--service", "s", "--routed", echoKey}},
		{withKey, []string{"whoami", "--json=" + echoKey}},
		{withKey, []string{"version", echoKey}},
		{withKey, []string{"help", "whoami", echoKey}},
		{nil, []string{"whoami", "--wait=otl_abcdef=ghijkl"}},
		{nil, []string{"whoami", "Bearer otl_x"}},
		{nil, []string{"otl_abcdef"}},
		{nil, []string{"help", "OTL_abcdef"}},
		{nil, []string{"--otl_abcdef", "whoami"}},
	} {
		for _, asJSON := range []bool{false, true} {
			a := tt.args
			if asJSON {
				a = append(append([]string{}, a...), "--json")
			}
			code, out, errOut := runIn(testEnv{vars: tt.vars}, a...)
			if code != 2 || out != "" {
				t.Errorf("%q: code=%d stdout=%q", a, code, out)
			}
			if run := leaks(errOut, echoKey); run != "" || strings.Contains(strings.ToLower(errOut), "otl_abc") || strings.Contains(errOut, "Bearer") {
				t.Errorf("%q: stderr echoes %q: %q", a, run, errOut)
			}
		}
	}
}

func TestUsageErrorsNameWhatIsWrongWithoutTheValue(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"whoami", echoKey}, "otherlode: whoami: unexpected argument\nRun \"otherlode help whoami\" for its flags.\n"},
		{[]string{"help", echoKey}, "otherlode: unknown command\n" + helpHint + "\n"},
		{[]string{echoKey}, "otherlode: unknown command\n" + helpHint + "\n"},
		{[]string{"whoami", "--" + echoKey}, "otherlode: whoami: unknown flag\nRun \"otherlode help whoami\" for its flags.\n"},
		{[]string{"whoami", "--key-stdin=" + echoKey}, "otherlode: whoami: --key-stdin needs true or false\nRun \"otherlode help whoami\" for its flags.\n"},
		{[]string{"whoami", "--nope=1"}, "otherlode: whoami: unknown flag \"--nope\"\nRun \"otherlode help whoami\" for its flags.\n"},
		{[]string{"nope"}, "otherlode: unknown command \"nope\"\n" + helpHint + "\n"},
		{[]string{"--" + echoKey, "whoami"}, "otherlode: the flag comes before the command; flags go after the command\n" + helpHint + "\n"},
		{[]string{"--wait=true", "whoami"}, "otherlode: the flag \"--wait\" comes before the command; flags go after the command\n" + helpHint + "\n"},
		{[]string{"list-never-hit", "--service", "s", "--limit", "0"}, "otherlode: list-never-hit: --limit must be a whole number from 1 to 5000\nRun \"otherlode help list-never-hit\" for its flags.\n"},
	} {
		code, out, errOut := runIn(testEnv{vars: map[string]string{"OTHERLODE_READ_KEY": echoKey}}, tt.args...)
		if code != 2 || out != "" || errOut != tt.want {
			t.Errorf("%q: code=%d stdout=%q stderr=%q", tt.args, code, out, errOut)
		}
	}
}

func TestEveryByteOnStderrHasTheConfiguredKeyRemovedInAnyCase(t *testing.T) {
	handlers := map[string]http.HandlerFunc{
		"error":  answer(400, `{"error":"key `+strings.ToUpper(key)+` refused"}`),
		"202":    answer(202, `{"status":"computing","last_failed_at":"`+key+`"}`, "Retry-After", "1"),
		"escape": answer(400, `{"error":"key OTL\u005f`+key[4:]+` refused"}`),
		"429":    answer(429, `{"error":"slow `+strings.ToUpper(key)+`"}`, "Retry-After", "1"),
	}
	for name, h := range handlers {
		for _, extra := range [][]string{nil, {"--json"}, {"--wait"}, {"--wait", "--json"}} {
			env, _ := stack(t, h)
			var slept []time.Duration
			env.sleeps = &slept
			_, out, errOut := runIn(env, append([]string{"whoami"}, extra...)...)
			if run := leaks(out+errOut, key); run != "" {
				t.Errorf("%s %v: %q shows: %q", name, extra, run, errOut)
			}
		}
	}
}

func TestHelpDescribesTheGlobalFlags(t *testing.T) {
	_, out, _ := runArgs("help", "whoami")
	for _, w := range []string{"Global flags:", "--json", "--key-stdin", "--wait", "--help"} {
		if !strings.Contains(out, w) {
			t.Errorf("help lacks %q\n%s", w, out)
		}
	}
}

func TestThereIsNoKeyFlag(t *testing.T) {
	for _, args := range [][]string{{"whoami", "--key", "otl_x"}, {"whoami", "--key=otl_x"}, {"whoami", "--server", "http://localhost"}} {
		env, _ := stack(t, answer(200, `{}`))
		if code, _, errOut := runIn(env, args...); code != 2 || !strings.Contains(errOut, "unknown flag") {
			t.Errorf("%v: code=%d stderr=%q", args, code, errOut)
		}
	}
}

func TestJSONAppliesToUsageErrors(t *testing.T) {
	env, _ := stack(t, answer(200, `{}`))
	for _, args := range [][]string{
		{"whoami", "--nope", "--json"}, {"whoami", "--json", "--nope"}, {"whoami", "--json=true", "extra"},
		{"list-never-hit", "--json"}, {"list-never-hit", "--service", "s", "--limit", "0", "--json"},
	} {
		code, out, errOut := runIn(env, args...)
		if code != 2 || out != "" || !strings.HasPrefix(errOut, `{"status":0,"error":"`+args[0]+`: `) || !strings.HasSuffix(errOut, `,"retry_after_seconds":null,"last_failed_at":null}`+"\n") || strings.Count(errOut, "\n") != 1 {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, out, errOut)
		}
	}
	for _, args := range [][]string{{"whoami", "--nope", "--json=false"}, {"whoami", "--nope"}, {"whoami", "--json=false", "--json=maybe"}} {
		code, _, errOut := runIn(env, args...)
		if code != 2 || !strings.HasPrefix(errOut, "otherlode: whoami: ") {
			t.Errorf("%v: code=%d stderr=%q", args, code, errOut)
		}
	}
}

func TestCommandUsageErrorsPointAtTheCommandHelp(t *testing.T) {
	code, out, errOut := runArgs("list-never-hit")
	want := "otherlode: list-never-hit: --service is required\nRun \"otherlode help list-never-hit\" for its flags.\n"
	if code != 2 || out != "" || errOut != want {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	_, _, errOut = runArgs("list_never_hit", "--service", "s", "--limit", "0")
	if want := "otherlode: list-never-hit: --limit must be a whole number from 1 to 5000\nRun \"otherlode help list-never-hit\" for its flags.\n"; errOut != want {
		t.Errorf("stderr=%q", errOut)
	}
	_, _, errOut = runArgs("whoami", "--json", "--nope")
	if strings.Contains(errOut, "Run ") {
		t.Errorf("json error holds a hint: %q", errOut)
	}
}

func TestUnderscoresReadAsHyphens(t *testing.T) {
	env, _ := stack(t, answer(200, `{}`))
	if code, out, errOut := runIn(env, "list_never_hit", "--service", "s", "--class_prefix", "x", "--key_stdin"); code != 2 || out != "" || !strings.Contains(errOut, "stdin held no read key") {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if code, out, errOut := runIn(env, "help", "list_never_hit"); code != 0 || errOut != "" || strings.Contains(out, "Also written") {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func TestKeyStdinRefusesATerminal(t *testing.T) {
	env, _ := stack(t, answer(200, `{}`))
	env.tty = true
	code, out, errOut := runIn(env, "whoami", "--key-stdin")
	if code != 2 || out != "" || !strings.Contains(errOut, "pipe") || strings.Contains(errOut, key) {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if code, _, _ := runIn(env, "whoami"); code != 0 {
		t.Errorf("a terminal on stdin without --key-stdin: code=%d", code)
	}
}

func TestDevNullIsNotATerminal(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Skip(err)
	}
	defer f.Close()
	if isTerminal(f) {
		t.Fatal("/dev/null counts as a terminal")
	}
	env, _ := stack(t, answer(200, `{}`))
	var out, errOut bytes.Buffer
	e := environment{getenv: func(k string) string { return env.vars[k] }, stdin: f, stdinTTY: isTerminal(f)}
	if code := run(context.Background(), e, []string{"whoami", "--key-stdin"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "stdin held no read key") {
		t.Errorf("code=%d stderr=%q", code, errOut.String())
	}
}

func TestSignalEndsAReadFromStdin(t *testing.T) {
	env, _ := stack(t, answer(200, `{}`))
	pr, pw := io.Pipe()
	defer pw.Close()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	var out, errOut bytes.Buffer
	e := environment{getenv: func(k string) string { return env.vars[k] }, stdin: pr}
	start := time.Now()
	code := run(ctx, e, []string{"whoami", "--key-stdin"}, &out, &errOut)
	if code != 130 || out.Len() != 0 || !strings.Contains(errOut.String(), "cancelled") || time.Since(start) > 2*time.Second {
		t.Errorf("code=%d stdout=%q stderr=%q after %s", code, out.String(), errOut.String(), time.Since(start))
	}
}

func TestKeyWithNonASCIIOrQuotesIsRefused(t *testing.T) {
	env, _ := stack(t, answer(200, `{}`))
	for _, bad := range []string{"otl_\u00e9", `otl_"x`, `otl_\x`} {
		env.vars["OTHERLODE_READ_KEY"] = bad
		code, out, errOut := runIn(env, "whoami")
		if code != 2 || out != "" || strings.Contains(errOut, "otl_") {
			t.Errorf("%q: code=%d stdout=%q stderr=%q", bad, code, out, errOut)
		}
	}
}

func TestAShortKeyIsNotRemovedFromTheMessageThatRefusesIt(t *testing.T) {
	env := testEnv{vars: map[string]string{"OTHERLODE_READ_KEY": "short"}}
	code, _, errOut := runIn(env, "whoami")
	if code != 2 || !strings.Contains(errOut, "is shorter than the minimum of 32 bytes") || strings.Contains(errOut, "[key removed]") {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
	code, _, errOut = runIn(env, "whoami", "extra")
	if code != 2 || strings.Contains(errOut, "[key removed]") {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
}

func TestSignalChannelHoldsTwoSignals(t *testing.T) {
	if c := signalChannel(); cap(c) < 2 {
		t.Errorf("capacity = %d", cap(c))
	}
}

func TestSignalDuringAStdinReadBeatsAnEndedRead(t *testing.T) {
	for i := 0; i < 200; i++ {
		ctx, cancel := context.WithCancelCause(context.Background())
		stdin := strings.NewReader("")
		e := environment{getenv: func(string) string { return "" }, stdin: stdinCancelling{stdin, func() { cancel(errInterrupted) }}}
		var out, errOut bytes.Buffer
		if code := run(ctx, e, []string{"whoami", "--key-stdin"}, &out, &errOut); code != 130 {
			t.Fatalf("round %d: code=%d stderr=%q", i, code, errOut.String())
		}
	}
}

type stdinCancelling struct {
	r      io.Reader
	cancel func()
}

func (s stdinCancelling) Read(p []byte) (int, error) {
	s.cancel()
	return s.r.Read(p)
}

func TestWhoamiNamesTheServerInATerminalAlone(t *testing.T) {
	env, _ := stack(t, answer(200, `{"tenant":"acme"}`))
	server := env.vars["OTHERLODE_SERVER_URL"]
	if code, out, _ := runIn(env, "whoami"); code != 0 || strings.Contains(out, server) {
		t.Errorf("in a pipe: code=%d stdout=%q, want the server's JSON alone", code, out)
	}
	env.outTTY = true
	if code, out, _ := runIn(env, "whoami"); code != 0 || !strings.HasSuffix(out, "\nServer: "+server+"\n") {
		t.Errorf("in a terminal: code=%d stdout=%q, want it to end with the server", code, out)
	}
}

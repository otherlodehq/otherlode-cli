package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("OTHERLODE_TEST_RUN_MAIN") == "1" {
		if fd := os.Getenv("OTHERLODE_TEST_READY_FD"); fd != "" {
			installed = func() { _, _ = os.NewFile(3, "ready").Write([]byte{1}) }
		}
		main()
		return
	}
	os.Exit(m.Run())
}

func childEnv(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(name) {
		case "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY", "OTHERLODE_SERVER_URL", "OTHERLODE_READ_KEY":
			continue
		}
		env = append(env, kv)
	}
	return append(env, append([]string{"OTHERLODE_TEST_RUN_MAIN=1"}, extra...)...)
}

func child(env []string, args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = childEnv(env...)
	return cmd
}

func skipWithoutSignals(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("signals differ on Windows")
	}
}

func TestHTTPRequestNeverGoesToAProxy(t *testing.T) {
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(proxy.Close)
	var auth atomic.Value
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.Store(r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(target.Close)
	host := strings.Replace(target.URL, "127.0.0.1", "LOCALHOST", 1)
	cmd := child([]string{"HTTP_PROXY=" + proxy.URL, "http_proxy=" + proxy.URL, "OTHERLODE_SERVER_URL=" + host, "OTHERLODE_READ_KEY=" + key}, "whoami")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil || out.String() != "{\"ok\":true}\n" || errOut.Len() != 0 {
		t.Fatalf("err=%v stdout=%q stderr=%q", err, out.String(), errOut.String())
	}
	if got := auth.Load(); got != "Bearer "+key {
		t.Errorf("the server saw %v", got)
	}
	if n := proxied.Load(); n != 0 {
		t.Errorf("the proxy received %d requests", n)
	}
}

type started struct {
	cmd  *exec.Cmd
	done chan error
	err  *bytes.Buffer
}

func startChild(t *testing.T, serverURL string, stdout io.Writer, args ...string) *started {
	t.Helper()
	cmd := child([]string{"OTHERLODE_SERVER_URL=" + serverURL, "OTHERLODE_READ_KEY=" + key}, args...)
	st := &started{cmd: cmd, done: make(chan error, 1), err: &bytes.Buffer{}}
	cmd.Stdout, cmd.Stderr = stdout, st.err
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	go func() { st.done <- cmd.Wait() }()
	return st
}

func (s *started) exitCode(t *testing.T, within time.Duration) int {
	t.Helper()
	select {
	case err := <-s.done:
		if err == nil {
			return 0
		}
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		t.Fatal(err)
	case <-time.After(within):
		t.Fatalf("the process did not exit within %s; stderr=%q", within, s.err.String())
	}
	return -1
}

func hang(arrived chan<- struct{}) http.HandlerFunc {
	var once atomic.Bool
	return func(w http.ResponseWriter, r *http.Request) {
		if once.CompareAndSwap(false, true) {
			close(arrived)
		}
		<-r.Context().Done()
	}
}

func TestSignalsEndARequestWithTheirExitCodes(t *testing.T) {
	skipWithoutSignals(t)
	for _, tt := range []struct {
		sig  os.Signal
		code int
		msg  string
	}{
		{os.Interrupt, 130, "otherlode: request cancelled\n"},
		{syscall.SIGTERM, 143, "otherlode: terminated\n"},
	} {
		arrived := make(chan struct{})
		srv := httptest.NewServer(hang(arrived))
		t.Cleanup(srv.Close)
		st := startChild(t, srv.URL, io.Discard, "whoami")
		select {
		case <-arrived:
		case <-time.After(10 * time.Second):
			t.Fatal("the request never arrived")
		}
		if err := st.cmd.Process.Signal(tt.sig); err != nil {
			t.Fatal(err)
		}
		if code := st.exitCode(t, 10*time.Second); code != tt.code || st.err.String() != tt.msg {
			t.Errorf("%v: code=%d stderr=%q", tt.sig, code, st.err.String())
		}
	}
}

func TestSIGTERMUnderJSONIsOneJSONObject(t *testing.T) {
	skipWithoutSignals(t)
	arrived := make(chan struct{})
	srv := httptest.NewServer(hang(arrived))
	t.Cleanup(srv.Close)
	st := startChild(t, srv.URL, io.Discard, "whoami", "--json")
	<-arrived
	_ = st.cmd.Process.Signal(syscall.SIGTERM)
	want := `{"status":0,"error":"terminated","retry_after_seconds":null,"last_failed_at":null}` + "\n"
	if code := st.exitCode(t, 10*time.Second); code != 143 || st.err.String() != want {
		t.Errorf("code=%d stderr=%q", code, st.err.String())
	}
}

func TestASecondSignalEndsAProcessBlockedOnStdout(t *testing.T) {
	skipWithoutSignals(t)
	for _, tt := range []struct {
		sig  os.Signal
		code int
	}{{os.Interrupt, 130}, {syscall.SIGTERM, 143}} {
		big := `{"a":"` + strings.Repeat("x", 256<<10) + `"}`
		sent := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, big)
			close(sent)
		}))
		t.Cleanup(srv.Close)
		pr, pw, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pr.Close(); pw.Close() })
		st := startChild(t, srv.URL, pw, "whoami")
		select {
		case <-sent:
		case <-time.After(10 * time.Second):
			t.Fatal("the request never arrived")
		}
		waitUntilBlockedOnStdout(t, pr)
		if err := st.cmd.Process.Signal(tt.sig); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-st.done:
			t.Fatalf("%v: the first signal ended the process: %v, stderr=%q", tt.sig, err, st.err.String())
		case <-time.After(300 * time.Millisecond):
		}
		if err := st.cmd.Process.Signal(tt.sig); err != nil {
			t.Fatal(err)
		}
		if code := st.exitCode(t, 5*time.Second); code != tt.code {
			t.Errorf("%v: code=%d stderr=%q", tt.sig, code, st.err.String())
		}
	}
}

func TestAFullDiskIsACannotWriteError(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("/dev/full is Linux only")
	}
	full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { full.Close() })
	srv := httptest.NewServer(answer(200, `{}`))
	t.Cleanup(srv.Close)
	const msg = "otherlode: cannot write the output: no space left on device\n"
	for _, args := range [][]string{{"whoami"}, {"help"}, {"version"}, {"help", "whoami"}} {
		st := startChild(t, srv.URL, full, args...)
		if code := st.exitCode(t, 10*time.Second); code != 1 || st.err.String() != msg {
			t.Errorf("%v: code=%d stderr=%q", args, code, st.err.String())
		}
	}
	st := startChild(t, srv.URL, full, "whoami", "--json")
	want := `{"status":0,"error":"cannot write the output: no space left on device","retry_after_seconds":null,"last_failed_at":null}` + "\n"
	if code := st.exitCode(t, 10*time.Second); code != 1 || st.err.String() != want {
		t.Errorf("json: code=%d stderr=%q", code, st.err.String())
	}
}

func TestCtrlCDuringARetriedRequestIsExit130(t *testing.T) {
	var n atomic.Int32
	arrived := make(chan struct{})
	env, _ := stack(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			return
		}
		close(arrived)
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancelCause(context.Background())
	go func() { <-arrived; cancel(errInterrupted) }()
	env.context = ctx
	code, out, errOut := runIn(env, "whoami", "--wait")
	if code != 130 || out != "" || !strings.HasSuffix(errOut, "otherlode: request cancelled\n") {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func waitUntilBlockedOnStdout(t *testing.T, pr *os.File) {
	t.Helper()
	_ = pr.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := pr.Read(make([]byte, 1)); err != nil {
		t.Fatalf("the process wrote nothing: %v", err)
	}
}

func readyPipe(t *testing.T, cmd *exec.Cmd) func() {
	t.Helper()
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.ExtraFiles = []*os.File{pw}
	cmd.Env = append(cmd.Env, "OTHERLODE_TEST_READY_FD=3")
	return func() {
		t.Helper()
		pw.Close()
		_ = pr.SetReadDeadline(time.Now().Add(10 * time.Second))
		if _, err := pr.Read(make([]byte, 1)); err != nil {
			t.Fatalf("the process never installed its signal handlers: %v", err)
		}
		pr.Close()
	}
}

func TestSignalDuringAKeyReadFromAPipeThatEndsAtOnceIs130(t *testing.T) {
	skipWithoutSignals(t)
	srv := httptest.NewServer(answer(200, `{}`))
	t.Cleanup(srv.Close)
	for i := 0; i < 20; i++ {
		pr, pw, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd := child([]string{"OTHERLODE_SERVER_URL=" + srv.URL}, "whoami", "--key-stdin")
		cmd.Stdin = pr
		var errOut bytes.Buffer
		cmd.Stderr = &errOut
		ready := readyPipe(t, cmd)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		pr.Close()
		ready()
		_ = cmd.Process.Signal(os.Interrupt)
		pw.Close()
		err = cmd.Wait()
		ee, ok := err.(*exec.ExitError)
		if !ok || ee.ExitCode() != 130 || errOut.String() != "otherlode: request cancelled\n" {
			t.Fatalf("round %d: err=%v stderr=%q", i, err, errOut.String())
		}
	}
}

func TestAClosedStdoutPipeEndsTheProcessWithSIGPIPE(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGPIPE on Windows")
	}
	srv := httptest.NewServer(answer(200, `{}`))
	t.Cleanup(srv.Close)
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	pr.Close()
	st := startChild(t, srv.URL, pw, "whoami")
	pw.Close()
	select {
	case err := <-st.done:
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("err = %v", err)
		}
		ws, ok := ee.Sys().(syscall.WaitStatus)
		if !ok || !ws.Signaled() || ws.Signal() != syscall.SIGPIPE {
			t.Errorf("status = %v", ee)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the process did not end")
	}
}

func rawServer(t *testing.T, serve func(i int, conn net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for i := 0; ; i++ {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(i int, conn net.Conn) {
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
				serve(i, conn)
			}(i, conn)
		}
	}()
	return "http://" + ln.Addr().String()
}

func TestTheStandardLoggerWritesNothing(t *testing.T) {
	for _, args := range [][]string{{"whoami", "--wait", "--json"}, {"whoami", "--wait"}} {
		url := rawServer(t, func(i int, conn net.Conn) {
			if i == 0 {
				_, _ = io.WriteString(conn, "HTTP/1.1 429 Too Many Requests\r\nRetry-After: 1\r\nContent-Length: 2\r\n\r\n{}JUNK "+key)
				time.Sleep(1500 * time.Millisecond)
				return
			}
			_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 11\r\n\r\n{\"ok\":true}")
		})
		cmd := child([]string{"OTHERLODE_SERVER_URL=" + url, "OTHERLODE_READ_KEY=" + key}, args...)
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil || out.String() != "{\"ok\":true}\n" {
			t.Fatalf("%v: err=%v stdout=%q stderr=%q", args, err, out.String(), errOut.String())
		}
		want := ""
		if len(args) == 2 {
			want = "otherlode: too many requests; retrying in 1 s\n"
		}
		if errOut.String() != want {
			t.Errorf("%v: stderr = %q", args, errOut.String())
		}
	}
}

func TestHTTP2DebugOutputGoesNowhere(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("SSL_CERT_FILE trusts the test server only on Linux")
	}
	srv := httptest.NewUnstartedServer(answer(200, `{"ok":true}`))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := child([]string{"SSL_CERT_FILE=" + ca, "GODEBUG=http2debug=2", "OTHERLODE_SERVER_URL=" + srv.URL, "OTHERLODE_READ_KEY=" + key}, "whoami", "--json")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil || out.String() != "{\"ok\":true}\n" || errOut.Len() != 0 {
		t.Errorf("err=%v stdout=%q stderr=%q", err, out.String(), errOut.String())
	}
}

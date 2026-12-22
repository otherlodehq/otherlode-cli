package main

import (
	"bytes"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func openPty(t *testing.T) *os.File {
	t.Helper()
	_, slave := openPtyPair(t)
	return slave
}

func openPtyPair(t *testing.T) (master, slave *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { master.Close() })
	var unlock, n int32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); e != 0 {
		t.Skip(e)
	}
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n))); e != 0 {
		t.Skip(e)
	}
	slave, err = os.OpenFile("/dev/pts/"+itoa(int(n)), os.O_RDWR, 0)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { slave.Close() })
	return master, slave
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func TestIsTerminalSeesATerminalAndNothingElse(t *testing.T) {
	slave := openPty(t)
	if !isTerminal(slave) {
		t.Error("a pty slave is not a terminal")
	}
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	pr, pw, _ := os.Pipe()
	defer pr.Close()
	defer pw.Close()
	file, _ := os.Open("/proc/self/status")
	defer file.Close()
	for name, f := range map[string]*os.File{"null": null, "pipe read": pr, "pipe write": pw, "file": file} {
		if isTerminal(f) {
			t.Errorf("%s counts as a terminal", name)
		}
	}
}

func TestKeyStdinOnATerminalIsAUsageErrorInTheRealProcess(t *testing.T) {
	slave := openPty(t)
	cmd := child([]string{"OTHERLODE_SERVER_URL=http://127.0.0.1:1", "OTHERLODE_READ_KEY=" + key}, "whoami", "--key-stdin")
	cmd.Stdin = slave
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(10*time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	err := cmd.Wait()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 2 || !strings.Contains(errOut.String(), "pipe the key in") {
		t.Errorf("err=%v stderr=%q", err, errOut.String())
	}
}

func onAPty(t *testing.T, serverURL string, args ...string) (out, errOut string) {
	t.Helper()
	master, slave := openPtyPair(t)
	cmd := child([]string{"OTHERLODE_SERVER_URL=" + serverURL, "OTHERLODE_READ_KEY=" + key}, args...)
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = slave, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	slave.Close()
	timer := time.AfterFunc(20*time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	raw, _ := io.ReadAll(master)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v: %v, stderr=%q", args, err, stderr.String())
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n"), stderr.String()
}

func TestTheRealProcessPrintsATableOnATerminalAndJSONElsewhere(t *testing.T) {
	srv := httptest.NewServer(answer(200, unclassified))
	t.Cleanup(srv.Close)
	args := []string{"list-unclassified", "--service", "s"}
	if out, errOut := onAPty(t, srv.URL, args...); out != unclassifiedTable || errOut != unclassifiedLine {
		t.Errorf("terminal: stdout=%q stderr=%q", out, errOut)
	}
	if out, errOut := onAPty(t, srv.URL, append(args, "--json")...); out != unclassified+"\n" || errOut != "" {
		t.Errorf("terminal with --json: stdout=%q stderr=%q", out, errOut)
	}
	var out bytes.Buffer
	st := startChild(t, srv.URL, &out, args...)
	if code := st.exitCode(t, 20*time.Second); code != 0 || out.String() != unclassified+"\n" || st.err.String() != unclassifiedLine {
		t.Errorf("pipe: code=%d stdout=%q stderr=%q", code, out.String(), st.err.String())
	}
}

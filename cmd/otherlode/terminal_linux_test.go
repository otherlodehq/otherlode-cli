package main

import (
	"bytes"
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
	slave, err := os.OpenFile("/dev/pts/"+itoa(int(n)), os.O_RDWR, 0)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { slave.Close() })
	return slave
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

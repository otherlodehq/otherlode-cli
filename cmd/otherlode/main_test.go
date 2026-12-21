package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func runArgs(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestVersion(t *testing.T) {
	for _, arg := range []string{"version", "--version", "-v"} {
		code, out, errOut := runArgs(arg)
		if code != 0 || out != "otherlode "+version+"\n" || errOut != "" {
			t.Errorf("%s: code=%d stdout=%q stderr=%q", arg, code, out, errOut)
		}
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{}, {"help"}, {"-h"}, {"--help"}, {"-help"}} {
		code, out, errOut := runArgs(args...)
		if code != 0 || out != usage || errOut != "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, out, errOut)
		}
	}
}

func TestUnknownCommandFailsWithUsageOnStderr(t *testing.T) {
	code, out, errOut := runArgs("frobnicate")
	if code != 2 || out != "" {
		t.Fatalf("code=%d stdout=%q", code, out)
	}
	if !strings.Contains(errOut, "frobnicate") || !strings.HasSuffix(errOut, usage) {
		t.Fatalf("stderr = %q, want the command name and usage", errOut)
	}
}

func TestExtraArgumentFails(t *testing.T) {
	for _, args := range [][]string{{"version", "extra"}, {"help", "extra"}, {"--version", "extra"}, {"-h", "extra"}} {
		code, out, errOut := runArgs(args...)
		if code != 2 || out != "" {
			t.Errorf("%v: code=%d stdout=%q", args, code, out)
		}
		if !strings.Contains(errOut, `"extra"`) || !strings.HasSuffix(errOut, usage) {
			t.Errorf("%v: stderr = %q, want the argument and usage", args, errOut)
		}
	}
}

func TestFailedStdoutWriteReturnsOne(t *testing.T) {
	for _, args := range [][]string{{}, {"help"}, {"version"}} {
		var errOut bytes.Buffer
		if code := run(args, failWriter{}, &errOut); code != 1 {
			t.Errorf("%v: code = %d, want 1", args, code)
		}
	}
}

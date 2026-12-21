package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"go.otherlode.dev/cli/internal/commands"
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
		if code != 0 || out != usage() || errOut != "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, out, errOut)
		}
	}
}

func TestUnknownCommandFailsWithUsageOnStderr(t *testing.T) {
	code, out, errOut := runArgs("frobnicate")
	if code != 2 || out != "" {
		t.Fatalf("code=%d stdout=%q", code, out)
	}
	if !strings.Contains(errOut, "frobnicate") || !strings.HasSuffix(errOut, usage()) {
		t.Fatalf("stderr = %q, want the command name and usage", errOut)
	}
}

func TestExtraArgumentFails(t *testing.T) {
	for _, args := range [][]string{{"version", "extra"}, {"help", "extra"}, {"--version", "extra"}, {"-h", "extra"}} {
		code, out, errOut := runArgs(args...)
		if code != 2 || out != "" {
			t.Errorf("%v: code=%d stdout=%q", args, code, out)
		}
		if !strings.Contains(errOut, `"extra"`) || !strings.HasSuffix(errOut, usage()) {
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

func TestValidCommandStopsAtTheMissingClient(t *testing.T) {
	for _, args := range [][]string{{"whoami"}, {"list_never_hit", "--service", "s"}} {
		code, out, errOut := runArgs(args...)
		name := strings.ReplaceAll(args[0], "_", "-")
		if code != 1 || out != "" || errOut != "otherlode: "+name+" needs the HTTP client, which is not built yet\n" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, out, errOut)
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
	for _, args := range [][]string{{"help", "version"}, {"help", "help"}, {"help", "--help"}, {"help", "-h"}, {"help", "-help"}, {"help", "--version"}, {"help", "-v"}} {
		code, out, errOut := runArgs(args...)
		if code != 0 || out != usage() || errOut != "" {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, out, errOut)
		}
	}
	code, _, errOut := runArgs("help", "help", "extra")
	if code != 2 || !strings.Contains(errOut, `"extra"`) {
		t.Errorf("code=%d stderr=%q", code, errOut)
	}
}

func TestHelpFlagWinsOverABadFlag(t *testing.T) {
	code, out, errOut := runArgs("list-never-hit", "--limit", "0", "--help")
	if code != 0 || errOut != "" || !strings.Contains(out, "Usage: otherlode list-never-hit") {
		t.Errorf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

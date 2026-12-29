package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"go.otherlode.dev/cli/internal/client"
	"go.otherlode.dev/cli/internal/commands"
	"go.otherlode.dev/cli/internal/table"
	"go.otherlode.dev/cli/internal/text"
)

type environment struct {
	getenv    func(string) string
	stdin     io.Reader
	stdinTTY  bool
	stdoutTTY bool
	now       func() time.Time
	sleep     func(context.Context, time.Duration) error
	fetched   func()
}

var reservedWords = []string{"version", "help", "--help", "-h", "--version"}

var (
	errTerminated  = fmt.Errorf("terminated: %w", context.Canceled)
	errInterrupted = fmt.Errorf("interrupted: %w", context.Canceled)
)

const helpHint = `Run "otherlode help" for the commands.`

var loadTable = sync.OnceValues(commands.Load)

func usageText(t *commands.Table) string {
	return "Usage: otherlode <command> [flags]\n\nCommands:\n" +
		t.List(commands.Row{Name: "version", Summary: "Print the version"},
			commands.Row{Name: "help", Summary: "Print this help, or the help of one command"}) +
		"\nRun otherlode help <command> for the flags of a command.\n" +
		"An underscore in a command or flag name reads as a hyphen.\n"
}

var installed func()

func signalChannel() chan os.Signal { return make(chan os.Signal, 2) }

func main() {
	log.SetOutput(io.Discard)
	ctx, cancel := context.WithCancelCause(context.Background())
	signals := signalChannel()
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	if installed != nil {
		installed()
	}
	go func() {
		first := <-signals
		if first == syscall.SIGTERM {
			cancel(errTerminated)
		} else {
			cancel(errInterrupted)
		}
		if second := <-signals; second == syscall.SIGTERM {
			os.Exit(client.ExitTerminated)
		}
		os.Exit(client.ExitInterrupted)
	}()
	env := environment{getenv: os.Getenv, stdin: os.Stdin, stdinTTY: isTerminal(os.Stdin), stdoutTTY: isTerminal(os.Stdout)}
	os.Exit(run(ctx, env, os.Args[1:], os.Stdout, os.Stderr))
}

type reporter struct {
	stdout, stderr io.Writer
	json           bool
	key            string
}

func (r *reporter) fail(e client.Error) int {
	e = e.WithKey(r.key)
	if r.json {
		_, _ = r.stderr.Write(append(e.JSON(), '\n'))
	} else {
		_, _ = fmt.Fprintln(r.stderr, e.Text())
	}
	return e.Exit
}

func (r *reporter) usageError(message, hint string) int {
	return r.fail(client.Error{Message: message, Hint: hint, Exit: client.ExitUsage})
}

func (r *reporter) interrupted(ctx context.Context) int {
	if errors.Is(context.Cause(ctx), errTerminated) {
		return r.fail(client.Error{Message: "terminated", Exit: client.ExitTerminated})
	}
	return r.fail(client.Error{Message: "request cancelled", Exit: client.ExitInterrupted})
}

func (r *reporter) print(out string) int {
	if _, err := io.WriteString(r.stdout, out); err != nil {
		return r.cannotWrite(err)
	}
	return client.ExitOK
}

func (r *reporter) cannotWrite(err error) int {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return r.fail(client.Error{Message: "cannot write the output: " + err.Error(), Exit: client.ExitFailure})
}

func run(ctx context.Context, env environment, args []string, stdout, stderr io.Writer) int {
	r := &reporter{stdout: stdout, stderr: stderr, json: jsonRequested(args)}
	if k := strings.TrimRight(env.getenv(client.KeyEnv), "\r\n "); len(k) >= client.MinKeyLength {
		r.key = k
	}
	table, err := loadTable()
	if err != nil {
		return r.fail(client.Error{Message: err.Error(), Exit: client.ExitFailure})
	}
	if len(args) == 0 {
		return r.print(usageText(table))
	}
	var out string
	switch args[0] {
	case "help":
		if len(args) == 3 && isHelpFlag(args[2]) {
			args = args[:2]
		}
		if len(args) > 2 {
			return r.usageError(text.Echo("unexpected argument", args[2]), helpHint)
		}
		if len(args) == 2 && !slices.Contains(reservedWords, args[1]) {
			c, ok := table.Lookup(args[1])
			if !ok {
				return r.usageError(text.Echo("unknown command", args[1]), helpHint)
			}
			return r.print(c.Help())
		}
		return r.print(usageText(table))
	case "-h", "--help":
		out = usageText(table)
	case "version", "--version":
		out = "otherlode " + version + "\n"
		if args[0] == "version" && len(args) == 2 && isHelpFlag(args[1]) {
			return r.print(usageText(table))
		}
	default:
		if strings.HasPrefix(args[0], "-") {
			return r.usageError(text.EchoFlag("the flag", args[0])+" comes before the command; flags go after the command", helpHint)
		}
		c, ok := table.Lookup(args[0])
		if !ok {
			return r.usageError(text.Echo("unknown command", args[0]), helpHint)
		}
		return runCommand(ctx, env, r, c, args[1:])
	}
	if len(args) > 1 {
		return r.usageError(text.Echo("unexpected argument", args[1]), helpHint)
	}
	return r.print(out)
}

func isHelpFlag(a string) bool { return a == "-h" || a == "--help" }

func jsonRequested(args []string) bool {
	on := false
	for _, a := range args {
		switch a {
		case "--json", "--json=true":
			on = true
		case "--json=false":
			on = false
		}
	}
	return on
}

func runCommand(ctx context.Context, env environment, r *reporter, c *commands.Command, args []string) int {
	req, err := c.Parse(args)
	switch {
	case errors.Is(err, commands.ErrHelp):
		return r.print(c.Help())
	case err != nil:
		return r.usageError(c.Name+": "+err.Error(), fmt.Sprintf("Run \"otherlode help %s\" for its flags.", c.Name))
	}
	g := req.Globals()
	r.json = g.JSON
	if g.KeyStdin && env.stdinTTY {
		return r.fail(client.Error{Message: "--key-stdin reads the key from a pipe, and stdin is a terminal; pipe the key in", Exit: client.ExitUsage})
	}
	raw := env.getenv("OTHERLODE_SERVER_URL")
	if raw == "" {
		raw = client.DefaultServer
	}
	base, err := client.ParseServer(raw)
	if err != nil {
		return r.fail(client.Error{Message: err.Error(), Exit: client.ExitUsage})
	}
	key, err := client.ReadKeyContext(ctx, env.getenv(client.KeyEnv), env.stdin, g.KeyStdin)
	if errors.Is(err, context.Canceled) {
		return r.interrupted(ctx)
	}
	if err != nil {
		r.key = ""
		return r.fail(client.Error{Message: err.Error(), Exit: client.ExitUsage})
	}
	r.key = key
	cl := client.New(base, key, "otherlode-cli/"+version)
	cl.KeySource = client.KeyEnv
	if g.KeyStdin {
		cl.KeySource = client.KeyStdin
	}
	cl.Log = io.Discard
	if !g.JSON {
		cl.Log = r.stderr
	}
	if env.now != nil {
		cl.Now = env.now
	}
	if env.sleep != nil {
		cl.Sleep = env.sleep
	}
	body, rerr := cl.Get(ctx, req.PathAndQuery(), g.Wait)
	if rerr != nil {
		if rerr.Exit == client.ExitInterrupted {
			return r.interrupted(ctx)
		}
		return r.fail(*rerr)
	}
	out, op := append(body, '\n'), c.Operation()
	if env.stdoutTTY && !g.JSON {
		if tables, ok := table.Render(op, body, client.Redactor(key)); ok {
			if op == "whoami" {
				tables += "\nServer: " + base + "\n"
			}
			out = []byte(tables)
		}
	}
	var missing []string
	if !g.JSON {
		missing = table.Missing(op, body, table.Request{
			Offset: req.Offset(), NamedRoots: req.Has("root") || req.Has("cluster"), MaxBudget: req.AtMaximum("budget"),
			Status: req.Value("status"),
		})
	}
	if env.fetched != nil {
		env.fetched()
	}
	if ctx.Err() != nil {
		return r.interrupted(ctx)
	}
	if _, err := r.stdout.Write(out); err != nil {
		return r.cannotWrite(err)
	}
	for _, line := range missing {
		_, _ = fmt.Fprintln(r.stderr, "otherlode: "+line)
	}
	return client.ExitOK
}

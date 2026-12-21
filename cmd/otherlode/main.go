package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"

	"go.otherlode.dev/cli/internal/commands"
)

var reservedWords = []string{"version", "help", "--help", "-h", "-help", "--version", "-v"}

var loadTable = sync.OnceValues(commands.Load)

func usageText(t *commands.Table) string {
	return "Usage: otherlode <command> [flags]\n\nCommands:\n" +
		t.List(commands.Row{Name: "version", Summary: "Print the version"},
			commands.Row{Name: "help", Summary: "Print this help, or the help of one command"}) +
		"\nRun otherlode help <command> for the flags of a command.\n"
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	table, err := loadTable()
	if err != nil {
		fmt.Fprintf(stderr, "otherlode: %v\n", err)
		return 1
	}
	usage := usageText(table)
	if len(args) == 0 {
		return write(stdout, usage)
	}
	var text string
	switch args[0] {
	case "help":
		if len(args) > 2 {
			fmt.Fprintf(stderr, "otherlode: unexpected argument %q\n\n%s", args[2], usage)
			return 2
		}
		if len(args) == 2 && !slices.Contains(reservedWords, args[1]) {
			c, ok := table.Lookup(args[1])
			if !ok {
				fmt.Fprintf(stderr, "otherlode: unknown command %q\n\n%s", args[1], usage)
				return 2
			}
			return write(stdout, c.Help())
		}
		return write(stdout, usage)
	case "-h", "--help", "-help":
		text = usage
	case "version", "--version", "-v":
		text = "otherlode " + version + "\n"
	default:
		c, ok := table.Lookup(args[0])
		if !ok {
			fmt.Fprintf(stderr, "otherlode: unknown command %q\n\n%s", args[0], usage)
			return 2
		}
		return runCommand(c, args[1:], stdout, stderr)
	}
	if len(args) > 1 {
		fmt.Fprintf(stderr, "otherlode: unexpected argument %q\n\n%s", args[1], usage)
		return 2
	}
	return write(stdout, text)
}

func runCommand(c *commands.Command, args []string, stdout, stderr io.Writer) int {
	_, err := c.Parse(args)
	switch {
	case errors.Is(err, commands.ErrHelp):
		return write(stdout, c.Help())
	case err != nil:
		fmt.Fprintf(stderr, "otherlode: %s: %v\n", c.Name, err)
		return 2
	}
	fmt.Fprintf(stderr, "otherlode: %s needs the HTTP client, which is not built yet\n", c.Name)
	return 1
}

func write(w io.Writer, text string) int {
	if _, err := io.WriteString(w, text); err != nil {
		return 1
	}
	return 0
}

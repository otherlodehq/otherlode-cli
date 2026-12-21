package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `Usage: otherlode <command>

Commands:
  version  Print the version
  help     Print this help
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return write(stdout, usage)
	}
	var text string
	switch args[0] {
	case "help", "-h", "--help", "-help":
		text = usage
	case "version", "--version", "-v":
		text = "otherlode " + version + "\n"
	default:
		fmt.Fprintf(stderr, "otherlode: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
	if len(args) > 1 {
		fmt.Fprintf(stderr, "otherlode: unexpected argument %q\n\n%s", args[1], usage)
		return 2
	}
	return write(stdout, text)
}

func write(w io.Writer, text string) int {
	if _, err := io.WriteString(w, text); err != nil {
		return 1
	}
	return 0
}

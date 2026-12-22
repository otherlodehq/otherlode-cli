package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.otherlode.dev/cli/internal/commands"
)

var (
	commandLine   = regexp.MustCompile("(?m)^(?:\\$ |[^`\n]*\\| )?(otherlode [^|>\n]+)")
	inlineCommand = regexp.MustCompile("`(otherlode [^`\n]+)`")
	commandName   = regexp.MustCompile("`((?:list|get)-[a-z-]+)`")
	flagName      = regexp.MustCompile("`(--[a-z-]+)")
)

func TestEveryCommandInTheDocsParses(t *testing.T) {
	table, err := commands.Load()
	if err != nil {
		t.Fatal(err)
	}
	readme, skill := readDoc(t, "../../README.md"), readDoc(t, "../../skills/otherlode/SKILL.md")
	type doc struct {
		path, text string
		commands   [][]string
		atLeast    int
	}
	docs := []doc{
		{"README.md", readme, namedCommands(readme), 3},
		{"SKILL.md", skill, namedCommands(skill), 12},
	}
	for _, page := range sitePages(t) {
		text := readDoc(t, page)
		docs = append(docs, doc{page, text, namedCommands(text), 0})
	}
	for _, doc := range docs {
		if len(doc.commands) < doc.atLeast {
			t.Errorf("%s: found %d commands, want at least %d", doc.path, len(doc.commands), doc.atLeast)
		}
		for _, m := range doc.commands {
			args := shellWords(m[1])[1:]
			if args[0] == "help" {
				args = append(args[1:], "--help")
			}
			if args[0] == "--help" || args[0] == "version" || args[0] == "<command>" {
				continue
			}
			cmd, ok := table.Lookup(args[0])
			if !ok {
				t.Errorf("%s: %q names no command", doc.path, m[1])
				continue
			}
			if _, err := cmd.Parse(args[1:]); err != nil && !errors.Is(err, commands.ErrHelp) {
				t.Errorf("%s: %q: %v", doc.path, m[1], err)
			}
		}
		for _, m := range commandName.FindAllStringSubmatch(doc.text, -1) {
			if _, ok := table.Lookup(m[1]); !ok {
				t.Errorf("%s: %s is no command", doc.path, m[1])
			}
		}
		for _, m := range flagName.FindAllStringSubmatch(doc.text, -1) {
			if !slices.ContainsFunc(table.Commands(), func(c *commands.Command) bool {
				return strings.Contains(c.Help(), "  "+m[1]+" ")
			}) && !slices.Contains([]string{"--flag", "--skill", "--dry-run"}, m[1]) {
				t.Errorf("%s: no command takes %s", doc.path, m[1])
			}
		}
	}
}

func TestEveryFieldInTheSkillIsInTheContract(t *testing.T) {
	skill, contract := readDoc(t, "../../skills/otherlode/SKILL.md"), readDoc(t, "../../internal/contract/openapi.json")
	fields := regexp.MustCompile("`([a-z]+(?:_[a-z]+)*)`").FindAllStringSubmatch(skill, -1)
	if len(fields) < 20 {
		t.Errorf("found %d fields, want at least 20", len(fields))
	}
	for _, m := range fields {
		if m[1] != "otherlode" && m[1] != "null" && m[1] != "true" && m[1] != "if" && !strings.Contains(contract, `"`+m[1]+`"`) {
			t.Errorf("%s is not in the contract", m[1])
		}
	}
}

func TestTheDocsNameEveryCommandAndLinkOnlyToWhatExists(t *testing.T) {
	table, err := commands.Load()
	if err != nil {
		t.Fatal(err)
	}
	named := readDoc(t, "../../docs/site/commands.md")
	for _, c := range table.Commands() {
		if !strings.Contains(named, "`"+c.Name+"`") {
			t.Errorf("commands.md does not name %s", c.Name)
		}
	}
	link := regexp.MustCompile(`\]\(([\w./-]+)?(?:#([a-z0-9-]+))?\)`)
	heading := regexp.MustCompile("(?m)^#+ (.+)$")
	for _, page := range append(sitePages(t), "../../README.md") {
		for _, m := range link.FindAllStringSubmatch(readDoc(t, page), -1) {
			target := page
			if strings.HasPrefix(m[1], "/") {
				continue
			}
			if m[1] != "" {
				target = filepath.Join(filepath.Dir(page), strings.TrimSuffix(m[1], ".md")+".md")
			}
			anchors := []string{""}
			for _, h := range heading.FindAllStringSubmatch(readDoc(t, target), -1) {
				anchors = append(anchors, strings.ReplaceAll(strings.ToLower(strings.ReplaceAll(h[1], "'", "")), " ", "-"))
			}
			if !slices.Contains(anchors, m[2]) {
				t.Errorf("%s: no heading for %s", page, m[0])
			}
		}
	}
}

func namedCommands(text string) [][]string {
	return append(commandLine.FindAllStringSubmatch(text, -1), inlineCommand.FindAllStringSubmatch(text, -1)...)
}

func sitePages(t *testing.T) []string {
	t.Helper()
	pages, err := filepath.Glob("../../docs/site/*.md")
	if err != nil || len(pages) < 6 {
		t.Fatalf("found %d pages: %v", len(pages), err)
	}
	return pages
}

func readDoc(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\\\n", " ")
}

func shellWords(s string) []string {
	words := strings.Fields(s)
	for i, w := range words {
		words[i] = strings.Trim(w, `'`)
	}
	return words
}

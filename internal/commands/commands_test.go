package commands

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"go.otherlode.dev/cli/internal/contract"
	"go.otherlode.dev/cli/internal/text"
)

var wantNames = []string{
	"get-graph-closure",
	"get-report",
	"list-absent-references",
	"list-call-edges",
	"list-class-call-edges",
	"list-classes",
	"list-dependencies",
	"list-endpoints",
	"list-failed-to-initialize",
	"list-failed-to-load",
	"list-graph-roots",
	"list-hit-elsewhere",
	"list-instances",
	"list-method-call-edges",
	"list-never-hit",
	"list-never-initialized",
	"list-never-instantiated",
	"list-never-loaded",
	"list-optional-parameters",
	"list-probes",
	"list-removed",
	"list-services",
	"list-stale-hit",
	"list-unclassified",
	"list-unreached-clusters",
	"whoami",
}

func load(t *testing.T) *Table {
	t.Helper()
	table, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func parseArgs(t *testing.T, name string, args ...string) (*Request, error) {
	t.Helper()
	c, ok := load(t).Lookup(name)
	if !ok {
		t.Fatalf("no command %q", name)
	}
	return c.Parse(args)
}

func TestCommandNames(t *testing.T) {
	var got []string
	for _, c := range load(t).Commands() {
		got = append(got, c.Name)
	}
	if !slices.Equal(got, wantNames) {
		t.Errorf("commands = %v\nwant       %v", got, wantNames)
	}
}

func TestEveryBaseOperationHasACommand(t *testing.T) {
	ops, err := contract.Load()
	if err != nil {
		t.Fatal(err)
	}
	table := load(t)
	for _, op := range ops {
		c, ok := table.Lookup(op.ID)
		if !ok {
			t.Errorf("no command for %s", op.ID)
			continue
		}
		if c.Name != strings.ReplaceAll(op.ID, "_", "-") {
			t.Errorf("%s is named %s", op.ID, c.Name)
		}
		if again, _ := table.Lookup(c.Name); again != c {
			t.Errorf("%s: the kebab name and the operation ID name different commands", op.ID)
		}
	}
}

func TestLookupReadsAnUnderscoreAsAHyphen(t *testing.T) {
	table := load(t)
	want, _ := table.Lookup("list-never-hit")
	for _, name := range []string{"list_never_hit", "list-never_hit", "list_never-hit"} {
		if got, ok := table.Lookup(name); !ok || got != want {
			t.Errorf("Lookup(%q) = %v, %v", name, got, ok)
		}
	}
}

func TestLookupRefusesWhatIsNotACommand(t *testing.T) {
	table := load(t)
	for _, name := range []string{"", "version", "help", "list_never_hit_in_namespace", "list-never-hit-in-namespace", "List-Never-Hit", "nope"} {
		if _, ok := table.Lookup(name); ok {
			t.Errorf("Lookup(%q) found a command", name)
		}
	}
}

func TestPathAndQuery(t *testing.T) {
	root := `{"kind":"class","class_name":"A"}`
	rootEncoded := "%7B%22kind%22%3A%22class%22%2C%22class_name%22%3A%22A%22%7D"
	tests := []struct {
		name string
		cmd  string
		args []string
		want string
	}{
		{"slash in the service", "list-never-hit", []string{"--service", "a/b"}, "/api/v1/services/a%2Fb/never-hit?limit=50"},
		{"space and percent in the service", "list-never-hit", []string{"--service", "my svc%x"}, "/api/v1/services/my%20svc%25x/never-hit?limit=50"},
		{"equals form", "list-never-hit", []string{"--service=s", "--limit=10"}, "/api/v1/services/s/never-hit?limit=10"},
		{"namespace", "list-never-hit", []string{"--service", "s", "--namespace", "ns/x y"}, "/api/v1/namespaces/ns%2Fx%20y/services/s/never-hit?limit=50"},
		{"snake case alias", "list_never_hit", []string{"--service", "s"}, "/api/v1/services/s/never-hit?limit=50"},
		{"repeated array flag", "get-graph-closure", []string{"--service", "s", "--root", root, "--root", "b"}, "/api/v1/services/s/graph-closure?budget=100&limit=50&root=" + rootEncoded + "&root=b"},
		{"bare boolean", "list-probes", []string{"--service", "s", "--routed"}, "/api/v1/services/s/probes?limit=50&routed=true"},
		{"false boolean", "list-probes", []string{"--service", "s", "--routed=false", "--include-generated=true"}, "/api/v1/services/s/probes?include_generated=true&limit=50&routed=false"},
		{"integers at their lower bounds", "list-never-hit", []string{"--service", "s", "--limit", "1", "--active-within-days", "1", "--known-for-days", "1", "--offset", "0"}, "/api/v1/services/s/never-hit?active_within_days=1&known_for_days=1&limit=1&offset=0"},
		{"integers at their upper bounds", "list-never-hit", []string{"--service", "s", "--limit", "5000", "--active-within-days", "36500"}, "/api/v1/services/s/never-hit?active_within_days=36500&limit=5000"},
		{"budget at its bounds", "get-graph-closure", []string{"--service", "s", "--budget", "2000"}, "/api/v1/services/s/graph-closure?budget=2000&limit=50"},
		{"budget default", "get-graph-closure", []string{"--service", "s"}, "/api/v1/services/s/graph-closure?budget=100&limit=50"},
		{"question mark and hash in the service", "list-never-hit", []string{"--service", "a?b#c"}, "/api/v1/services/a%3Fb%23c/never-hit?limit=50"},
		{"unicode in the service and namespace", "list-never-hit", []string{"--service", "café-日本", "--namespace", "ñ?#"}, "/api/v1/namespaces/%C3%B1%3F%23/services/caf%C3%A9-%E6%97%A5%E6%9C%AC/never-hit?limit=50"},
		{"equals sign in the service", "list-never-hit", []string{"--service=a=b"}, "/api/v1/services/a=b/never-hit?limit=50"},
		{"leading plus on an integer", "list-never-hit", []string{"--service", "s", "--limit", "+07", "--offset=-0"}, "/api/v1/services/s/never-hit?limit=7&offset=0"},
		{"budget at its lower bound", "get-graph-closure", []string{"--service", "s", "--budget", "1", "--limit", "5000"}, "/api/v1/services/s/graph-closure?budget=1&limit=5000"},
		{"enum value", "list-never-hit", []string{"--service", "s", "--kind", "branch", "--routine=include"}, "/api/v1/services/s/never-hit?kind=branch&limit=50&routine=include"},
		{"query value is encoded", "list-never-hit", []string{"--service", "s", "--class-prefix", "a b&c=d"}, "/api/v1/services/s/never-hit?class_prefix=a+b%26c%3Dd&limit=50"},
		{"underscore in a flag name", "list-never-hit", []string{"--service", "s", "--class_prefix", "x"}, "/api/v1/services/s/never-hit?class_prefix=x&limit=50"},
		{"underscore in a flag name with a value", "list-never-hit", []string{"--service", "s", "--class_prefix=x", "--active_within_days", "3"}, "/api/v1/services/s/never-hit?active_within_days=3&class_prefix=x&limit=50"},
		{"underscore in a global flag", "list-never-hit", []string{"--service", "s", "--key_stdin"}, "/api/v1/services/s/never-hit?limit=50"},
		{"integer after a dash that is in range", "list-never-hit", []string{"--service", "s", "--limit", "+5"}, "/api/v1/services/s/never-hit?limit=5"},
		{"flags in any order", "list-never-hit", []string{"--version", "1", "--service", "s", "--environment", "prod"}, "/api/v1/services/s/never-hit?environment=prod&limit=50&version=1"},
		{"no limit parameter", "whoami", nil, "/api/v1/me"},
		{"no service", "list-services", []string{"--include", "findings"}, "/api/v1/services?include=findings"},
		{"a service and no limit parameter", "get-report", []string{"--service", "s"}, "/api/v1/services/s/report"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := parseArgs(t, tt.cmd, tt.args...)
			if err != nil {
				t.Fatal(err)
			}
			if got := r.PathAndQuery(); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestPathAndQueryIsDeterministic(t *testing.T) {
	args := []string{"--service", "s", "--kind", "method", "--offset", "3", "--class-prefix", "x", "--version", "v", "--environment", "e"}
	first, err := parseArgs(t, "list-never-hit", args...)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		again, err := parseArgs(t, "list-never-hit", args...)
		if err != nil {
			t.Fatal(err)
		}
		if first.PathAndQuery() != again.PathAndQuery() {
			t.Fatalf("%s differs from %s", first.PathAndQuery(), again.PathAndQuery())
		}
	}
}

func TestRefusals(t *testing.T) {
	roots := []string{"--service", "s"}
	for i := 0; i < 101; i++ {
		roots = append(roots, "--root", fmt.Sprint(i))
	}
	tests := []struct {
		name string
		cmd  string
		args []string
		want string
	}{
		{"missing service", "list-never-hit", nil, "--service"},
		{"service dot dot", "list-never-hit", []string{"--service", ".."}, "--service"},
		{"service dot", "list-never-hit", []string{"--service", "."}, "--service"},
		{"empty service", "list-never-hit", []string{"--service", ""}, "--service cannot be empty"},
		{"namespace dot dot", "list-never-hit", []string{"--service", "s", "--namespace", ".."}, "--namespace"},
		{"namespace dot", "list-never-hit", []string{"--service", "s", "--namespace", "."}, "--namespace"},
		{"limit below minimum", "list-never-hit", []string{"--service", "s", "--limit", "0"}, "--limit"},
		{"limit above maximum", "list-never-hit", []string{"--service", "s", "--limit", "5001"}, "--limit"},
		{"negative offset", "list-never-hit", []string{"--service", "s", "--offset", "-1"}, "--offset"},
		{"days above maximum", "list-stale-hit", []string{"--service", "s", "--days", "36501"}, "--days"},
		{"budget below minimum", "get-graph-closure", []string{"--service", "s", "--budget", "0"}, "--budget"},
		{"budget above maximum", "get-graph-closure", []string{"--service", "s", "--budget", "2001"}, "--budget"},
		{"too many roots", "get-graph-closure", roots, "--root"},
		{"not a number", "list-never-hit", []string{"--service", "s", "--limit", "abc"}, "--limit"},
		{"number too large", "list-never-hit", []string{"--service", "s", "--limit", "99999999999999999999"}, "--limit"},
		{"not in the enum", "list-never-hit", []string{"--service", "s", "--kind", "bogus"}, "--kind"},
		{"empty enum value", "list-never-hit", []string{"--service", "s", "--routine", ""}, "--routine"},
		{"not a boolean", "list-probes", []string{"--service", "s", "--routed=maybe"}, "--routed"},
		{"missing required query flag", "list-class-call-edges", []string{"--service", "s"}, "--class"},
		{"missing method flags", "list-method-call-edges", []string{"--service", "s", "--class", "C"}, "--method-name"},
		{"negative offset joined with equals", "list-never-hit", []string{"--service", "s", "--offset=-1"}, "--offset"},
		{"help with a value", "list-never-hit", []string{"--service", "s", "--help=yes"}, "--help takes no value"},
		{"unknown flag", "list-never-hit", []string{"--service", "s", "--nope", "x"}, "--nope"},
		{"unknown flag with value", "list-never-hit", []string{"--service", "s", "--nope=x"}, "--nope"},
		{"empty environment", "list-never-hit", []string{"--service", "s", "--environment", ""}, "--environment cannot be empty"},
		{"blank environment", "list-never-hit", []string{"--service", "s", "--environment=  \t"}, "--environment cannot be empty"},
		{"blank class prefix", "list-never-hit", []string{"--service", "s", "--class-prefix", "\u00a0\u2003"}, "--class-prefix cannot be empty"},
		{"blank service", "list-never-hit", []string{"--service", "  "}, "--service cannot be empty"},
		{"empty array item", "get-graph-closure", []string{"--service", "s", "--root", ""}, "--root cannot be empty"},
		{"blank array item after a good one", "get-graph-closure", []string{"--service", "s", "--root", "a", "--root", " "}, "--root cannot be empty"},
		{"blank namespace says to leave the flag out", "list-never-hit", []string{"--service", "s", "--namespace", " "}, "leave the flag out for a service with no namespace"},
		{"empty namespace says to leave the flag out", "list-never-hit", []string{"--service", "s", "--namespace="}, "leave the flag out for a service with no namespace"},
		{"invalid UTF-8 in the service", "list-never-hit", []string{"--service", "a\xffb"}, "--service holds bytes that are not valid UTF-8"},
		{"invalid UTF-8 in a query flag", "list-never-hit", []string{"--service", "s", "--class-prefix=\xc3("}, "--class-prefix holds bytes that are not valid UTF-8"},
		{"invalid UTF-8 in the namespace", "list-never-hit", []string{"--service", "s", "--namespace", "\xff"}, "--namespace holds bytes that are not valid UTF-8"},
		{"invalid UTF-8 in an array item", "get-graph-closure", []string{"--service", "s", "--root", "\xff"}, "--root holds bytes that are not valid UTF-8"},
		{"bare boolean then false", "list-probes", []string{"--service", "s", "--routed", "false"}, "write --routed=false"},
		{"bare boolean then true", "list-probes", []string{"--service", "s", "--routed", "true"}, "write --routed=true"},
		{"global boolean then false", "list-probes", []string{"--service", "s", "--wait", "false"}, "write --wait=false"},
		{"underscore flag given twice", "list-never-hit", []string{"--service", "s", "--class-prefix", "a", "--class_prefix", "b"}, "--class-prefix is given twice"},
		{"namespace on a command without a service", "whoami", []string{"--namespace", "n"}, "--namespace"},
		{"service on a command without a service", "list-services", []string{"--service", "s"}, "--service"},
		{"positional argument", "list-never-hit", []string{"--service", "s", "extra"}, `"extra"`},
		{"positional before flags", "list-never-hit", []string{"extra", "--service", "s"}, `"extra"`},
		{"single dash flag", "list-never-hit", []string{"--service", "s", "-limit", "5"}, `"-limit"`},
		{"double dash", "list-never-hit", []string{"--service", "s", "--"}, `"--"`},
		{"separate value that starts with a dash", "list-never-hit", []string{"--service", "--namespace", "x"}, "--service=<value>"},
		{"negative number as a separate value", "list-never-hit", []string{"--service", "s", "--offset", "-1"}, "--offset must be a whole number of at least 0"},
		{"negative number below the limit minimum", "list-never-hit", []string{"--service", "s", "--limit", "-5"}, "--limit must be a whole number from 1 to 5000"},
		{"dash value that is not a number", "list-never-hit", []string{"--service", "s", "--limit", "-x"}, "--limit must be a whole number from 1 to 5000"},
		{"another flag as the integer value", "list-never-hit", []string{"--service", "s", "--limit", "--wait"}, "--limit must be a whole number from 1 to 5000"},
		{"offset dash letter", "list-never-hit", []string{"--service", "s", "--offset", "-x"}, "--offset must be a whole number of at least 0"},
		{"help as the value of a string flag", "list-never-hit", []string{"--service", "-h"}, "--service needs a value"},
		{"long help as the value of a string flag", "list-never-hit", []string{"--service", "--help"}, "--service needs a value"},
		{"help as the value of an integer flag", "list-never-hit", []string{"--service", "s", "--limit", "-h"}, "--limit must be a whole number from 1 to 5000"},
		{"help as the value after an underscore name", "list-never-hit", []string{"--service", "s", "--class_prefix", "-h"}, "--class-prefix needs a value"},
		{"dash value after other flags", "list-never-hit", []string{"--service", "s", "--limit", "1", "--class-prefix", "-x"}, "--class-prefix=<value>"},
		{"flag without a value", "list-never-hit", []string{"--service"}, "--service"},
		{"flag given twice", "list-never-hit", []string{"--service", "s", "--limit", "1", "--limit", "2"}, "--limit"},
		{"service given twice", "list-never-hit", []string{"--service", "s", "--service", "t"}, "--service"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := parseArgs(t, tt.cmd, tt.args...)
			if err == nil {
				t.Fatalf("accepted; request %s", r.PathAndQuery())
			}
			if errors.Is(err, ErrHelp) {
				t.Fatal("asked for help")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not name %s", err, tt.want)
			}
		})
	}
}

func TestHelpFlag(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"-h"}, {"--service", "s", "--help"}} {
		if _, err := parseArgs(t, "list-never-hit", args...); !errors.Is(err, ErrHelp) {
			t.Errorf("%v: err = %v, want ErrHelp", args, err)
		}
	}
	for _, args := range [][]string{{"--limit", "0", "--help"}, {"--bogus", "-h"}, {"--help", "extra"}, {"--routed", "-h"}, {"--service=x", "-h"}, {"--service", "s", "-h"}, {"--wait", "--help"}} {
		if _, err := parseArgs(t, "list-never-hit", args...); !errors.Is(err, ErrHelp) {
			t.Errorf("%v: err = %v, want ErrHelp", args, err)
		}
	}
	if _, err := parseArgs(t, "list-never-hit", "--class-prefix=--help", "--service", "s"); errors.Is(err, ErrHelp) {
		t.Error("a value joined with = was read as the help flag")
	}
}

func TestHelpTokenAsAValueIsNotHelp(t *testing.T) {
	for _, args := range [][]string{{"--service", "-h"}, {"--service", "--help"}, {"--service", "s", "--class-prefix", "-h"}} {
		if _, err := parseArgs(t, "list-never-hit", args...); err == nil || errors.Is(err, ErrHelp) {
			t.Errorf("%v: err = %v", args, err)
		}
	}
}

func TestUsageErrorsNeverEchoAValue(t *testing.T) {
	const secret = "s3cr=et/abc==0123456789abcdefghijkl"
	for _, args := range [][]string{
		{"--service", "s", "--limit=" + secret}, {"--service", "s", "--limit", secret}, {"--service", "s", "--kind", secret},
		{"--service", "s", "--routed=" + secret}, {"--key-stdin=" + secret}, {"--wait=" + secret}, {"--json", secret},
		{"--" + secret}, {secret}, {"--service", "s", "--" + secret + "=1"}, {"--service", "s", "--nope=otl_abcdef=ghijkl"},
		{"--service", "s", "Bearer otl_x"}, {"--service", "s", "--limit", "\xff"}, {"--service=\xff"}, {"--service", "s", "--routine", "\x1b[31m"},
	} {
		_, err := parseArgs(t, "list-never-hit", args...)
		if err == nil {
			t.Errorf("%q: accepted", args)
			continue
		}
		for i := 0; i+8 <= len(secret); i++ {
			if strings.Contains(strings.ToLower(err.Error()), strings.ToLower(secret[i:i+8])) {
				t.Errorf("%q: %q echoes %q", args, err, secret[i:i+8])
			}
		}
		if strings.Contains(err.Error(), "otl_") || strings.ContainsAny(err.Error(), "\x1b") || strings.Contains(err.Error(), string([]byte{0xff})) {
			t.Errorf("%q: %q", args, err)
		}
	}
	for args, want := range map[string]string{
		"--nope=x":         `unknown flag "--nope"`,
		"--nope=" + secret: `unknown flag`,
		secret:             `unexpected argument`,
		"extra":            `unexpected argument "extra"`,
	} {
		_, err := parseArgs(t, "list-never-hit", "--service", "s", args)
		if err == nil || err.Error() != want {
			t.Errorf("%q: err = %v, want %q", args, err, want)
		}
	}
}

func TestEnvironmentHelpDoesNotPromiseThatBlankMeansEveryEnvironment(t *testing.T) {
	for _, c := range load(t).Commands() {
		if strings.Contains(c.Help(), "Blank means") {
			t.Errorf("%s help says blank is allowed:\n%s", c.Name, c.Help())
		}
	}
	c, _ := load(t).Lookup("list-never-hit")
	if !strings.Contains(c.Help(), "none selects the runs that named none.") {
		t.Errorf("the rest of the description is gone:\n%s", c.Help())
	}
}

func TestSingleDashHelpIsNotHelp(t *testing.T) {
	if _, err := parseArgs(t, "list-never-hit", "-help"); err == nil || errors.Is(err, ErrHelp) || !strings.Contains(err.Error(), `"-help"`) {
		t.Errorf("err = %v", err)
	}
}

func TestHelpHasNoAlsoWrittenLine(t *testing.T) {
	for _, c := range load(t).Commands() {
		if strings.Contains(c.Help(), "Also written") {
			t.Errorf("%s help holds an alias:\n%s", c.Name, c.Help())
		}
	}
}

func TestCommandHelpNamesEveryFlag(t *testing.T) {
	ops, err := contract.Load()
	if err != nil {
		t.Fatal(err)
	}
	table := load(t)
	for _, op := range ops {
		c, _ := table.Lookup(op.ID)
		help := c.Help()
		want := []string{"otherlode " + c.Name, op.Summary, "--help"}
		if op.HasService() {
			want = append(want, "--service", "--namespace")
		}
		for _, p := range op.Params {
			want = append(want, "--"+strings.ReplaceAll(p.Name, "_", "-"), strings.ReplaceAll(p.Description, " Blank means every environment.", ""))
		}
		for _, w := range want {
			if !strings.Contains(help, w) {
				t.Errorf("%s: help lacks %q\n%s", c.Name, w, help)
			}
		}
	}
}

func TestCommandHelpStatesLimitsAndDefaults(t *testing.T) {
	c, _ := load(t).Lookup("list-stale-hit")
	help := c.Help()
	for _, w := range []string{"One of: method, branch.", "Default: 30.", "Default: 50.", "Minimum 1, maximum 5000."} {
		if !strings.Contains(help, w) {
			t.Errorf("help lacks %q\n%s", w, help)
		}
	}
	c, _ = load(t).Lookup("get-graph-closure")
	help = c.Help()
	rootLine := help[strings.Index(help, "--root"):]
	rootLine = rootLine[:strings.Index(rootLine, "\n")]
	if n := strings.Count(rootLine, "100"); n != 1 {
		t.Errorf("help states the repeat limit %d times\n%s", n, help)
	}
	if !strings.Contains(help, "Default: 100.") {
		t.Errorf("help lacks the budget default\n%s", help)
	}
}

func TestHelpHasNoControlCharacters(t *testing.T) {
	table := load(t)
	all := table.List()
	for _, c := range table.Commands() {
		all += c.Help()
	}
	for _, r := range all {
		if r != '\n' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)) {
			t.Errorf("help holds U+%04X", r)
		}
	}
}

func TestListIsSortedByCommandName(t *testing.T) {
	table := load(t)
	list := "\n" + table.List(Row{"version", "Print the version"})
	pos := -1
	for _, c := range table.Commands() {
		i := strings.Index(list, "\n  "+c.Name+" ")
		if i < 0 || !strings.Contains(list, c.Summary()) {
			t.Fatalf("list lacks %s or its summary", c.Name)
		}
		if i < pos {
			t.Errorf("%s is out of order", c.Name)
		}
		pos = i
	}
	if !strings.Contains(list, "\n  version ") || strings.Index(list, "\n  version ") < pos {
		t.Errorf("the extra row is not last:\n%s", list)
	}
}

func TestCommandsReservedNamesAreFree(t *testing.T) {
	for _, c := range load(t).Commands() {
		if c.Name == "version" || c.Name == "help" {
			t.Errorf("%s is reserved", c.Name)
		}
	}
}

func fixtureTable(t *testing.T, ops ...contract.Operation) *Table {
	t.Helper()
	table, err := build(ops)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

const hostile = "\x1b[31m\u202e\u200b\u2028\u009b\x7f"

func hostileOp() contract.Operation {
	def := "d" + hostile
	return contract.Operation{
		ID: "fix_op", Summary: "summary" + hostile, Description: "description" + hostile,
		Path: "/services/{service}/fix", NamespacePath: "/namespaces/{namespace}/services/{service}/fix",
		Params: []contract.Param{{Name: "kind", Type: contract.String, Description: "kind" + hostile,
			Enum: []string{"a" + hostile, "b"}, Default: &def}},
	}
}

func TestHelpAndListStripHostileContractText(t *testing.T) {
	table := fixtureTable(t, hostileOp())
	c, _ := table.Lookup("fix-op")
	for name, out := range map[string]string{
		"Help": c.Help(),
		"List": table.List(Row{"extra" + hostile, "row" + hostile}),
	} {
		flat := strings.ReplaceAll(out, "\n", "")
		if text.Strip(flat) != flat {
			t.Errorf("%s holds a control or format character: %q", name, out)
		}
		if !strings.Contains(out, "summary") {
			t.Errorf("%s lost the summary: %q", name, out)
		}
	}
	if help := c.Help(); !strings.Contains(help, "One of: a[31m, b.") || !strings.Contains(help, "Default: d[31m.") {
		t.Errorf("help = %q", help)
	}
}

func TestErrorsStripEnumValues(t *testing.T) {
	c, _ := fixtureTable(t, hostileOp()).Lookup("fix-op")
	_, err := c.Parse([]string{"--service", "s", "--kind", "zzz"})
	if err == nil {
		t.Fatal("accepted a value outside the enum")
	}
	if text.Strip(err.Error()) != err.Error() {
		t.Errorf("error holds a control or format character: %q", err)
	}
	if !strings.Contains(err.Error(), "a[31m, b") {
		t.Errorf("error = %q", err)
	}
}

func TestListAlignsByRunes(t *testing.T) {
	table := fixtureTable(t, hostileOp())
	list := table.List(Row{"日本語", "x"}, Row{"ab", "y"})
	col := -1
	for _, line := range strings.Split(strings.TrimSuffix(list, "\n"), "\n") {
		i := strings.LastIndex(line, "  ")
		n := len([]rune(line[:i]))
		if col >= 0 && n != col {
			t.Errorf("summary column is %d in %q, want %d", n, line, col)
		}
		col = n
	}
}

func TestReservedFlagNamesAreRefused(t *testing.T) {
	for _, name := range []string{"service", "namespace", "help", "json", "key_stdin", "wait", "server"} {
		op := contract.Operation{ID: "fix_op", Path: "/fix", Params: []contract.Param{{Name: name, Type: contract.String}}}
		if _, err := build([]contract.Operation{op}); err == nil {
			t.Errorf("accepted a query parameter named %s", name)
		}
	}
	op := contract.Operation{ID: "fix_op", Path: "/fix", Params: []contract.Param{{Name: "keys", Type: contract.String}}}
	if _, err := build([]contract.Operation{op}); err != nil {
		t.Error(err)
	}
}

func TestRepeatSentenceIsAddedOnlyWhenTheDescriptionLacksTheLimit(t *testing.T) {
	three := int64(3)
	op := contract.Operation{ID: "fix_op", Path: "/fix", Params: []contract.Param{
		{Name: "silent", Type: contract.Array, MaxItems: &three, Description: "Values."},
		{Name: "stated", Type: contract.Array, MaxItems: &three, Description: "Up to 3 values."},
		{Name: "open", Type: contract.Array, Description: "Values."},
	}}
	c, _ := fixtureTable(t, op).Lookup("fix-op")
	help := c.Help()
	for _, w := range []string{"Values. Repeat the flag to give more values, up to 3 times.", "Up to 3 values.\n", "Values. Repeat the flag to give more values.\n"} {
		if !strings.Contains(help, w) {
			t.Errorf("help lacks %q\n%s", w, help)
		}
	}
}

func flagGolden(table *Table) string {
	var b strings.Builder
	for _, c := range table.Commands() {
		fmt.Fprintf(&b, "%s\n", c.Name)
		for _, f := range c.flags {
			fmt.Fprintf(&b, "  --%s %s", f.name, f.param.Type)
			if f.param.Required {
				b.WriteString(" required")
			}
			if len(f.param.Enum) > 0 {
				b.WriteString(" enum=" + strings.Join(f.param.Enum, "|"))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

func TestFlagSetMatchesGoldenFile(t *testing.T) {
	const path = "testdata/flags.golden"
	got := flagGolden(load(t))
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the flags differ from %s; if the change only adds, run with UPDATE_GOLDEN=1\ngot:\n%s", path, got)
	}
}

func TestHelpCollapsesWhitespaceInContractText(t *testing.T) {
	op := hostileOp()
	op.Summary = "first\nsecond"
	op.Description = "line one\nline two\t\ttabbed\u2028x\u2029y   z"
	op.Params[0].Description = "a\n\nb"
	table := fixtureTable(t, op)
	c, _ := table.Lookup("fix-op")
	help := c.Help()
	for _, w := range []string{"first second\n", "line one line two tabbed x y z\n", "a b "} {
		if !strings.Contains(help, w) {
			t.Errorf("help lacks %q\n%s", w, help)
		}
	}
	if !strings.Contains(table.List(), "  first second\n") {
		t.Errorf("list = %q", table.List())
	}
}

func TestRepeatSentenceMatchesTheLimitAsAWholeNumber(t *testing.T) {
	five := int64(5)
	for desc, wantSentence := range map[string]bool{"Up to 50 values.": true, "Up to 5 values.": false, "Values 15.": true, "Up to 5.": false} {
		op := contract.Operation{ID: "fix_op", Path: "/fix", Params: []contract.Param{{Name: "v", Type: contract.Array, MaxItems: &five, Description: desc}}}
		c, _ := fixtureTable(t, op).Lookup("fix-op")
		if got := strings.Contains(c.Help(), "up to 5 times"); got != wantSentence {
			t.Errorf("%q: sentence = %v, want %v", desc, got, wantSentence)
		}
	}
}

func TestSentDefaultOutsideTheRangeIsRefused(t *testing.T) {
	ten, twoHundred := int64(10), int64(200)
	for name, p := range map[string]contract.Param{
		"limit above its maximum":  {Name: "limit", Type: contract.Integer, Max: &ten},
		"budget below its minimum": {Name: "budget", Type: contract.Integer, Min: &twoHundred},
	} {
		op := contract.Operation{ID: "fix_op", Path: "/fix", Params: []contract.Param{p}}
		if _, err := build([]contract.Operation{op}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	op := contract.Operation{ID: "fix_op", Path: "/fix", Params: []contract.Param{{Name: "limit", Type: contract.Integer, Max: &twoHundred}}}
	if _, err := build([]contract.Operation{op}); err != nil {
		t.Error(err)
	}
}

func TestOutOfRangeNotANumberAndDashValuesShareOneWordingThatEchoesNothing(t *testing.T) {
	for _, tt := range []struct {
		flag, want string
		values     []string
	}{
		{"--limit", "--limit must be a whole number from 1 to 5000", []string{"0", "5001", "99999", "-5", "abc", "-x", "--wait", "-h", "99999999999999999999", "1.5"}},
		{"--offset", "--offset must be a whole number of at least 0", []string{"-1", "x", "-x", "--help"}},
	} {
		for _, v := range tt.values {
			for _, args := range [][]string{{tt.flag, v}, {tt.flag + "=" + v}} {
				_, err := parseArgs(t, "list-never-hit", append([]string{"--service", "s"}, args...)...)
				if err == nil || err.Error() != tt.want {
					t.Errorf("%v: err = %v, want %q", args, err, tt.want)
				}
			}
		}
	}
	two := int64(2)
	for name, p := range map[string]contract.Param{
		"maximum only": {Name: "n", Type: contract.Integer, Max: &two},
		"no range":     {Name: "n", Type: contract.Integer},
	} {
		op := contract.Operation{ID: "fix_op", Path: "/fix", Params: []contract.Param{p}}
		c, _ := fixtureTable(t, op).Lookup("fix-op")
		want := "--n must be a whole number"
		if p.Max != nil {
			want += " of at most 2"
		}
		if _, err := c.Parse([]string{"--n=x"}); err == nil || err.Error() != want {
			t.Errorf("%s: err = %v, want %q", name, err, want)
		}
	}
}

func TestGlobalFlagsAreParsedAlongsideTheCommandsFlags(t *testing.T) {
	for _, name := range []string{"whoami", "list-never-hit", "list-services"} {
		args := []string{"--json", "--key-stdin", "--wait"}
		if name == "list-never-hit" {
			args = append(args, "--service", "s")
		}
		r, err := parseArgs(t, name, args...)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := r.Globals(); got != (Globals{JSON: true, KeyStdin: true, Wait: true}) {
			t.Errorf("%s: globals = %+v", name, got)
		}
		if strings.Contains(r.PathAndQuery(), "json") || strings.Contains(r.PathAndQuery(), "wait") {
			t.Errorf("%s: a global flag reached the query: %s", name, r.PathAndQuery())
		}
	}
	r, err := parseArgs(t, "whoami")
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Globals(); got != (Globals{}) {
		t.Errorf("globals = %+v, want none set", got)
	}
}

func TestGlobalFlagsTakeBooleanValues(t *testing.T) {
	r, err := parseArgs(t, "whoami", "--json=false", "--wait=true")
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Globals(); got != (Globals{Wait: true}) {
		t.Errorf("globals = %+v", got)
	}
	for _, args := range [][]string{{"--json=maybe"}, {"--wait", "--wait"}, {"--key-stdin=1"}} {
		if _, err := parseArgs(t, "whoami", args...); err == nil {
			t.Errorf("%v: accepted", args)
		}
	}
}

func TestHelpListsGlobalFlagsInTheirOwnSection(t *testing.T) {
	c, _ := load(t).Lookup("list-never-hit")
	help := c.Help()
	i := strings.Index(help, "\nGlobal flags:\n")
	if i < 0 {
		t.Fatalf("help has no global flags section\n%s", help)
	}
	own, global := help[:i], help[i:]
	for _, w := range []string{"--json", "--key-stdin", "--wait"} {
		if strings.Contains(own, w) || !strings.Contains(global, w) {
			t.Errorf("%s is not only in the global section\n%s", w, help)
		}
	}
	if !strings.Contains(own, "--service") || !strings.Contains(global, "--help") {
		t.Errorf("help = %s", help)
	}
}

func TestValueErrorsStateWhatIsNeeded(t *testing.T) {
	for _, args := range [][]string{{"--limit", "abc"}, {"--kind", "bogus"}, {"--limit", "0"}, {"--json=maybe"}} {
		_, err := parseArgs(t, "list-never-hit", append([]string{"--service", "s"}, args...)...)
		if err == nil || strings.Contains(err.Error(), ", not ") {
			t.Errorf("%v: err = %v", args, err)
		}
	}
	for args, want := range map[string]string{
		"--limit=abc":   "--limit must be a whole number from 1 to 5000",
		"--json=maybe":  "--json needs true or false",
		"--routine=zzz": "--routine must be one of exclude, include",
	} {
		_, err := parseArgs(t, "list-never-hit", "--service", "s", args)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", args, err, want)
		}
	}
	if _, err := parseArgs(t, "list-probes", "--service", "s", "--routed=maybe"); err == nil || !strings.Contains(err.Error(), "--routed needs true or false") {
		t.Errorf("err = %v", err)
	}
}

func TestGlobalFlagHelpStatesTheWaitLimitAndTheJSONStreams(t *testing.T) {
	c, _ := load(t).Lookup("whoami")
	help := c.Help()
	for _, w := range []string{"for up to 10 minutes in total", "one JSON object on stderr", "no wait lines", "in a terminal too", "no lines about missing rows"} {
		if !strings.Contains(help, w) {
			t.Errorf("help lacks %q\n%s", w, help)
		}
	}
}

func TestRequestTellsWhatDecidesTheMissingRows(t *testing.T) {
	r, err := parseArgs(t, "get-graph-closure", "--service", "s")
	if err != nil {
		t.Fatal(err)
	}
	if r.Offset() != 0 || r.Has("root") || r.Has("cluster") || r.AtMaximum("budget") {
		t.Errorf("defaults: offset=%d root=%v cluster=%v maximum=%v", r.Offset(), r.Has("root"), r.Has("cluster"), r.AtMaximum("budget"))
	}
	r, err = parseArgs(t, "get-graph-closure", "--service", "s", "--root", "{}", "--budget", "2000", "--offset", "7")
	if err != nil {
		t.Fatal(err)
	}
	if r.Offset() != 7 || !r.Has("root") || r.Has("cluster") || !r.AtMaximum("budget") || r.AtMaximum("offset") || r.AtMaximum("nope") {
		t.Errorf("offset=%d root=%v cluster=%v maximum=%v", r.Offset(), r.Has("root"), r.Has("cluster"), r.AtMaximum("budget"))
	}
	if r, err = parseArgs(t, "get-graph-closure", "--service", "s", "--budget", "1999"); err != nil || r.AtMaximum("budget") {
		t.Errorf("1999: err=%v maximum=%v", err, r.AtMaximum("budget"))
	}
	if c, _ := load(t).Lookup("list-never-hit"); c.Operation() != "list_never_hit" {
		t.Errorf("operation = %s", c.Operation())
	}
}

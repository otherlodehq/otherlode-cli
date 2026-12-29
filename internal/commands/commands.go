// Package commands builds the CLI's commands from the contract, parses their
// flags and builds the request path.
package commands

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.otherlode.dev/cli/internal/contract"
	"go.otherlode.dev/cli/internal/text"
)

const apiPrefix = "/api/v1"

var (
	sentDefaults  = map[string]string{"limit": "50", "budget": "100"}
	reservedFlags = []string{"service", "namespace", "help", "json", "key-stdin", "wait", "server"}
)

// ErrHelp is returned by Parse when the arguments ask for the command's help.
var ErrHelp = errors.New("help requested")

type role int

const (
	query role = iota
	service
	namespace
	global
)

var globalFlags = []contract.Param{
	{Name: "json", Type: contract.Boolean, Description: "Print the server's JSON in a terminal too, print an error as one JSON object on stderr, and print no wait lines and no lines about missing rows."},
	{Name: "key-stdin", Type: contract.Boolean, Description: "Read the read key from the first line of stdin and ignore OTHERLODE_READ_KEY."},
	{Name: "wait", Type: contract.Boolean, Description: "Retry after the server's Retry-After, for up to 10 minutes in total, when it answers 202, 429 or 503."},
}

// Globals are the flags every command takes.
type Globals struct{ JSON, KeyStdin, Wait bool }

type flagSpec struct {
	name        string
	sendDefault bool
	role        role
	param       contract.Param
}

// Command is one contract operation as a CLI command.
type Command struct {
	// Name is the operation ID in kebab case.
	Name  string
	op    contract.Operation
	flags []*flagSpec
	byArg map[string]*flagSpec
}

// Table is the set of commands built from the contract.
type Table struct {
	cmds   []*Command
	byName map[string]*Command
}

// Load builds the commands from the embedded contract. It returns an error
// when the contract has a shape the CLI does not handle.
func Load() (*Table, error) {
	ops, err := contract.Load()
	if err != nil {
		return nil, err
	}
	return build(ops)
}

func build(ops []contract.Operation) (*Table, error) {
	t := &Table{byName: map[string]*Command{}}
	for _, op := range ops {
		c, err := newCommand(op)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", op.ID, err)
		}
		if _, dup := t.byName[c.Name]; dup || c.Name == "version" || c.Name == "help" {
			return nil, fmt.Errorf("the name %s is taken", c.Name)
		}
		t.byName[c.Name] = c
		t.cmds = append(t.cmds, c)
	}
	slices.SortFunc(t.cmds, func(a, b *Command) int { return strings.Compare(a.Name, b.Name) })
	return t, nil
}

func newCommand(op contract.Operation) (*Command, error) {
	c := &Command{Name: strings.ReplaceAll(op.ID, "_", "-"), op: op, byArg: map[string]*flagSpec{}}
	add := func(f *flagSpec) error {
		if f.name == "help" || c.byArg[f.name] != nil {
			return fmt.Errorf("the flag --%s clashes", f.name)
		}
		c.flags = append(c.flags, f)
		c.byArg[f.name] = f
		return nil
	}
	if op.HasService() {
		err := add(&flagSpec{name: "service", role: service, param: contract.Param{
			Name: "service", Type: contract.String, Required: true, Description: "The service name."}})
		if err != nil {
			return nil, err
		}
		err = add(&flagSpec{name: "namespace", role: namespace, param: contract.Param{
			Name: "namespace", Type: contract.String,
			Description: "The service's namespace. Leave it out for a service in the unspecified namespace."}})
		if err != nil {
			return nil, err
		}
	}
	for _, p := range op.Params {
		name := strings.ReplaceAll(p.Name, "_", "-")
		if slices.Contains(reservedFlags, name) {
			return nil, fmt.Errorf("the parameter %s clashes with the reserved flag --%s", p.Name, name)
		}
		p.Description = strings.ReplaceAll(p.Description, " Blank means every environment.", "")
		f := &flagSpec{name: name, param: p}
		if d, ok := sentDefaults[p.Name]; ok && p.Type == contract.Integer {
			n, _ := strconv.ParseInt(d, 10, 64)
			if (p.Min != nil && n < *p.Min) || (p.Max != nil && n > *p.Max) {
				return nil, fmt.Errorf("the default %s of --%s is outside its range", d, name)
			}
			f.sendDefault, f.param.Default = true, &d
		}
		if err := add(f); err != nil {
			return nil, err
		}
	}
	for _, p := range globalFlags {
		if err := add(&flagSpec{name: p.Name, role: global, param: p}); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// Lookup returns the command with this kebab-case name. An underscore in the
// name reads as a hyphen.
func (t *Table) Lookup(name string) (*Command, bool) {
	c, ok := t.byName[strings.ReplaceAll(name, "_", "-")]
	return c, ok
}

// Commands returns the commands sorted by name.
func (t *Table) Commands() []*Command { return t.cmds }

// Operation returns the contract's operation ID.
func (c *Command) Operation() string { return c.op.ID }

// Summary returns the operation's one-line summary.
func (c *Command) Summary() string { return c.op.Summary }

// Request is a command with its parsed flags.
type Request struct {
	cmd       *Command
	service   string
	namespace string
	hasNS     bool
	query     url.Values
	globals   Globals
}

// Globals returns the global flags the arguments set.
func (r *Request) Globals() Globals { return r.globals }

// Offset returns the offset the request asks for, or 0.
func (r *Request) Offset() int64 {
	n, _ := strconv.ParseInt(r.query.Get("offset"), 10, 64)
	return n
}

// Has reports whether the request sends the query parameter name.
func (r *Request) Has(name string) bool { return r.query.Has(name) }

// Value returns the first value the request sends for the query parameter
// name, or "".
func (r *Request) Value(name string) string { return r.query.Get(name) }

// AtMaximum reports whether the request sends the largest value the contract
// allows for the query parameter name.
func (r *Request) AtMaximum(name string) bool {
	for _, p := range r.cmd.op.Params {
		if p.Name == name && p.Max != nil {
			return r.query.Get(name) == strconv.FormatInt(*p.Max, 10)
		}
	}
	return false
}

// Parse reads the command's flags from args. It returns ErrHelp when args
// ask for help. Any other error is a usage error.
func (c *Command) Parse(args []string) (*Request, error) {
	r := &Request{cmd: c, query: url.Values{}}
	if c.helpRequested(args) {
		return nil, ErrHelp
	}
	seen := map[string]bool{}
	bare := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") || a == "--" {
			if (a == "true" || a == "false") && bare != "" {
				return nil, fmt.Errorf("%s; write --%s=%s", text.Echo("unexpected argument", a), bare, a)
			}
			return nil, errors.New(text.Echo("unexpected argument", a))
		}
		bare = ""
		name, val, hasVal := strings.Cut(a[2:], "=")
		if name == "help" && hasVal {
			return nil, errors.New("--help takes no value")
		}
		f := c.byArg[strings.ReplaceAll(name, "_", "-")]
		if f == nil {
			return nil, errors.New(text.EchoFlag("unknown flag", a))
		}
		name = f.name
		switch {
		case f.param.Type == contract.Boolean && !hasVal:
			val, bare = "true", name
		case !hasVal:
			if i++; i == len(args) {
				return nil, fmt.Errorf("--%s needs a value", name)
			}
			val = args[i]
			if _, numeric := strconv.ParseInt(val, 10, 64); strings.HasPrefix(val, "-") && numeric != nil {
				if f.param.Type == contract.Integer {
					return nil, wholeNumberError(f)
				}
				return nil, fmt.Errorf("--%s needs a value that does not start with a dash; to give one, write --%s=<value>", name, name)
			}
		}
		if seen[name] && f.param.Type != contract.Array {
			return nil, fmt.Errorf("--%s is given twice", name)
		}
		seen[name] = true
		if err := r.set(f, val); err != nil {
			return nil, err
		}
	}
	for _, f := range c.flags {
		if f.param.Required && !seen[f.name] {
			return nil, fmt.Errorf("--%s is required", f.name)
		}
		if f.sendDefault && !seen[f.name] {
			r.query.Set(f.param.Name, *f.param.Default)
		}
	}
	return r, nil
}

func (c *Command) helpRequested(args []string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-h" || a == "--help" {
			return true
		}
		if strings.HasPrefix(a, "--") && !strings.Contains(a, "=") {
			if f := c.byArg[strings.ReplaceAll(a[2:], "_", "-")]; f != nil && f.param.Type != contract.Boolean {
				i++
			}
		}
	}
	return false
}

func (r *Request) set(f *flagSpec, val string) error {
	p := f.param
	switch f.role {
	case global:
		if val != "true" && val != "false" {
			return fmt.Errorf("--%s needs true or false", f.name)
		}
		on := val == "true"
		switch f.name {
		case "json":
			r.globals.JSON = on
		case "key-stdin":
			r.globals.KeyStdin = on
		case "wait":
			r.globals.Wait = on
		}
		return nil
	}
	if p.Type == contract.String || p.Type == contract.Array {
		if !utf8.ValidString(val) {
			return fmt.Errorf("--%s holds bytes that are not valid UTF-8", f.name)
		}
		if strings.TrimSpace(val) == "" {
			if f.role == namespace {
				return errors.New("--namespace cannot be empty; leave the flag out for a service with no namespace")
			}
			return fmt.Errorf("--%s cannot be empty", f.name)
		}
	}
	switch f.role {
	case service, namespace:
		if val == "." || val == ".." {
			return fmt.Errorf("--%s cannot be %q", f.name, val)
		}
		if f.role == service {
			r.service = val
		} else {
			r.namespace, r.hasNS = val, true
		}
		return nil
	}
	switch p.Type {
	case contract.Integer:
		n, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return wholeNumberError(f)
		}
		if p.Min != nil && n < *p.Min || p.Max != nil && n > *p.Max {
			return wholeNumberError(f)
		}
		val = strconv.FormatInt(n, 10)
	case contract.Boolean:
		if val != "true" && val != "false" {
			return fmt.Errorf("--%s needs true or false", f.name)
		}
	case contract.Array:
		if p.MaxItems != nil && int64(len(r.query[p.Name])) >= *p.MaxItems {
			return fmt.Errorf("--%s takes at most %d values", f.name, *p.MaxItems)
		}
	}
	if len(p.Enum) > 0 && !slices.Contains(p.Enum, val) {
		enum := make([]string, len(p.Enum))
		for i, e := range p.Enum {
			enum[i] = clean(e)
		}
		return fmt.Errorf("--%s must be one of %s", f.name, strings.Join(enum, ", "))
	}
	if p.Type == contract.Array {
		r.query.Add(p.Name, val)
	} else {
		r.query.Set(p.Name, val)
	}
	return nil
}

// PathAndQuery returns the request path and query, starting at /api/v1. The
// query holds only the flags that were set and the sent defaults, limit and
// budget. The path escapes the service and the namespace.
func (r *Request) PathAndQuery() string {
	path := r.cmd.op.Path
	var values []string
	if r.cmd.op.HasService() {
		values = []string{"{service}", url.PathEscape(r.service)}
		if r.hasNS {
			path = r.cmd.op.NamespacePath
			values = append(values, "{namespace}", url.PathEscape(r.namespace))
		}
	}
	path = strings.NewReplacer(values...).Replace(path)
	if q := r.query.Encode(); q != "" {
		return apiPrefix + path + "?" + q
	}
	return apiPrefix + path
}

func wholeNumberError(f *flagSpec) error {
	p := f.param
	msg := "--" + f.name + " must be a whole number"
	switch {
	case p.Min != nil && p.Max != nil:
		msg += fmt.Sprintf(" from %d to %d", *p.Min, *p.Max)
	case p.Min != nil:
		msg += fmt.Sprintf(" of at least %d", *p.Min)
	case p.Max != nil:
		msg += fmt.Sprintf(" of at most %d", *p.Max)
	}
	return errors.New(msg)
}

func wholeNumber(n int64) *regexp.Regexp {
	return regexp.MustCompile(`(^|\D)` + strconv.FormatInt(n, 10) + `($|\D)`)
}

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\t', '\u2028', '\u2029':
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(text.Strip(s)), " ")
}

// Row is one line of the command list.
type Row struct{ Name, Summary string }

// List returns the command list: one aligned row per command, then the extra
// rows. It holds no control characters other than newlines.
func (t *Table) List(extra ...Row) string {
	rows := make([]Row, 0, len(t.cmds)+len(extra))
	for _, c := range t.cmds {
		rows = append(rows, Row{c.Name, c.op.Summary})
	}
	rows = append(rows, extra...)
	width := 0
	for i := range rows {
		rows[i] = Row{clean(rows[i].Name), clean(rows[i].Summary)}
		width = max(width, utf8.RuneCountInString(rows[i].Name))
	}
	var b strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, r.Name, r.Summary)
	}
	return b.String()
}

// Help returns the command's description and flags. It holds no control
// characters other than newlines.
func (c *Command) Help() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Usage: otherlode %s [flags]\n\n", clean(c.Name))
	b.WriteString(clean(c.op.Summary) + "\n")
	if c.op.Description != "" {
		b.WriteString(clean(c.op.Description) + "\n")
	}
	var own, shared []Row
	for _, f := range c.flags {
		if f.role == global {
			shared = append(shared, Row{f.usage(), f.describe()})
		} else {
			own = append(own, Row{f.usage(), f.describe()})
		}
	}
	shared = append(shared, Row{"--help", "Print this help."})
	width := 0
	for _, r := range slices.Concat(own, shared) {
		width = max(width, utf8.RuneCountInString(r.Name))
	}
	for _, section := range []struct {
		title string
		rows  []Row
	}{{"Flags", own}, {"Global flags", shared}} {
		if len(section.rows) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s:\n", section.title)
		for _, r := range section.rows {
			fmt.Fprintf(&b, "  %-*s  %s\n", width, r.Name, r.Summary)
		}
	}
	return b.String()
}

func (f *flagSpec) usage() string {
	name := clean("--" + f.name)
	switch f.param.Type {
	case contract.Integer:
		return name + " int"
	case contract.Boolean:
		return name
	}
	return name + " string"
}

func (f *flagSpec) describe() string {
	p := f.param
	parts := []string{}
	if d := clean(p.Description); d != "" {
		parts = append(parts, d)
	}
	if p.Required {
		parts = append(parts, "Required.")
	}
	if len(p.Enum) > 0 {
		enum := make([]string, len(p.Enum))
		for i, e := range p.Enum {
			enum[i] = clean(e)
		}
		parts = append(parts, "One of: "+strings.Join(enum, ", ")+".")
	}
	switch {
	case p.Min != nil && p.Max != nil:
		parts = append(parts, fmt.Sprintf("Minimum %d, maximum %d.", *p.Min, *p.Max))
	case p.Min != nil:
		parts = append(parts, fmt.Sprintf("Minimum %d.", *p.Min))
	case p.Max != nil:
		parts = append(parts, fmt.Sprintf("Maximum %d.", *p.Max))
	}
	switch p.Type {
	case contract.Boolean:
		parts = append(parts, fmt.Sprintf("Write --%s or --%s=false.", f.name, f.name))
	case contract.Array:
		if p.MaxItems != nil && !wholeNumber(*p.MaxItems).MatchString(p.Description) {
			parts = append(parts, fmt.Sprintf("Repeat the flag to give more values, up to %d times.", *p.MaxItems))
		} else if p.MaxItems == nil {
			parts = append(parts, "Repeat the flag to give more values.")
		}
	}
	if p.Default != nil {
		parts = append(parts, "Default: "+clean(*p.Default)+".")
	}
	return strings.Join(parts, " ")
}

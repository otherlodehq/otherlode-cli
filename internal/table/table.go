// Package table prints a response of the read API as text for a terminal, and
// says which rows a response leaves out.
package table

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.otherlode.dev/cli/internal/text"
)

const (
	none   = "-"
	maxPad = 48
)

// Render returns the response body of the operation op as tables, with redact
// applied to every cell and no control character other than newlines. It
// reports false when it has no table for op or for a body of that shape.
func Render(op string, body []byte, redact func(string) string) (string, bool) {
	v, ok := views[op]
	if !ok {
		return "", false
	}
	p := printer{redact: redact}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var doc map[string]any
	if dec.Decode(&doc) != nil || doc == nil || p.view(v, doc, body) != nil || p.footer(doc) != nil {
		return "", false
	}
	return p.out.String(), true
}

type printer struct {
	out    strings.Builder
	redact func(string) string
	dates  bool
}

func (p *printer) view(v view, doc map[string]any, body []byte) error {
	if v.pairs != nil {
		return p.pairs(v.pairs, doc)
	}
	if v.flat {
		rows, err := p.flatten(body)
		if err != nil || len(rows) == 0 {
			return errShape
		}
		p.write(rows)
	}
	for _, s := range v.sections {
		if err := p.section(s, doc); err != nil {
			return err
		}
	}
	return nil
}

func (p *printer) pairs(columns []column, doc map[string]any) error {
	var rows [][]string
	found := false
	for _, c := range columns {
		s, err := p.cell(c, doc)
		if err != nil {
			return err
		}
		found = found || s != none
		rows = append(rows, []string{c.header, s})
	}
	if !found {
		return errShape
	}
	p.write(rows)
	return nil
}

func (p *printer) section(s section, doc map[string]any) error {
	list, ok := doc[s.field].([]any)
	if !ok {
		return errShape
	}
	if len(list) == 0 && s.whenAny {
		return nil
	}
	if p.out.Len() > 0 {
		p.out.WriteString("\n")
	}
	if s.title != "" {
		p.out.WriteString(s.title + "\n")
	}
	if len(list) == 0 {
		p.out.WriteString("No rows.\n")
		return nil
	}
	rows := make([][]string, len(list)+1)
	for _, c := range s.columns {
		cells := make([]string, len(list))
		empty := true
		for i, row := range list {
			if _, ok := row.(map[string]any); !ok {
				return errShape
			}
			var err error
			if cells[i], err = p.cell(c, row); err != nil {
				return err
			}
			empty = empty && (cells[i] == none || cells[i] == c.usual)
		}
		if c.optional && empty {
			continue
		}
		p.dates = p.dates || c.date && !empty
		rows[0] = append(rows[0], c.header)
		for i, cell := range cells {
			rows[i+1] = append(rows[i+1], cell)
		}
	}
	p.write(rows)
	return nil
}

func (p *printer) cell(c column, row any) (string, error) {
	values := make([]any, len(c.paths))
	for i, path := range c.paths {
		var err error
		if values[i], err = resolve(row, path); err != nil {
			return "", err
		}
	}
	s, err := c.cell(values)
	return p.clean(s), err
}

func (p *printer) clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return ' '
		}
		return r
	}, s)
	s = p.redact(text.Strip(s))
	if strings.TrimSpace(s) == "" {
		return none
	}
	return s
}

func (p *printer) write(rows [][]string) {
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], min(maxPad, utf8.RuneCountInString(cell)))
		}
	}
	for _, row := range rows {
		last := len(row) - 1
		for i, cell := range row[:last] {
			p.out.WriteString(cell)
			p.out.WriteString(strings.Repeat(" ", max(0, widths[i]-utf8.RuneCountInString(cell))+2))
		}
		p.out.WriteString(row[last] + "\n")
	}
}

func (p *printer) footer(doc map[string]any) error {
	asOf, err := firstDate([]any{doc["as_of"]})
	if err != nil {
		return err
	}
	since, err := firstDate([]any{doc["watched_since"]})
	if err != nil {
		return err
	}
	var parts []string
	if asOf != "" {
		parts = append(parts, "As of "+p.clean(asOf)+" UTC.")
	}
	if since != "" {
		parts = append(parts, "Watched since "+p.clean(since)+" UTC.")
	}
	if len(parts) == 0 && p.dates {
		parts = append(parts, "Times are in UTC.")
	}
	if len(parts) > 0 {
		p.out.WriteString("\n" + strings.Join(parts, " ") + "\n")
	}
	return nil
}

func isDateName(name string) bool {
	return name == "as_of" || strings.HasSuffix(name, "_at") || strings.HasSuffix(name, "_since")
}

func (p *printer) flatten(body []byte) ([][]string, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var rows [][]string
	var walk func(path []string) error
	walk = func(path []string) error {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		cell := ""
		switch tok {
		case json.Delim('{'):
			for dec.More() {
				key, err := dec.Token()
				if err != nil {
					return err
				}
				if err := walk(append(slices.Clone(path), key.(string))); err != nil {
					return err
				}
			}
			_, err := dec.Token()
			return err
		case json.Delim('['):
			n := 0
			for ; dec.More(); n++ {
				var skipped json.RawMessage
				if err := dec.Decode(&skipped); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
			cell = strconv.Itoa(n)
		default:
			if cell, err = scalar(tok); err != nil {
				return err
			}
			if len(path) > 0 && isDateName(path[len(path)-1]) {
				cell = formatDate(cell)
			}
		}
		rows = append(rows, []string{p.clean(strings.Join(path, ".")), p.clean(cell)})
		return nil
	}
	err := walk(nil)
	return rows, err
}

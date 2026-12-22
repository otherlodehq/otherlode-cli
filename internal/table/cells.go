package table

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

var errShape = errors.New("the response has an unexpected shape")

func resolve(v any, path string) (any, error) {
	if v == nil {
		return nil, nil
	}
	step, rest, more := strings.Cut(path, ".")
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, errShape
	}
	name, each := strings.CutSuffix(step, "[]")
	next := obj[name]
	if !each {
		if !more {
			return next, nil
		}
		return resolve(next, rest)
	}
	if next == nil {
		return nil, nil
	}
	items, ok := next.([]any)
	if !ok {
		return nil, errShape
	}
	if !more {
		return items, nil
	}
	out := make([]any, len(items))
	for i, item := range items {
		var err error
		if out[i], err = resolve(item, rest); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scalar(v any) (string, error) {
	switch v := v.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	case json.Number:
		return v.String(), nil
	case bool:
		return strconv.FormatBool(v), nil
	}
	return "", errShape
}

func items(v any) ([]any, error) {
	if v == nil {
		return nil, nil
	}
	l, ok := v.([]any)
	if !ok {
		return nil, errShape
	}
	return l, nil
}

func firstOf(values []any) (string, error) {
	for _, v := range values {
		if s, err := scalar(v); s != "" || err != nil {
			return s, err
		}
	}
	return "", nil
}

func formatDate(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.UTC().Format("2006-01-02 15:04")
}

func firstDate(values []any) (string, error) {
	s, err := firstOf(values)
	return formatDate(s), err
}

func lengthOf(values []any) (string, error) {
	if values[0] == nil {
		return "", nil
	}
	l, err := items(values[0])
	return strconv.Itoa(len(l)), err
}

func appendDistinct(out []string, v any) ([]string, error) {
	if l, ok := v.([]any); ok {
		for _, item := range l {
			var err error
			if out, err = appendDistinct(out, item); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	s, err := scalar(v)
	if s != "" && !slices.Contains(out, s) {
		out = append(out, s)
	}
	return out, err
}

func listOf(values []any) (string, error) {
	out, err := appendDistinct(nil, values[0])
	return strings.Join(out, ", "), err
}

func fileAndLine(values []any) (string, error) {
	file, err := scalar(values[0])
	if err != nil {
		return "", err
	}
	line, err := scalar(values[1])
	if n, bad := strconv.Atoi(line); bad != nil || n <= 0 {
		return file, err
	}
	if file == "" {
		file = none
	}
	return file + ":" + line, err
}

func classAndMethod(values []any) (string, error) {
	class, err := scalar(values[0])
	if err != nil {
		return "", err
	}
	method, err := scalar(values[1])
	if method == "" {
		return class, err
	}
	return class + "#" + method, err
}

func reference(values []any) (string, error) {
	verb, err := scalar(values[0])
	if err != nil {
		return "", err
	}
	route, err := scalar(values[1])
	if err != nil {
		return "", err
	}
	if verb != "" || route != "" {
		return strings.TrimSpace(verb + " " + route), nil
	}
	if s, err := classAndMethod(values[2:4]); s != "" || err != nil {
		return s, err
	}
	return firstOf(values[4:])
}

func firstEach(values []any) ([]any, error) {
	first := make([]any, len(values))
	for i, v := range values {
		l, err := items(v)
		if err != nil {
			return nil, err
		}
		if len(l) > 0 {
			first[i] = l[0]
		}
	}
	return first, nil
}

func firstLocation(values []any) (string, error) {
	for ; len(values) > 0; values = values[2:] {
		if s, err := fileAndLine(values[:2]); s != "" || err != nil {
			return s, err
		}
	}
	return "", nil
}

func words(values []any) (string, error) {
	var out []string
	for _, v := range values {
		s, err := scalar(v)
		if err != nil {
			return "", err
		}
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " "), nil
}

func notesOf(names []string) func([]any) (string, error) {
	return func(values []any) (string, error) {
		var out []string
		for i, v := range values {
			name, whenFalse := strings.CutPrefix(names[i], "!")
			found, err := appendDistinct(nil, v)
			if err != nil {
				return "", err
			}
			for _, s := range found {
				switch {
				case whenFalse && v == false:
					s = name + "=false"
				case whenFalse, v == false, s == "none", s == "0":
					continue
				case v == true:
					s = name
				default:
					s = name + "=" + s
				}
				out = append(out, s)
			}
		}
		return strings.Join(out, ", "), nil
	}
}

func is(words ...string) func(any) bool {
	return func(v any) bool {
		s, ok := v.(string)
		return ok && slices.Contains(words, s)
	}
}

func aboveZero(v any) bool {
	s, err := scalar(v)
	return err == nil && s != "" && s != "0"
}

func flagsAgainstStatus(values []any) (string, error) {
	status, err := scalar(values[0])
	if err != nil {
		return "", err
	}
	var out []string
	for i, flag := range []struct{ name, status string }{{"dead", "never-called"}, {"stale", "stale"}} {
		if set, ok := values[i+1].(bool); ok && set != (status == flag.status) {
			out = append(out, flag.name+"="+strconv.FormatBool(set))
		}
	}
	return strings.Join(out, ", "), nil
}

func environments(values []any) (string, error) {
	first, err := scalar(values[0])
	if err != nil {
		return "", err
	}
	names, err := items(values[1])
	if err != nil {
		return "", err
	}
	since, err := items(values[2])
	if err != nil {
		return "", err
	}
	out := make([]string, len(names))
	for i := range names {
		if out[i], err = scalar(names[i]); err != nil {
			return "", err
		}
		at, err := scalar(since[i])
		if err != nil {
			return "", err
		}
		if at != "" && at != first {
			out[i] += " since " + formatDate(at)
		}
	}
	return strings.Join(out, ", "), nil
}

func partsText(kinds, texts any) (string, error) {
	kind, err := items(kinds)
	if err != nil {
		return "", err
	}
	text, err := items(texts)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for i := range min(len(kind), len(text)) {
		s, err := scalar(text[i])
		if err != nil {
			return "", err
		}
		if kind[i] == "string_literal" {
			s = `"` + s + `"`
		}
		b.WriteString(s)
	}
	return b.String(), nil
}

func conditionText(values []any) (string, error) {
	if s, err := partsText(values[0], values[1]); s != "" || err != nil {
		return s, err
	}
	return firstOf(values[2:])
}

func outcome(values []any) (string, error) {
	role, err := scalar(values[0])
	if err != nil {
		return "", err
	}
	label, err := partsText(values[2], values[3])
	if err != nil {
		return "", err
	}
	if label == "" {
		if label, err = scalar(values[1]); err != nil {
			return "", err
		}
	}
	return strings.TrimSpace(role + " " + label), nil
}

var outcomeNotes = notesOf([]string{"routine", "unread_shape", "dates_capped"})

func outcomeAndNotes(values []any) (string, error) {
	s, err := outcome(values[:4])
	if err != nil {
		return "", err
	}
	marks, err := outcomeNotes(values[4:])
	if marks != "" {
		s = strings.TrimSpace(s + " (" + marks + ")")
	}
	return s, err
}

func eachFinding(inFinding any, columns []any, cell func([]any) (string, error)) ([]string, error) {
	marks, err := items(inFinding)
	if err != nil {
		return nil, err
	}
	lists := make([][]any, len(columns))
	for i, c := range columns {
		if lists[i], err = items(c); err != nil {
			return nil, err
		}
	}
	var out []string
	for i, mark := range marks {
		if mark != true {
			continue
		}
		values := make([]any, len(lists))
		for j, l := range lists {
			if i < len(l) {
				values[j] = l[i]
			}
		}
		s, err := cell(values)
		if err != nil {
			return nil, err
		}
		if s == "" {
			s = none
		}
		out = append(out, s)
	}
	return out, nil
}

func findingOutcomes(values []any) (string, error) {
	out, err := eachFinding(values[0], values[1:], outcomeAndNotes)
	return strings.Join(out, ", "), err
}

func findingValues(values []any) (string, error) {
	if s, err := scalar(values[0]); s != "" || err != nil {
		return s, err
	}
	out, err := eachFinding(values[1], values[2:], firstOf)
	return strings.Join(out, ", "), err
}

func findingDates(values []any) (string, error) {
	if s, err := scalar(values[0]); s != "" || err != nil {
		return formatDate(s), err
	}
	out, err := eachFinding(values[1], values[2:], firstDate)
	if len(slices.Compact(slices.Clone(out))) == 1 {
		out = out[:1]
	}
	return strings.Join(out, ", "), err
}

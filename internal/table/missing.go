package table

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Request is what decides how a person can ask for the rows a response left
// out.
type Request struct {
	Offset int64
	// NamedRoots is set when the request names a root or a cluster.
	NamedRoots bool
	// MaxBudget is set when the request's budget is the largest allowed.
	MaxBudget bool
	// Status is the status the request keeps, or "" for every status.
	Status string
}

type object map[string]json.RawMessage

func value[T any](o object, name string) (v T, ok bool) {
	raw, ok := o[name]
	if !ok || string(raw) == "null" || json.Unmarshal(raw, &v) != nil {
		return v, false
	}
	return v, true
}

// Missing returns one line for each way that the response body of the
// operation op leaves rows out, and nothing for a body it cannot read.
func Missing(op string, body []byte, req Request) []string {
	v := views[op]
	var o object
	if json.Unmarshal(body, &o) != nil {
		return nil
	}
	var lines []string
	if v.paged {
		if line := pageLine(o, v.sections[0].field, "total", row, req.Offset); line != "" {
			lines = append(lines, line)
		}
	}
	if op == "get_graph_closure" {
		lines = append(lines, closureLines(o, req)...)
	}
	if n, _ := value[int64](o, "capped_hidden"); n > 0 && v.hidden != (noun{}) {
		lines = append(lines, fmt.Sprintf("%d %s left out because %s dates or history can't be trusted", n, v.hidden.of(n), noun{"its", "their"}.of(n)))
	}
	if line := heldBackLine(o); line != "" && leavesHeldBackOut(op, req.Status) {
		lines = append(lines, line)
	}
	complete, ok := value[bool](o, "listing_complete")
	if n, _ := value[int64](o, "instances_awaiting_listing"); ok && !complete && n > 0 {
		lines = append(lines, fmt.Sprintf("%d %s not listed all %s dependencies yet, so rows can be missing", n, noun{"instance has", "instances have"}.of(n), noun{"its", "their"}.of(n)))
	}
	return lines
}

// Endpoints and dependencies held back are rows with a status of their own.
func leavesHeldBackOut(op, status string) bool {
	switch op {
	case "list_endpoints":
		return status == "never-called"
	case "list_dependencies":
		return slices.Contains([]string{"unused", "unloaded", "unreached", "no-live-reference"}, status)
	}
	return true
}

func heldBackLine(o object) string {
	held, _ := value[object](o, "held_back")
	var parts []string
	if n, _ := value[int64](held, "counts_behind"); n > 0 {
		parts = append(parts, fmt.Sprintf("%d with counts behind", n))
	}
	if n, _ := value[int64](held, "without_evidence"); n > 0 {
		parts = append(parts, fmt.Sprintf("%d without evidence", n))
	}
	if len(parts) == 0 {
		return ""
	}
	return "not listed in this scope: " + strings.Join(parts, ", ")
}

func (n noun) of(count int64) string {
	if count == 1 {
		return n.one
	}
	return n.many
}

func counts(o object, field, total string) (shown, all int64, ok bool) {
	list, ok := value[[]json.RawMessage](o, field)
	if !ok {
		return 0, 0, false
	}
	all, ok = value[int64](o, total)
	return int64(len(list)), all, ok
}

func pageLine(o object, field, total string, n noun, offset int64) string {
	shown, all, ok := counts(o, field, total)
	switch {
	case !ok || all <= 0:
		return ""
	case shown == 0 && offset >= all:
		return fmt.Sprintf("no %s at offset %d; there %s %d", n.many, offset, noun{"is", "are"}.of(all), all)
	case shown == 0:
		return fmt.Sprintf("0 of %d %s shown", all, n.many)
	case shown < all-offset:
		return fmt.Sprintf("%d of %d %s shown; for the next page, use --offset %d", shown, all, n.many, offset+shown)
	case offset > 0 && shown == 1:
		return fmt.Sprintf("%s %d of %d shown", n.one, offset+1, all)
	case offset > 0:
		return fmt.Sprintf("%s %d to %d of %d shown", n.many, offset+1, offset+shown, all)
	}
	return ""
}

func closureLines(o object, req Request) []string {
	advice := "; for more, raise --budget"
	if req.MaxBudget {
		advice = ""
	}
	var lines []string
	if cut, _ := value[bool](o, "cut"); cut {
		if shown, all, ok := counts(o, "methods", "methods_total"); ok {
			lines = append(lines, fmt.Sprintf("%d of %d methods shown%s", shown, all, advice))
		}
	}
	if line := rootLine(o, req, advice); line != "" {
		lines = append(lines, line)
	}
	return lines
}

func rootLine(o object, req Request, advice string) string {
	used, all, ok := counts(o, "roots", "roots_total")
	next := req.Offset + used
	switch {
	case !ok || all <= 0 || used == all:
		return ""
	case req.NamedRoots:
		return fmt.Sprintf("the graph starts from %d of %d roots%s", used, all, advice)
	case used == 0:
		return pageLine(o, "roots", "roots_total", root, req.Offset)
	case next < all:
		return fmt.Sprintf("the graph starts from %d of %d roots; for the next roots, use --offset %d", used, all, next)
	case used == 1:
		return fmt.Sprintf("the graph starts from root %d of %d", next, all)
	}
	return fmt.Sprintf("the graph starts from roots %d to %d of %d", req.Offset+1, next, all)
}

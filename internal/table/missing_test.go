package table

import (
	"slices"
	"strings"
	"testing"
)

func body(rows string, n int, rest string) []byte {
	return []byte(`{"` + rows + `":[` + strings.TrimSuffix(strings.Repeat("{},", n), ",") + `]` + rest + `}`)
}

func TestMissing(t *testing.T) {
	for _, tt := range []struct {
		name string
		op   string
		body []byte
		req  Request
		want []string
	}{
		{"all rows", "list_probes", body("probes", 3, `,"total":3`), Request{}, nil},
		{"no rows at all", "list_probes", body("probes", 0, `,"total":0`), Request{}, nil},
		{"no rows at all with an offset", "list_probes", body("probes", 0, `,"total":0`), Request{Offset: 5}, nil},
		{"first page", "list_probes", body("probes", 50, `,"total":312`), Request{}, []string{"50 of 312 rows shown; for the next page, use --offset 50"}},
		{"middle page", "list_probes", body("probes", 50, `,"total":312`), Request{Offset: 100}, []string{"50 of 312 rows shown; for the next page, use --offset 150"}},
		{"one row left", "list_probes", body("probes", 50, `,"total":51`), Request{}, []string{"50 of 51 rows shown; for the next page, use --offset 50"}},
		{"last page", "list_probes", body("probes", 12, `,"total":312`), Request{Offset: 300}, []string{"rows 301 to 312 of 312 shown"}},
		{"last page of one row", "list_probes", body("probes", 1, `,"total":312`), Request{Offset: 311}, []string{"row 312 of 312 shown"}},
		{"at the end", "list_probes", body("probes", 0, `,"total":312`), Request{Offset: 312}, []string{"no rows at offset 312; there are 312"}},
		{"past the end", "list_probes", body("probes", 0, `,"total":312`), Request{Offset: 500}, []string{"no rows at offset 500; there are 312"}},
		{"past the end of one", "list_probes", body("probes", 0, `,"total":1`), Request{Offset: 5}, []string{"no rows at offset 5; there is 1"}},
		{"an empty page before the end", "list_probes", body("probes", 0, `,"total":312`), Request{}, []string{"0 of 312 rows shown"}},

		{"roots before filters", "list_graph_roots", body("roots", 2, `,"total":2,"roots_total":9`), Request{}, nil},
		{"paged roots", "list_graph_roots", body("roots", 2, `,"total":5,"roots_total":9`), Request{}, []string{"2 of 5 rows shown; for the next page, use --offset 2"}},

		{"capped methods and outcomes", "list_never_hit", body("rows", 1, `,"total":1,"capped_hidden":7`), Request{}, []string{"7 methods or outcomes left out because their dates or history can't be trusted"}},
		{"one capped method or outcome", "list_stale_hit", body("rows", 1, `,"total":1,"capped_hidden":1`), Request{}, []string{"1 method or outcome left out because its dates or history can't be trusted"}},
		{"capped endpoints", "list_endpoints", body("endpoints", 1, `,"total":1,"capped_hidden":2`), Request{}, []string{"2 rows left out because their dates or history can't be trusted"}},
		{"nothing capped", "list_dependencies", body("dependencies", 1, `,"total":1,"capped_hidden":0,"listing_complete":true,"instances_awaiting_listing":0`), Request{}, nil},

		{"two instances have not listed", "list_dependencies", body("dependencies", 1, `,"total":1,"capped_hidden":0,"listing_complete":false,"instances_awaiting_listing":2`), Request{}, []string{"2 instances have not listed all their dependencies yet, so rows can be missing"}},
		{"one instance has not listed", "list_absent_references", body("absent_references", 0, `,"total":0,"listing_complete":false,"instances_awaiting_listing":1`), Request{}, []string{"1 instance has not listed all its dependencies yet, so rows can be missing"}},

		{"no count of the instances that have not listed", "list_dependencies", body("dependencies", 1, `,"total":1,"listing_complete":false`), Request{}, nil},
		{"a null count of the instances that have not listed", "list_dependencies", body("dependencies", 1, `,"total":1,"listing_complete":false,"instances_awaiting_listing":null`), Request{}, nil},

		{"counts behind and code without evidence", "list_never_hit", body("rows", 0, `,"total":0,"held_back":{"counts_behind":3,"without_evidence":2}`), Request{}, []string{"not listed in this scope: 3 with counts behind, 2 without evidence"}},
		{"counts behind alone", "list_never_loaded", body("classes", 1, `,"total":1,"held_back":{"counts_behind":1,"without_evidence":null}`), Request{}, []string{"not listed in this scope: 1 with counts behind"}},
		{"code without evidence alone", "list_endpoints", body("endpoints", 1, `,"total":1,"held_back":{"counts_behind":0,"without_evidence":4}`), Request{Status: "never-called"}, []string{"not listed in this scope: 4 without evidence"}},
		{"every endpoint, held back or not", "list_endpoints", body("endpoints", 4, `,"total":4,"held_back":{"counts_behind":0,"without_evidence":4}`), Request{}, nil},
		{"the endpoints held back", "list_endpoints", body("endpoints", 4, `,"total":4,"held_back":{"counts_behind":0,"without_evidence":4}`), Request{Status: "without-evidence"}, nil},
		{"unused dependencies", "list_dependencies", body("dependencies", 1, `,"total":1,"held_back":{"counts_behind":2,"without_evidence":0}`), Request{Status: "unused"}, []string{"not listed in this scope: 2 with counts behind"}},
		{"every dependency", "list_dependencies", body("dependencies", 1, `,"total":1,"held_back":{"counts_behind":2,"without_evidence":0}`), Request{}, nil},
		{"nothing held back", "list_endpoints", body("endpoints", 1, `,"total":1,"held_back":{"counts_behind":0,"without_evidence":0}`), Request{Status: "never-called"}, nil},
		{"held back not counted in a live read", "list_endpoints", body("endpoints", 1, `,"total":1,"held_back":null`), Request{Status: "never-called"}, nil},

		{"every reason", "list_dependencies", body("dependencies", 1, `,"total":4,"capped_hidden":3,"listing_complete":false,"instances_awaiting_listing":2`), Request{}, []string{
			"1 of 4 rows shown; for the next page, use --offset 1",
			"3 rows left out because their dates or history can't be trusted",
			"2 instances have not listed all their dependencies yet, so rows can be missing",
		}},

		{"an uncut closure", "get_graph_closure", closure(2, 3, `"roots_total":2,"methods_total":3,"cut":false`), Request{}, nil},
		{"a cut closure", "get_graph_closure", closure(2, 3, `"roots_total":2,"methods_total":640,"cut":true`), Request{}, []string{"3 of 640 methods shown; for more, raise --budget"}},
		{"a cut closure at the maximum", "get_graph_closure", closure(2, 3, `"roots_total":2,"methods_total":640,"cut":true`), Request{MaxBudget: true}, []string{"3 of 640 methods shown"}},
		{"more roots", "get_graph_closure", closure(2, 3, `"roots_total":9,"methods_total":3,"cut":false`), Request{Offset: 4}, []string{"the graph starts from 2 of 9 roots; for the next roots, use --offset 6"}},
		{"the last roots", "get_graph_closure", closure(2, 3, `"roots_total":9,"methods_total":3,"cut":false`), Request{Offset: 7}, []string{"the graph starts from roots 8 to 9 of 9"}},
		{"the last root", "get_graph_closure", closure(1, 3, `"roots_total":9,"methods_total":3,"cut":false`), Request{Offset: 8}, []string{"the graph starts from root 9 of 9"}},
		{"no roots yet", "get_graph_closure", closure(0, 0, `"roots_total":9,"methods_total":0,"cut":false`), Request{}, []string{"0 of 9 roots shown"}},
		{"past the last root", "get_graph_closure", closure(0, 0, `"roots_total":9,"methods_total":0,"cut":false`), Request{Offset: 9}, []string{"no roots at offset 9; there are 9"}},
		{"named roots cut", "get_graph_closure", closure(1, 3, `"roots_total":2,"methods_total":640,"cut":true`), Request{NamedRoots: true}, []string{"3 of 640 methods shown; for more, raise --budget", "the graph starts from 1 of 2 roots; for more, raise --budget"}},
		{"named roots cut at the maximum", "get_graph_closure", closure(1, 3, `"roots_total":2,"methods_total":640,"cut":true`), Request{NamedRoots: true, MaxBudget: true}, []string{"3 of 640 methods shown", "the graph starts from 1 of 2 roots"}},

		{"no total", "list_probes", body("probes", 3, ``), Request{}, nil},
		{"a total that is text", "list_probes", body("probes", 3, `,"total":"312"`), Request{}, nil},
		{"a total with a fraction", "list_probes", body("probes", 3, `,"total":4.5`), Request{}, nil},
		{"a null total", "list_probes", body("probes", 0, `,"total":null`), Request{Offset: 3}, nil},
		{"no rows field", "list_probes", []byte(`{"total":312}`), Request{}, nil},
		{"rows that are not a list", "list_probes", []byte(`{"probes":{},"total":312}`), Request{}, nil},
		{"null rows", "list_probes", []byte(`{"probes":null,"total":312}`), Request{}, nil},
		{"not an object", "list_probes", []byte(`[1]`), Request{}, nil},
		{"null", "list_probes", []byte(`null`), Request{}, nil},
		{"a view with no rows", "whoami", []byte(`{"total":312}`), Request{}, nil},
		{"an unknown operation", "nope", body("rows", 1, `,"total":312`), Request{}, nil},
	} {
		if got := Missing(tt.op, tt.body, tt.req); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func closure(roots, methods int, rest string) []byte {
	return body("roots", roots, `,"methods":[`+strings.TrimSuffix(strings.Repeat("{},", methods), ",")+`],`+rest)
}

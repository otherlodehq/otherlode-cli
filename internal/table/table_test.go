package table

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func same(s string) string { return s }

func operationOf(file string) string {
	op, _, _ := strings.Cut(filepath.Base(file), ".")
	return op
}

func fixtures(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("testdata/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	return files
}

func read(t *testing.T, file string) []byte {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestServerResponsesMatchTheGoldenTables(t *testing.T) {
	for _, file := range fixtures(t) {
		op := operationOf(file)
		if _, ok := views[op]; !ok {
			t.Errorf("%s: no view", file)
			continue
		}
		got, ok := Render(op, read(t, file), same)
		if !ok {
			t.Errorf("%s: no table", file)
			continue
		}
		golden := strings.TrimSuffix(file, ".json") + ".golden"
		if os.Getenv("UPDATE_GOLDEN") != "" {
			if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if want := string(read(t, golden)); got != want {
			t.Errorf("%s: got\n%s\nwant\n%s", file, got, want)
		}
	}
}

func decode(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

const hostile = "a\x1b[31mb\u009b2Jc\u202ed\u200be\tf\ng\r\u2028h\u0085i\x7fj\x00k"

func poison(v any) any {
	switch v := v.(type) {
	case string:
		return v + hostile
	case []any:
		for i := range v {
			v[i] = poison(v[i])
		}
	case map[string]any:
		for _, k := range slices.Collect(maps.Keys(v)) {
			item := poison(v[k])
			v[k] = item
			v[k+hostile] = item
		}
	}
	return v
}

func assertPlain(t *testing.T, name, s string) {
	t.Helper()
	if !utf8.ValidString(s) {
		t.Errorf("%s: not valid UTF-8", name)
	}
	for _, r := range s {
		if r != '\n' && unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			t.Errorf("%s: holds %U", name, r)
			return
		}
	}
}

func TestNoTableOrLineHoldsAControlCharacter(t *testing.T) {
	for _, file := range fixtures(t) {
		dec := json.NewDecoder(bytes.NewReader(read(t, file)))
		dec.UseNumber()
		var doc any
		if err := dec.Decode(&doc); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(poison(doc))
		if err != nil {
			t.Fatal(err)
		}
		raw = bytes.ReplaceAll(raw, []byte("[31mb"), []byte("[31m\xffb"))
		clean, _ := Render(operationOf(file), read(t, file), same)
		out, ok := Render(operationOf(file), raw, same)
		if !ok {
			t.Errorf("%s: no table", file)
			continue
		}
		assertPlain(t, file, out)
		if got, want := strings.Count(out, "\n"), strings.Count(clean, "\n"); got != want && operationOf(file) != "get_report" {
			t.Errorf("%s: %d lines, want %d\n%s", file, got, want, out)
		}
		if operationOf(file) != "whoami" && !strings.Contains(out, "[31m\ufffdb2Jcde f g") {
			t.Errorf("%s: the hostile text is not in the table\n%s", file, out)
		}
		for _, line := range Missing(operationOf(file), raw, Request{}) {
			assertPlain(t, file, line)
		}
	}
}

func TestTheKeyIsRemovedFromACellAfterItIsAssembled(t *testing.T) {
	redact := func(s string) string { return strings.ReplaceAll(s, "SECRET", "[key removed]") }
	for name, body := range map[string]string{
		"a condition in two parts": `{"rows":[{"kind":"branch","condition":[{"kind":"code","text":"SEC"},{"kind":"code","text":"RET"}],"outcomes":[]}]}`,
		"a zero-width character":   `{"rows":[{"kind":"method","class_name":"SEC\u200bRET"}]}`,
		"a date":                   `{"rows":[{"kind":"method","first_known_at":"SECRET"}]}`,
		"the footer":               `{"rows":[],"as_of":"SEC\u200bRET","watched_since":"SECRET"}`,
	} {
		out, ok := Render("list_never_hit", []byte(body), redact)
		if !ok || strings.Contains(out, "SECRET") || !strings.Contains(out, "[key removed]") {
			t.Errorf("%s: %v %q", name, ok, out)
		}
	}
	out, ok := Render("get_report", []byte(`{"SEC":{"RET":1},"SEC\u200bRET":"SECRET","n":1,"disabled_endpoint_modules":[],"framework_markers":[]}`), func(s string) string {
		return strings.ReplaceAll(redact(s), "SEC.RET", "[key removed]")
	})
	if want := "[key removed]              1\n[key removed]              [key removed]\nn                          1\ndisabled_endpoint_modules  0\nframework_markers          0\n"; !ok || out != want {
		t.Errorf("get_report: %v %q, want %q", ok, out, want)
	}
}

func TestABodyWithoutTheExpectedShapeHasNoTable(t *testing.T) {
	for _, tt := range []struct{ op, body string }{
		{"nope", `{"rows":[]}`},
		{"list_never_hit", `{}`},
		{"list_never_hit", `[]`},
		{"list_never_hit", `null`},
		{"list_never_hit", `3`},
		{"list_never_hit", `{"rows":null}`},
		{"list_never_hit", `{"rows":{}}`},
		{"list_never_hit", `{"rows":[null]}`},
		{"list_never_hit", `{"rows":["x"]}`},
		{"list_never_hit", `{"rows":[{"class_name":{"a":1}}]}`},
		{"list_never_hit", `{"rows":[{"condition":"x"}]}`},
		{"list_never_hit", `{"rows":[{"condition":["x"]}]}`},
		{"list_never_hit", `{"rows":[{"outcomes":[{"in_finding":true,"role":[]}]}]}`},
		{"list_never_hit", `{"rows":[],"as_of":[]}`},
		{"list_never_hit", `{"rows":[],"watched_since":{}}`},
		{"list_never_loaded", `{"classes":[{"methods":3}]}`},
		{"list_services", `{"services":[]}`},
		{"list_services", `{"services":[{"findings":"ready"}],"not_tracked_services":[]}`},
		{"list_absent_references", `{"absent_references":[{"sites":{}}]}`},
		{"get_graph_closure", `{"methods":[],"endpoints":[],"classes":[],"edges":[]}`},
		{"whoami", `{}`},
		{"whoami", `{"ok":true}`},
		{"whoami", `{"tenant":"a","user":"b"}`},
		{"get_report", `{}`},
		{"get_report", `[]`},
		{"get_report", `null`},
	} {
		if out, ok := Render(tt.op, []byte(tt.body), same); ok || out != "" {
			t.Errorf("%s %s: %v %q", tt.op, tt.body, ok, out)
		}
	}
}

func render(t *testing.T, op, body string) string {
	t.Helper()
	out, ok := Render(op, []byte(body), same)
	if !ok {
		t.Fatalf("%s: no table for %s", op, body)
	}
	return out
}

func TestCells(t *testing.T) {
	for _, tt := range []struct{ name, op, body, want string }{
		{"a missing, null, empty or blank value", "list_unclassified", `{"classes":[{"bucket":null,"class_name":"","reason":" \t"},{"class_name":"a.B"}]}`,
			"BUCKET  CLASS  REASON\n-       -      -\n-       a.B    -\n"},
		{"an unknown field and a wrong scalar type", "list_unclassified", `{"classes":[{"bucket":true,"class_name":12,"reason":"r","new":{"x":[1]}}]}`,
			"BUCKET  CLASS  REASON\ntrue    12     r\n"},
		{"a large number", "list_absent_references", `{"absent_references":[{"sites_total":1234567890123456789,"class_name":"a.B","sites":[]}]}`,
			"REFERENCES           CLASS  FIRST SITE\n1234567890123456789  a.B    -\n"},
		{"the first site", "list_absent_references", `{"absent_references":[{"sites_total":2,"class_name":"a.B","sites":[{"class_name":"c.D","method_name":null},{"class_name":"e.F","method_name":"g"}]}]}`,
			"REFERENCES  CLASS  FIRST SITE\n2           a.B    c.D\n"},
		{"an unknown kind", "list_removed", `{"rows":[{"kind":"route","verb":"GET","stopped_at":"2026-12-22T09:30:59Z"},{"kind":"new"}]}`,
			"KIND   STOPPED           NAME\nroute  2026-12-22 09:30  GET\nnew    -                 -\n\nTimes are in UTC.\n"},
		{"a date with an offset, a fraction and no date at all", "list_removed", `{"rows":[{"kind":"class","class_name":"a.B","stopped_at":"2026-12-22T01:30:00.5+02:00"},{"kind":"class","class_name":"a.C","stopped_at":"soon"}],"as_of":"2026-12-22T09:30:59Z"}`,
			"KIND   STOPPED           NAME\nclass  2026-12-21 23:30  a.B\nclass  soon              a.C\n\nAs of 2026-12-22 09:30 UTC.\n"},
		{"locations", "list_probes", `{"probes":[{"source_file":"A.kt","line":7},{"source_file":"A.kt","line":-1},{"source_file":"A.kt","line":0},{"line":7},{"line":0},{"source_file":"A.kt"}],"watched_since":"2026-11-02T08:10:00Z"}`,
			"KIND  HITS  LAST HIT  FIRST KNOWN  LOCATION  CLASS  METHOD  OUTCOME  CONDITION OR PARAMETER  DESCRIPTOR\n" +
				strings.Join([]string{"A.kt:7", "A.kt  ", "A.kt  ", "-:7   ", "-     ", "A.kt  "}, "|") + "\n\nWatched since 2026-11-02 08:10 UTC.\n"},
		{"no rows", "list_probes", `{"probes":[],"as_of":"2026-12-22T09:30:00Z","watched_since":"2026-11-02T08:10:00Z"}`,
			"No rows.\n\nAs of 2026-12-22 09:30 UTC. Watched since 2026-11-02 08:10 UTC.\n"},
		{"no rows and no dates", "list_instances", `{"instances":[]}`, "No rows.\n"},
		{"services", "list_services", `{"services":[],"not_tracked_services":[{"name":"b","instances":1}]}`,
			"No rows.\n\nNot tracked services\nNAMESPACE  SERVICE  INSTANCES  LAST SEEN\n-          b        1          -\n"},
	} {
		got := render(t, tt.op, tt.body)
		if tt.name == "locations" {
			var cells []string
			for _, line := range strings.Split(got, "\n")[1:7] {
				cells = append(cells, line[35:41])
			}
			head, tail, _ := strings.Cut(got, "\n")
			got = head + "\n" + strings.Join(cells, "|") + "\n\n" + strings.SplitN(tail, "\n\n", 2)[1]
		}
		if got != tt.want {
			t.Errorf("%s: got\n%q\nwant\n%q", tt.name, got, tt.want)
		}
	}
}

func TestConditionsAndOutcomes(t *testing.T) {
	site := func(condition, outcomes string) string {
		out := render(t, "list_stale_hit", `{"rows":[{"kind":"branch","condition":`+condition+`,"outcomes":[`+outcomes+`]}]}`)
		return strings.TrimPrefix(strings.TrimSuffix(strings.Split(out, "\n")[1], "  -"), "branch  ")
	}
	const a, b = `"first_known_at":"2026-01-01T00:00:00Z"`, `"first_known_at":"2026-02-01T00:00:00Z"`
	for _, tt := range []struct{ name, condition, outcomes, want string }{
		{"a literal is quoted as served", `[{"kind":"code","text":"s == "},{"kind":"string_literal","text":"a\"b\\"},{"kind":"code","text":" && "},{"kind":"placeholder","text":"…"}]`,
			`{"in_finding":true,"role":"taken","hits_total":3,"last_hit_at":"2026-03-01T00:00:00Z",` + a + `}`,
			`2026-03-01 00:00  3     2026-01-01 00:00  -         -      -       taken     s == "a"b\" && …`},
		{"no condition", `null`, `{"in_finding":true,"role":"taken",` + a + `}`,
			`-         -     2026-01-01 00:00  -         -      -       taken     -`},
		{"only outcomes in the finding", `[]`, `{"in_finding":false,"role":"taken","hits_total":9,` + a + `},{"in_finding":true,"role":"fall_through","hits_total":3,` + b + `}`,
			`-         3     2026-02-01 00:00  -         -      -       fall_through  -`},
		{"one shared date and every hit count", `[]`, `{"in_finding":true,"role":"taken","hits_total":3,` + a + `},{"in_finding":true,"role":"fall_through","hits_total":3,` + a + `}`,
			`-         3, 3  2026-01-01 00:00  -         -      -       taken, fall_through  -`},
		{"different dates", `[]`, `{"in_finding":true,"role":"case","case_key":4,"case_label":[],"hits_total":1,` + a + `},{"in_finding":true,"role":"case","case_key":5,"case_label":[{"kind":"string_literal","text":"x"}],"hits_total":2,` + b + `},{"in_finding":true,"role":"default","hits_total":3},{"in_finding":true,"role":null}`,
			`-         1, 2, 3, -  2026-01-01 00:00, 2026-02-01 00:00, -, -  -         -      -       case 4, case "x", default, -  -`},
		{"what qualifies each outcome", `[]`, `{"in_finding":true,"role":"taken","routine":"throw_only","unread_shape":"none","dates_capped":true},{"in_finding":true,"role":"fall_through","routine":"none","dates_capped":false},{"in_finding":false,"role":"default","routine":"null_default"}`,
			`- -, - - - - - taken (routine=throw_only, dates_capped), fall_through -`},
	} {
		got := site(tt.condition, tt.outcomes)
		if strings.Join(strings.Fields(got), " ") != strings.Join(strings.Fields(tt.want), " ") {
			t.Errorf("%s: got\n%s\nwant\n%s", tt.name, got, tt.want)
		}
	}
}

func TestALongCellPushesOnlyItsOwnRow(t *testing.T) {
	long := strings.Repeat("x", 60)
	out := render(t, "list_unclassified", fmt.Sprintf(`{"classes":[{"bucket":"b","class_name":%q,"reason":"r1"},{"bucket":"b","class_name":"é.漢","reason":%q}]}`, long, long))
	want := "BUCKET  CLASS" + strings.Repeat(" ", 45) + "REASON\n" +
		"b       " + long + "  r1\n" +
		"b       é.漢" + strings.Repeat(" ", 47) + long + "\n"
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

func TestTheReportKeepsTheServedOrder(t *testing.T) {
	out := render(t, "get_report", `{"z":{"b":2,"a":{"last_seen_at":"2026-12-22T09:30:00Z","none":null}},"list":[{"x":1},[2,3]],"version":"2026-12-22T09:30:00Z","empty":[],"as_of":"2026-12-22T09:30:00Z","on":true,"disabled_endpoint_modules":[],"framework_markers":[{"id":"grpc-server","kind":"started","label":"A gRPC server ran","classes":["x.Y","x.Z"],"instances":2}]}`)
	want := "z.b                        2\nz.a.last_seen_at           2026-12-22 09:30\nz.a.none                   -\nlist                       2\nversion                    2026-12-22T09:30:00Z\nempty                      0\nas_of                      2026-12-22 09:30\non                         true\ndisabled_endpoint_modules  0\nframework_markers          1\n\nFramework markers\nINSTANCES  FRAMEWORK    KIND     MEANING            CLASSES\n2          grpc-server  started  A gRPC server ran  x.Y, x.Z\n\nAs of 2026-12-22 09:30 UTC.\n"
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

func TestTheClosureNotesARecordedHitThatTheStatusHides(t *testing.T) {
	out := render(t, "get_graph_closure", `{"methods":[
		{"status":"never-hit","class_name":"a.B","method_name":"probed","probe":{"recorded_hit":true}},
		{"status":"never-hit","class_name":"a.B","method_name":"bare","node":{"recorded_hit":true}},
		{"status":"stale","class_name":"a.B","method_name":"old","probe":{"recorded_hit":true}},
		{"status":"not-judged","class_name":"a.B","method_name":"inlined","probe":{"recorded_hit":true,"inline":true}},
		{"status":"live","class_name":"a.B","method_name":"runs","probe":{"recorded_hit":true}}],"endpoints":[],"classes":[],"edges":[],"roots_not_found":[]}`)
	for _, line := range strings.Split(out, "\n") {
		for method, want := range map[string]bool{"probed": true, "bare": true, "old": false, "inlined": true, "runs": false} {
			if strings.Contains(line, method) && strings.Contains(line, "recorded_hit") != want {
				t.Errorf("%s: got %q, want recorded_hit noted: %v", method, line, want)
			}
		}
	}
	if strings.Count(out, "a.B") < 5 {
		t.Errorf("the methods are missing:\n%s", out)
	}
}

func TestTheClosureNotesTheHitsThatTheStatusHides(t *testing.T) {
	out := render(t, "get_graph_closure", `{"methods":[
		{"status":"not-judged","class_name":"a.B","method_name":"inlined","probe":{"hits_total":5,"recorded_hit":false,"inline":true}},
		{"status":"live","class_name":"a.B","method_name":"runs","probe":{"hits_total":5}},
		{"status":"never-hit","class_name":"a.B","method_name":"idle","probe":{"hits_total":0}}],"endpoints":[],"classes":[],"edges":[],"roots_not_found":[]}`)
	if !strings.Contains(out, "hits_total=5, inline") || strings.Count(out, "hits_total") != 1 {
		t.Errorf("want hits_total=5 on the inlined method alone, got\n%s", out)
	}
}

func cellsUnder(t *testing.T, op, body, header string) []string {
	t.Helper()
	first, _, _ := strings.Cut(render(t, op, body), "\n")
	if !strings.Contains("  "+first+"  ", "  "+header+"  ") {
		return nil
	}
	s := views[op].sections[0]
	c := s.columns[slices.IndexFunc(s.columns, func(c column) bool { return c.header == header })]
	var out []string
	for _, row := range decode(t, []byte(body))[s.field].([]any) {
		cell, err := (&printer{redact: same}).cell(c, row)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, cell)
	}
	return out
}

func TestWhatWeakensOrWithholdsAClaimIsInTheTable(t *testing.T) {
	const method = `"class_name":"a.B","method_name":"m"`
	for _, tt := range []struct {
		name, op, body, header string
		want                   []string
	}{
		{"a withheld outcome", "list_probes", `{"probes":[{"kind":"branch","hits_total":0,"claim_withheld":true},{"kind":"branch","hits_total":0,"claim_withheld":false}]}`, "NOTES", []string{"claim_withheld", "-"}},
		{"every mark of a probe", "list_probes", `{"probes":[{"counts_behind":true,"without_evidence":true,"recorded_hit":true,"inline":true,"generated_by":"enum","unread_shape":"value_class"}]}`, "NOTES",
			[]string{"recorded_hit, counts_behind, without_evidence, inline, generated_by=enum, unread_shape=value_class"}},
		{"a recorded hit beside its count", "list_probes", `{"probes":[{"hits_total":0,"recorded_hit":true},{"hits_total":4,"recorded_hit":true},{"hits_total":0,"recorded_hit":false}]}`, "NOTES", []string{"recorded_hit", "-", "-"}},
		{"a recorded hit of an outcome's method", "list_unreached_clusters", `{"clusters":[{"root":{"root_kind":"untaken_outcome","recorded_hit":true}},{"root":{"root_kind":"uncalled","recorded_hit":true}}]}`, "NOTES", []string{"-", "recorded_hit"}},
		{"a recorded call beside its count", "list_endpoints", `{"endpoints":[{"calls_total":0,"call_recorded":true},{"calls_total":3,"call_recorded":true}]}`, "NOTES", []string{"call_recorded", "-"}},
		{"an outcome without its site", "list_never_hit", `{"rows":[{"kind":"method","class_name":"a.B","method_name":"dead","outcomes":[],"condition":[]},{"kind":"branch","class_name":"a.B","method_name":"runs","condition":[],"outcomes":[{"role":null,"branch_key":"k","in_finding":true,"dates_capped":false}]}],"capped_hidden":0}`, "KIND", []string{"method", "branch"}},
		{"a stale outcome without its site", "list_stale_hit", `{"rows":[{"kind":"method","class_name":"a.B","method_name":"dead","outcomes":[],"condition":[]},{"kind":"branch","class_name":"a.B","method_name":"runs","condition":[],"outcomes":[{"role":null,"branch_key":"k","in_finding":true,"dates_capped":false}]}],"capped_hidden":0}`, "KIND", []string{"method", "branch"}},
		{"no marks", "list_probes", `{"probes":[{"counts_behind":false,"generated_by":"none","unread_shape":"none","routine":null}]}`, "NOTES", nil},
		{"overloads", "list_probes", `{"probes":[{` + method + `,"method_descriptor":"()V"},{` + method + `,"method_descriptor":"(Ljava/lang/String;[I)Lcom/acme/Deep$Inner;"}]}`, "DESCRIPTOR",
			[]string{"()V", "(Ljava/lang/String;[I)Lcom/acme/Deep$Inner;"}},
		{"two outcomes of one method", "list_unreached_clusters", `{"clusters":[
			{"root":{` + method + `,"line":1,"source_file":"B.kt","root_kind":"untaken_outcome","site":{"line":7,"source_file":"B.kt","condition":[{"kind":"code","text":"x"}],"outcomes":[{"in_finding":true,"role":"taken"},{"in_finding":false,"role":"fall_through"}]}}},
			{"root":{` + method + `,"line":1,"source_file":"B.kt","root_kind":"untaken_outcome","site":{"line":7,"source_file":"B.kt","condition":[{"kind":"code","text":"x"}],"outcomes":[{"in_finding":false,"role":"taken"},{"in_finding":true,"role":"fall_through"}]}}}]}`, "OUTCOME",
			[]string{"taken", "fall_through"}},
		{"the line of the condition", "list_unreached_clusters", `{"clusters":[{"root":{"line":1,"source_file":"B.kt","site":{"line":7,"source_file":"B.kt"}}},{"root":{"line":1,"source_file":"B.kt","site":null}}]}`, "LOCATION", []string{"B.kt:7", "B.kt:1"}},
		{"a possible caller in production", "list_unreached_clusters", `{"clusters":[{"test_only_unconfirmed":true,"test_callers_total":3,"root":{"recorded_hit":true}},{"test_only_unconfirmed":false,"test_callers_total":0,"root":{}}]}`, "NOTES",
			[]string{"recorded_hit, test_only_unconfirmed, test_callers_total=3", "-"}},
		{"the finding of a class root", "list_unreached_clusters", `{"clusters":[{"root":{"root_kind":"class_finding","class_name":"a.B","method_name":"","finding":"never_loaded"}}]}`, "ROOT FINDING", []string{"never_loaded"}},
		{"an outside caller", "list_unreached_clusters", `{"clusters":[{"root":{"outside_caller":{"kind":"overrides_method","type_name":"java.lang.Runnable"}}},{"root":{"outside_caller":{"kind":"assembly","type_name":""}}},{"root":{"outside_caller":null}}]}`, "OUTSIDE CALLER",
			[]string{"overrides_method java.lang.Runnable", "assembly", "-"}},
		{"environments past the limit", "list_services", `{"services":[{"name":"s","not_tracked_environments":["qa","dev"]},{"name":"t","not_tracked_environments":[]}],"not_tracked_services":[]}`, "NOT TRACKED ENVIRONMENTS", []string{"qa, dev", "-"}},
		{"an environment watched for less time", "list_services", `{"services":[{"watched_since":"2026-08-19T08:30:12Z","environments":[{"name":"prod","watched_since":"2026-08-19T08:30:12Z"},{"name":"staging","watched_since":"2026-09-02T11:47:30Z"}]}],"not_tracked_services":[]}`, "ENVIRONMENTS",
			[]string{"prod, staging since 2026-09-02 11:47"}},
		{"an incomplete listing", "list_services", `{"services":[{"findings":{"status":"ready","dependencies":{"listing_complete":false,"instances_awaiting_listing":2}}}],"not_tracked_services":[]}`, "NOTES", []string{"dependencies.listing_complete=false, dependencies.instances_awaiting_listing=2"}},
		{"an overridable function", "list_optional_parameters", `{"optional_parameters":[{"overridable":true,"inline":false},{"overridable":false,"inline":true,"generated_by":"record","unread_shape":"scala_enum"}]}`, "NOTES", []string{"overridable", "inline, generated_by=record, unread_shape=scala_enum"}},
		{"an instance no finding uses", "list_instances", `{"instances":[{"fields_stripped":true,"history_lost":true,"deltas_received":false,"dependencies_listed":true}]}`, "NOTES", []string{"fields_stripped, history_lost, deltas_received=false"}},
		{"counts behind", "list_instances", `{"instances":[{"counts_behind_since":"2026-12-22T09:30:00Z"},{"counts_behind_since":null}]}`, "COUNTS BEHIND SINCE", []string{"2026-12-22 09:30", "-"}},
		{"the baseline", "list_instances", `{"instances":[{"baseline":"none"}]}`, "BASELINE", []string{"none"}},
		{"a shared failure", "list_failed_to_initialize", `{"classes":[{"carried_from":["a.Base","a.Top"]}]}`, "CARRIED FROM", []string{"a.Base, a.Top"}},
		{"a route beside its pattern", "list_endpoints", `{"endpoints":[{"route_template":"/a","template_kind":"path"},{"route_template":"/a","template_kind":"regex"}]}`, "TEMPLATE KIND", []string{"path", "regex"}},
		{"paths alone", "list_endpoints", `{"endpoints":[{"route_template":"/a","template_kind":"path"}]}`, "TEMPLATE KIND", nil},
		{"an outside route", "list_endpoints", `{"endpoints":[{"handler_included":false},{"handler_included":true},{"module_disabled":true}]}`, "NOTES", []string{"handler_included=false", "-", "module_disabled"}},
		{"roots whose flags differ from the status", "list_graph_roots", `{"roots":[{"status":"never-called","dead":false,"stale":false},{"status":"never-called","dead":true,"stale":false},{"status":"live","dead":true,"stale":false},{"status":"stale","dead":false,"stale":false},{"status":"live","dead":false,"stale":true},{"status":"never-hit","dead":false,"stale":false},{"status":"live"}]}`, "NOTES",
			[]string{"dead=false", "-", "dead=true", "stale=false", "stale=true", "-", "-"}},
		{"marks of the methods of a class", "list_never_loaded", `{"classes":[{"methods":["a","b","c"],"methods_generated_by":["none","enum","enum"],"methods_unread_shape":["none","none","value_class"]}]}`, "NOTES", []string{"methods_generated_by=enum, methods_unread_shape=value_class"}},
		{"methods that were not judged", "list_classes", `{"classes":[{"methods":{"known":9,"never_hit":1,"counts_behind":5,"without_evidence":0}}]}`, "NOTES", []string{"methods.counts_behind=5"}},
		{"a virtual call", "list_call_edges", `{"edges":[{"virtual":true},{"virtual":false}]}`, "NOTES", []string{"virtual", "-"}},
	} {
		if got := cellsUnder(t, tt.op, tt.body, tt.header); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %s: %q, want %q", tt.name, tt.header, got, tt.want)
		}
	}
}

func TestListServicesNotesTheCountsBehindOfEachFinding(t *testing.T) {
	out, ok := Render("list_services", []byte(`{"services":[{"name":"shop","findings":{"status":"ready","methods":{"never_hit":0,"counts_behind":3},"classes":{"never_loaded":0,"counts_behind":0}}}],"not_tracked_services":[]}`), func(s string) string { return s })
	if !ok || !strings.Contains(out, "counts_behind=3") || strings.Contains(out, "counts_behind=0") {
		t.Errorf("ok=%v\n%s", ok, out)
	}
}

func TestListHitElsewhereShowsEachServiceAndItsLastHit(t *testing.T) {
	out, ok := Render("list_hit_elsewhere", []byte(`{"services":[{"namespace":null,"name":"billing","last_hit_at":"2026-12-28T22:18:37Z"}]}`), func(s string) string { return s })
	if !ok || !strings.Contains(out, "billing") || !strings.Contains(out, "2026-12-28 22:18") {
		t.Errorf("ok=%v\n%s", ok, out)
	}
}

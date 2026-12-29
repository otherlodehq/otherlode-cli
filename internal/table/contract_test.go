package table

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"go.otherlode.dev/cli/internal/contract"
)

type schema struct {
	Ref        string             `json:"$ref"`
	Type       any                `json:"type"`
	Format     string             `json:"format"`
	Enum       []any              `json:"enum"`
	Items      *schema            `json:"items"`
	Properties map[string]*schema `json:"properties"`
	OneOf      []*schema          `json:"oneOf"`
	AnyOf      []*schema          `json:"anyOf"`
}

type apiDoc struct {
	schemas   map[string]*schema
	responses map[string]*schema
	params    map[string][]string
}

func loadDoc(t *testing.T) apiDoc {
	t.Helper()
	raw, err := os.ReadFile("../contract/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Paths map[string]struct {
			Get struct {
				ID        string `json:"operationId"`
				Responses map[string]struct {
					Content map[string]struct {
						Schema *schema `json:"schema"`
					} `json:"content"`
				} `json:"responses"`
			} `json:"get"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]*schema `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	d := apiDoc{schemas: file.Components.Schemas, responses: map[string]*schema{}, params: map[string][]string{}}
	for _, item := range file.Paths {
		d.responses[item.Get.ID] = item.Get.Responses["200"].Content["application/json"].Schema
	}
	ops, err := contract.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range ops {
		if d.responses[op.ID] == nil {
			t.Fatalf("%s has no JSON 200 response", op.ID)
		}
		d.params[op.ID] = []string{}
		for _, p := range op.Params {
			d.params[op.ID] = append(d.params[op.ID], p.Name)
		}
	}
	return d
}

func (d apiDoc) variants(s *schema) []*schema {
	if s == nil {
		return nil
	}
	if s.Ref != "" {
		return d.variants(d.schemas[strings.TrimPrefix(s.Ref, "#/components/schemas/")])
	}
	if union := slices.Concat(s.OneOf, s.AnyOf); len(union) > 0 {
		var out []*schema
		for _, u := range union {
			out = append(out, d.variants(u)...)
		}
		return out
	}
	if s.Type == "null" {
		return nil
	}
	return []*schema{s}
}

func (d apiDoc) at(s *schema, path string) []*schema {
	found := d.variants(s)
	for _, step := range strings.Split(path, ".") {
		name, each := strings.CutSuffix(step, "[]")
		var next []*schema
		for _, f := range found {
			for _, v := range d.variants(f.Properties[name]) {
				if each {
					next = append(next, d.variants(v.Items)...)
				} else {
					next = append(next, v)
				}
			}
		}
		found = next
	}
	return found
}

func isType(s *schema, name string) bool {
	if list, ok := s.Type.([]any); ok {
		return slices.Contains(list, any(name))
	}
	return s.Type == name
}

func kindOf(s *schema) string {
	if k := s.Properties["kind"]; k != nil && len(k.Enum) == 1 {
		return k.Enum[0].(string)
	}
	return ""
}

var blankFor = map[string]map[string][]string{
	"list_never_hit": {"method": {"OUTCOMES", "CONDITION"}, "branch": {"NOTES"}},
	"list_stale_hit": {"method": {"OUTCOMES", "CONDITION"}, "branch": {"NOTES"}},
	"list_removed": {
		"class": {"TEMPLATE KIND", "DESCRIPTOR"}, "method": {"TEMPLATE KIND"},
		"endpoint": {"DESCRIPTOR"}, "dependency": {"TEMPLATE KIND", "DESCRIPTOR"},
	},
	"list_graph_roots": {"endpoint": {"DESCRIPTOR"}, "method": {"TEMPLATE KIND"}},
}

func TestEveryOperationHasAViewAndEveryViewAnOperation(t *testing.T) {
	d := loadDoc(t)
	for id := range d.params {
		if _, ok := views[id]; !ok {
			t.Errorf("%s has no view", id)
		}
	}
	for id := range views {
		if _, ok := d.params[id]; !ok {
			t.Errorf("the view %s has no operation", id)
		}
	}
}

func TestViewsNameOnlyFieldsOfTheContract(t *testing.T) {
	d := loadDoc(t)
	for id, v := range views {
		body := d.responses[id]
		for _, p := range v.pairs {
			for _, path := range p.paths {
				if len(d.at(body, path)) == 0 {
					t.Errorf("%s: the response has no field %s", id, path)
				}
			}
		}
		for _, s := range v.sections {
			if !slices.ContainsFunc(d.at(body, s.field), func(f *schema) bool { return isType(f, "array") }) {
				t.Errorf("%s: the response has no array %s", id, s.field)
			}
			rows := d.at(body, s.field+"[]")
			for _, c := range s.columns {
				for _, path := range c.paths {
					if !slices.ContainsFunc(rows, func(r *schema) bool { return len(d.at(r, path)) > 0 }) {
						t.Errorf("%s: no row of %s has the field %s", id, s.field, path)
					}
				}
			}
			for _, r := range rows {
				var blank []string
				for _, c := range s.columns {
					if !slices.ContainsFunc(c.paths, func(path string) bool { return len(d.at(r, path)) > 0 }) {
						blank = append(blank, c.header)
					}
				}
				if want := blankFor[id][kindOf(r)]; !slices.Equal(blank, want) {
					t.Errorf("%s: a row of %s with kind %q has nothing for %v, want %v", id, s.field, kindOf(r), blank, want)
				}
			}
		}
	}
	for id := range blankFor {
		if rows := d.at(d.responses[id], views[id].sections[0].field+"[]"); len(rows) < 2 {
			t.Errorf("%s: the test sees %d row variants, want at least 2", id, len(rows))
		}
	}
}

const (
	namesTheCode   = "names the code again, as a compiler or a generic signature does; CLASS, METHOD, DESCRIPTOR and LOCATION identify it"
	identifiesOnly = "an index or a key that identifies the outcome or the condition; no claim rests on it"
	lineRanges     = "the lines an outcome guards; the finding is the outcome, which the table names"
	judgedAlready  = "how many instances the server judged the row from; the server marks a row they are no evidence for"
	otherDates     = "a date no claim rests on; the table shows the date the finding is about"
	repeatsAsOf    = "says how the answer was read; the footer gives the time it is from"
	repeatsRequest = "repeats a flag of the request, or the default that the help prints"
	itsEndpoints   = "the endpoints of the method, which list-endpoints judges"
	labelOnly      = "a label for the field that the table shows"
	noOutcomeShown = "the table makes no statement about a branch outcome"
	otherCluster   = "names a cluster that list-unreached-clusters shows with its qualifiers"
	judgedCode     = "how much code the findings were judged from; get-report shows it"
	noHitsShown    = "the table makes no statement about whether the caller or the callee ran"
)

var notShownAnywhere = map[string]string{
	"created_in": namesTheCode, "lambda_body": namesTheCode, "captured_count": namesTheCode, "body_kind": namesTheCode,
	"source_name": namesTheCode, "kotlin_kind": namesTheCode, "class_source_file": namesTheCode, "lambda_interface": namesTheCode,
	"body_interface": namesTheCode, "creation_ordinal": namesTheCode, "parameter_names": namesTheCode, "generic_signature": namesTheCode,
	"extension_receiver": namesTheCode, "go_kind": namesTheCode, "go_package": namesTheCode, "go_name": namesTheCode, "go_signature": namesTheCode,
	"template_kind_label": labelOnly, "from_snapshot": repeatsAsOf, "instances_known": judgedAlready,
}

func with(maps ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

var (
	siteNotShown = map[string]string{
		"rows[].branch_index": identifiesOnly, "rows[].branch_key": identifiesOnly, "rows[].site_key": identifiesOnly, "rows[].guard": identifiesOnly,
		"rows[].routes": itsEndpoints, "rows[].outcomes[].branch_index": identifiesOnly, "rows[].outcomes[].branch_key": identifiesOnly,
		"rows[].outcomes[].first_hit_at": otherDates, "rows[].outcomes[].guarded_lines": lineRanges, "rows[].outcomes[].partly_guarded_lines": lineRanges,
	}
	edgeNotShown = map[string]string{
		"edges[].captured_count": namesTheCode, "edges[].guard": "the outcome that leads to the call; the call exists either way",
		"edges[].declared_owner": "the class that the caller's code names; the callee is the method the server resolved",
		"edges[].caller.line":    "the table identifies the caller by its descriptor", "edges[].caller.source_file": "the table identifies the caller by its descriptor",
		"edges[].callee.line": "the table identifies the callee by its descriptor", "edges[].callee.source_file": "the table identifies the callee by its descriptor",
		"edges[].caller.hits_total": noHitsShown, "edges[].caller.never_loaded": noHitsShown, "edges[].caller.generated_by": noHitsShown,
		"edges[].caller.unread_shape": noHitsShown, "edges[].caller.counts_behind": noHitsShown, "edges[].caller.without_evidence": noHitsShown, "edges[].caller.recorded_hit": noHitsShown,
		"edges[].callee.hits_total": noHitsShown, "edges[].callee.never_loaded": noHitsShown, "edges[].callee.generated_by": noHitsShown,
		"edges[].callee.unread_shape": noHitsShown, "edges[].callee.counts_behind": noHitsShown, "edges[].callee.without_evidence": noHitsShown, "edges[].callee.recorded_hit": noHitsShown,
	}
)

func endpointNotShown(at string) map[string]string {
	out := map[string]string{}
	for name, reason := range map[string]string{
		"verbatim_template": "the route as the framework spells it; ROUTE identifies the endpoint", "discovery_source": "STATUS already weighs how the endpoint was found",
		"first_called_at": otherDates, "handler_created_in": namesTheCode, "handler_lambda_body": namesTheCode, "handler_captured_count": namesTheCode,
		"handler_source_file": namesTheCode, "handler_body_kind": namesTheCode, "handler_source_name": namesTheCode, "handler_kotlin_kind": namesTheCode,
		"handler_body_interface": namesTheCode, "handler_go_kind": namesTheCode, "handler_go_package": namesTheCode, "handler_go_name": namesTheCode,
		"handler_go_signature": namesTheCode, "handler_lambda_interface": namesTheCode, "handler_creation_ordinal": namesTheCode, "handler_line": namesTheCode,
		"handler_parameter_names": namesTheCode, "handler_generic_signature": namesTheCode, "handler_extension_receiver": namesTheCode,
	} {
		out[at+name] = reason
	}
	return out
}

var notShown = map[string]map[string]string{
	"whoami": {"agent": "says what kind of key made the request"},
	"list_services": {
		"services[].findings.methods.known": judgedCode, "services[].findings.classes.declared": judgedCode, "services[].findings.classes.loaded": judgedCode,
		"services[].findings.endpoints.known": judgedCode, "services[].findings.dependencies.known": judgedCode,
		"services[].findings.platforms": "the platforms of the runs; every count stands on either",
	},
	"list_instances": {
		"instances[].run_id": "identifies the run that the row is about", "instances[].runs": "how many runs the row stands for", "instances[].first_seen_at": otherDates,
	},
	"get_report": {
		"platforms":                                    "the platforms of the runs; every count stands on either",
		"unread_shapes.agent_versions":                 "the agents that sent the unread shapes, which the report counts",
		"unreached_clusters.largest.root.routes":       itsEndpoints,
		"unreached_clusters.largest.root.reached_from": "list-method-call-edges shows the callers",
		"unreached_clusters.largest.root.site":         otherCluster,
	},
	"list_never_hit": with(siteNotShown, map[string]string{
		"rows[].outcomes[].hits_total": "an outcome on this list has no hit", "rows[].outcomes[].last_hit_at": "an outcome on this list has no hit",
	}),
	"list_stale_hit": with(siteNotShown, map[string]string{"rows[].first_hit_at": otherDates, "days": repeatsRequest}),
	"list_probes": {
		"probes[].branch_index": identifiesOnly, "probes[].branch_key": identifiesOnly, "probes[].site_index": identifiesOnly, "probes[].site_key": identifiesOnly,
		"probes[].guard": identifiesOnly, "probes[].guarded_lines": lineRanges, "probes[].partly_guarded_lines": lineRanges,
		"probes[].routes": itsEndpoints, "probes[].first_hit_at": otherDates, "probes[].target_class_name": "the class that a Scala default belongs to; the row names the parameter",
	},
	"list_classes": {
		"classes[].methods.hit":  "METHODS less METHODS NEVER HIT and the counts in NOTES",
		"classes[].branch_sites": "the table counts no conditions; list-never-hit lists them", "classes[].routed": itsEndpoints,
	},
	"list_never_loaded":         {},
	"list_never_initialized":    {"classes[].instances_loading": judgedAlready},
	"list_never_instantiated":   {"classes[].instances_loading": judgedAlready},
	"list_failed_to_load":       {"classes[].failing_for_days": "the days between the two dates shown"},
	"list_failed_to_initialize": {"classes[].failing_for_days": "the days between the two dates shown"},
	"list_unclassified":         {"classes[].platform": "Otherlode claims nothing about these classes on either platform"},
	"list_removed": {
		"rows[].line": "NAME and DESCRIPTOR identify the method", "rows[].source_file": "NAME identifies the class or method", "rows[].identities": "the versions that were removed; NAME identifies the library",
	},
	"list_endpoints": with(endpointNotShown("endpoints[]."), map[string]string{"days": repeatsRequest}),
	"list_optional_parameters": {
		"optional_parameters[].first_omitted_at": otherDates, "optional_parameters[].last_omitted_at": otherDates,
	},
	"list_unreached_clusters": {
		"clusters[].root.hits_total": "ROOT KIND says whether the root ran", "clusters[].root.routes": itsEndpoints,
		"clusters[].root.reached_from": "the call-edge commands show the callers, and ROOT KIND says that one ran",
		"clusters[].root.site.kind":    "always branch", "clusters[].root.site.class_name": "the class of the root", "clusters[].root.site.method_name": "the method of the root",
		"clusters[].root.site.method_descriptor": "the method of the root", "clusters[].root.site.site_key": identifiesOnly, "clusters[].root.site.guard": identifiesOnly, "clusters[].root.site.routes": itsEndpoints,
		"clusters[].root.site.outcomes[].branch_index": identifiesOnly, "clusters[].root.site.outcomes[].branch_key": identifiesOnly, "clusters[].root.site.outcomes[].hits_total": "ROOT KIND says the outcome was never taken",
		"clusters[].root.site.outcomes[].first_known_at": otherDates, "clusters[].root.site.outcomes[].first_hit_at": otherDates, "clusters[].root.site.outcomes[].last_hit_at": otherDates,
		"clusters[].root.site.outcomes[].guarded_lines": lineRanges, "clusters[].root.site.outcomes[].partly_guarded_lines": lineRanges,
		"clusters[].whole_classes": "METHODS counts them; the server puts a method there only when it judged it never hit", "clusters[].members": "METHODS counts them; the server puts a method there only when it judged it never hit",
		"clusters[].test_callers": "NOTES counts them",
	},
	"list_call_edges": edgeNotShown, "list_class_call_edges": edgeNotShown, "list_method_call_edges": edgeNotShown,
	"list_graph_roots": {
		"roots[].handler": "list-endpoints names the handler", "roots[].cluster_under": "says only that the root leads to a cluster", "roots[].hits_total": "STATUS already weighs the hits",
		"roots[].recorded_hit": "STATUS already weighs the hits", "roots[].last_hit_at": "STATUS already weighs the hits", "days": repeatsRequest,
	},
	"get_graph_closure": with(endpointNotShown("endpoints[]."), map[string]string{
		"methods[].entry": "says that the method is a root", "methods[].cluster": otherCluster, "methods[].roots_cluster": otherCluster, "methods[].outcome_clusters": otherCluster,
		"methods[].outcomes": noOutcomeShown, "methods[].naming": namesTheCode,
		"methods[].probe.kind": "always method", "methods[].probe.class_name": "the method of the row", "methods[].probe.method_name": "the method of the row", "methods[].probe.method_descriptor": "the method of the row",
		"methods[].probe.branch_index": noOutcomeShown, "methods[].probe.branch_key": noOutcomeShown, "methods[].probe.site_index": noOutcomeShown, "methods[].probe.site_key": noOutcomeShown,
		"methods[].probe.condition": noOutcomeShown, "methods[].probe.guard": noOutcomeShown, "methods[].probe.role": noOutcomeShown, "methods[].probe.case_key": noOutcomeShown,
		"methods[].probe.case_label": noOutcomeShown, "methods[].probe.guarded_lines": noOutcomeShown, "methods[].probe.partly_guarded_lines": noOutcomeShown,
		"methods[].probe.routine": noOutcomeShown, "methods[].probe.claim_withheld": noOutcomeShown,
		"methods[].probe.parameter_index": "set on an optional parameter only", "methods[].probe.parameter_name": "set on an optional parameter only",
		"methods[].probe.overridable": "set on an optional parameter only", "methods[].probe.target_class_name": "set on an optional parameter only", "methods[].probe.routes": itsEndpoints,
		"methods[].probe.line": "list-probes gives the line", "methods[].probe.source_file": "list-probes gives the file", "methods[].probe.first_known_at": "list-probes gives the dates", "methods[].probe.first_hit_at": "list-probes gives the dates", "methods[].probe.last_hit_at": "STATUS already weighs the last hit",
		"methods[].node.class_name": "the method of the row", "methods[].node.method_name": "the method of the row", "methods[].node.method_descriptor": "the method of the row",
		"methods[].node.line": "list-probes gives the line", "methods[].node.source_file": "list-probes gives the file", "methods[].node.hits_total": "STATUS already weighs the hits",
		"methods[].node.never_loaded": "STATUS says never-loaded",
		"classes[].naming":            namesTheCode, "classes[].initialiser_hits": "how often the static initialiser ran; FINDING says when it never did", "classes[].initialiser_ran": "FINDING says when the static initialiser never ran",
		"classes[].cluster": otherCluster, "classes[].roots_cluster": otherCluster,
		"edges[].from.kind": "FROM is a route, a method or a class name", "edges[].to.kind": "TO is a route, a method or a class name",
		"edges[].shown": "says what the web app draws", "days": repeatsRequest, "budget": repeatsRequest,
	}),
	"list_dependencies": {
		"dependencies[].identities[].group_id": "DEPENDENCY names it", "dependencies[].identities[].artifact_id": "DEPENDENCY names it",
		"dependencies[].class_count": "how many classes the jar holds; STATUS says when it holds none", "dependencies[].discovery_sources": "how the agent found the library; STATUS already weighs it",
		"dependencies[].first_loaded_at": otherDates, "dependencies[].sites": "the references behind STATUS, which already weighs them", "dependencies[].sites_total": "the references behind STATUS, which already weighs them",
		"dependencies[].sbom": "what the build lists; it does not say whether the library is used",
	},
	"list_absent_references": {
		"absent_references[].sites[].failed_since": "a date of a failure that NOTES names", "absent_references[].sites[].line": "the class, method and descriptor identify the site", "absent_references[].sites[].source_file": "the class, method and descriptor identify the site",
	},
}

var readByMissingAndTheFooter = map[string][]string{
	"get_graph_closure":      {"roots", "roots_total", "methods_total", "cut", "as_of"},
	"list_dependencies":      {"total", "capped_hidden", "listing_complete", "instances_awaiting_listing", "watched_since", "as_of"},
	"list_absent_references": {"total", "listing_complete", "instances_awaiting_listing", "as_of"},
	"list_graph_roots":       {"total", "roots_total", "as_of"},
	"list_never_hit":         {"total", "capped_hidden", "watched_since", "as_of"},
	"list_stale_hit":         {"total", "capped_hidden", "watched_since", "as_of"},
	"list_endpoints":         {"total", "capped_hidden", "watched_since", "as_of"},
}

func (d apiDoc) fields(s *schema, prefix string, visit func(path string, array bool) bool) {
	for _, v := range d.variants(s) {
		for name, p := range v.Properties {
			for _, f := range d.variants(p) {
				array := isType(f, "array")
				if !visit(prefix+name, array) {
					continue
				}
				if array {
					d.fields(f.Items, prefix+name+"[].", visit)
				} else {
					d.fields(f, prefix+name+".", visit)
				}
			}
		}
	}
}

func (d apiDoc) hasFields(s *schema, path string) bool {
	return slices.ContainsFunc(d.at(s, path), func(f *schema) bool {
		return len(f.Properties) > 0 || isType(f, "array") && slices.ContainsFunc(d.variants(f.Items), func(i *schema) bool { return len(i.Properties) > 0 })
	})
}

func TestEveryFieldOfTheContractIsShownOrListedWithAReason(t *testing.T) {
	d := loadDoc(t)
	usedAnywhere := map[string]bool{}
	for id, v := range views {
		shown := map[string]bool{}
		for _, p := range v.pairs {
			for _, path := range p.paths {
				shown[path] = true
			}
		}
		for _, s := range v.sections {
			for _, c := range s.columns {
				for _, path := range c.paths {
					shown[s.field+"[]."+strings.TrimSuffix(path, "[]")] = true
				}
			}
		}
		read := readByMissingAndTheFooter[id]
		if read == nil {
			read = []string{"total", "watched_since", "as_of"}
		}
		read = append(slices.Clone(read), "held_back.counts_behind", "held_back.without_evidence")
		used := map[string]bool{}
		d.fields(d.responses[id], "", func(path string, array bool) bool {
			name := path[strings.LastIndexAny(path, ".")+1:]
			reason, listed := notShown[id][path]
			used[path] = true
			switch {
			case shown[path]:
				if listed {
					t.Errorf("%s: %s is shown and is listed as not shown: %s", id, path, reason)
				}
				return false
			case listed:
				if reason == "" {
					t.Errorf("%s: %s is listed as not shown without a reason", id, path)
				}
				return false
			case slices.Contains(read, path):
				return false
			case notShownAnywhere[name] != "":
				usedAnywhere[name] = true
				return false
			case v.flat && !array:
				return true
			case d.hasFields(d.responses[id], path):
				return true
			}
			t.Errorf("%s: no table shows %s, and the list of fields that are not shown lacks it", id, path)
			return false
		})
		for path := range notShown[id] {
			if !used[path] {
				t.Errorf("%s: the list of fields that are not shown has %s, which the response does not have", id, path)
			}
		}
	}
	for name := range notShownAnywhere {
		if !usedAnywhere[name] {
			t.Errorf("no response has the field %s", name)
		}
	}
}

func TestDateColumnsAreTheContractsDates(t *testing.T) {
	d := loadDoc(t)
	isDate := func(found []*schema) bool {
		return slices.ContainsFunc(found, func(f *schema) bool { return f.Format == "date-time" })
	}
	for id, v := range views {
		for _, s := range v.sections {
			for _, c := range s.columns {
				date := slices.ContainsFunc(c.paths, func(p string) bool { return isDate(d.at(d.responses[id], s.field+"[]."+p)) })
				if date != c.date {
					t.Errorf("%s: %s: a date in the contract %v, in the view %v", id, c.header, date, c.date)
				}
			}
		}
	}
	var walk func(s *schema, name string)
	seen := map[string]bool{}
	walk = func(s *schema, name string) {
		for _, f := range d.variants(s) {
			if name != "" && len(f.Properties) == 0 {
				seen[name] = true
				if date := f.Format == "date-time"; date != isDateName(name) {
					t.Errorf("get_report: %s: a date in the contract %v, by its name %v", name, date, isDateName(name))
				}
			}
			for n, p := range f.Properties {
				walk(p, n)
			}
		}
	}
	walk(d.responses["get_report"], "")
	if !seen["as_of"] || !seen["last_seen_at"] || !seen["never_hit"] {
		t.Errorf("the walk of the report saw %v", seen)
	}
}

func TestMissingRowsAreCheckedWhereverTheContractCountsThem(t *testing.T) {
	d := loadDoc(t)
	for id, v := range views {
		has := func(name string) bool { return len(d.at(d.responses[id], name)) > 0 }
		if has("total") != v.paged {
			t.Errorf("%s: total in the contract %v, paged %v", id, has("total"), v.paged)
		}
		if v.paged && !slices.Contains(d.params[id], "offset") {
			t.Errorf("%s is paged and takes no offset", id)
		}
		if has("capped_hidden") != (v.hidden != noun{}) {
			t.Errorf("%s: capped_hidden in the contract %v, hidden %+v", id, has("capped_hidden"), v.hidden)
		}
	}
}

func TestTheContractHasTheFieldsThatMissingAndTheFooterRead(t *testing.T) {
	d := loadDoc(t)
	for id, names := range readByMissingAndTheFooter {
		for _, name := range names {
			if len(d.at(d.responses[id], name)) == 0 {
				t.Errorf("%s: the response has no field %s", id, name)
			}
		}
	}
}

func TestEveryTableThatNamesAMethodPrintsItsDescriptor(t *testing.T) {
	d := loadDoc(t)
	for id, v := range views {
		for _, s := range v.sections {
			var paths []string
			for _, c := range s.columns {
				paths = append(paths, c.paths...)
			}
			for _, path := range paths {
				prefix, isMethod := strings.CutSuffix(path, "method_name")
				want := prefix + "method_descriptor"
				if path == "handler_method" {
					want, isMethod = "handler_descriptor", true
				}
				if isMethod && !slices.Contains(paths, want) {
					t.Errorf("%s: %s names a method by %s and does not print %s", id, s.field, path, want)
				}
				if isMethod && len(d.at(d.responses[id], s.field+"[]."+want)) == 0 {
					t.Errorf("%s: the response has no %s", id, want)
				}
			}
		}
	}
}

func (d apiDoc) samples(s *schema, flag bool) []any {
	var out []any
	for _, v := range d.variants(s) {
		switch {
		case v.Properties != nil:
			var objects []any
			for name, p := range v.Properties {
				for i, value := range d.samples(p, flag) {
					if i == len(objects) {
						objects = append(objects, map[string]any{})
					}
					objects[i].(map[string]any)[name] = value
				}
			}
			for _, o := range objects[1:] {
				for name, value := range objects[0].(map[string]any) {
					if _, ok := o.(map[string]any)[name]; !ok {
						o.(map[string]any)[name] = value
					}
				}
			}
			out = append(out, objects...)
		case isType(v, "array"):
			out = append(out, any(d.samples(v.Items, flag)))
		case isType(v, "boolean"):
			out = append(out, flag)
		case isType(v, "integer"):
			out = append(out, 7)
		case v.Format == "date-time":
			out = append(out, "2026-12-22T09:30:00Z")
		case len(v.Enum) > 0:
			last := v.Enum[len(v.Enum)-1]
			if last == nil {
				last = v.Enum[len(v.Enum)-2]
			}
			out = append(out, last)
		default:
			out = append(out, "text")
		}
	}
	return out
}

func TestEveryColumnAndNotePrintsForABodyWithEveryField(t *testing.T) {
	d := loadDoc(t)
	for id, v := range views {
		cells := map[string]string{}
		for _, flag := range []bool{true, false} {
			for _, body := range d.samples(d.responses[id], flag) {
				raw, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				if _, ok := Render(id, raw, same); !ok {
					t.Errorf("%s: no table for %s", id, raw)
				}
				p := &printer{redact: same}
				for _, s := range v.sections {
					doc := decode(t, raw)
					rows, _ := doc[s.field].([]any)
					for _, c := range s.columns {
						for _, row := range rows {
							cell, err := p.cell(c, row)
							if err != nil {
								t.Errorf("%s: %s: %v", id, c.header, err)
							}
							if cell != none {
								cells[s.field+" "+c.header] += cell + ", "
							}
						}
					}
				}
			}
		}
		for _, s := range v.sections {
			for _, c := range s.columns {
				got := cells[s.field+" "+c.header]
				if got == "" {
					t.Errorf("%s: %s: %s prints nothing", id, s.field, c.header)
				}
				if !strings.HasSuffix(c.header, "NOTES") {
					continue
				}
				for _, path := range c.paths {
					if name := path[strings.LastIndex(path, ".")+1:]; !slices.Contains([]string{"status", "hits_total", "calls_total", "root_kind", "recorded_hit", "call_recorded"}, name) && !strings.Contains(got, name) {
						t.Errorf("%s: %s: %s has no note for %s: %s", id, s.field, c.header, path, got)
					}
				}
			}
		}
	}
}

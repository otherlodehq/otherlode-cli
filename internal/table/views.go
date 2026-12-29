package table

import (
	"slices"
	"strings"
)

type view struct {
	sections []section
	pairs    []column
	flat     bool
	paged    bool
	hidden   noun
}

type section struct {
	title   string
	field   string
	whenAny bool
	columns []column
}

type column struct {
	header   string
	paths    []string
	cell     func(values []any) (string, error)
	date     bool
	optional bool
	usual    string
}

type noun struct{ one, many string }

var (
	row             = noun{"row", "rows"}
	root            = noun{"root", "roots"}
	methodOrOutcome = noun{"method or outcome", "methods or outcomes"}
)

func field(header string, paths ...string) column {
	return column{header: header, paths: paths, cell: firstOf}
}

func ifAny(c column) column {
	c.optional = true
	return c
}

func date(header, path string) column {
	return column{header: header, paths: []string{path}, cell: firstDate, date: true}
}

func outcomeDate(header, name string) column {
	return column{header: header, paths: []string{name, "outcomes[].in_finding", "outcomes[]." + name}, cell: findingDates, date: true}
}

func list(header, path string) column {
	return column{header: header, paths: []string{path}, cell: listOf}
}

func length(header, path string) column {
	return column{header: header, paths: []string{path}, cell: lengthOf}
}

func location(prefixes ...string) column {
	c := column{header: "LOCATION", cell: firstLocation}
	for _, prefix := range prefixes {
		c.paths = append(c.paths, prefix+"source_file", prefix+"line")
	}
	return c
}

func method(header, prefix string) column {
	return column{header: header, paths: []string{prefix + "class_name", prefix + "method_name"}, cell: classAndMethod}
}

func ref(header, prefix string) column {
	return column{header: header, paths: []string{prefix + "verb", prefix + "route_template", prefix + "class_name", prefix + "method_name"}, cell: reference}
}

func descriptor(header, prefix string) column {
	return field(header, prefix+"method_descriptor")
}

func templateKind(header, prefix string) column {
	return column{header: header, paths: []string{prefix + "template_kind"}, cell: firstOf, optional: true, usual: "path"}
}

func outsideCaller(prefix string) column {
	return ifAny(column{header: "OUTSIDE CALLER", paths: []string{prefix + "outside_caller.kind", prefix + "outside_caller.type_name"}, cell: words})
}

func notes(names ...string) column {
	c := column{header: "NOTES", optional: true, cell: notesOf(names)}
	for _, name := range names {
		c.paths = append(c.paths, strings.TrimPrefix(name, "!"))
	}
	return c
}

func recorded(flag, beside string, saysSo func(any) bool) column {
	note := notesOf([]string{flag[strings.LastIndex(flag, ".")+1:]})
	return column{header: "NOTES", optional: true, paths: []string{beside, flag}, cell: func(values []any) (string, error) {
		if saysSo(values[0]) {
			return "", nil
		}
		return note(values[1:])
	}}
}

func (c column) and(other column) column {
	first, second, n := c.cell, other.cell, len(c.paths)
	c.paths = slices.Concat(c.paths, other.paths)
	c.cell = func(values []any) (string, error) {
		a, err := first(values[:n])
		if err != nil {
			return "", err
		}
		b, err := second(values[n:])
		if a == "" || b == "" {
			return a + b, err
		}
		return a + ", " + b, err
	}
	return c
}

func (c column) under(prefix string) column {
	c.paths = slices.Clone(c.paths)
	for i, path := range c.paths {
		c.paths[i] = prefix + path
	}
	return c
}

func (c column) as(header string) column {
	c.header = header
	return c
}

func (c column) ofFirst(header string) column {
	cell := c.cell
	c.header, c.cell = header, func(values []any) (string, error) {
		first, err := firstEach(values)
		if err != nil {
			return "", err
		}
		return cell(first)
	}
	return c
}

var (
	class       = field("CLASS", "class_name")
	methodName  = field("METHOD", "method_name")
	sourceFile  = field("LOCATION", "source_file")
	inlinedFrom = ifAny(field("INLINED FROM", "inlined_from_class_name"))
	firstKnown  = date("FIRST KNOWN", "first_known_at")
	classMarks  = notes("methods_generated_by", "methods_unread_shape")

	condition      = []string{"condition[].kind", "condition[].text"}
	siteCondition  = column{header: "CONDITION", paths: condition, cell: conditionText}
	siteOutcomes   = column{header: "OUTCOMES", paths: []string{"outcomes[].in_finding", "outcomes[].role", "outcomes[].case_key", "outcomes[].case_label[].kind", "outcomes[].case_label[].text", "outcomes[].routine", "outcomes[].unread_shape", "outcomes[].dates_capped"}, cell: findingOutcomes}
	siteNotes      = notes("dates_capped", "generated_by", "unread_shape")
	probeOutcome   = column{header: "OUTCOME", paths: []string{"role", "case_key", "case_label[].kind", "case_label[].text"}, cell: outcome}
	probeCondition = column{header: "CONDITION OR PARAMETER", paths: append(condition[:2:2], "parameter_name", "parameter_index"), cell: conditionText}
	outcomeHits    = column{header: "HITS", paths: []string{"hits_total", "outcomes[].in_finding", "outcomes[].hits_total"}, cell: findingValues}

	endpointColumns = []column{field("VERB", "verb"), field("STATUS", "status"), field("CALLS", "calls_total"), date("LAST CALLED", "last_called_at"), firstKnown,
		field("FRAMEWORK", "framework"), field("ROUTE", "route_template"), templateKind("TEMPLATE KIND", ""),
		{header: "HANDLER", paths: []string{"handler_class", "handler_method"}, cell: classAndMethod},
		recorded("call_recorded", "calls_total", aboveZero).and(notes("module_disabled", "counts_behind", "!handler_included", "dates_capped")),
		ifAny(field("HANDLER DESCRIPTOR", "handler_descriptor"))}
)

func rows(field string, columns ...column) view {
	return view{sections: []section{{field: field, columns: columns}}, paged: true}
}

func (v view) hiding(n noun) view {
	v.hidden = n
	return v
}

var callEdges = rows("edges", field("KIND", "kind"), method("CALLER", "caller."), method("CALLEE", "callee."), notes("virtual"),
	descriptor("CALLER DESCRIPTOR", "caller."), descriptor("CALLEE DESCRIPTOR", "callee."))

var views = map[string]view{
	"whoami": {pairs: []column{field("tenant", "tenant"), field("user", "user.email"), field("role", "user.role")}},
	"list_services": {sections: []section{
		{field: "services", columns: []column{
			field("NAMESPACE", "namespace"), field("SERVICE", "name"), field("INSTANCES", "instances"),
			date("LAST SEEN", "last_seen_at"), date("WATCHED SINCE", "watched_since"),
			ifAny(field("FINDINGS", "findings.status")),
			ifAny(field("METHODS NEVER HIT", "findings.methods.never_hit")),
			ifAny(field("CONDITIONS WITH NEVER-HIT OUTCOME", "findings.branch_sites.with_never_hit_outcome")),
			ifAny(field("CLASSES NEVER LOADED", "findings.classes.never_loaded")),
			ifAny(field("ENDPOINTS NEVER CALLED", "findings.endpoints.never_called")),
			ifAny(field("DEPENDENCIES UNLOADED", "findings.dependencies.unloaded")),
			ifAny(field("DEPENDENCIES UNREFERENCED", "findings.dependencies.unreferenced")),
			ifAny(field("DEPENDENCIES UNREACHED", "findings.dependencies.unreached")),
			ifAny(field("DEPENDENCIES WITH NO LIVE REFERENCE", "findings.dependencies.no_live_reference")),
			ifAny(date("FINDINGS AS OF", "findings.as_of")),
			ifAny(date("FINDINGS LAST FAILED", "findings.last_failed_at")),
			notes("methods.counts_behind", "branch_sites.counts_behind", "classes.counts_behind", "endpoints.counts_behind", "dependencies.counts_behind",
				"!dependencies.listing_complete", "dependencies.instances_awaiting_listing").under("findings."),
			{header: "ENVIRONMENTS", paths: []string{"watched_since", "environments[].name", "environments[].watched_since"}, cell: environments, date: true},
			ifAny(list("NOT TRACKED ENVIRONMENTS", "not_tracked_environments")),
		}},
		{title: "Not tracked services", field: "not_tracked_services", whenAny: true, columns: []column{
			field("NAMESPACE", "namespace"), field("SERVICE", "name"), field("INSTANCES", "instances"), date("LAST SEEN", "last_seen_at"),
		}},
	}},
	"list_hit_elsewhere": {sections: []section{{field: "services", columns: []column{
		field("NAMESPACE", "namespace"), field("SERVICE", "name"), date("LAST HIT", "last_hit_at"),
	}}}},
	"list_instances": {sections: []section{{field: "instances", columns: []column{
		date("LAST SEEN", "last_seen_at"), field("ENDED CLEANLY", "ended_cleanly"), field("AGENT", "agent_version"),
		field("VERSION", "version"), field("BASELINE", "baseline"), ifAny(date("COUNTS BEHIND SINCE", "counts_behind_since")),
		field("ENVIRONMENT", "environment"), field("INSTANCE", "instance_id"),
		notes("fields_stripped", "unknown_fields", "history_lost", "earlier_run_history_lost", "earlier_run_unsettled", "starting", "!deltas_received", "!dependencies_listed"),
	}}}},
	"get_report": {flat: true, sections: []section{
		{title: "Disabled endpoint modules", field: "disabled_endpoint_modules", whenAny: true, columns: []column{
			field("INSTANCES", "instances"), field("MODULE", "module"), field("KIND", "kind"), field("MEANING", "kind_label"), field("REASON", "reason"),
		}},
		{title: "Framework markers", field: "framework_markers", whenAny: true, columns: []column{
			field("INSTANCES", "instances"), field("FRAMEWORK", "id"), field("KIND", "kind"), field("MEANING", "label"), list("CLASSES", "classes"),
		}},
	}},
	"list_never_hit": rows("rows",
		field("KIND", "kind"), outcomeDate("FIRST KNOWN", "first_known_at"), location(""), class, methodName, siteOutcomes, siteCondition, inlinedFrom, siteNotes, descriptor("DESCRIPTOR", "")).hiding(methodOrOutcome),
	"list_stale_hit": rows("rows",
		field("KIND", "kind"), outcomeDate("LAST HIT", "last_hit_at"), outcomeHits, outcomeDate("FIRST KNOWN", "first_known_at"),
		location(""), class, methodName, siteOutcomes, siteCondition, inlinedFrom, siteNotes, descriptor("DESCRIPTOR", "")).hiding(methodOrOutcome),
	"list_probes": rows("probes",
		field("KIND", "kind"), field("HITS", "hits_total"), date("LAST HIT", "last_hit_at"), firstKnown, location(""), class, methodName, probeOutcome, probeCondition,
		inlinedFrom, outsideCaller(""),
		recorded("recorded_hit", "hits_total", aboveZero).and(notes("claim_withheld", "counts_behind", "without_evidence", "in_never_hit_code", "inline", "overridable", "generated_by", "unread_shape", "routine", "dates_capped")),
		descriptor("DESCRIPTOR", "")),
	"list_classes": rows("classes",
		field("METHODS", "methods.known"), field("METHODS NEVER HIT", "methods.never_hit"), field("FINDING", "finding"), sourceFile, class,
		notes("failed_to_initialize", "methods.counts_behind", "methods.without_evidence", "methods.in_class_findings", "methods.in_never_hit_code", "methods.unjudged_constructors")),
	"list_never_loaded": rows("classes",
		length("METHODS", "methods"), field("INSTANCES DECLARING", "instances_declaring"), sourceFile, class, classMarks),
	"list_never_initialized":  rows("classes", length("METHODS", "methods"), firstKnown, sourceFile, class, classMarks),
	"list_never_instantiated": rows("classes", length("METHODS", "methods"), firstKnown, sourceFile, class, classMarks),
	"list_failed_to_load": rows("classes",
		field("INSTANCES", "instances_naming"), date("FIRST FAILED", "first_failed_at"), date("LAST FAILED", "last_failed_at"), class),
	"list_failed_to_initialize": rows("classes",
		field("INSTANCES", "instances_naming"), date("FIRST FAILED", "first_failed_at"), date("LAST FAILED", "last_failed_at"), class, list("REASONS", "reasons"), ifAny(list("CARRIED FROM", "carried_from"))),
	"list_unclassified": rows("classes", field("BUCKET", "bucket"), class, field("REASON", "reason")),
	"list_removed": rows("rows", field("KIND", "kind"), date("STOPPED", "stopped_at"),
		column{header: "NAME", paths: []string{"verb", "route_template", "class_name", "method_name", "identity_key"}, cell: reference},
		templateKind("TEMPLATE KIND", ""), ifAny(descriptor("DESCRIPTOR", ""))),
	"list_endpoints": rows("endpoints", endpointColumns...).hiding(row),
	"list_optional_parameters": rows("optional_parameters",
		field("OMITTED", "omissions_total"), field("CALLS", "target_hits_total"), firstKnown, location(""), class, methodName, field("PARAMETER", "parameter_name", "parameter_index"),
		notes("overridable", "inline", "generated_by", "unread_shape"), descriptor("DESCRIPTOR", "")),
	"list_unreached_clusters": rows("clusters",
		field("METHODS", "members_total"), field("NEVER-LOADED CLASSES", "never_loaded_classes"), field("ROOT KIND", "root.root_kind"), ifAny(field("ROOT FINDING", "root.finding")),
		location("root.site.", "root."), method("ROOT", "root."), ifAny(siteOutcomes.under("root.site.").as("OUTCOME")), ifAny(siteCondition.under("root.site.")),
		ifAny(inlinedFrom.under("root.site.")), outsideCaller("root."),
		recorded("root.recorded_hit", "root.root_kind", is("untaken_outcome")).and(notes("test_only_unconfirmed", "test_callers_total")).and(notes("never_loaded", "counts_behind", "without_evidence", "generated_by", "unread_shape").under("root.")),
		descriptor("DESCRIPTOR", "root.")),
	"list_call_edges":        callEdges,
	"list_class_call_edges":  callEdges,
	"list_method_call_edges": callEdges,
	"list_graph_roots": rows("roots", field("KIND", "kind"), field("STATUS", "status"), ref("ROOT", ""), templateKind("TEMPLATE KIND", ""),
		ifAny(column{header: "NOTES", paths: []string{"status", "dead", "stale"}, cell: flagsAgainstStatus}), ifAny(descriptor("DESCRIPTOR", ""))),
	"get_graph_closure": {sections: []section{
		{title: "Roots not found", field: "roots_not_found", whenAny: true, columns: []column{field("KIND", "kind"), ref("ROOT", ""), templateKind("TEMPLATE KIND", ""), ifAny(descriptor("DESCRIPTOR", ""))}},
		{title: "Methods", field: "methods", columns: []column{field("STATUS", "status"), class, methodName, inlinedFrom.under("probe."), outsideCaller("probe."),
			recorded("probe.recorded_hit", "status", is("live", "stale")).and(recorded("probe.hits_total", "status", is("live", "stale"))).and(notes("stub")).and(notes("counts_behind", "without_evidence", "in_never_hit_code", "inline", "generated_by", "unread_shape", "dates_capped").under("probe.")).
				and(recorded("node.recorded_hit", "status", is("live", "stale"))).and(notes("counts_behind", "without_evidence", "generated_by", "unread_shape").under("node.")),
			descriptor("DESCRIPTOR", "")}},
		{title: "Endpoints", field: "endpoints", columns: endpointColumns},
		{title: "Classes", field: "classes", columns: []column{field("FINDING", "finding"), class}},
		{title: "Edges", field: "edges", columns: []column{field("KIND", "kind"), ref("FROM", "from."), ref("TO", "to."), templateKind("FROM TEMPLATE KIND", "from."), templateKind("TO TEMPLATE KIND", "to."),
			notes("virtual"), ifAny(descriptor("FROM DESCRIPTOR", "from.")), ifAny(descriptor("TO DESCRIPTOR", "to."))}},
	}},
	"list_dependencies": rows("dependencies",
		field("STATUS", "status"), field("CLASSES LOADED", "loaded_classes_total"), date("LAST LOADED", "last_loaded_at"), firstKnown,
		field("DEPENDENCY", "identity_key"), list("VERSIONS", "identities[].versions[]"), notes("dates_capped")).hiding(row),
	"list_absent_references": rows("absent_references",
		field("REFERENCES", "sites_total"), class, method("", "sites[].").ofFirst("FIRST SITE"),
		ifAny(notes("never_loaded", "counts_behind", "failed_to_load", "failed_to_initialize", "generated").under("sites[].").ofFirst("FIRST SITE NOTES")),
		ifAny(descriptor("", "sites[].").ofFirst("FIRST SITE DESCRIPTOR"))),
}

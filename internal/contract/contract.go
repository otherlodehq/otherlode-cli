// Package contract holds the server's OpenAPI description of its read API.
package contract

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

//go:embed openapi.json
var raw []byte

const namespacedSuffix = "_in_namespace"

// The types a query parameter can have.
const (
	String  = "string"
	Integer = "integer"
	Boolean = "boolean"
	Array   = "array"
)

// Operation is one base GET operation of the contract.
type Operation struct {
	ID            string
	Summary       string
	Description   string
	Path          string // The path template, such as /services/{service}/never-hit.
	NamespacePath string // The path template under a namespace. Empty when Path has no {service}.
	Params        []Param
}

// HasService reports whether the path takes a service.
func (o Operation) HasService() bool { return o.NamespacePath != "" }

// Param is one query parameter. An Array parameter holds strings.
type Param struct {
	Name        string
	Description string
	Type        string
	Required    bool
	Min, Max    *int64
	MaxItems    *int64
	Enum        []string
	Default     *string
}

// Load returns the base operations of the embedded contract, sorted by
// operation ID. It returns an error for a shape it does not know.
func Load() ([]Operation, error) { return parse(raw) }

type document struct {
	Paths map[string]struct {
		Get *struct {
			ID          string     `json:"operationId"`
			Summary     string     `json:"summary"`
			Description string     `json:"description"`
			Parameters  []rawParam `json:"parameters"`
		} `json:"get"`
	} `json:"paths"`
	Components struct {
		Parameters map[string]rawParam `json:"parameters"`
	} `json:"components"`
}

type rawParam struct {
	Ref         string                     `json:"$ref"`
	Name        string                     `json:"name"`
	In          string                     `json:"in"`
	Required    bool                       `json:"required"`
	Description string                     `json:"description"`
	Schema      map[string]json.RawMessage `json:"schema"`
	keys        map[string]json.RawMessage
}

func (rp *rawParam) UnmarshalJSON(b []byte) error {
	type plain rawParam
	if err := json.Unmarshal(b, (*plain)(rp)); err != nil {
		return err
	}
	return json.Unmarshal(b, &rp.keys)
}

func (rp rawParam) checkKeys() error {
	for k, v := range rp.keys {
		switch k {
		case "name", "in", "required", "description", "schema":
		case "style":
			if string(v) != `"form"` {
				return fmt.Errorf("parameter %s has the style %s", rp.Name, v)
			}
		case "explode":
			if string(v) != "true" {
				return fmt.Errorf("parameter %s has explode %s", rp.Name, v)
			}
		default:
			return fmt.Errorf("parameter %s uses the key %q", rp.Name, k)
		}
	}
	return nil
}

var (
	placeholder = regexp.MustCompile(`\{([^}]*)\}`)
	namePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

	schemaKeywords = []string{"type", "minimum", "maximum", "maxItems", "minLength", "enum", "default", "items", "contentMediaType", "contentSchema"}
	itemKeywords   = []string{"type", "contentMediaType", "contentSchema"}
)

func parse(data []byte) ([]Operation, error) {
	var doc document
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("read the contract: %w", err)
	}
	pathOf := map[string]string{}
	for path, item := range doc.Paths {
		if item.Get == nil {
			return nil, fmt.Errorf("the contract has no GET at %s", path)
		}
		pathOf[item.Get.ID] = path
	}
	for id, path := range pathOf {
		if !namePattern.MatchString(id) {
			return nil, fmt.Errorf("the operation ID %q is not lowercase letters, digits and underscores", id)
		}
		if base, ok := strings.CutSuffix(id, namespacedSuffix); ok {
			if pathOf[base] == "" || path != "/namespaces/{namespace}"+pathOf[base] {
				return nil, fmt.Errorf("%s is not %s under /namespaces/{namespace}", id, base)
			}
		}
	}
	ids := make([]string, 0, len(pathOf))
	for id := range pathOf {
		if !strings.HasSuffix(id, namespacedSuffix) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	var ops []Operation
	for _, id := range ids {
		path := pathOf[id]
		get := doc.Paths[path].Get
		for _, m := range placeholder.FindAllStringSubmatch(path, -1) {
			if m[1] != "service" {
				return nil, fmt.Errorf("%s: path %s has the parameter {%s}", id, path, m[1])
			}
		}
		op := Operation{ID: id, Summary: get.Summary, Description: get.Description, Path: path}
		if strings.Contains(path, "{service}") {
			if _, ok := pathOf[id+namespacedSuffix]; !ok {
				return nil, fmt.Errorf("%s has no %s%s", id, id, namespacedSuffix)
			}
			op.NamespacePath = "/namespaces/{namespace}" + path
		}
		for _, rp := range get.Parameters {
			if rp.Ref != "" {
				name := strings.TrimPrefix(rp.Ref, "#/components/parameters/")
				var ok bool
				if rp, ok = doc.Components.Parameters[name]; !ok {
					return nil, fmt.Errorf("%s: unknown parameter %s", id, name)
				}
			}
			if err := rp.checkKeys(); err != nil {
				return nil, fmt.Errorf("%s: %w", id, err)
			}
			switch rp.In {
			case "path":
				continue
			case "query":
			default:
				return nil, fmt.Errorf("%s: parameter %s is in %q", id, rp.Name, rp.In)
			}
			p, err := rp.param()
			if err != nil {
				return nil, fmt.Errorf("%s: %w", id, err)
			}
			op.Params = append(op.Params, p)
		}
		ops = append(ops, op)
	}
	return ops, nil
}

func (rp rawParam) param() (Param, error) {
	if !namePattern.MatchString(rp.Name) {
		return Param{}, fmt.Errorf("the parameter name %q is not lowercase letters, digits and underscores", rp.Name)
	}
	p := Param{Name: rp.Name, Description: rp.Description, Required: rp.Required}
	for k := range rp.Schema {
		if !slices.Contains(schemaKeywords, k) {
			return p, fmt.Errorf("parameter %s uses the schema keyword %q", rp.Name, k)
		}
	}
	if raw, ok := rp.Schema["minLength"]; ok && string(raw) != "1" {
		return p, fmt.Errorf("parameter %s has the minLength %s", rp.Name, raw)
	}
	var items struct {
		Type string `json:"type"`
	}
	if raw, ok := rp.Schema["items"]; ok {
		var keys map[string]json.RawMessage
		if err := json.Unmarshal(raw, &keys); err != nil {
			return p, fmt.Errorf("parameter %s: items: %w", rp.Name, err)
		}
		for k := range keys {
			if !slices.Contains(itemKeywords, k) {
				return p, fmt.Errorf("parameter %s uses the items keyword %q", rp.Name, k)
			}
		}
		_ = json.Unmarshal(raw, &items)
	}
	for key, dst := range map[string]any{"type": &p.Type, "minimum": &p.Min, "maximum": &p.Max, "maxItems": &p.MaxItems, "enum": &p.Enum} {
		if raw, ok := rp.Schema[key]; ok {
			if err := json.Unmarshal(raw, dst); err != nil {
				return p, fmt.Errorf("parameter %s: %s: %w", rp.Name, key, err)
			}
		}
	}
	switch p.Type {
	case String, Integer, Boolean:
	case Array:
		if items.Type != String {
			return p, fmt.Errorf("parameter %s is an array of %q", rp.Name, items.Type)
		}
	default:
		return p, fmt.Errorf("parameter %s has the type %q", rp.Name, p.Type)
	}
	if raw, ok := rp.Schema["default"]; ok {
		if string(raw) == "null" {
			return p, fmt.Errorf("parameter %s has a null default", rp.Name)
		}
		var str string
		if json.Unmarshal(raw, &str) != nil {
			str = string(raw)
		}
		p.Default = &str
	}
	return p, nil
}

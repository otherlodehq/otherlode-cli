package contract

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestVendoredCopyMatchesServerCopy(t *testing.T) {
	path := os.Getenv("OTHERLODE_SERVER_OPENAPI")
	if path == "" {
		t.Skip("OTHERLODE_SERVER_OPENAPI is not set")
	}
	server, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(server, raw) {
		t.Fatalf("internal/contract/openapi.json differs from %s; copy the server's file over it", path)
	}
}

func TestShape(t *testing.T) {
	var doc struct {
		Paths map[string]struct {
			Get struct {
				ID string `json:"operationId"`
			} `json:"get"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	pathOf := map[string]string{}
	for path, item := range doc.Paths {
		if item.Get.ID == "" {
			t.Fatalf("%s has no GET operation", path)
		}
		pathOf[item.Get.ID] = path
	}
	base := 0
	for id, path := range pathOf {
		name, twin := strings.CutSuffix(id, "_in_namespace")
		if !twin {
			base++
			continue
		}
		if got, want := path, "/namespaces/{namespace}"+pathOf[name]; got != want {
			t.Errorf("%s is at %s, want %s", id, got, want)
		}
	}
	if base != 25 {
		t.Errorf("the contract has %d base operations, want 25; update the command list in the tests", base)
	}
	ops, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != base {
		t.Errorf("Load returned %d operations, want %d", len(ops), base)
	}
	for _, op := range ops {
		if op.Path != pathOf[op.ID] {
			t.Errorf("%s: Path = %s, want %s", op.ID, op.Path, pathOf[op.ID])
		}
		if strings.Contains(op.Path, "{service}") {
			if want := "/namespaces/{namespace}" + op.Path; op.NamespacePath != want {
				t.Errorf("%s: NamespacePath = %s, want %s", op.ID, op.NamespacePath, want)
			}
		} else if op.NamespacePath != "" {
			t.Errorf("%s: NamespacePath = %s, want none", op.ID, op.NamespacePath)
		}
	}
}

func TestParseRefusesAShapeItDoesNotKnow(t *testing.T) {
	cases := map[string]string{
		"extra path parameter": `{"paths":{"/a/{id}":{"get":{"operationId":"x"}}}}`,
		"twin at wrong path":   `{"paths":{"/services/{service}/a":{"get":{"operationId":"x"}},"/other/{service}/a":{"get":{"operationId":"x_in_namespace"}}}}`,
		"missing twin":         `{"paths":{"/services/{service}/a":{"get":{"operationId":"x"}}}}`,
		"no GET":               `{"paths":{"/a":{}}}`,
		"header parameter":     `{"paths":{"/a":{"get":{"operationId":"x","parameters":[{"name":"h","in":"header","schema":{"type":"string"}}]}}}}`,
		"unknown type":         `{"paths":{"/a":{"get":{"operationId":"x","parameters":[{"name":"q","in":"query","schema":{"type":"number"}}]}}}}`,
		"unknown reference":    `{"paths":{"/a":{"get":{"operationId":"x","parameters":[{"$ref":"#/components/parameters/Nope"}]}}}}`,
		"not JSON":             `{`,
	}
	for name, in := range cases {
		if _, err := parse([]byte(in)); err == nil {
			t.Errorf("%s: parse accepted %s", name, in)
		}
	}
}

func TestParseReadsParameters(t *testing.T) {
	in := `{"paths":{"/a":{"get":{"operationId":"x","summary":"S","parameters":[
		{"$ref":"#/components/parameters/N"},
		{"name":"v","in":"query","required":true,"description":"D","schema":{"type":"array","maxItems":3,"items":{"type":"string"}}}]}}},
		"components":{"parameters":{"N":{"name":"n","in":"query","schema":{"type":"integer","minimum":1,"maximum":9,"default":4}}}}}`
	ops, err := parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 || len(ops[0].Params) != 2 {
		t.Fatalf("ops = %+v", ops)
	}
	n, v := ops[0].Params[0], ops[0].Params[1]
	if n.Name != "n" || n.Type != Integer || *n.Min != 1 || *n.Max != 9 || n.Default == nil || *n.Default != "4" {
		t.Errorf("n = %+v", n)
	}
	if v.Name != "v" || v.Type != Array || !v.Required || *v.MaxItems != 3 || v.Description != "D" {
		t.Errorf("v = %+v", v)
	}
}

func opWithParam(param string) string {
	return `{"paths":{"/a":{"get":{"operationId":"x","parameters":[` + param + `]}}}}`
}

func TestParseRefusesSchemaKeywordsItDoesNotHandle(t *testing.T) {
	for _, kw := range []string{`"pattern":"^a"`, `"format":"uri"`, `"minLength":1`, `"maxLength":9`,
		`"exclusiveMinimum":0`, `"nullable":true`, `"oneOf":[{"type":"string"}]`, `"$ref":"#/x"`, `"not":{}`, `"const":"a"`} {
		in := opWithParam(`{"name":"q","in":"query","schema":{"type":"string",` + kw + `}}`)
		if _, err := parse([]byte(in)); err == nil {
			t.Errorf("accepted the schema keyword %s", kw)
		}
	}
	in := opWithParam(`{"name":"q","in":"query","schema":{"type":"array","items":{"type":"string","pattern":"a"}}}`)
	if _, err := parse([]byte(in)); err == nil {
		t.Error("accepted a keyword in items")
	}
}

func TestParseAcceptsTheKeywordsItHandles(t *testing.T) {
	in := opWithParam(`{"name":"q","in":"query","schema":{"type":"array","maxItems":2,"items":{"type":"string","contentMediaType":"application/json","contentSchema":{"type":"object"}}}},
		{"name":"s","in":"query","schema":{"type":"string","enum":["a"],"default":"a","contentMediaType":"application/json","contentSchema":{"type":"object"}}},
		{"name":"i","in":"query","schema":{"type":"integer","minimum":1,"maximum":2,"default":1}}`)
	if _, err := parse([]byte(in)); err != nil {
		t.Fatal(err)
	}
}

func TestParseRefusesANullDefault(t *testing.T) {
	in := opWithParam(`{"name":"q","in":"query","schema":{"type":"string","default":null}}`)
	if _, err := parse([]byte(in)); err == nil {
		t.Error("accepted a null default")
	}
}

func TestParseRefusesBadNames(t *testing.T) {
	for _, id := range []string{"List-x", "1x", "x y", "X", "", "x.y", "é"} {
		in := `{"paths":{"/a":{"get":{"operationId":"` + id + `"}}}}`
		if _, err := parse([]byte(in)); err == nil {
			t.Errorf("accepted the operation ID %q", id)
		}
	}
	for _, name := range []string{"Q", "q-r", "1q", "q r", "", "q.r"} {
		in := opWithParam(`{"name":"` + name + `","in":"query","schema":{"type":"string"}}`)
		if _, err := parse([]byte(in)); err == nil {
			t.Errorf("accepted the parameter name %q", name)
		}
	}
	good := opWithParam(`{"name":"a_b2","in":"query","schema":{"type":"string"}}`)
	if _, err := parse([]byte(good)); err != nil {
		t.Error(err)
	}
}

func TestParseRefusesParameterKeysItDoesNotHandle(t *testing.T) {
	for _, extra := range []string{`"deprecated":true`, `"allowEmptyValue":true`, `"allowReserved":true`, `"example":"x"`,
		`"style":"simple"`, `"style":"deepObject"`, `"explode":false`, `"examples":{}`, `"content":{}`} {
		in := opWithParam(`{"name":"q","in":"query",` + extra + `,"schema":{"type":"string"}}`)
		if _, err := parse([]byte(in)); err == nil {
			t.Errorf("accepted the parameter key %s", extra)
		}
	}
	in := opWithParam(`{"name":"q","in":"query","required":true,"description":"d","style":"form","explode":true,"schema":{"type":"string"}}`)
	if _, err := parse([]byte(in)); err != nil {
		t.Error(err)
	}
}

func TestParseChecksTheKeysOfAReferencedParameter(t *testing.T) {
	in := `{"paths":{"/a":{"get":{"operationId":"x","parameters":[{"$ref":"#/components/parameters/N"}]}}},
		"components":{"parameters":{"N":{"name":"n","in":"query","deprecated":true,"schema":{"type":"string"}}}}}`
	if _, err := parse([]byte(in)); err == nil {
		t.Error("accepted a deprecated referenced parameter")
	}
}

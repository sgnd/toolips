package cli

import (
	"sort"
	"strings"
	"testing"
)

// The commands that became stable in v1.3.0 keep the names and JSON types of
// their data fields until v2.0.0 (README, section "Stability"). Each case
// lists every field of data, from the struct tags, and its JSON type; a
// field added, renamed, removed or retyped fails here. The data commands
// also echo their inputs under "data" (the type word of the command).
func TestStableDataFields(t *testing.T) {
	jsonFile := writeFile(t, "a.json", `{"a":1}`)
	yamlFile := writeFile(t, "a.yaml", "a: 1\n")
	csvFile := writeFile(t, "a.csv", "a,b\n1,2\n")
	cases := []struct {
		args []string
		want map[string]string
	}{
		{[]string{"text", "encode", "foobar"}, map[string]string{"encoding": "string", "bytes": "number", "text": "string"}},
		{[]string{"text", "decode", "Zm9vYmFy"}, map[string]string{"encoding": "string", "bytes": "number", "text": "string"}},
		{[]string{"text", "hash", "abc"}, map[string]string{"algo": "string", "hmac": "bool", "sum": "string"}},
		{[]string{"security", "uuid", "create"}, map[string]string{"version": "number", "uuids": "array"}},
		{[]string{"security", "secret", "create"}, map[string]string{"bytes": "number", "encoding": "string", "secrets": "array"}},
		{[]string{"data", "json", "format", jsonFile}, map[string]string{"data": "array", "format": "string", "bytes": "number", "text": "string"}},
		{[]string{"data", "json", "check", jsonFile}, map[string]string{"data": "array", "format": "string", "valid": "bool", "bytes": "number"}},
		{[]string{"data", "json", "convert", jsonFile, "--format", "yaml"}, map[string]string{"data": "array", "from": "string", "format": "string", "bytes": "number", "text": "string"}},
		{[]string{"data", "yaml", "convert", yamlFile, "--format", "json"}, map[string]string{"data": "array", "from": "string", "format": "string", "bytes": "number", "text": "string"}},
		{[]string{"data", "csv", "convert", csvFile, "--format", "json"}, map[string]string{"data": "array", "from": "string", "format": "string", "bytes": "number", "text": "string"}},
	}
	for _, c := range cases {
		name := strings.Join(c.args[:3], " ")
		code, env := runFailure(t, append(c.args, "-o", "json"))
		data, ok := env["data"].(map[string]any)
		if code != 0 || !ok {
			t.Errorf("%s: exit %d, data %v", name, code, env["data"])
			continue
		}
		got := map[string]string{}
		for k, v := range data {
			got[k] = jsonType(v)
		}
		if a, b := fieldList(got), fieldList(c.want); a != b {
			t.Errorf("%s: data fields\n got %s\nwant %s", name, a, b)
		}
	}
}

func jsonType(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "bool"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	case nil:
		return "null"
	}
	return "unknown"
}

func fieldList(m map[string]string) string {
	var s []string
	for k, v := range m {
		s = append(s, k+":"+v)
	}
	sort.Strings(s)
	return strings.Join(s, " ")
}

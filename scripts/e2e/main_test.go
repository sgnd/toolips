package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The check passes only one JSON object whose ok and error code are the ones
// asked for, so a wrong answer of toolips fails the end to end run.
func TestCheckResult(t *testing.T) {
	cases := []struct {
		name, in, ok, code string
		pass               bool
	}{
		{"success", `{"ok":true,"command":"version"}`, "true", "-", true},
		{"refusal", `{"ok":false,"command":"image.resize","error":{"code":"USAGE"}}`, "false", "USAGE", true},
		{"ok differs", `{"ok":false,"command":"version","error":{"code":"USAGE"}}`, "true", "-", false},
		{"code differs", `{"ok":false,"command":"x","error":{"code":"INPUT_NOT_FOUND"}}`, "false", "USAGE", false},
		{"error expected, none given", `{"ok":false,"command":"x"}`, "false", "USAGE", false},
		{"not JSON", `ok`, "true", "-", false},
		{"empty", ``, "true", "-", false},
		{"two objects", `{"ok":true,"command":"a"}{"ok":true,"command":"b"}`, "true", "-", false},
		{"no ok field", `{"command":"version"}`, "false", "-", false},
		{"no command", `{"ok":true}`, "true", "-", false},
		{"bad OK argument", `{"ok":true,"command":"version"}`, "yes", "-", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := checkResult(strings.NewReader(c.in), c.ok, c.code)
			if (err == nil) != c.pass {
				t.Errorf("pass %v, want %v (err %v)", err == nil, c.pass, err)
			}
		})
	}
}

// missing names every schema command that was not run, and fails then.
func TestMissing(t *testing.T) {
	dir := t.TempDir()
	schema := filepath.Join(dir, "schema.json")
	seen := filepath.Join(dir, "seen.txt")
	write := func(p, s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(schema, `{"ok":true,"data":{"commands":[{"id":"list"},{"id":"image.resize"}]}}`)
	write(seen, "list\nlist\n")
	var out strings.Builder
	if err := missing(schema, seen, &out); err == nil || out.String() != "image.resize\n" {
		t.Errorf("one missing: err %v, printed %q", err, out.String())
	}
	write(seen, "image.resize\nlist\n")
	out.Reset()
	if err := missing(schema, seen, &out); err != nil || out.String() != "" {
		t.Errorf("none missing: err %v, printed %q", err, out.String())
	}
	write(schema, `{"ok":true,"data":{"commands":[]}}`)
	if err := missing(schema, seen, &out); err == nil {
		t.Error("an empty schema passed")
	}
}

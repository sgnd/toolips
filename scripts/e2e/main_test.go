package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// silent prints a TCP and a UDP address that take a connection and a
// packet and answer nothing.
func TestSilent(t *testing.T) {
	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- silent(2*time.Second, w); w.Close() }()
	var tcp, udp string
	if _, err := fmt.Fscan(r, &tcp, &udp); err != nil {
		t.Fatal(err)
	}
	c, err := net.DialTimeout("tcp", tcp, time.Second)
	if err != nil {
		t.Fatalf("tcp %s: %v", tcp, err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if n, err := c.Read(make([]byte, 1)); n != 0 || err == nil {
		t.Errorf("tcp answered: %d bytes, %v", n, err)
	}
	u, err := net.Dial("udp", udp)
	if err != nil {
		t.Fatalf("udp %s: %v", udp, err)
	}
	defer u.Close()
	_, _ = u.Write([]byte("question"))
	_ = u.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if n, err := u.Read(make([]byte, 1)); n != 0 || err == nil {
		t.Errorf("udp answered: %d bytes, %v", n, err)
	}
	go io.Copy(io.Discard, r)
	if err := <-done; err != nil {
		t.Error(err)
	}
}

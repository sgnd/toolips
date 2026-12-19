package out

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPrintJSON(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{Format: "json", Pretty: true, Version: "test", Start: time.Now(), W: &buf}
	p.Print("version", map[string]string{"version": "test"}, nil)
	var env Envelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if !env.OK || env.Command != "version" || env.Meta.Contract != Contract {
		t.Fatalf("bad envelope: %+v", env)
	}
}

func TestFailUsage(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{Format: "json", Version: "test", Start: time.Now(), W: &buf}
	code := p.Fail("pdf.merge", Usage("need at least two files"))
	if code != ExitInvalid {
		t.Fatalf("exit=%d", code)
	}
	var env Envelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.OK || env.Error == nil || env.Error.Code != "USAGE" {
		t.Fatalf("bad fail: %+v", env)
	}
}

func TestPrintText(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{Format: "text", Version: "test", Start: time.Now(), W: &buf}
	p.Print("list", textResult{s: "pdf\nimage\n"}, nil)
	if !strings.Contains(buf.String(), "pdf") {
		t.Fatalf("got %q", buf.String())
	}
}

type textResult struct{ s string }

func (t textResult) Text() string { return t.s }

type texter struct{ s string }

func (t texter) Text() string { return t.s }

func TestPrintTextCases(t *testing.T) {
	cases := []struct {
		name string
		data any
		want string
	}{
		{"texter adds newline", texter{"hi"}, "hi\n"},
		{"texter keeps newline", texter{"hi\n"}, "hi\n"},
		{"plain data as JSON", map[string]int{"n": 1}, "{\n  \"n\": 1\n}\n"},
		{"nil prints nothing", nil, ""},
	}
	for _, c := range cases {
		var buf bytes.Buffer
		p := &Printer{Format: "text", W: &buf, Start: time.Now(), DryRun: true}
		p.Print("x", c.data, nil)
		if buf.String() != c.want {
			t.Errorf("%s: got %q, want %q", c.name, buf.String(), c.want)
		}
	}
}

func TestFailTextAndDefaults(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{Format: "text", W: &buf, Start: time.Now()}
	if code := p.Fail("x", errors.New("boom")); code != ExitFailed {
		t.Fatalf("exit %d", code)
	}
	if buf.Len() != 0 {
		t.Fatalf("text errors go to stderr, stdout got %q", buf.String())
	}
	p.Print("x", texter{"partial"}, E(CodeHostUnreachable, "", "down"))

	for _, exit := range []int{ExitFailed, ExitInvalid, ExitNotFound, ExitUnreachable, ExitRequired, ExitExists} {
		if defaultHint(exit) == "" {
			t.Errorf("no default hint for exit %d", exit)
		}
	}
	e := E(CodeWriteFailed, "", "msg").WithHint("do this")
	if e.Hint != "do this" || !strings.Contains(e.Error(), "WRITE_FAILED: msg") {
		t.Errorf("got %+v / %q", e, e.Error())
	}
	p.DryRun = true
	p.Reset()
	if p.DryRun {
		t.Error("Reset kept DryRun")
	}
}

func TestSafeText(t *testing.T) {
	cases := map[string]string{
		"plain":       "plain",
		"tab\tnl\n":   "tab\tnl\n",
		"cr\rover":    `cr\x0dover`,
		"esc\x1b[31m": `esc\x1b[31m`,
		"c1\u009bx":   `c1\x9bx`,
		"del\x7f":     `del\x7f`,
		"unicode é 漢": "unicode é 漢",
	}
	for in, want := range cases {
		if got := SafeText(in); got != want {
			t.Errorf("SafeText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWouldNeedIsOnceAndReset(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{Format: "json", W: &buf, Start: time.Now(), DryRun: true}
	p.Need("--yes")
	p.Need("--yes")
	p.Print("x", map[string]int{"n": 1}, nil)
	var env Envelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Meta.WouldNeed) != 1 || env.Meta.Contract != 2 {
		t.Errorf("meta = %+v", env.Meta)
	}
	p.Reset()
	if p.WouldNeed != nil {
		t.Error("Reset kept WouldNeed")
	}
}

// controlBytes lists the control characters a terminal acts on that are left
// in s: every one of 0x00 to 0x1f but tab and newline, 0x7f, and the C1
// controls 0x80 to 0x9f written as the two bytes UTF-8 gives them.
func controlBytes(s string) []string {
	var found []string
	for _, r := range s {
		if (r < 0x20 && r != '\t' && r != '\n') || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			found = append(found, string(r))
		}
	}
	return found
}

const hostile = "a\x1b]0;TITLE\x07b\x1b[2Jc\rd\u009be\x7ff"

// A message or a hint can carry text from a file or the network. On a
// terminal it never acts as a control sequence, in any command.
func TestFailTextEscapesControlCharacters(t *testing.T) {
	var stdout, stderr bytes.Buffer
	p := &Printer{Format: "text", Version: "test", Start: time.Now(), W: &stdout, Err: &stderr}
	e := E(CodeUsage, "hint "+hostile, "message "+hostile)
	e.Code = "CODE" + hostile
	if code := p.Fail("x", e); code != ExitInvalid {
		t.Fatalf("exit %d", code)
	}
	if c := controlBytes(stderr.String()); len(c) != 0 {
		t.Errorf("stderr carries control characters %q: %q", c, stderr.String())
	}
	for _, want := range []string{`message a\x1b]0;TITLE\x07b`, `hint a\x1b]0;TITLE\x07b`, `\x9b`, `\x7f`} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr %q does not show %q as text", stderr.String(), want)
		}
	}
	if stdout.Len() != 0 {
		t.Errorf("an error wrote to standard output: %q", stdout.String())
	}
}

func TestPrintTextEscapesControlCharacters(t *testing.T) {
	var stdout, stderr bytes.Buffer
	p := &Printer{Format: "text", Version: "test", Start: time.Now(), W: &stdout, Err: &stderr}
	p.Print("x", textResult{s: "name " + hostile + "\nsecond\tline\n"}, nil)
	if c := controlBytes(stdout.String()); len(c) != 0 {
		t.Errorf("a result carries control characters %q: %q", c, stdout.String())
	}
	if !strings.Contains(stdout.String(), "\nsecond\tline\n") {
		t.Errorf("newline and tab must stay: %q", stdout.String())
	}
	// A result with no text of its own is shown as indented JSON.
	stdout.Reset()
	p.Print("x", map[string]string{"name": hostile}, nil)
	if c := controlBytes(stdout.String()); len(c) != 0 {
		t.Errorf("a data result carries control characters %q: %q", c, stdout.String())
	}
	// A soft error beside data is printed as an error is.
	stderr.Reset()
	p.Print("x", textResult{s: "ok\n"}, E(CodeHashMismatch, "", "message "+hostile))
	if c := controlBytes(stderr.String()); len(c) != 0 {
		t.Errorf("a soft error carries control characters %q: %q", c, stderr.String())
	}
}

// JSON is for programs, but a person can ask for it on a terminal: the C1
// controls and DEL, which encoding/json leaves as they are, are escaped too.
// The value that a program decodes is the same.
func TestPrintJSONEscapesControlCharacters(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{Format: "json", Version: "test", Start: time.Now(), W: &buf}
	p.Print("x", map[string]string{"name": hostile}, nil)
	if c := controlBytes(buf.String()); len(c) != 0 {
		t.Errorf("JSON carries control characters %q: %q", c, buf.String())
	}
	var env struct{ Data map[string]string }
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("not JSON any more: %v: %q", err, buf.String())
	}
	if env.Data["name"] != hostile {
		t.Errorf("decoded %q, want %q", env.Data["name"], hostile)
	}
	// Text that is not control characters is not touched: é is C3 A9, ¢ is C2 A2.
	buf.Reset()
	p.Print("x", map[string]string{"name": "é¢ ü 日本"}, nil)
	var plain struct{ Data map[string]string }
	if err := json.Unmarshal(buf.Bytes(), &plain); err != nil || plain.Data["name"] != "é¢ ü 日本" {
		t.Errorf("plain text changed: %q, %v", plain.Data["name"], err)
	}
}

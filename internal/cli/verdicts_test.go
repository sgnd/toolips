package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/toolips/internal/out"
)

// The tests here hold the rule that a command never answers ok, valid or
// exit 0 on a wrong, partial or cut result.

// classicPDF is a one-page PDF with a classic cross-reference table, as
// many PDF writers make it.
func classicPDF(t *testing.T) []byte {
	t.Helper()
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

// cutPDF is classicPDF cut short after its objects, before the
// cross-reference table: no trailer and no %%EOF, as a download that
// stopped leaves it. pdfcpu rebuilds the table and reads it as whole.
func cutPDF(t *testing.T) string {
	t.Helper()
	b := classicPDF(t)
	i := bytes.Index(b, []byte("xref\n"))
	p := filepath.Join(t.TempDir(), "cut.pdf")
	if err := os.WriteFile(p, b[:i], 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// Every command that reads a PDF goes through the one input check, so a cut
// PDF is PDF_INVALID (exit 2) in each, never valid or a result.
func TestCutPDFIsInvalid(t *testing.T) {
	cut := cutPDF(t)
	whole := filepath.Join(t.TempDir(), "whole.pdf")
	if err := os.WriteFile(whole, classicPDF(t), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cases := [][]string{
		{"document", "pdf", "check", cut},
		{"document", "pdf", "show", cut},
		{"document", "pdf", "merge", whole, cut, "--to", filepath.Join(dir, "m.pdf")},
		{"document", "pdf", "merge", whole, cut, "--to", filepath.Join(dir, "dry.pdf"), "--dry-run"},
		{"document", "pdf", "rotate", cut, "--to", filepath.Join(dir, "r.pdf")},
		{"document", "pdf", "compress", cut, "--to", filepath.Join(dir, "c.pdf")},
		{"document", "pdf", "page", "list", cut},
		{"document", "pdf", "image", "list", cut},
	}
	for _, args := range cases {
		code, env := runFailure(t, append(args, "-o", "json"))
		e := errOf(env)
		msg, _ := e["message"].(string)
		if code != out.ExitInvalid || env["ok"] != false || e["code"] != "PDF_INVALID" || !strings.Contains(msg, "cut short") {
			t.Errorf("%v: exit %d, ok %v, error %v; want PDF_INVALID saying cut short", args[:3], code, env["ok"], e)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "m.pdf")); err == nil {
		t.Error("merge wrote its output from a cut PDF")
	}
	// The whole file still passes.
	if code, env := runFailure(t, []string{"document", "pdf", "check", whole, "-o", "json"}); code != 0 {
		t.Errorf("whole PDF: exit %d, %v", code, errOf(env))
	}
}

// Every command with --pages goes through the one range check: a page the
// PDF does not have is USAGE (exit 2), in a dry run too, and nothing is
// written. Before, pdfcpu clipped the range or skipped the page and the
// command answered ok.
func TestPagesPastTheEnd(t *testing.T) {
	src := fivePages(t)
	cases := [][]string{
		{"document", "pdf", "rotate", src, "--pages", "9"},
		{"document", "pdf", "page", "delete", src, "--pages", "5-6"},
		{"document", "pdf", "page", "extract", src, "--pages", "1-7"},
		{"document", "pdf", "page", "move", src, "--pages", "9", "--after", "0"},
		{"document", "pdf", "page", "list", src, "--pages", "9"},
		{"document", "pdf", "image", "list", src, "--pages", "9"},
		{"document", "pdf", "edit", src, "--watermark", "DRAFT", "--pages", "9"},
		{"document", "pdf", "edit", src, "--number", "--pages", "2,9"},
		{"document", "pdf", "resize", src, "--paper", "Letter", "--pages", "9"},
		{"document", "pdf", "crop", src, "--margin", "10", "--pages", "9"},
		{"document", "pdf", "rotate", src, "--pages", "l-5"},
	}
	for _, c := range cases {
		for _, dry := range []bool{false, true} {
			dst := filepath.Join(t.TempDir(), "o.pdf")
			args := append(append([]string{}, c...), "--to", dst, "-o", "json")
			if c[2] == "page" && c[3] == "list" || c[2] == "image" {
				args = append(append([]string{}, c...), "-o", "json")
			}
			if dry {
				args = append(args, "--dry-run")
			}
			code, env := runFailure(t, args)
			e := errOf(env)
			msg, _ := e["message"].(string)
			if code != out.ExitInvalid || e["code"] != "USAGE" || !strings.Contains(msg, "and the PDF has 5 pages") {
				t.Errorf("%v (dry run %t): exit %d, error %v; want USAGE naming the page", c, dry, code, e)
			}
			if _, err := os.Stat(dst); err == nil {
				t.Errorf("%v (dry run %t): wrote %s", c, dry, dst)
			}
		}
	}
	// Pages that are there still work.
	dst := filepath.Join(t.TempDir(), "o.pdf")
	if code, env := runFailure(t, []string{"document", "pdf", "rotate", src, "--pages", "2-5", "--to", dst, "-o", "json"}); code != 0 {
		t.Errorf("--pages 2-5: exit %d, %v", code, errOf(env))
	}
}

// A web site list that --max-pages cut short gives no clean verdict, and
// says how many pages it left out.
func TestWebSiteListPartialHasNoVerdict(t *testing.T) {
	s, _ := webSite(t, false)
	code, text := runText(t, []string{"web", "site", "list", s.URL + "/", "--max-pages", "1"})
	if code != 0 || strings.Contains(text, "no problems found") || !strings.Contains(text, "no verdict") {
		t.Errorf("--max-pages 1: exit %d, text:\n%s", code, text)
	}
	code, env := runFailure(t, []string{"web", "site", "list", s.URL + "/", "--max-pages", "1", "-o", "json"})
	if n, _ := dataOf(env)["not_listed"].(float64); code != 0 || n < 1 {
		t.Errorf("--max-pages 1 json: exit %d, not_listed %v", code, dataOf(env)["not_listed"])
	}
}

// A 0-byte file is not valid CSV: it is how a failed download looks.
func TestEmptyCSVIsNotValid(t *testing.T) {
	empty := writeFile(t, "empty.csv", "")
	code, env := runFailure(t, []string{"data", "csv", "check", empty, "-o", "json"})
	if code != out.ExitInvalid || errOf(env)["code"] != "CSV_INVALID" || dataOf(env)["valid"] != false {
		t.Errorf("exit %d, error %v, data %v", code, errOf(env), dataOf(env))
	}
	code, text := runText(t, []string{"data", "csv", "check", empty})
	if code != out.ExitInvalid || strings.Contains(text, "valid CSV") {
		t.Errorf("text: exit %d, %q", code, text)
	}
}

// runAuto runs a command without -o, its standard output a terminal or
// not, and returns its exit code and what it wrote to stdout and stderr.
func runAuto(t *testing.T, terminal bool, args []string) (int, string, string) {
	t.Helper()
	old, oldTerm := out.P, stdoutIsTerminal
	var so, se bytes.Buffer
	out.P = &out.Printer{Format: "json", Version: Version, Start: time.Now(), W: &so, Err: &se}
	stdoutIsTerminal = func() bool { return terminal }
	defer func() { out.P, stdoutIsTerminal = old, oldTerm }()
	code := executeArgs(args)
	return code, so.String(), se.String()
}

// A usage error that cobra finds before the command runs (a missing
// argument, an unknown flag) follows the auto rule as every answer does:
// text at a terminal, JSON when piped, and -o when given.
func TestUsageErrorFollowsAutoFormat(t *testing.T) {
	for _, args := range [][]string{{"file", "show"}, {"file", "compare", "a.pdf"}, {"file", "show", "--bogus", "x"}} {
		code, so, se := runAuto(t, true, args)
		if code != out.ExitInvalid || strings.Contains(so+se, `"ok":false`) || !strings.Contains(se, "USAGE") {
			t.Errorf("%v at a terminal: exit %d, stdout %q, stderr %q; want text", args, code, so, se)
		}
		code, so, _ = runAuto(t, false, args)
		if code != out.ExitInvalid || !strings.Contains(so, `"ok":false`) {
			t.Errorf("%v piped: exit %d, stdout %q; want JSON", args, code, so)
		}
		code, so, _ = runAuto(t, true, append(args, "-o", "json"))
		if code != out.ExitInvalid || !strings.Contains(so, `"ok":false`) {
			t.Errorf("%v -o json at a terminal: exit %d, stdout %q; want JSON", args, code, so)
		}
	}
}

// A misspelt command name with a flag after it names the misspelt word and
// offers the close one, not "unknown flag".
func TestMisspeltCommandBeforeAFlag(t *testing.T) {
	cases := []struct {
		args       []string
		word, near string
	}{
		{[]string{"documnet", "pdf", "merge", "a.pdf", "b.pdf", "--to", "x.pdf"}, "documnet", "document"},
		{[]string{"document", "pdf", "mrege", "a.pdf", "b.pdf", "--to", "x.pdf"}, "mrege", "merge"},
		{[]string{"-o", "json", "document", "pdf", "mrege", "a.pdf", "--to", "x.pdf"}, "mrege", "merge"},
		// The value of a flag that takes one is not the command word.
		{[]string{"document", "pdf", "--to", "x.pdf", "mrege", "a.pdf"}, "mrege", "merge"},
		{[]string{"document", "pdf", "--pages", "1-2", "--to=y.pdf", "rotat", "a.pdf"}, "rotat", "rotate"},
		{[]string{"document", "pdf", "--dry-run", "mrege", "a.pdf", "--to", "x.pdf"}, "mrege", "merge"},
	}
	for _, c := range cases {
		code, env := runFailure(t, append(c.args, "-o", "json"))
		e := errOf(env)
		msg, _ := e["message"].(string)
		if code != out.ExitInvalid || !strings.Contains(msg, `unknown command "`+c.word+`"`) || e["suggestion"] != c.near {
			t.Errorf("%v: exit %d, error %v; want unknown command %q, suggestion %q", c.args, code, e, c.word, c.near)
		}
	}
	// An unknown flag on a real command is still an unknown flag.
	code, env := runFailure(t, []string{"document", "pdf", "merge", "--bogus", "a.pdf", "b.pdf", "-o", "json"})
	if msg, _ := errOf(env)["message"].(string); code != out.ExitInvalid || !strings.Contains(msg, "unknown flag: --bogus") {
		t.Errorf("--bogus: exit %d, %v", code, errOf(env))
	}
}

// What "file hash FILE > sums" saves when the output is not a terminal (the
// JSON answer) is a list "file check --sum-file" reads.
func TestFileHashSavedThenChecked(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(a, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, so, _ := runAuto(t, false, []string{"file", "hash", a})
	if code != 0 || !strings.HasPrefix(so, "{") {
		t.Fatalf("file hash piped: exit %d, %q", code, so)
	}
	sums := filepath.Join(dir, "sums.txt")
	if err := os.WriteFile(sums, []byte(so), 0o600); err != nil {
		t.Fatal(err)
	}
	code, env := runFailure(t, []string{"file", "check", a, "--sum-file", sums, "-o", "json"})
	if code != 0 || dataOf(env)["ok"] != float64(1) {
		t.Errorf("file check of the saved JSON: exit %d, data %v, error %v", code, dataOf(env), errOf(env))
	}
	// A changed file is still a mismatch.
	if err := os.WriteFile(a, []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _ := runFailure(t, []string{"file", "check", a, "--sum-file", sums, "-o", "json"}); code != out.ExitFailed {
		t.Errorf("changed file: exit %d, want %d", code, out.ExitFailed)
	}
}

// pdf merge reads each input before it writes, the dry run too, and a
// locked input is named in the error and its hint, not the first input.
func TestMergeLockedInputNamed(t *testing.T) {
	dir := t.TempDir()
	first := fivePages(t)
	pw := filepath.Join(dir, "pw.txt")
	_ = os.WriteFile(pw, []byte("open sesame\n"), 0o600)
	locked := filepath.Join(dir, "locked.pdf")
	if code := runCaptured(t, []string{"document", "pdf", "encrypt", first, "--password-file", pw, "--to", locked, "-o", "json"}); code != 0 {
		t.Fatalf("encrypt exit %d", code)
	}
	for _, dry := range []bool{false, true} {
		dst := filepath.Join(t.TempDir(), "m.pdf")
		args := []string{"document", "pdf", "merge", first, locked, "--to", dst, "-o", "json"}
		if dry {
			args = append(args, "--dry-run")
		}
		code, env := runFailure(t, args)
		e := errOf(env)
		hint, _ := e["hint"].(string)
		if code != 4 || e["code"] != "PDF_PASSWORD_WRONG" || !strings.Contains(hint, "decrypt ") || !strings.Contains(hint, locked) || strings.Contains(hint, first) {
			t.Errorf("dry run %t: exit %d, error %v; want the hint to name %s", dry, code, e, locked)
		}
	}
}

// The compare commands say in their help that a difference is exit 0.
func TestCompareHelpStatesExitCode(t *testing.T) {
	for name, long := range map[string]string{
		"json": dataJSONCompare().Long, "yaml": dataYAMLCompare().Long, "csv": dataCSVCompare().Long,
	} {
		if !strings.Contains(strings.Join(strings.Fields(long), " "), "Files that differ are not an error either: the exit code is 0") {
			t.Errorf("data %s compare help does not state the exit code of a difference", name)
		}
	}
}

// pdf show on a locked PDF says the pages, form and signatures are
// unknown, not 0 and false; -o json keeps its types and marks the file
// locked.
func TestPDFShowLockedSaysUnknown(t *testing.T) {
	dir := t.TempDir()
	pw := filepath.Join(dir, "pw.txt")
	_ = os.WriteFile(pw, []byte("open sesame\n"), 0o600)
	locked := filepath.Join(dir, "locked.pdf")
	if code := runCaptured(t, []string{"document", "pdf", "encrypt", fivePages(t), "--password-file", pw, "--to", locked, "-o", "json"}); code != 0 {
		t.Fatalf("encrypt exit %d", code)
	}
	code, text := runText(t, []string{"document", "pdf", "show", locked})
	if code != 0 || !strings.Contains(text, "pages unknown (locked), form unknown (locked), signatures unknown (locked)") {
		t.Errorf("text: exit %d, %q", code, text)
	}
	code, env := runFailure(t, []string{"document", "pdf", "show", locked, "-o", "json"})
	f := dataOf(env)["files"].([]any)[0].(map[string]any)
	if code != 0 || f["locked"] != true || jsonType(f["pages"]) != "number" || jsonType(f["form"]) != "bool" || jsonType(f["signatures"]) != "bool" {
		t.Errorf("json: exit %d, file %v", code, f)
	}
}

// A usage error with an empty -o value (as a script passes an unset
// variable) follows the auto rule, as a run with no -o does, and as the
// command does once it runs: text at a terminal, JSON when piped. With no
// -o at all the -o reader answers "auto", so only an empty value reaches
// the empty case of that rule.
func TestUsageErrorWithAnEmptyOutputFlag(t *testing.T) {
	for _, args := range [][]string{{"file", "show", "-o", ""}, {"file", "show", "--output="}} {
		code, so, se := runAuto(t, true, args)
		if code != out.ExitInvalid || strings.Contains(so+se, `"ok":false`) || !strings.Contains(se, "USAGE") {
			t.Errorf("%q at a terminal: exit %d, stdout %q, stderr %q; want text", args, code, so, se)
		}
		code, so, _ = runAuto(t, false, args)
		if code != out.ExitInvalid || !strings.Contains(so, `"ok":false`) {
			t.Errorf("%q piped: exit %d, stdout %q; want JSON", args, code, so)
		}
	}
}

// A bad -o value is a usage error that follows the auto rule: the value
// itself cannot be used, so the answer is text at a terminal and JSON when
// piped.
func TestBadOutputFlagFollowsAutoFormat(t *testing.T) {
	for _, args := range [][]string{
		{"document", "pdf", "merge", "a.pdf", "b.pdf", "--to", "x.pdf", "-o", "xml"},
		{"file", "show", "--output=yaml"},
		{"file", "show", "a.txt", "-o", "xml"},
	} {
		code, so, se := runAuto(t, true, args)
		if code != out.ExitInvalid || strings.Contains(so+se, `"ok":false`) || !strings.Contains(se, "USAGE") {
			t.Errorf("%q at a terminal: exit %d, stdout %q, stderr %q; want text", args, code, so, se)
		}
		code, so, _ = runAuto(t, false, args)
		if code != out.ExitInvalid || !strings.Contains(so, `"ok":false`) {
			t.Errorf("%q piped: exit %d, stdout %q; want JSON", args, code, so)
		}
	}
}

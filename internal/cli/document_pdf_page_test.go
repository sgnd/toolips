package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pdfx"
)

// fivePages writes a PDF whose pages are squares of 10, 20, 30, 40 and 50
// points: the size names the page.
func fivePages(t *testing.T) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "five.pdf")
	pdfOf(t, src, 10, 20, 30, 40, 50)
	return src
}

// pageSizes reads the widths of the pages of a PDF, in order.
func pageSizes(t *testing.T, path string) []int {
	t.Helper()
	l, err := pdfx.ListPages(context.Background(), path, "")
	if err != nil {
		t.Fatal(err)
	}
	var w []int
	for _, p := range l.Pages {
		w = append(w, int(p.WidthPoints))
	}
	return w
}

// runText runs a command with the text printer and returns its exit code and
// what it printed on standard output.
func runText(t *testing.T, args []string) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	old := out.P
	out.P = &out.Printer{Format: "text", Version: Version, Start: time.Now(), W: &buf}
	defer func() { out.P = old }()
	code := executeArgs(append(args, "-o", "text"))
	return code, buf.String()
}

func dataOf(env map[string]any) map[string]any {
	d, _ := env["data"].(map[string]any)
	return d
}

func errOf(env map[string]any) map[string]any {
	e, _ := env["error"].(map[string]any)
	return e
}

func TestPDFPageListJSON(t *testing.T) {
	src := fivePages(t)
	code, env := runFailure(t, []string{"document", "pdf", "page", "list", src, "-o", "json"})
	if code != 0 || env["ok"] != true || env["command"] != "document.pdf.page.list" {
		t.Fatalf("exit %d, envelope %v", code, env)
	}
	d := dataOf(env)
	if in, _ := d["document"].([]any); len(in) != 1 || in[0] != src {
		t.Errorf("data.document = %v, want [%s]", d["document"], src)
	}
	if d["page_count"] != float64(5) {
		t.Errorf("data.page_count = %v, want 5", d["page_count"])
	}
	pages, _ := d["pages"].([]any)
	if len(pages) != 5 {
		t.Fatalf("%d pages listed, want 5", len(pages))
	}
	third, _ := pages[2].(map[string]any)
	want := map[string]any{"number": float64(3), "width_points": float64(30), "height_points": float64(30), "rotation_degrees": float64(0)}
	for k, v := range want {
		if third[k] != v {
			t.Errorf("page 3 %s = %v, want %v (page: %v)", k, third[k], v, third)
		}
	}
}

func TestPDFPageListShowsARotation(t *testing.T) {
	src := fivePages(t)
	turned := filepath.Join(t.TempDir(), "turned.pdf")
	if err := pdfx.Rotate(context.Background(), src, turned, 90, []string{"2"}); err != nil {
		t.Fatal(err)
	}
	_, env := runFailure(t, []string{"document", "pdf", "page", "list", turned, "--pages", "2", "-o", "json"})
	pages, _ := dataOf(env)["pages"].([]any)
	if len(pages) != 1 {
		t.Fatalf("pages = %v", pages)
	}
	if p, _ := pages[0].(map[string]any); p["rotation_degrees"] != float64(90) {
		t.Errorf("page 2 = %v, want rotation 90", p)
	}
}

func TestPDFPageListSelection(t *testing.T) {
	src := fivePages(t)
	_, env := runFailure(t, []string{"document", "pdf", "page", "list", src, "--pages", "2-3", "-o", "json"})
	d := dataOf(env)
	if pages, _ := d["pages"].([]any); len(pages) != 2 || d["page_count"] != float64(5) {
		t.Errorf("--pages 2-3: pages %v, page_count %v; want 2 pages of 5", d["pages"], d["page_count"])
	}
	// A selection that matches nothing is an empty list that says so.
	code, env := runFailure(t, []string{"document", "pdf", "page", "list", src, "--pages", "9", "-o", "json"})
	if pages, ok := dataOf(env)["pages"].([]any); code != 0 || !ok || len(pages) != 0 {
		t.Errorf("--pages 9: exit %d, pages %v; want exit 0 and []", code, dataOf(env)["pages"])
	}
	code, text := runText(t, []string{"document", "pdf", "page", "list", src, "--pages", "9"})
	if code != 0 || !strings.Contains(text, `no pages match "9"`) {
		t.Errorf("--pages 9 text: exit %d, %q", code, text)
	}
}

func TestPDFPageListText(t *testing.T) {
	src := fivePages(t)
	code, text := runText(t, []string{"document", "pdf", "page", "list", src, "--pages", "1,5"})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, text)
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) != 4 || !strings.Contains(lines[0], "5 pages") {
		t.Fatalf("text = %q, want a header with the page count, a column line and two pages", text)
	}
	if f := strings.Fields(lines[3]); !slices.Equal(f, []string{"5", "50", "50", "0"}) {
		t.Errorf("last line %q = %v, want page 5, 50 by 50, rotation 0", lines[3], f)
	}
}

func TestPDFPageListErrors(t *testing.T) {
	dir := t.TempDir()
	notPDF := filepath.Join(dir, "a.pdf")
	if err := os.WriteFile(notPDF, []byte("this is not a PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := fivePages(t)
	cases := []struct {
		name string
		args []string
		exit int
		code string
	}{
		{"missing file", []string{"document", "pdf", "page", "list", filepath.Join(dir, "none.pdf")}, out.ExitNotFound, "INPUT_NOT_FOUND"},
		{"not a PDF", []string{"document", "pdf", "page", "list", notPDF}, out.ExitInvalid, "PDF_INVALID"},
		{"no file", []string{"document", "pdf", "page", "list"}, out.ExitInvalid, "USAGE"},
		{"two files", []string{"document", "pdf", "page", "list", src, src}, out.ExitInvalid, "USAGE"},
		{"bad selection", []string{"document", "pdf", "page", "list", src, "--pages", "two"}, out.ExitInvalid, "USAGE"},
	}
	for _, c := range cases {
		code, env := runFailure(t, append(c.args, "-o", "json"))
		e := errOf(env)
		if code != c.exit || e["code"] != c.code {
			t.Errorf("%s: exit %d, error %v; want exit %d %s", c.name, code, e, c.exit, c.code)
		}
		if hint, _ := e["hint"].(string); !strings.Contains(hint, "`toolips ") {
			t.Errorf("%s: hint %q names no command", c.name, hint)
		}
	}
}

func TestPDFPageListStopsAtThePageLimit(t *testing.T) {
	old := pdfx.Limits
	pdfx.Limits.Pages = 4
	defer func() { pdfx.Limits = old }()
	code, env := runFailure(t, []string{"document", "pdf", "page", "list", fivePages(t), "-o", "json"})
	e := errOf(env)
	if code != out.ExitInvalid || e["code"] != "PDF_TOO_LARGE" {
		t.Fatalf("exit %d, error %v; want PDF_TOO_LARGE", code, e)
	}
	if hint, _ := e["hint"].(string); !strings.Contains(hint, "4 pages") {
		t.Errorf("hint %q does not say the page limit", hint)
	}
}

func TestPDFPageMove(t *testing.T) {
	src := fivePages(t)
	dst := filepath.Join(t.TempDir(), "moved.pdf")
	code, env := runFailure(t, []string{"document", "pdf", "page", "move", src, "--pages", "4,2", "--after", "5", "--to", dst, "-o", "json"})
	if code != 0 || env["command"] != "document.pdf.page.move" {
		t.Fatalf("exit %d, envelope %v", code, env)
	}
	d := dataOf(env)
	if files, _ := d["files"].([]any); len(files) != 1 || files[0] != dst || d["count"] != float64(1) {
		t.Errorf("files %v, count %v; want [%s] and 1", d["files"], d["count"], dst)
	}
	if moved, _ := d["moved"].([]any); len(moved) != 2 || moved[0] != float64(2) || moved[1] != float64(4) || d["after"] != float64(5) {
		t.Errorf("moved %v, after %v; want [2 4] and 5", d["moved"], d["after"])
	}
	if in, _ := d["document"].([]any); len(in) != 1 || in[0] != src {
		t.Errorf("data.document = %v, want [%s]", d["document"], src)
	}
	if got, want := pageSizes(t, dst), []int{10, 30, 50, 20, 40}; !slices.Equal(got, want) {
		t.Errorf("page sizes %v, want %v", got, want)
	}
	if got, want := pageSizes(t, src), []int{10, 20, 30, 40, 50}; !slices.Equal(got, want) {
		t.Errorf("the input changed to %v", got)
	}
}

func TestPDFPageMoveToTheFront(t *testing.T) {
	src := fivePages(t)
	dst := filepath.Join(t.TempDir(), "front.pdf")
	if code := runCaptured(t, []string{"document", "pdf", "page", "move", src, "--pages", "l", "--after", "0", "--to", dst}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got, want := pageSizes(t, dst), []int{50, 10, 20, 30, 40}; !slices.Equal(got, want) {
		t.Errorf("page sizes %v, want %v", got, want)
	}
}

func TestPDFPageMoveDefaultName(t *testing.T) {
	src := fivePages(t)
	if code := runCaptured(t, []string{"document", "pdf", "page", "move", src, "--pages", "1", "--after", "5"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := strings.TrimSuffix(src, ".pdf") + ".moved.pdf"
	if got := pageSizes(t, want); !slices.Equal(got, []int{20, 30, 40, 50, 10}) {
		t.Errorf("%s has pages %v", want, got)
	}
}

func TestPDFPageMoveText(t *testing.T) {
	src := fivePages(t)
	dst := filepath.Join(t.TempDir(), "o.pdf")
	_, text := runText(t, []string{"document", "pdf", "page", "move", src, "--pages", "2-3", "--after", "5", "--to", dst})
	if !strings.Contains(text, dst) || !strings.Contains(text, "moved pages 2-3 to after page 5") {
		t.Errorf("text = %q", text)
	}
	_, text = runText(t, []string{"document", "pdf", "page", "move", src, "--pages", "5", "--after", "0", "--to", filepath.Join(t.TempDir(), "p.pdf")})
	if !strings.Contains(text, "moved page 5 to the front") {
		t.Errorf("text = %q", text)
	}
}

func TestPDFPageMoveSaysWhenNothingChanged(t *testing.T) {
	src := fivePages(t)
	dst := filepath.Join(t.TempDir(), "same.pdf")
	_, env := runFailure(t, []string{"document", "pdf", "page", "move", src, "--pages", "2-3", "--after", "1", "--to", dst, "-o", "json"})
	if note, _ := dataOf(env)["note"].(string); !strings.Contains(note, "already in this order") {
		t.Errorf("note = %q, want it to say the pages were already in this order", note)
	}
}

func TestPDFPageMoveNeedsPagesAndAfter(t *testing.T) {
	src := fivePages(t)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no --pages", []string{"--after", "0"}, "--pages is required"},
		{"no --after", []string{"--pages", "1"}, "--after is required"},
	}
	for _, c := range cases {
		args := append([]string{"document", "pdf", "page", "move", src}, c.args...)
		code, env := runFailure(t, append(args, "-o", "json"))
		e := errOf(env)
		if msg, _ := e["message"].(string); code != out.ExitInvalid || e["code"] != "USAGE" || !strings.Contains(msg, c.want) {
			t.Errorf("%s: exit %d, error %v; want USAGE saying %q", c.name, code, e, c.want)
		}
		if hint, _ := e["hint"].(string); !strings.Contains(hint, "`toolips ") {
			t.Errorf("%s: hint %q names no command", c.name, hint)
		}
	}
	// --after 0 is a place, not a missing flag.
	if code := runCaptured(t, []string{"document", "pdf", "page", "move", src, "--pages", "5", "--after", "0", "--dry-run"}); code != 0 {
		t.Errorf("--after 0: exit %d", code)
	}
}

func TestPDFPageMoveRefusesWhatCannotBeMeant(t *testing.T) {
	src := fivePages(t)
	cases := []struct {
		name  string
		pages string
		after string
		want  string
	}{
		{"nothing matches", "9", "0", `no pages match "9"`},
		{"after the last page", "1", "6", "after page 6"},
		{"after a negative page", "1", "-1", "after page -1"},
		{"into the moved pages", "2-3", "2", "one of the pages being moved"},
		{"a bad selection", "two", "0", `"two"`},
	}
	for _, c := range cases {
		for _, dry := range []bool{false, true} {
			dst := filepath.Join(t.TempDir(), "o.pdf")
			args := []string{"document", "pdf", "page", "move", src, "--pages", c.pages, "--after=" + c.after, "--to", dst, "-o", "json"}
			if dry {
				args = append(args, "--dry-run")
			}
			code, env := runFailure(t, args)
			e := errOf(env)
			if msg, _ := e["message"].(string); code != out.ExitInvalid || e["code"] != "USAGE" || !strings.Contains(msg, c.want) {
				t.Errorf("%s (dry run %t): exit %d, error %v; want USAGE saying %q", c.name, dry, code, e, c.want)
			}
			if _, err := os.Stat(dst); err == nil {
				t.Errorf("%s (dry run %t): wrote %s", c.name, dry, dst)
			}
		}
	}
}

func TestPDFPageMoveDryRun(t *testing.T) {
	src := fivePages(t)
	dst := filepath.Join(t.TempDir(), "o.pdf")
	code, env := runFailure(t, []string{"document", "pdf", "page", "move", src, "--pages", "1", "--after", "5", "--to", dst, "--dry-run", "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	d := dataOf(env)
	if moved, _ := d["moved"].([]any); len(moved) != 1 || moved[0] != float64(1) {
		t.Errorf("a dry run names the pages it would move: %v", d)
	}
	if meta, _ := env["meta"].(map[string]any); meta["dry_run"] != true {
		t.Errorf("meta.dry_run = %v", meta["dry_run"])
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("a dry run wrote a file")
	}
}

func TestPDFPageMoveNeverReplacesAFileUnasked(t *testing.T) {
	src := fivePages(t)
	dst := filepath.Join(t.TempDir(), "o.pdf")
	args := []string{"document", "pdf", "page", "move", src, "--pages", "1", "--after", "5", "--to", dst}
	if code := runCaptured(t, args); code != 0 {
		t.Fatalf("first run exit %d", code)
	}
	code, env := runFailure(t, append(args, "-o", "json"))
	if e := errOf(env); code != out.ExitExists || e["code"] != "OUTPUT_EXISTS" {
		t.Errorf("second run: exit %d, error %v; want OUTPUT_EXISTS", code, e)
	}
	if code := runCaptured(t, append(args, "--overwrite")); code != 0 {
		t.Errorf("--overwrite: exit %d", code)
	}
	// The input is never the output, not even with --overwrite.
	code, env = runFailure(t, []string{"document", "pdf", "page", "move", src, "--pages", "1", "--after", "5", "--to", src, "--overwrite", "-o", "json"})
	if e := errOf(env); code != out.ExitInvalid || e["code"] != "USAGE" {
		t.Errorf("--to the input: exit %d, error %v; want USAGE", code, e)
	}
	if got := pageSizes(t, src); !slices.Equal(got, []int{10, 20, 30, 40, 50}) {
		t.Errorf("the input changed to %v", got)
	}
}

func TestPDFPageMoveBadInputFiles(t *testing.T) {
	dir := t.TempDir()
	notPDF := filepath.Join(dir, "a.pdf")
	if err := os.WriteFile(notPDF, []byte("this is not a PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		file string
		exit int
		code string
	}{
		"missing":   {filepath.Join(dir, "none.pdf"), out.ExitNotFound, "INPUT_NOT_FOUND"},
		"not a PDF": {notPDF, out.ExitInvalid, "PDF_INVALID"},
	} {
		code, env := runFailure(t, []string{"document", "pdf", "page", "move", c.file, "--pages", "1", "--after", "0", "--to", filepath.Join(dir, "o.pdf"), "-o", "json"})
		if e := errOf(env); code != c.exit || e["code"] != c.code {
			t.Errorf("%s: exit %d, error %v; want exit %d %s", name, code, e, c.exit, c.code)
		}
	}
}

func TestPDFPageMoveStopsAtThePageLimit(t *testing.T) {
	old := pdfx.Limits
	pdfx.Limits.Pages = 4
	defer func() { pdfx.Limits = old }()
	args := []string{"document", "pdf", "page", "move", fivePages(t), "--pages", "1", "--after", "5", "--to", filepath.Join(t.TempDir(), "o.pdf"), "-o", "json"}
	code, env := runFailure(t, args)
	if e := errOf(env); code != out.ExitInvalid || e["code"] != "PDF_TOO_LARGE" {
		t.Errorf("exit %d, error %v; want PDF_TOO_LARGE", code, e)
	}
}

// The commands are in the table with the tiers the spec gives them: a list
// only looks, a move writes a new file.
func TestPageCommandsInSchema(t *testing.T) {
	_, env := runFailure(t, []string{"schema", "document", "pdf", "page", "-o", "json"})
	cmds, _ := dataOf(env)["commands"].([]any)
	got := map[string]map[string]any{}
	for _, c := range cmds {
		m := c.(map[string]any)
		got[m["path"].(string)] = m
	}
	for path, tier := range map[string]string{
		"document pdf page list": "read", "document pdf page move": "change",
		"document pdf page extract": "change", "document pdf page delete": "change",
	} {
		c, ok := got[path]
		if !ok {
			t.Errorf("schema has no %q", path)
			continue
		}
		if c["tier"] != tier || c["field"] != "document" {
			t.Errorf("%s: tier %v, field %v; want %s and document", path, c["tier"], c["field"], tier)
		}
	}
	move, ok := got["document pdf page move"]
	if !ok {
		t.Fatal("schema has no document pdf page move")
	}
	var flags []string
	for _, f := range move["flags"].([]any) {
		flags = append(flags, f.(map[string]any)["name"].(string))
	}
	for _, want := range []string{"pages", "after", "to", "overwrite"} {
		if !slices.Contains(flags, want) {
			t.Errorf("page move has no --%s (flags %v)", want, flags)
		}
	}
	if slices.Contains(flags, "to-dir") {
		t.Error("page move writes one file: it has no --to-dir")
	}
}

// A file name is data from outside: it never reaches a terminal as a control
// sequence.
func TestPDFPageListNeverPrintsControlSequences(t *testing.T) {
	src := fivePages(t)
	bad := filepath.Join(t.TempDir(), "a\x1b[31mred.pdf")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, data, 0o600); err != nil {
		t.Skipf("this system does not allow that file name: %v", err)
	}
	_, text := runText(t, []string{"document", "pdf", "page", "list", bad})
	if strings.Contains(text, "\x1b") {
		t.Errorf("text carries an escape character: %q", text)
	}
}

package cli

import (
	"bytes"
	"context"
	"fmt"
	"github.com/spf13/cobra"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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

// sameInNewOrder checks a move the way a reader would: the output lists, with
// the size and the rotation of the input's pages, in the new order. order
// holds the page numbers of the input, in the order they have after the move.
func sameInNewOrder(t *testing.T, src, dst string, order []int) {
	t.Helper()
	in, err := pdfx.ListPages(context.Background(), src, "")
	if err != nil {
		t.Fatalf("the input does not list: %v", err)
	}
	got, err := pdfx.ListPages(context.Background(), dst, "")
	if err != nil {
		t.Errorf("the output does not list: %v", err)
		return
	}
	if len(got.Pages) != len(order) {
		t.Errorf("the output has %d pages, want %d", len(got.Pages), len(order))
		return
	}
	for i, n := range order {
		want := in.Pages[n-1]
		want.Number = i + 1
		if got.Pages[i] != want {
			t.Errorf("output page %d is %+v, want %+v (page %d of the input)", i+1, got.Pages[i], want, n)
		}
	}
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
	// A page past the end is a usage error, never an empty list with exit 0.
	code, env := runFailure(t, []string{"document", "pdf", "page", "list", src, "--pages", "9", "-o", "json"})
	if msg, _ := errOf(env)["message"].(string); code != out.ExitInvalid || errOf(env)["code"] != "USAGE" || !strings.Contains(msg, "names page 9, and the PDF has 5 pages") {
		t.Errorf("--pages 9: exit %d, error %v; want USAGE naming page 9", code, errOf(env))
	}
	// A selection of real pages that leaves none is an empty list that says so.
	code, text := runText(t, []string{"document", "pdf", "page", "list", src, "--pages", "!1-5"})
	if code != 0 || !strings.Contains(text, `no pages match "!1-5"`) {
		t.Errorf("--pages !1-5 text: exit %d, %q", code, text)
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
	sameInNewOrder(t, src, dst, []int{1, 3, 5, 2, 4})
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
	sameInNewOrder(t, src, dst, []int{5, 1, 2, 3, 4})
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
	sameInNewOrder(t, src, want, []int{2, 3, 4, 5, 1})
}

func TestPDFPageMoveText(t *testing.T) {
	src := fivePages(t)
	dst := filepath.Join(t.TempDir(), "o.pdf")
	_, text := runText(t, []string{"document", "pdf", "page", "move", src, "--pages", "2-3", "--after", "5", "--to", dst})
	if !strings.Contains(text, dst) || !strings.Contains(text, "moved pages 2-3 to after page 5") {
		t.Errorf("text = %q", text)
	}
	sameInNewOrder(t, src, dst, []int{1, 4, 5, 2, 3})
	front := filepath.Join(t.TempDir(), "p.pdf")
	_, text = runText(t, []string{"document", "pdf", "page", "move", src, "--pages", "5", "--after", "0", "--to", front})
	if !strings.Contains(text, "moved page 5 to the front") {
		t.Errorf("text = %q", text)
	}
	sameInNewOrder(t, src, front, []int{5, 1, 2, 3, 4})
}

func TestPDFPageMoveSaysWhenNothingChanged(t *testing.T) {
	src := fivePages(t)
	dst := filepath.Join(t.TempDir(), "same.pdf")
	_, env := runFailure(t, []string{"document", "pdf", "page", "move", src, "--pages", "2-3", "--after", "1", "--to", dst, "-o", "json"})
	if note, _ := dataOf(env)["note"].(string); !strings.Contains(note, "already in this order") {
		t.Errorf("note = %q, want it to say the pages were already in this order", note)
	}
	sameInNewOrder(t, src, dst, []int{1, 2, 3, 4, 5})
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
		{"a page past the end", "9", "0", `names page 9, and the PDF has 5 pages`},
		{"nothing matches", "!1-5", "0", `no pages match "!1-5"`},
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
	sameInNewOrder(t, src, dst, []int{2, 3, 4, 5, 1})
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

// signedPages writes a PDF of three pages (10, 20 and 30 points wide) that
// holds a signature. A move would make the signature invalid.
func signedPages(t *testing.T) string {
	t.Helper()
	return pagesFromObjects(t, "signed.pdf", []string{
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [6 0 R] /SigFlags 3 >> >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 10 10] /Annots [6 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 20 20] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 30 30] >>",
		"<< /FT /Sig /T (Signature1) /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /V 7 0 R /P 3 0 R >>",
		"<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /adbe.pkcs7.detached /ByteRange [0 100 200 100] /Contents <00000000> /M (D:20260101000000Z) >>",
	})
}

// emptySignatureFieldPages is signedPages without the signature: the form
// has the field where a person may sign, and nobody has.
func emptySignatureFieldPages(t *testing.T) string {
	t.Helper()
	return pagesFromObjects(t, "empty-field.pdf", []string{
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [6 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 10 10] /Annots [6 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 20 20] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 30 30] >>",
		"<< /FT /Sig /T (Signature1) /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /P 3 0 R >>",
	})
}

// pagesFromObjects writes the numbered objects (the first is the catalog) as
// a PDF with a classic cross-reference table.
func pagesFromObjects(t *testing.T, name string, objs []string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("%PDF-1.7\n")
	var offs []int
	for i, o := range objs {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// A move makes every signature of a signed PDF invalid, so a caller who is
// an agent is stopped until the user agrees, and nothing is written.
func TestPDFPageMoveStopsAtASignedPDF(t *testing.T) {
	src := signedPages(t)
	dst := filepath.Join(t.TempDir(), "o.pdf")
	code, env := runFailure(t, []string{"document", "pdf", "page", "move", src, "--pages", "3", "--after", "0", "--to", dst, "-o", "json"})
	e := errOf(env)
	msg, _ := e["message"].(string)
	hint, _ := e["hint"].(string)
	if code != out.ExitRequired || e["code"] != "CONFIRM_REQUIRED" {
		t.Fatalf("exit %d, error %v; want CONFIRM_REQUIRED, exit 6", code, e)
	}
	if !strings.Contains(msg, "signed") || !strings.Contains(msg, "invalid") {
		t.Errorf("message %q does not say the PDF is signed and a move makes the signatures invalid", msg)
	}
	if !strings.Contains(hint, "--yes") || !strings.Contains(hint, "`toolips ") {
		t.Errorf("hint %q does not name the run with --yes", hint)
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("wrote a file although the PDF is signed")
	}
}

func TestPDFPageMoveSignedWithYes(t *testing.T) {
	src := signedPages(t)
	dst := filepath.Join(t.TempDir(), "o.pdf")
	code, env := runFailure(t, []string{"document", "pdf", "page", "move", src, "--pages", "3", "--after", "0", "--to", dst, "--yes", "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d, envelope %v", code, env)
	}
	if note, _ := dataOf(env)["note"].(string); !strings.Contains(note, "signatures") || !strings.Contains(note, "no longer valid") {
		t.Errorf("note = %q, want it to say the signatures are no longer valid", note)
	}
	if got, want := pageSizes(t, dst), []int{30, 10, 20}; !slices.Equal(got, want) {
		t.Errorf("page sizes %v, want %v", got, want)
	}
	sameInNewOrder(t, src, dst, []int{3, 1, 2})
}

func TestPDFPageMoveDryRunSaysWhatASignedPDFNeeds(t *testing.T) {
	src := signedPages(t)
	dst := filepath.Join(t.TempDir(), "o.pdf")
	code, env := runFailure(t, []string{"document", "pdf", "page", "move", src, "--pages", "3", "--after", "0", "--to", dst, "--dry-run", "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d, envelope %v", code, env)
	}
	meta, _ := env["meta"].(map[string]any)
	if need, _ := meta["would_need"].([]any); len(need) != 1 || need[0] != "--yes" {
		t.Errorf("meta.would_need = %v, want [--yes]", meta["would_need"])
	}
	if note, _ := dataOf(env)["note"].(string); !strings.Contains(note, "signatures") {
		t.Errorf("note = %q, want it to name the signatures", note)
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("a dry run wrote a file")
	}
}

// An unsigned PDF is not stopped, with or without a form.
func TestPDFPageMoveDoesNotStopAnUnsignedPDF(t *testing.T) {
	src := fivePages(t)
	dst := filepath.Join(t.TempDir(), "o.pdf")
	code, env := runFailure(t, []string{"document", "pdf", "page", "move", src, "--pages", "5", "--after", "0", "--to", dst, "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d, envelope %v", code, env)
	}
	if note, _ := dataOf(env)["note"].(string); strings.Contains(note, "signature") {
		t.Errorf("note = %q for a PDF with no signature", note)
	}
	sameInNewOrder(t, src, dst, []int{5, 1, 2, 3, 4})
}

// A signature field that nobody has signed is not a signature: the move is
// not stopped, and neither the move nor a dry run says that signatures are
// invalid. --yes changes nothing about that.
func TestPDFPageMoveDoesNotStopAtAnEmptySignatureField(t *testing.T) {
	src := emptySignatureFieldPages(t)
	for _, extra := range [][]string{nil, {"--yes"}, {"--dry-run"}} {
		dst := filepath.Join(t.TempDir(), "o.pdf")
		args := append([]string{"document", "pdf", "page", "move", src, "--pages", "3", "--after", "0", "--to", dst, "-o", "json"}, extra...)
		code, env := runFailure(t, args)
		if code != 0 {
			t.Errorf("%v: exit %d, error %v; want it to go through", extra, code, errOf(env))
			continue
		}
		if note, _ := dataOf(env)["note"].(string); strings.Contains(note, "signature") || strings.Contains(note, "no longer valid") {
			t.Errorf("%v: note = %q for a PDF that holds no signature", extra, note)
		}
		meta, _ := env["meta"].(map[string]any)
		if need, _ := meta["would_need"].([]any); len(need) != 0 {
			t.Errorf("%v: meta.would_need = %v, want nothing", extra, need)
		}
		if extra == nil || extra[0] == "--yes" {
			sameInNewOrder(t, src, dst, []int{3, 1, 2})
		}
	}
}

// A person at a terminal is asked; only y or yes goes on.
func TestConfirmAsksAPerson(t *testing.T) {
	old := callerIsAgent
	callerIsAgent = func() bool { return false }
	t.Cleanup(func() { callerIsAgent = old })
	stop := out.E(out.CodeConfirmRequired, "agent hint", "stop")
	declined := out.E(out.CodeConfirmRequired, "run it again", "declined")
	for answer, goesOn := range map[string]bool{"y\n": true, "yes\n": true, "Y\n": true, "n\n": false, "\n": false, "": false, "sure\n": false} {
		cmd := &cobra.Command{}
		cmd.Flags().Bool("yes", false, "")
		cmd.SetIn(strings.NewReader(answer))
		err := confirm(cmd, "Question.", stop, declined)
		if goesOn && err != nil || !goesOn && err != error(declined) {
			t.Errorf("answer %q: got %v, want goes on %t", answer, err, goesOn)
		}
	}
	// An agent never gets the question: it gets the stop.
	callerIsAgent = func() bool { return true }
	cmd := &cobra.Command{}
	cmd.Flags().Bool("yes", false, "")
	cmd.SetIn(strings.NewReader("y\n"))
	if err := confirm(cmd, "Question.", stop, declined); err != stop {
		t.Errorf("agent: got %v, want the stop", err)
	}
	// --yes passes for both.
	_ = cmd.Flags().Set("yes", "true")
	if err := confirm(cmd, "Question.", stop, declined); err != nil {
		t.Errorf("--yes: got %v", err)
	}
}

// runTextErr is runText that also returns what the command wrote to standard
// error.
func runTextErr(t *testing.T, args []string) (code int, stdout, stderr string) {
	t.Helper()
	var so, se bytes.Buffer
	old := out.P
	out.P = &out.Printer{Format: "text", Version: Version, Start: time.Now(), W: &so, Err: &se}
	defer func() { out.P = old }()
	code = executeArgs(append(args, "-o", "text"))
	return code, so.String(), se.String()
}

// hostilePDF is a PDF whose page tree names a type that holds an escape
// sequence (a terminal title change). What pdfcpu says about it is text from
// the file.
func hostilePDF(t *testing.T) string {
	t.Helper()
	body := "%PDF-1.7\n" +
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n" +
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n" +
		"3 0 obj\n<< /Type /Pa#1B#5D0;TITLE#07ge /Parent 2 0 R /MediaBox [0 0 100 100] >>\nendobj\n" +
		"trailer\n<< /Size 4 /Root 1 0 R >>\n%%EOF\n"
	p := filepath.Join(t.TempDir(), "evil.pdf")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// controlsIn lists what a terminal may act on that is left in s: a control
// character, and a byte that is not UTF-8 (a raw 0x9b is a control of its own
// in an 8-bit terminal).
func controlsIn(s string) []string {
	var found []string
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && size == 1) || (r < 0x20 && r != '\t' && r != '\n') || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			found = append(found, s[i:i+size])
		}
		i += size
	}
	return found
}

// What a PDF says about itself in an error never reaches a terminal as a
// control sequence, for the commands that read PDFs.
func TestPDFErrorsNeverPrintControlSequences(t *testing.T) {
	evil := hostilePDF(t)
	for _, args := range [][]string{
		{"document", "pdf", "page", "list", evil},
		{"document", "pdf", "page", "move", evil, "--pages", "1", "--after", "0", "--to", filepath.Join(t.TempDir(), "o.pdf")},
		{"document", "pdf", "show", evil},
		{"document", "pdf", "compress", evil, "--to", filepath.Join(t.TempDir(), "c.pdf")},
	} {
		code, _, stderr := runTextErr(t, args)
		if code == 0 {
			t.Fatalf("%v: exit 0; the PDF is not valid, so the test shows nothing", args)
		}
		if c := controlsIn(stderr); len(c) != 0 {
			t.Errorf("%v: stderr carries control characters %q: %q", args, c, stderr)
		}
		if !strings.Contains(stderr, `Pa\x1b]0;TITLE\x07ge`) {
			t.Errorf("%v: stderr %q does not show the name from the file as text", args, stderr)
		}
	}
}

// The same with a raw byte in the file that is not UTF-8: 0x9b is the control
// that starts a sequence in a terminal in 8-bit mode.
func TestPDFErrorsNeverPrintRawControlBytes(t *testing.T) {
	body := "%PDF-1.7\n" +
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n" +
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n" +
		"3 0 obj\n<< /Type /Pa\x9bge /Parent 2 0 R /MediaBox [0 0 100 100] >>\nendobj\n" +
		"trailer\n<< /Size 4 /Root 1 0 R >>\n%%EOF\n"
	evil := filepath.Join(t.TempDir(), "raw.pdf")
	if err := os.WriteFile(evil, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"document", "pdf", "page", "list", evil},
		{"document", "pdf", "show", evil},
	} {
		code, _, stderr := runTextErr(t, args)
		if code == 0 {
			t.Fatalf("%v: exit 0; the PDF is not valid, so the test shows nothing", args)
		}
		if c := controlsIn(stderr); len(c) != 0 {
			t.Errorf("%v: stderr carries %q: %q", args, c, stderr)
		}
		if !strings.Contains(stderr, `Pa\x9bge`) {
			t.Errorf("%v: stderr %q does not show the name from the file as text", args, stderr)
		}
	}
}

// A file name is data from outside. The note of a dry run holds the name of
// the file it would write.
func TestPDFPageMoveNoteNeverPrintsControlSequences(t *testing.T) {
	src := fivePages(t)
	bad := filepath.Join(t.TempDir(), "a\x1b[2Jb.pdf")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, data, 0o600); err != nil {
		t.Skipf("this system does not allow that file name: %v", err)
	}
	code, stdout, stderr := runTextErr(t, []string{"document", "pdf", "page", "move", bad, "--pages", "1", "--after", "5", "--dry-run"})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if c := controlsIn(stdout + stderr); len(c) != 0 {
		t.Errorf("the dry run carries control characters %q: %q %q", c, stdout, stderr)
	}
	if !strings.Contains(stdout, `a\x1b[2Jb.moved.pdf`) {
		t.Errorf("stdout %q does not show the file name as text", stdout)
	}
}

// The question holds a folder or file name, which is data from outside.
func TestConfirmQuestionNeverPrintsControlSequences(t *testing.T) {
	old := callerIsAgent
	callerIsAgent = func() bool { return false }
	t.Cleanup(func() { callerIsAgent = old })
	var asked bytes.Buffer
	cmd := &cobra.Command{}
	cmd.Flags().Bool("yes", false, "")
	cmd.SetIn(strings.NewReader("y\n"))
	cmd.SetErr(&asked)
	if err := confirm(cmd, "This replaces 4 files in a\x1b]0;x\x07b.", nil, nil); err != nil {
		t.Fatal(err)
	}
	if c := controlsIn(asked.String()); len(c) != 0 {
		t.Errorf("the question carries control characters %q: %q", c, asked.String())
	}
	if !strings.Contains(asked.String(), `a\x1b]0;x\x07b.`) {
		t.Errorf("the question %q does not show the name as text", asked.String())
	}
}

func TestUpperFirst(t *testing.T) {
	for in, want := range map[string]string{"": "", "a": "A", "page 2": "Page 2"} {
		if got := upperFirst(in); got != want {
			t.Errorf("upperFirst(%q) = %q, want %q", in, got, want)
		}
	}
}

// A move adds its note line only when there is a note.
func TestPageMoveTextNote(t *testing.T) {
	with := pageMoveOut{filesOut: filesOut{Note: "a note"}, Moved: []int{2}}.Text()
	if !strings.HasSuffix(with, "to the front\na note\n") {
		t.Errorf("with a note: %q", with)
	}
	if without := (pageMoveOut{Moved: []int{2}}).Text(); !strings.HasSuffix(without, "to the front\n") || strings.HasSuffix(without, "\n\n") {
		t.Errorf("without a note: %q", without)
	}
}

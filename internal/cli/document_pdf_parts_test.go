package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/pdfx/pdftest"
)

// The commands of `document pdf` that batch 2 adds: check, resize, crop,
// strip, image list, bookmark, attachment and form. The expected text and
// values come from what pdftest.Sample is written to hold.

func samplePDF(t *testing.T) string {
	t.Helper()
	return writeNamed(t, "sample.pdf", pdftest.Sample())
}

func plainPDF(t *testing.T) string {
	t.Helper()
	return writeNamed(t, "plain.pdf", pdftest.Plain(2))
}

// signedSample is a one-page PDF with a signature whose byte range does not
// cover the file, as a file changed after signing has.
func signedSample(t *testing.T) string {
	t.Helper()
	return writeNamed(t, "signed.pdf", pdftest.Assemble([]string{
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [4 0 R] /SigFlags 3 >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [4 0 R] >>",
		"<< /FT /Sig /T (Signature1) /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /V 5 0 R /P 3 0 R >>",
		"<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /adbe.pkcs7.detached /ByteRange [0 100 200 100] /Contents <00000000> /M (D:20260101000000Z) /Name (A person) >>",
	}, ""))
}

func TestPDFPartsTextGolden(t *testing.T) {
	in := samplePDF(t)
	name := filepath.Base(in)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"image", "list", in}, name + `: 1 picture
page  object  name      pixels     bits  colour      filter       bytes
1     7       Im1       2x2        8     DeviceRGB   -            12
`},
		{[]string{"bookmark", "list", in}, `Introduction  page 1
Details  page 3
  Part A  page 3
`},
		{[]string{"attachment", "list", in}, name + `: 2 attachments
  ../escape.txt  19 bytes
  note.txt  13 bytes  A short note
`},
		{[]string{"form", "show", in}, name + `: 2 fields
  name  text  "Ada"
  agree  checkbox  false
`},
	} {
		code, text := runText(t, append([]string{"document", "pdf"}, c.args...))
		text = strings.ReplaceAll(text, in, name)
		if code != 0 || text != c.want {
			t.Errorf("%v: exit %d\n%s\nwant\n%s", c.args[:2], code, text, c.want)
		}
	}
}

func TestPDFCheck(t *testing.T) {
	in, plain := samplePDF(t), plainPDF(t)
	code, env := runFailure(t, []string{"document", "pdf", "check", in, plain, "-o", "json"})
	if code != 0 || env["ok"] != true {
		t.Fatalf("exit %d: %v", code, env)
	}
	files := dataOf(env)["files"].([]any)
	first := files[0].(map[string]any)
	if len(files) != 2 || first["valid"] != true || len(first["warnings"].([]any)) != 3 || len(first["signatures"].([]any)) != 0 {
		t.Errorf("files %v, want the sample valid with its 3 script warnings", files)
	}
	code, text := runText(t, []string{"document", "pdf", "check", plain})
	if code != 0 || text != plain+"  valid PDF, 0 warnings, 0 signatures\n" {
		t.Errorf("text: exit %d %q", code, text)
	}

	// A signature whose signed bytes cannot be read is unknown, with the
	// problem named; it does not fail the check.
	signed := signedSample(t)
	code, env = runFailure(t, []string{"document", "pdf", "check", signed, "-o", "json"})
	if code != 0 {
		t.Fatalf("signed: exit %d %v", code, errOf(env))
	}
	sig := dataOf(env)["files"].([]any)[0].(map[string]any)["signatures"].([]any)[0].(map[string]any)
	if sig["field"] != "Signature1" || sig["status"] != "unknown" || sig["signer"] != "A person" ||
		sig["signed_at"] != "2026-01-01T00:00:00Z" || len(sig["problems"].([]any)) == 0 {
		t.Errorf("signature %v", sig)
	}
	if _, text := runText(t, []string{"document", "pdf", "check", signed}); !strings.Contains(text, "  valid PDF, 0 warnings, 1 signature (1 not checked in full: read its problems)\n  signature Signature1: unknown, by A person, 2026-01-01T00:00:00Z\n    ") {
		t.Errorf("text %q", text)
	}

	bad := writeText(t, "bad.pdf", "%PDF-1.7\nnot a pdf\n")
	if code, env := runFailure(t, []string{"document", "pdf", "check", bad, in, "-o", "json"}); code != 2 || errOf(env)["code"] != "PDF_INVALID" {
		t.Errorf("not a PDF: exit %d %v", code, errOf(env))
	}
}

func TestPDFResizeCropStrip(t *testing.T) {
	in := plainPDF(t)
	d := t.TempDir()
	for _, args := range [][]string{
		{"resize", in, "--paper", "A5", "--to", filepath.Join(d, "a5.pdf")},
		{"resize", in, "--factor", "0.5", "--pages", "1", "--to", filepath.Join(d, "half.pdf")},
		{"crop", in, "--margin", "36", "--to", filepath.Join(d, "crop.pdf")},
	} {
		if code, env := runFailure(t, append(append([]string{"document", "pdf"}, args...), "-o", "json")); code != 0 {
			t.Fatalf("%v: exit %d %v", args, code, errOf(env))
		}
	}
	for file, want := range map[string][]int{"a5.pdf": {420, 420}, "half.pdf": {306, 612}, "crop.pdf": {540, 540}} {
		if got := pageSizes(t, filepath.Join(d, file)); !slices.Equal(got, want) {
			t.Errorf("%s: widths %v, want %v", file, got, want)
		}
	}

	out := filepath.Join(d, "stripped.pdf")
	code, env := runFailure(t, []string{"document", "pdf", "strip", samplePDF(t), "--to", out, "-o", "json"})
	if code != 0 {
		t.Fatalf("strip: exit %d %v", code, errOf(env))
	}
	removed := dataOf(env)["removed"].(map[string]any)
	if removed["metadata"] != true || removed["annotations"] != 2.0 || removed["scripts"] != 3.0 || len(removed["empty_pages"].([]any)) != 1 {
		t.Errorf("removed %v", removed)
	}
	code, text := runText(t, []string{"document", "pdf", "strip", samplePDF(t), "--scripts", "--to", filepath.Join(d, "s.pdf")})
	if code != 0 || !strings.HasSuffix(text, "removed no metadata, 0 annotations, 3 scripts, no empty pages\n") {
		t.Errorf("strip --scripts: exit %d %q", code, text)
	}
}

func TestPDFBookmarkEditRoundTrip(t *testing.T) {
	in := samplePDF(t)
	_, env := runFailure(t, []string{"document", "pdf", "bookmark", "list", in, "-o", "json"})
	if n := len(dataOf(env)["bookmarks"].([]any)); n != 2 {
		t.Fatalf("bookmarks %v", dataOf(env))
	}
	from := writeText(t, "b.json", `{"bookmarks": [{"title": "Start", "page": 1}, {"title": "End", "page": 3, "children": [{"title": "Last", "page": 3}]}]}`)
	out := filepath.Join(t.TempDir(), "b.pdf")
	if code, env := runFailure(t, []string{"document", "pdf", "bookmark", "edit", in, "--from", from, "--to", out, "-o", "json"}); code != 0 {
		t.Fatalf("edit: exit %d %v", code, errOf(env))
	}
	code, text := runText(t, []string{"document", "pdf", "bookmark", "list", out})
	if want := "Start  page 1\nEnd  page 3\n  Last  page 3\n"; code != 0 || text != want {
		t.Errorf("after edit: %q, want %q", text, want)
	}
	list := writeText(t, "l.json", `[]`)
	out2 := filepath.Join(t.TempDir(), "none.pdf")
	if code, _ := runFailure(t, []string{"document", "pdf", "bookmark", "edit", in, "--from", list, "--to", out2, "-o", "json"}); code != 0 {
		t.Fatalf("empty list: exit %d", code)
	}
	if _, text := runText(t, []string{"document", "pdf", "bookmark", "list", out2}); !strings.HasSuffix(text, ": no bookmarks\n") {
		t.Errorf("after an empty list: %q", text)
	}
}

func TestPDFFormEditRoundTrip(t *testing.T) {
	in := samplePDF(t)
	from := writeText(t, "v.json", `{"name": "Grace Hopper", "agree": true}`)
	out := filepath.Join(t.TempDir(), "f.pdf")
	code, env := runFailure(t, []string{"document", "pdf", "form", "edit", in, "--from", from, "--to", out, "-o", "json"})
	if code != 0 || !slices.Equal(anyStrings(dataOf(env)["set"]), []string{"name", "agree"}) {
		t.Fatalf("edit: exit %d %v", code, env)
	}
	_, env = runFailure(t, []string{"document", "pdf", "form", "show", out, "-o", "json"})
	fields := dataOf(env)["fields"].([]any)
	if fields[0].(map[string]any)["value"] != "Grace Hopper" || fields[1].(map[string]any)["value"] != true {
		t.Errorf("after edit: %v", fields)
	}
}

func anyStrings(v any) []string {
	var s []string
	for _, e := range v.([]any) {
		s = append(s, e.(string))
	}
	return s
}

func TestPDFAttachmentExtract(t *testing.T) {
	in := samplePDF(t)
	parent := t.TempDir()
	dir := filepath.Join(parent, "files")
	code, env := runFailure(t, []string{"document", "pdf", "attachment", "extract", in, "--to-dir", dir, "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d %v", code, errOf(env))
	}
	want := []string{filepath.Join(dir, "escape.txt"), filepath.Join(dir, "note.txt")}
	if got := anyStrings(dataOf(env)["files"]); !slices.Equal(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
	if ents, _ := os.ReadDir(parent); len(ents) != 1 {
		t.Errorf("beside the folder: %v", ents)
	}
	// Again into the same folder: refused, then replaced with --overwrite.
	if code, env := runFailure(t, []string{"document", "pdf", "attachment", "extract", in, "--to-dir", dir, "-o", "json"}); code != 8 || errOf(env)["code"] != "OUTPUT_EXISTS" {
		t.Errorf("again: exit %d %v", code, errOf(env))
	}
	if code, env := runFailure(t, []string{"document", "pdf", "attachment", "extract", in, "--to-dir", dir, "--overwrite", "-o", "json"}); code != 0 {
		t.Errorf("--overwrite: exit %d %v", code, errOf(env))
	}
	// A PDF without attachments: ok, nothing written.
	none := filepath.Join(parent, "none")
	code, env = runFailure(t, []string{"document", "pdf", "attachment", "extract", plainPDF(t), "--to-dir", none, "-o", "json"})
	if code != 0 || dataOf(env)["count"] != 0.0 {
		t.Errorf("no attachments: exit %d %v", code, env)
	}
	if _, err := os.Stat(none); err == nil {
		t.Error("no attachments made a folder")
	}
}

// Replacing more than three files in a folder stops an agent, as for the
// other folder writers.
func TestPDFAttachmentExtractReplaceStop(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a", "b", "c", "d"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	asCaller(t, true)
	code, env := runFailure(t, []string{"document", "pdf", "attachment", "extract", samplePDF(t), "--to-dir", dir, "--overwrite", "-o", "json"})
	if code != 6 || errOf(env)["code"] != "CONFIRM_REQUIRED" {
		t.Errorf("exit %d %v", code, errOf(env))
	}
}

func TestPDFPartsRefusals(t *testing.T) {
	in := samplePDF(t)
	d := t.TempDir()
	exists := writeText(t, "exists.pdf", "x")
	badJSON := writeText(t, "bad.json", "{")
	typo := writeText(t, "typo.json", `[{"title": "x", "pgae": 1}]`)
	unknown := writeText(t, "unknown.json", `{"nobody": "x"}`)
	locked := lockedPDF(t)
	o := filepath.Join(d, "o.pdf")
	for _, c := range []struct {
		code string
		exit int
		args []string
	}{
		{"USAGE", 2, []string{"resize", in, "--to", o}},
		{"USAGE", 2, []string{"resize", in, "--paper", "A4", "--factor", "2", "--to", o}},
		{"USAGE", 2, []string{"resize", in, "--paper", "Napkin", "--to", o}},
		{"USAGE", 2, []string{"resize", in, "--factor", "0", "--to", o}},
		{"USAGE", 2, []string{"resize", in, "--paper", "A4", "--pages", "2-3-4", "--to", o}},
		{"USAGE", 2, []string{"crop", in, "--to", o}},
		{"USAGE", 2, []string{"crop", in, "--margin", "1 2 3 4 5", "--to", o}},
		{"USAGE", 2, []string{"image", "list", in, "--pages", "x"}},
		{"USAGE", 2, []string{"bookmark", "edit", in, "--to", o}},
		{"USAGE", 2, []string{"form", "edit", in, "--from", unknown, "--to", o}},
		{"USAGE", 2, []string{"attachment", "extract", in, "--name", "other.txt", "--to-dir", filepath.Join(d, "x")}},
		{"JSON_INVALID", 2, []string{"bookmark", "edit", in, "--from", badJSON, "--to", o}},
		{"JSON_INVALID", 2, []string{"bookmark", "edit", in, "--from", typo, "--to", o}},
		{"JSON_INVALID", 2, []string{"form", "edit", in, "--from", badJSON, "--to", o}},
		{"INPUT_NOT_FOUND", 3, []string{"form", "edit", in, "--from", filepath.Join(d, "none.json"), "--to", o}},
		{"INPUT_NOT_FOUND", 3, []string{"strip", filepath.Join(d, "none.pdf"), "--to", o}},
		{"OUTPUT_EXISTS", 8, []string{"strip", in, "--to", exists}},
		{"OUTPUT_EXISTS", 8, []string{"crop", in, "--margin", "10", "--to", exists}},
		{"PDF_PASSWORD_WRONG", 4, []string{"strip", locked, "--to", o}},
		{"PDF_PASSWORD_WRONG", 4, []string{"attachment", "list", locked}},
		{"PDF_PASSWORD_WRONG", 4, []string{"form", "show", locked}},
		{"PDF_PASSWORD_WRONG", 4, []string{"bookmark", "list", locked}},
		{"PDF_PASSWORD_WRONG", 4, []string{"image", "list", locked}},
	} {
		code, env := runFailure(t, append(append([]string{"document", "pdf"}, c.args...), "-o", "json"))
		if code != c.exit || errOf(env)["code"] != c.code {
			t.Errorf("%v: exit %d %v, want %s exit %d", c.args, code, errOf(env), c.code, c.exit)
		}
	}
	if _, err := os.Stat(o); err == nil {
		t.Error("a refused run wrote its output")
	}
	if b, _ := os.ReadFile(exists); string(b) != "x" {
		t.Error("a refused run replaced a file")
	}
}

// A dry run says what it would write and writes nothing.
func TestPDFPartsDryRun(t *testing.T) {
	in := samplePDF(t)
	d := t.TempDir()
	from := writeText(t, "v.json", `{"name": "x"}`)
	for _, args := range [][]string{
		{"strip", in, "--to", filepath.Join(d, "a.pdf")},
		{"resize", in, "--paper", "A4", "--to", filepath.Join(d, "b.pdf")},
		{"crop", in, "--margin", "5", "--to", filepath.Join(d, "c.pdf")},
		{"form", "edit", in, "--from", from, "--to", filepath.Join(d, "e.pdf")},
		{"attachment", "extract", in, "--to-dir", filepath.Join(d, "f")},
	} {
		if code, env := runFailure(t, append(append([]string{"document", "pdf"}, args...), "--dry-run", "-o", "json")); code != 0 {
			t.Errorf("%v: exit %d %v", args, code, errOf(env))
		}
	}
	if ents, _ := os.ReadDir(d); len(ents) != 0 {
		t.Errorf("a dry run wrote %v", ents)
	}
}

// image extract on a PDF without pictures says so: "no files written" next
// to a note that it saved pictures would contradict itself.
func TestPDFImageExtractWithoutPictures(t *testing.T) {
	in := plainPDF(t)
	code, text := runText(t, []string{"document", "pdf", "image", "extract", in, "--to-dir", filepath.Join(t.TempDir(), "imgs")})
	if code != 0 || text != "no files written\nthe PDF holds no pictures; pages are not drawn as pictures\n" {
		t.Errorf("exit %d, text %q", code, text)
	}
}

// Every command that writes one PDF writes it to the name given, and says
// so when the name does not end in .pdf: in a dry run, and in the note of
// the real one.
func TestAPDFUnderAnotherNameIsNoted(t *testing.T) {
	const want = "the output is a PDF, though its name does not end in .pdf"
	in := plainPDF(t)
	img := filepath.Join(t.TempDir(), "p.png")
	writePNG(t, img, 8, 8)
	pw := writeText(t, "pw", "s3cret-pass\n")
	for name, args := range map[string][]string{
		"merge":   {"document", "pdf", "merge", in, in},
		"rotate":  {"document", "pdf", "rotate", in},
		"shrink":  {"document", "pdf", "compress", in},
		"lock":    {"document", "pdf", "encrypt", in, "--password-file", pw},
		"extract": {"document", "pdf", "page", "extract", in, "--pages", "1"},
		"move":    {"document", "pdf", "page", "move", in, "--pages", "2", "--after", "0"},
		"edit":    {"document", "pdf", "edit", in, "--number"},
		"resize":  {"document", "pdf", "resize", in, "--paper", "A4"},
		"strip":   {"document", "pdf", "strip", in},
		"images":  {"image", "merge", img},
	} {
		for file, noted := range map[string]bool{"out.txt": true, "out": true, "out.pdf": false, "OUT2.PDF": false} {
			to := filepath.Join(t.TempDir(), file)
			for _, dry := range []string{"--dry-run", "--dry-run=false"} {
				code, env := runFailure(t, append(slices.Clone(args), "--to", to, dry, "-o", "json"))
				note, _ := dataOf(env)["note"].(string)
				if code != 0 || strings.Contains(note, want) != noted {
					t.Errorf("%s to %s, %s: exit %d, note %q, error %v; want the name noted: %v", name, file, dry, code, note, errOf(env), noted)
				}
			}
			if b, err := os.ReadFile(to); err != nil || !strings.HasPrefix(string(b), "%PDF-") {
				t.Errorf("%s to %s: no PDF was written there: %v", name, file, err)
			}
		}
	}
}

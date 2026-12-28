package pdfx

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/pdfx/pdftest"
)

// The tests of check, resize, crop, strip and the image, bookmark,
// attachment and form parts. Every expected value comes from what
// pdftest.Sample is written to hold, not from the code under test.

func samplePDF(t testing.TB) string {
	t.Helper()
	return writePDF(t, "sample.pdf", pdftest.Sample())
}

func writePDF(t testing.TB, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func pageWidths(t *testing.T, p string) [][2]float64 {
	t.Helper()
	l, err := ListPages(context.Background(), p, "")
	if err != nil {
		t.Fatal(err)
	}
	var s [][2]float64
	for _, pg := range l.Pages {
		s = append(s, [2]float64{pg.WidthPoints, pg.HeightPoints})
	}
	return s
}

func TestCheckFile(t *testing.T) {
	ctx := context.Background()
	c, err := CheckFile(ctx, samplePDF(t), false)
	if err != nil {
		t.Fatal(err)
	}
	// The sample runs one script from three places: its name tree, when
	// the file opens, and a link on page 1.
	if len(c.Warnings) != 3 || !strings.Contains(strings.Join(c.Warnings, "\n"), "JavaScript") {
		t.Errorf("warnings %q, want the three places of the script", c.Warnings)
	}
	if len(c.Signatures) != 0 || c.Invalid() {
		t.Errorf("signatures %v, want none", c.Signatures)
	}
	if _, err := CheckFile(ctx, samplePDF(t), true); err != nil {
		t.Errorf("strict: %v, want the sample to pass", err)
	}
	if c, err := CheckFile(ctx, writePDF(t, "p.pdf", pdftest.Plain(2)), false); err != nil || len(c.Warnings) != 0 {
		t.Errorf("plain: %v %v, want no warning", c, err)
	}
	if _, err := CheckFile(ctx, writePDF(t, "x.pdf", []byte("%PDF-1.7\nnot a pdf\n")), false); err == nil {
		t.Error("a file that is not a PDF passed the check")
	}
}

// A strict check refuses what the relaxed one lets through: here a name
// tree whose keys are out of order.
func TestCheckFileStrict(t *testing.T) {
	b := strings.Replace(string(pdftest.Sample()), "/Names [(../escape.txt) 15 0 R (note.txt) 13 0 R]", "/Names [(note.txt) 13 0 R (../escape.txt) 15 0 R]", 1)
	p := writePDF(t, "unordered.pdf", []byte(b))
	if _, err := CheckFile(context.Background(), p, false); err != nil {
		t.Errorf("relaxed: %v", err)
	}
	if _, err := CheckFile(context.Background(), p, true); err == nil {
		t.Error("strict: a name tree out of order passed")
	}
}

// A signature whose byte range does not cover the file is reported, and
// is not valid.
func TestCheckFileSignature(t *testing.T) {
	c, err := CheckFile(context.Background(), signedPDF(t, "signed field and flags"), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Signatures) != 1 || c.Signatures[0].Status == "valid" {
		t.Fatalf("signatures %+v, want one that is not valid", c.Signatures)
	}
	if c.Signatures[0].Field != "Signature1" {
		t.Errorf("field %q, want Signature1", c.Signatures[0].Field)
	}
}

// Only a signature found invalid fails a check; unknown does not.
func TestCheckInvalid(t *testing.T) {
	for _, c := range []struct {
		states []string
		want   bool
	}{{nil, false}, {[]string{"valid", "unknown"}, false}, {[]string{"valid", "invalid"}, true}} {
		var ch Check
		for _, s := range c.states {
			ch.Signatures = append(ch.Signatures, Signature{Status: s})
		}
		if ch.Invalid() != c.want {
			t.Errorf("%v: Invalid() = %v", c.states, !c.want)
		}
	}
}

func TestImages(t *testing.T) {
	ctx := context.Background()
	p := samplePDF(t)
	got, err := Images(ctx, p, "")
	want := []Image{{Page: 1, Object: 7, Name: "Im1", Width: 2, Height: 2, Bits: 8, ColorSpace: "DeviceRGB", Bytes: 12}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("images %+v %v, want %+v", got, err, want)
	}
	if got, err := Images(ctx, p, "2-3"); err != nil || len(got) != 0 {
		t.Errorf("pages 2-3: %+v %v, want none", got, err)
	}
	if _, err := Images(ctx, p, "2-3-4"); !errors.Is(err, ErrPageArg) {
		t.Errorf("a bad selection: %v, want ErrPageArg", err)
	}
}

var sampleBookmarks = []Bookmark{
	{Title: "Introduction", Page: 1},
	{Title: "Details", Page: 3, Children: []Bookmark{{Title: "Part A", Page: 3}}},
}

func TestBookmarks(t *testing.T) {
	got, err := Bookmarks(context.Background(), samplePDF(t))
	if err != nil || !reflect.DeepEqual(norm(got), sampleBookmarks) {
		t.Errorf("bookmarks %+v %v, want %+v", got, err, sampleBookmarks)
	}
	if got, err := Bookmarks(context.Background(), writePDF(t, "p.pdf", pdftest.Plain(1))); err != nil || len(got) != 0 {
		t.Errorf("no outline: %+v %v", got, err)
	}
}

// norm drops the empty child lists, so a test compares content.
func norm(bms []Bookmark) []Bookmark {
	for i := range bms {
		if len(bms[i].Children) == 0 {
			bms[i].Children = nil
		}
		norm(bms[i].Children)
	}
	return bms
}

func TestEditBookmarks(t *testing.T) {
	ctx := context.Background()
	in, d := samplePDF(t), t.TempDir()
	mine := []Bookmark{{Title: "One", Page: 1, Children: []Bookmark{{Title: "Two", Page: 2}}}}
	read := func(p string) []Bookmark {
		t.Helper()
		b, err := Bookmarks(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return norm(b)
	}
	replaced := filepath.Join(d, "r.pdf")
	if err := EditBookmarks(ctx, in, replaced, mine, false); err != nil {
		t.Fatal(err)
	}
	if got := read(replaced); !reflect.DeepEqual(got, mine) {
		t.Errorf("replaced: %+v, want %+v", got, mine)
	}
	added := filepath.Join(d, "a.pdf")
	more := []Bookmark{{Title: "End", Page: 3}}
	if err := EditBookmarks(ctx, in, added, more, true); err != nil {
		t.Fatal(err)
	}
	if got := read(added); !reflect.DeepEqual(got, append(slices.Clone(sampleBookmarks), more...)) {
		t.Errorf("added: %+v", got)
	}
	if err := EditBookmarks(ctx, in, filepath.Join(d, "early.pdf"), mine, true); !errors.Is(err, ErrPageArg) {
		t.Errorf("adding a bookmark of page 1 after one of page 3: %v, want an argument error", err)
	}
	cleared := filepath.Join(d, "c.pdf")
	if err := EditBookmarks(ctx, in, cleared, nil, false); err != nil {
		t.Fatal(err)
	}
	if got := read(cleared); len(got) != 0 {
		t.Errorf("cleared: %+v", got)
	}
	deep := Bookmark{Title: "x", Page: 1}
	for range MaxBookmarkDepth {
		deep = Bookmark{Title: "x", Page: 1, Children: []Bookmark{deep}}
	}
	many := make([]Bookmark, MaxBookmarks+1)
	for i := range many {
		many[i] = Bookmark{Title: "x", Page: 1}
	}
	for name, bms := range map[string][]Bookmark{
		"page 0":       {{Title: "x", Page: 0}},
		"past the end": {{Title: "x", Page: 4}},
		"a child past": {{Title: "x", Page: 1, Children: []Bookmark{{Title: "y", Page: 9}}}},
		"out of order": {{Title: "x", Page: 2}, {Title: "y", Page: 1}},
		"child before": {{Title: "x", Page: 2, Children: []Bookmark{{Title: "y", Page: 1}}}},
		"no title":     {{Title: " ", Page: 1}},
		"long title":   {{Title: strings.Repeat("x", MaxTitleBytes+1), Page: 1}},
		"too deep":     {deep},
		"too many":     many,
	} {
		out := filepath.Join(d, "bad.pdf")
		if err := EditBookmarks(ctx, in, out, bms, false); !errors.Is(err, ErrPageArg) {
			t.Errorf("%s: %v, want an argument error", name, err)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: a file was written", name)
		}
	}
	if err := EditBookmarks(ctx, in, filepath.Join(d, "n.pdf"), nil, true); !errors.Is(err, ErrPageArg) {
		t.Errorf("adding nothing: %v", err)
	}
}

func TestAttachments(t *testing.T) {
	got, err := Attachments(context.Background(), samplePDF(t))
	want := []Attachment{{Name: "../escape.txt", Bytes: 19}, {Name: "note.txt", Description: "A short note", Bytes: 13}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("attachments %+v %v, want %+v", got, err, want)
	}
	if got, err := Attachments(context.Background(), writePDF(t, "p.pdf", pdftest.Plain(1))); err != nil || len(got) != 0 {
		t.Errorf("none: %+v %v", got, err)
	}
}

// Every file lands inside the folder, under the last part of its name,
// and nothing is written beside it.
func TestExtractAttachmentsStaysInTheFolder(t *testing.T) {
	ctx := context.Background()
	in := samplePDF(t)
	parent := filepath.Join(t.TempDir(), "a", "b")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, "out")
	got, err := ExtractAttachments(ctx, in, dir, nil)
	if err != nil || !slices.Equal(got, []string{"escape.txt", "note.txt"}) {
		t.Fatalf("written %v %v", got, err)
	}
	for name, body := range map[string]string{"escape.txt": "should stay inside\n", "note.txt": "hello, world\n"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != body {
			t.Errorf("%s: %q %v, want %q", name, b, err, body)
		}
	}
	ents, _ := os.ReadDir(parent)
	if len(ents) != 1 || ents[0].Name() != "out" {
		t.Errorf("beside the folder: %v, want only out", ents)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(parent), "escape.txt")); err == nil {
		t.Error("escape.txt was written outside the folder")
	}

	one := filepath.Join(t.TempDir(), "one")
	if got, err := ExtractAttachments(ctx, in, one, []string{"note.txt"}); err != nil || !slices.Equal(got, []string{"note.txt"}) {
		t.Errorf("by name: %v %v", got, err)
	}
	if _, err := ExtractAttachments(ctx, in, filepath.Join(t.TempDir(), "x"), []string{"other.txt"}); !errors.Is(err, ErrPageArg) {
		t.Errorf("an unknown name: %v, want an argument error", err)
	}
	none := filepath.Join(t.TempDir(), "none")
	if got, err := ExtractAttachments(ctx, writePDF(t, "p.pdf", pdftest.Plain(1)), none, nil); err != nil || len(got) != 0 {
		t.Errorf("no attachments: %v %v", got, err)
	}
	if _, err := os.Stat(none); err == nil {
		t.Error("a PDF without attachments made the folder")
	}
}

// Over the limits, nothing is written: one file over the stream limit,
// and the count of files.
func TestAttachmentLimits(t *testing.T) {
	old := Limits
	defer func() { Limits = old }()
	Limits.DecodeBytes = 15 // escape.txt holds 19 bytes
	in := samplePDF(t)
	if _, err := Attachments(context.Background(), in); !IsTooLarge(err) {
		t.Errorf("list: %v, want too large", err)
	}
	dir := filepath.Join(t.TempDir(), "out")
	if _, err := ExtractAttachments(context.Background(), in, dir, nil); !IsTooLarge(err) {
		t.Errorf("extract: %v, want too large", err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("a refused extract made the folder")
	}
}

func TestAttachmentName(t *testing.T) {
	for in, want := range map[string]string{
		"note.txt":          "note.txt",
		"../escape.txt":     "escape.txt",
		"../../etc/passwd":  "passwd",
		`..\..\x.exe`:       "x.exe",
		`C:\Windows\x.dll`:  "x.dll",
		"/abs/path.pdf":     "path.pdf",
		"..":                "attachment",
		".":                 "attachment",
		"":                  "attachment",
		"...":               "attachment",
		"dir/":              "dir",
		"a:b?c*.txt":        "a_b_c_.txt",
		"bell\x07\x00.txt":  "bell__.txt",
		"trailing. ":        "trailing",
		"日本語.txt":           "日本語.txt",
		"<script>.html":     "_script_.html",
		"x\u202egnp.exe":    "x\u202egnp.exe",
		"a/b/../../../c.sh": "c.sh",
	} {
		if got := AttachmentName(in); got != want {
			t.Errorf("AttachmentName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUniqueNames(t *testing.T) {
	taken := map[string]bool{}
	var got []string
	for _, n := range []string{"a.txt", "A.txt", "a.txt", "b", "b", ".env", ".env"} {
		got = append(got, unique(n, taken))
	}
	want := []string{"a.txt", "A (2).txt", "a (3).txt", "b", "b (2)", ".env", ".env (2)"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Any name gives a name that stays in its folder: one part, not . or ..,
// no control character, and the same name again when cleaned twice.
func FuzzAttachmentName(f *testing.F) {
	for _, s := range []string{"", "..", "../x", `..\x`, "a/b", "C:x", "\x00", " .", "x\u202e"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n := AttachmentName(s)
		if n == "" || n == "." || n == ".." || strings.ContainsAny(n, `/\:`) || n != AttachmentName(n) {
			t.Fatalf("AttachmentName(%q) = %q", s, n)
		}
		for _, r := range n {
			if r < 0x20 || r == 0x7f {
				t.Fatalf("AttachmentName(%q) = %q holds a control character", s, n)
			}
		}
		if filepath.Base(n) != n {
			t.Fatalf("AttachmentName(%q) = %q is not one part of a path here", s, n)
		}
	})
}

func TestStrip(t *testing.T) {
	ctx := context.Background()
	in, d := samplePDF(t), t.TempDir()
	all := filepath.Join(d, "all.pdf")
	got, err := Strip(ctx, in, all, StripParts{true, true, true, true})
	// The sample has a title, a link and a comment, a script that runs
	// from the name tree, when the file opens and from the link, and an
	// empty page 2.
	want := Stripped{Metadata: true, Annotations: 2, Scripts: 3, EmptyPages: []int{2}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("stripped %+v %v, want %+v", got, err, want)
	}
	c, err := CheckFile(ctx, all, true)
	if err != nil || len(c.Warnings) != 0 {
		t.Errorf("after strip: %v %v, want a valid PDF with no script", c.Warnings, err)
	}
	info, err := ReadInfo(ctx, all)
	if err != nil || info.Title != "" || info.Author != "" || info.Pages != 2 {
		t.Errorf("after strip: %+v %v, want no title or author and 2 pages", info, err)
	}
	// What strip keeps: the form, the bookmarks (moved with their pages),
	// the attachments and the picture.
	if f, err := FormFields(ctx, all); err != nil || len(f) != 2 {
		t.Errorf("form after strip: %+v %v", f, err)
	}
	if b, err := Bookmarks(ctx, all); err != nil || len(b) != 2 || b[1].Page != 2 {
		t.Errorf("bookmarks after strip: %+v %v, want Details on page 2", b, err)
	}
	if a, err := Attachments(ctx, all); err != nil || len(a) != 2 {
		t.Errorf("attachments after strip: %+v %v", a, err)
	}
	if im, err := Images(ctx, all, ""); err != nil || len(im) != 1 {
		t.Errorf("pictures after strip: %+v %v", im, err)
	}

	meta := filepath.Join(d, "meta.pdf")
	got, err = Strip(ctx, in, meta, StripParts{Metadata: true})
	if err != nil || !reflect.DeepEqual(got, Stripped{Metadata: true, EmptyPages: []int{}}) {
		t.Errorf("metadata only: %+v %v", got, err)
	}
	if c, err := CheckFile(ctx, meta, false); err != nil || len(c.Warnings) != 3 {
		t.Errorf("metadata only kept the scripts? %v %v", c.Warnings, err)
	}
	if n := len(pageWidths(t, meta)); n != 3 {
		t.Errorf("metadata only: %d pages, want 3", n)
	}
}

// A PDF of empty pages keeps its first.
func TestStripKeepsOnePage(t *testing.T) {
	in := writePDF(t, "blank.pdf", pdftest.Assemble([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 5 0 R >>",
		pdftest.Stream("", " \n\t "),
	}, ""))
	out := filepath.Join(t.TempDir(), "o.pdf")
	got, err := Strip(context.Background(), in, out, StripParts{EmptyPages: true})
	if err != nil || !slices.Equal(got.EmptyPages, []int{2}) {
		t.Fatalf("%+v %v, want page 2 removed", got, err)
	}
	if w := pageWidths(t, out); len(w) != 1 || w[0][0] != 100 {
		t.Errorf("pages %v, want page 1 only", w)
	}
}

// Scripts written inside other objects, deeper than a page, are found.
func TestStripScriptsInNestedObjects(t *testing.T) {
	in := writePDF(t, "nested.pdf", pdftest.Assemble([]string{
		"<< /Type /Catalog /Pages 2 0 R /OpenAction << /S /JavaScript /JS (a\\(\\)) >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /AA << /O << /S /Launch /F (calc.exe) >> >>" +
			" /Annots [<< /Type /Annot /Subtype /Link /Rect [0 0 10 10] /A << /S /URI /URI (https://example.test) /Next << /S /JavaScript /JS (b\\(\\)) >> >> >>] >>",
	}, ""))
	out := filepath.Join(t.TempDir(), "o.pdf")
	got, err := Strip(context.Background(), in, out, StripParts{Scripts: true})
	if err != nil || got.Scripts != 3 {
		t.Fatalf("%+v %v, want 3 scripts: open, page action, a link's next action", got, err)
	}
	all := objectsText(t, out)
	for _, s := range []string{"JavaScript", "Launch", "calc.exe"} {
		if strings.Contains(all, s) {
			t.Errorf("the output still holds %s", s)
		}
	}
	if !strings.Contains(all, "example.test") {
		t.Error("the link to a web page went too")
	}
}

// objectsText is every object of the PDF at p written out, as pdfcpu reads
// them: the file itself may keep them in compressed object streams.
func objectsText(t *testing.T, p string) string {
	t.Helper()
	c, err := readPDF(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, e := range c.Table {
		if e != nil && !e.Free && e.Object != nil {
			b.WriteString(e.Object.String() + "\n")
		}
	}
	return b.String()
}

func TestStripRefusesObjectsTooDeep(t *testing.T) {
	deep := strings.Repeat("[", maxObjectDepth+5) + strings.Repeat("]", maxObjectDepth+5)
	in := writePDF(t, "deep.pdf", pdftest.Assemble([]string{
		"<< /Type /Catalog /Pages 2 0 R /X " + deep + " >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>",
	}, ""))
	out := filepath.Join(t.TempDir(), "o.pdf")
	if _, err := Strip(context.Background(), in, out, StripParts{Scripts: true}); err == nil {
		t.Error("a file nested too deep was cleaned")
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a refused strip wrote a file")
	}
}

func TestResizeAndCrop(t *testing.T) {
	ctx := context.Background()
	in, d := writePDF(t, "p.pdf", pdftest.Plain(2)), t.TempDir()
	out := filepath.Join(d, "a5.pdf")
	if err := Resize(ctx, in, out, "A5", 0, nil); err != nil {
		t.Fatal(err)
	}
	// A5 is 148 by 210 mm: 419.53 by 595.28 points, which pdfcpu rounds.
	if w := pageWidths(t, out); len(w) != 2 || w[0] != [2]float64{420, 595} {
		t.Errorf("A5: %v", w)
	}
	out = filepath.Join(d, "half.pdf")
	if err := Resize(ctx, in, out, "", 0.5, []string{"2"}); err != nil {
		t.Fatal(err)
	}
	if w := pageWidths(t, out); !reflect.DeepEqual(w, [][2]float64{{612, 792}, {306, 396}}) {
		t.Errorf("half of page 2: %v", w)
	}
	out = filepath.Join(d, "crop.pdf")
	if err := Crop(ctx, in, out, "10 20", nil); err != nil {
		t.Fatal(err)
	}
	if w := pageWidths(t, out); w[0] != [2]float64{612 - 40, 792 - 20} {
		t.Errorf("crop 10 20: %v", w)
	}
	for name, err := range map[string]error{
		"paper":     Resize(ctx, in, filepath.Join(d, "x.pdf"), "A99", 0, nil),
		"factor 0":  Resize(ctx, in, filepath.Join(d, "x.pdf"), "", 0, nil),
		"factor 11": Resize(ctx, in, filepath.Join(d, "x.pdf"), "", 11, nil),
		"margin":    Crop(ctx, in, filepath.Join(d, "x.pdf"), "a", nil),
		"5 numbers": Crop(ctx, in, filepath.Join(d, "x.pdf"), "1 2 3 4 5", nil),
		"box":       Crop(ctx, in, filepath.Join(d, "x.pdf"), "[0 0 10 10]", nil),
		"60%":       Crop(ctx, in, filepath.Join(d, "x.pdf"), "60%", nil),
	} {
		if !errors.Is(err, ErrPageArg) {
			t.Errorf("%s: %v, want an argument error", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(d, "x.pdf")); err == nil {
		t.Error("a refused change wrote a file")
	}
}

func TestFormFieldsAndFill(t *testing.T) {
	ctx := context.Background()
	in, d := samplePDF(t), t.TempDir()
	got, err := FormFields(ctx, in)
	want := []FormField{
		{ID: "18", Name: "name", Type: "text", Value: "Ada", Default: "", Pages: []int{1}},
		{ID: "19", Name: "agree", Type: "checkbox", Value: false, Default: false, Pages: []int{1}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("fields %+v %v, want %+v", got, err, want)
	}
	out := filepath.Join(d, "f.pdf")
	set, err := FillForm(ctx, in, out, map[string]any{"name": "Grace Hopper", "19": true})
	if err != nil || !slices.Equal(set, []string{"name", "agree"}) {
		t.Fatalf("set %v %v", set, err)
	}
	got, err = FormFields(ctx, out)
	if err != nil || got[0].Value != "Grace Hopper" || got[1].Value != true {
		t.Errorf("after fill: %+v %v", got, err)
	}
	for name, v := range map[string]map[string]any{
		"unknown field": {"nobody": "x"},
		"text as bool":  {"name": true},
		"box as string": {"agree": "yes"},
		"nothing":       {},
	} {
		bad := filepath.Join(d, "bad.pdf")
		if _, err := FillForm(ctx, in, bad, v); !errors.Is(err, ErrPageArg) {
			t.Errorf("%s: %v, want an argument error", name, err)
		}
		if _, err := os.Stat(bad); err == nil {
			t.Errorf("%s: a file was written", name)
		}
	}
	plain := writePDF(t, "p.pdf", pdftest.Plain(1))
	if f, err := FormFields(ctx, plain); err != nil || len(f) != 0 {
		t.Errorf("no form: %+v %v", f, err)
	}
	if _, err := FillForm(ctx, plain, filepath.Join(d, "n.pdf"), map[string]any{"x": "y"}); !errors.Is(err, ErrPageArg) {
		t.Errorf("fill without a form: %v", err)
	}
}

// The stream limit holds in the new commands that decode streams.
func TestNewCommandsRefuseBombs(t *testing.T) {
	old := Limits
	Limits.DecodeBytes = 1 << 20
	defer func() { Limits = old }()
	p := bombPDF(t, 4<<20)
	ctx := context.Background()
	d := t.TempDir()
	_, check := CheckFile(ctx, p, false)
	_, strip := Strip(ctx, p, filepath.Join(d, "s.pdf"), StripParts{EmptyPages: true})
	for name, err := range map[string]error{"check": check, "strip": strip} {
		if !IsTooLarge(err) {
			t.Errorf("%s: %v, want the decode limit error", name, err)
		}
	}
}

// The new commands read under the input size limit.
func TestNewCommandsRefuseLargeInputs(t *testing.T) {
	old := Limits
	Limits.InputBytes = 100
	defer func() { Limits = old }()
	p := samplePDF(t)
	ctx := context.Background()
	d := t.TempDir()
	_, e1 := CheckFile(ctx, p, false)
	_, e2 := Images(ctx, p, "")
	_, e3 := Bookmarks(ctx, p)
	_, e4 := Attachments(ctx, p)
	_, e5 := FormFields(ctx, p)
	_, e6 := Strip(ctx, p, filepath.Join(d, "s.pdf"), StripParts{Metadata: true})
	e7 := Resize(ctx, p, filepath.Join(d, "r.pdf"), "A4", 0, nil)
	e8 := Crop(ctx, p, filepath.Join(d, "c.pdf"), "10", nil)
	_, e9 := ExtractAttachments(ctx, p, filepath.Join(d, "x"), nil)
	for i, err := range []error{e1, e2, e3, e4, e5, e6, e7, e8, e9} {
		if !IsTooLarge(err) {
			t.Errorf("command %d: %v, want the input size limit", i+1, err)
		}
	}
}

// Any bytes: the readers and strip return, within the time limit, without
// a panic reaching the caller.
func FuzzCheckFile(f *testing.F) {
	fuzzSeeds(f)
	f.Add(pdftest.Sample())
	f.Fuzz(func(t *testing.T, data []byte) {
		p := filepath.Join(t.TempDir(), "f.pdf")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		withinTime(t, func() { _, _ = CheckFile(context.Background(), p, false) })
	})
}

func FuzzStrip(f *testing.F) {
	fuzzSeeds(f)
	f.Add(pdftest.Sample())
	f.Fuzz(func(t *testing.T, data []byte) {
		d := t.TempDir()
		p := filepath.Join(d, "f.pdf")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		withinTime(t, func() {
			_, _ = Strip(context.Background(), p, filepath.Join(d, "o.pdf"), StripParts{true, true, true, true})
		})
	})
}

// Any bytes: the attachments that are written stay in their folder.
func FuzzExtractAttachments(f *testing.F) {
	fuzzSeeds(f)
	f.Add(pdftest.Sample())
	f.Fuzz(func(t *testing.T, data []byte) {
		d := t.TempDir()
		p := filepath.Join(d, "f.pdf")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(d, "out")
		withinTime(t, func() { _, _ = ExtractAttachments(context.Background(), p, dir, nil) })
		ents, _ := os.ReadDir(d)
		for _, e := range ents {
			if e.Name() != "f.pdf" && e.Name() != "out" {
				t.Fatalf("%s was written beside the folder", e.Name())
			}
		}
	})
}

// attachmentPDF is a PDF of one page with one attachment, big.bin: size
// zero bytes packed with Flate, so a small file holds a large one.
func attachmentPDF(t testing.TB, size int) string {
	t.Helper()
	var z bytes.Buffer
	w, _ := zlib.NewWriterLevel(&z, zlib.BestCompression)
	_, _ = w.Write(make([]byte, size))
	_ = w.Close()
	return writePDF(t, "big.pdf", pdftest.Assemble([]string{
		"<< /Type /Catalog /Pages 2 0 R /Names << /EmbeddedFiles << /Names [(big.bin) 4 0 R] >> >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>",
		"<< /Type /Filespec /F (big.bin) /UF (big.bin) /EF << /F 5 0 R >> >>",
		fmt.Sprintf("<< /Type /EmbeddedFile /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream", z.Len(), z.Bytes()),
	}, ""))
}

// allocated is the memory fn takes from the heap, in all: a file read a
// piece at a time takes little, one held whole takes at least its size.
func allocated(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A large attachment is written, and one over the limit refused, without
// holding it in memory: under 8 MiB of the heap for a 48 MiB file and a
// 96 MiB one. Holding either whole would take 48 MiB or more.
func TestExtractAttachmentMemory(t *testing.T) {
	old := Limits
	defer func() { Limits = old }()
	Limits.DecodeBytes = 64 << 20
	ctx := context.Background()
	const most = 8 << 20

	in := attachmentPDF(t, 48<<20)
	dir := filepath.Join(t.TempDir(), "out")
	var err error
	if n := allocated(func() { _, err = ExtractAttachments(ctx, in, dir, nil) }); err != nil || n > most {
		t.Fatalf("48 MiB file: %d bytes of the heap, %v; want under %d and no error", n, err, most)
	}
	if fi, err := os.Stat(filepath.Join(dir, "big.bin")); err != nil || fi.Size() != 48<<20 {
		t.Fatalf("big.bin: %v %v, want 48 MiB", fi, err)
	}
	if n := allocated(func() { _, err = Attachments(ctx, in) }); err != nil || n > most {
		t.Errorf("list: %d bytes of the heap, %v", n, err)
	}

	bomb := attachmentPDF(t, 96<<20)
	refused := filepath.Join(t.TempDir(), "out")
	if n := allocated(func() { _, err = ExtractAttachments(ctx, bomb, refused, nil) }); !IsTooLarge(err) || n > most {
		t.Errorf("96 MiB file over a 64 MiB limit: %d bytes of the heap, %v; want too large under %d", n, err, most)
	}
	if _, err := os.Stat(refused); err == nil {
		t.Error("a refused extract made the folder")
	}
}

// signatureSeeds are the starts of the PKCS#7 data a signature holds: a
// SignedData sequence, one cut short, one with a length longer than the
// data, and nothing.
var signatureSeeds = [][]byte{
	{0x30, 0x80, 0x06, 0x09, 0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x07, 0x02, 0xa0, 0x80, 0x30, 0x80, 0x02, 0x01, 0x01, 0x00, 0x00},
	{0x30, 0x0b, 0x06, 0x09, 0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x07, 0x02},
	{0x30, 0x84, 0x7f, 0xff, 0xff, 0xff, 0x06, 0x09},
	{},
}

// brokenSignaturePDF is a PDF of one page whose form holds one signature,
// with the given PKCS#7 data, byte range and sub-filter.
func brokenSignaturePDF(contents []byte, byteRange [4]uint32, subFilter string) []byte {
	return pdftest.Assemble([]string{
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [4 0 R] /SigFlags 3 >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Annots [4 0 R] >>",
		"<< /FT /Sig /T (Signature1) /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /V 5 0 R /P 3 0 R >>",
		fmt.Sprintf("<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /%s /ByteRange [%d %d %d %d] /Contents <%x> /M (D:20260101000000Z) >>",
			subFilter, byteRange[0], byteRange[1], byteRange[2], byteRange[3], contents),
	}, "")
}

// Broken signatures: check returns within the time limit, without a panic
// reaching the caller, and never calls such a signature valid.
func FuzzCheckSignature(f *testing.F) {
	for _, s := range signatureSeeds {
		for _, sub := range []string{"adbe.pkcs7.detached", "adbe.pkcs7.sha1", "ETSI.CAdES.detached", "adbe.x509.rsa_sha1"} {
			f.Add(s, uint32(0), uint32(100), uint32(200), uint32(100), sub)
		}
	}
	f.Add([]byte{0x30}, uint32(0), uint32(0), uint32(0), uint32(0), "adbe.pkcs7.detached")
	f.Add([]byte{0x30}, uint32(1<<31), uint32(1<<31), uint32(1<<32-1), uint32(1<<32-1), "adbe.pkcs7.detached")
	f.Fuzz(func(t *testing.T, contents []byte, a, b, c, d uint32, subFilter string) {
		if len(contents) > 1<<16 || strings.ContainsAny(subFilter, " /<>[]()%\r\n\t\x00") || subFilter == "" {
			t.Skip()
		}
		p := filepath.Join(t.TempDir(), "f.pdf")
		if err := os.WriteFile(p, brokenSignaturePDF(contents, [4]uint32{a, b, c, d}, subFilter), 0o600); err != nil {
			t.Fatal(err)
		}
		withinTime(t, func() {
			res, err := CheckFile(context.Background(), p, false)
			if err != nil {
				return
			}
			for _, s := range res.Signatures {
				if s.Status == "valid" {
					t.Fatalf("a broken signature reads as valid: %+v", s)
				}
			}
		})
	})
}

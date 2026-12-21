package pdfx

import (
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytes"
	"compress/zlib"
	"fmt"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func TestConfIsOffline(t *testing.T) {
	if !conf().Offline {
		t.Fatal("pdfcpu must run offline so PDFs never leave the machine")
	}
}

func TestPDFDate(t *testing.T) {
	cases := map[string]string{
		"D:20261118111924+07'00'": "2026-11-18T11:19:24+07:00",
		"D:20261118111924Z":       "2026-11-18T11:19:24Z",
		"D:20261118111924":        "2026-11-18T11:19:24Z",
		"not a date":              "not a date",
		"":                        "",
	}
	for in, want := range cases {
		if got := pdfDate(in); got != want {
			t.Errorf("pdfDate(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProtectUnlock(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	f, err := os.Create(img)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	ctx := context.Background()
	src := filepath.Join(dir, "a.pdf")
	if err := FromImage(ctx, []string{img}, src); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(dir, "locked.pdf")
	if err := Protect(ctx, src, locked, "s3cret-pass"); err != nil {
		t.Fatal(err)
	}
	if info, err := ReadInfo(ctx, locked); err == nil && !info.Encrypted {
		t.Error("protected file is not encrypted")
	}
	if err := Unlock(ctx, locked, filepath.Join(dir, "bad.pdf"), "wrong"); err == nil {
		t.Error("wrong password unlocked the file")
	}
	open := filepath.Join(dir, "open.pdf")
	if err := Unlock(ctx, locked, open, "s3cret-pass"); err != nil {
		t.Fatal(err)
	}
	if info, err := ReadInfo(ctx, open); err != nil || info.Encrypted {
		t.Errorf("unlocked info = %+v, %v", info, err)
	}
	if err := Protect(ctx, src, locked, ""); err == nil {
		t.Error("empty password accepted")
	}
}

func TestNumberPages(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	f, err := os.Create(img)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewGray(image.Rect(0, 0, 200, 200))); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	ctx := context.Background()
	src := filepath.Join(dir, "a.pdf")
	if err := FromImage(ctx, []string{img, img}, src); err != nil {
		t.Fatal(err)
	}
	numbered := filepath.Join(dir, "n.pdf")
	if err := NumberPages(ctx, src, numbered, "%p of %P", "bc", nil); err != nil {
		t.Fatal(err)
	}
	r, err := os.Open(numbered)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	pi, err := api.PDFInfo(ctx, r, numbered, nil, false, conf())
	if err != nil {
		t.Fatal(err)
	}
	if !pi.Watermarked || pi.PageCount != 2 {
		t.Errorf("numbered: watermarked=%v pages=%d", pi.Watermarked, pi.PageCount)
	}
	if err := NumberPages(ctx, src, filepath.Join(dir, "x.pdf"), "", "middle", nil); err == nil {
		t.Error("bad position accepted")
	}
}

func bombPDF(t testing.TB, inflated int) string {
	var z bytes.Buffer
	w, _ := zlib.NewWriterLevel(&z, zlib.BestCompression)
	_, _ = w.Write(make([]byte, inflated))
	_ = w.Close()
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", z.Len(), z.Bytes()),
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offs := []int{}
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
	p := filepath.Join(t.TempDir(), "bomb.pdf")
	_ = os.WriteFile(p, b.Bytes(), 0o644)
	return p
}

// TestBombIsRefused: a 4 MiB zero stream against a 1 MiB limit. Every
// command that decodes page content must stop with the limit error.
func TestBombIsRefused(t *testing.T) {
	old := Limits
	Limits.DecodeBytes = 1 << 20
	defer func() { Limits = old }()
	p := bombPDF(t, 4<<20)
	ctx := context.Background()
	d := t.TempDir()
	errs := map[string]error{
		"compress":  Compress(ctx, p, filepath.Join(d, "c.pdf")),
		"number":    NumberPages(ctx, p, filepath.Join(d, "n.pdf"), "%p", "bc", nil),
		"watermark": Watermark(ctx, p, filepath.Join(d, "w.pdf"), "x", "", nil),
		"pages":     KeepPages(ctx, p, filepath.Join(d, "k.pdf"), "1"),
	}
	for name, err := range errs {
		if !IsTooLarge(err) {
			t.Errorf("%s: got %v, want the decode limit error", name, err)
		}
	}
}

func TestInputSizeLimit(t *testing.T) {
	old := Limits
	Limits.InputBytes = 100
	defer func() { Limits = old }()
	p := bombPDF(t, 10)
	if _, err := ReadInfo(context.Background(), p); !IsTooLarge(err) {
		t.Errorf("got %v, want the input size limit error", err)
	}
}

// FuzzReadInfo and FuzzCompress feed arbitrary bytes to the PDF reader.
// Run them with a time and memory limit, as docs/security records.
func FuzzReadInfo(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		p := filepath.Join(t.TempDir(), "f.pdf")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		withinTime(t, func() { _, _ = ReadInfo(context.Background(), p) })
	})
}

func FuzzCompress(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		d := t.TempDir()
		p := filepath.Join(d, "f.pdf")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		withinTime(t, func() { _ = Compress(context.Background(), p, filepath.Join(d, "out.pdf")) })
	})
}

func fuzzSeeds(f *testing.F) {
	for _, n := range []int{0, 100, 64 << 10} {
		b, err := os.ReadFile(bombPDF(f, n))
		if err == nil {
			f.Add(b)
		}
	}
	f.Add([]byte("%PDF-1.7\n%%EOF\n"))
	f.Add(rootIsAPageBytes)
}

// rootIsAPageBytes is a small file whose page tree root is a /Page with an
// empty /Kids. pdfcpu counts no page in it, and the code of pdfcpu that
// collects the page boxes for the summary of a PDF indexes the empty list
// and panics. A file must never end the process.
var rootIsAPageBytes = []byte("%PDF-1.7\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n" +
	"2 0 obj\n<< /Type /Page /Kids [] /Count 0 >>\nendobj\n" +
	"trailer\n<< /Size 3 /Root 1 0 R >>\n%%EOF\n")

func rootIsAPagePDF(t testing.TB) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "root-is-a-page.pdf")
	if err := os.WriteFile(p, rootIsAPageBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// recoverPDF answers a panic with ErrStructure, and leaves an error that was
// returned, and a call that went well, as they are.
func TestRecoverPDF(t *testing.T) {
	run := func(fn func() error) (err error) {
		defer recoverPDF(&err)
		return fn()
	}
	if err := run(func() error { panic("index out of range") }); err != ErrStructure {
		t.Errorf("a panic gave %v, want ErrStructure", err)
	}
	var arr []int
	if err := run(func() error { _ = arr[0]; return nil }); err != ErrStructure {
		t.Errorf("a runtime error gave %v, want ErrStructure", err)
	}
	own := errors.New("its own error")
	if err := run(func() error { return own }); err != own {
		t.Errorf("an error that was returned became %v", err)
	}
	if err := run(func() error { return nil }); err != nil {
		t.Errorf("a call that went well gave %v", err)
	}
}

// A damaged or hostile PDF can make the PDF library panic. No function of the
// package may pass that on: each answers with an error, or with what it can.
func TestAPanicInThePDFLibraryIsAnError(t *testing.T) {
	ctx := context.Background()
	in := rootIsAPagePDF(t)
	d := t.TempDir()
	o := func(name string) string { return filepath.Join(d, name) }
	pw := "x"
	if _, err := ReadInfo(ctx, in); err == nil || !strings.Contains(err.Error(), "cannot read") {
		t.Errorf("ReadInfo: got %v, want the error of a PDF that cannot be read", err)
	}
	// The rest ask pdfcpu for pages or not; they need only not end the process.
	_, _ = ListPages(ctx, in, "")
	_, _ = PlanMove(ctx, in, "1", 0)
	_, _ = MovePages(ctx, in, o("move.pdf"), "1", 0)
	_, _ = MovePagesInvalidatingSignatures(ctx, in, o("move-yes.pdf"), "1", 0)
	_ = Merge(ctx, []string{in, in}, o("merge.pdf"))
	_ = Split(ctx, in, o("split"), 1)
	_ = Compress(ctx, in, o("compress.pdf"))
	_ = Rotate(ctx, in, o("rotate.pdf"), 90, nil)
	_ = Watermark(ctx, in, o("watermark.pdf"), "text", "", nil)
	_ = ToImage(ctx, in, o("images"), nil)
	_ = KeepPages(ctx, in, o("keep.pdf"), "1")
	_ = RemovePages(ctx, in, o("remove.pdf"), "1")
	_ = NumberPages(ctx, in, o("number.pdf"), "%p", "bc", nil)
	_ = NUp(ctx, in, o("nup.pdf"), 4, "A4")
	_ = Booklet(ctx, in, o("booklet.pdf"), 2, "A4")
	_ = Protect(ctx, in, o("protect.pdf"), pw)
	_ = Unlock(ctx, in, o("unlock.pdf"), pw)
}

// withinTime fails the fuzz input when fn runs longer than 5 seconds, so
// the fuzzer saves inputs that hang, not only inputs that crash.
func withinTime(t *testing.T, fn func()) {
	done := make(chan struct{})
	go func() { fn(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("took longer than 5s")
	}
}

func TestNUpAndBooklet(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	f, _ := os.Create(img)
	_ = png.Encode(f, image.NewGray(image.Rect(0, 0, 50, 70)))
	_ = f.Close()
	ctx := context.Background()
	src := filepath.Join(dir, "a.pdf")
	if err := FromImage(ctx, []string{img, img, img, img}, src); err != nil {
		t.Fatal(err)
	}
	for name, fn := range map[string]func(string) error{
		"nup":     func(o string) error { return NUp(ctx, src, o, 4, "A4") },
		"booklet": func(o string) error { return Booklet(ctx, src, o, 2, "A4") },
	} {
		o := filepath.Join(dir, name+".pdf")
		if err := fn(o); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		info, err := ReadInfo(ctx, o)
		if err != nil || info.Pages < 1 || info.Pages >= 4 {
			t.Errorf("%s: %d pages, %v; want fewer sheets than the 4 pages", name, info.Pages, err)
		}
	}
	if err := NUp(ctx, src, filepath.Join(dir, "x.pdf"), 5, "A4"); err == nil {
		t.Error("5 per sheet accepted")
	}
}

// ownerLocked is five() locked with an owner password only: it opens without
// a password, and the owner password limits what may be done with it.
func ownerLocked(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "owner.pdf")
	c := conf()
	c.UserPW, c.OwnerPW = "", "owner"
	c.EncryptUsingAES = true
	c.EncryptKeyLength = 256
	c.Permissions = model.PermissionsNone
	if err := api.EncryptFile(context.Background(), five(t), p, c); err != nil {
		t.Fatal(err)
	}
	return p
}

func pdfInfo(t *testing.T, path string) *pdfcpu.PDFInfo {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	pi, err := api.PDFInfo(context.Background(), f, path, nil, false, conf())
	if err != nil {
		t.Fatal(err)
	}
	return pi
}

// The limits an owner password sets are never lost on the way: a move keeps
// the lock and its permissions, and the commands that would write the pages
// without them refuse the PDF as locked and write nothing.
func TestOwnerPasswordLimitsAreKeptOrRefused(t *testing.T) {
	ctx := context.Background()
	src := ownerLocked(t)
	in := pdfInfo(t, src)
	d := t.TempDir()
	moved := filepath.Join(d, "move.pdf")
	if _, err := MovePages(ctx, src, moved, "5", 0); err != nil {
		t.Fatalf("move: %v", err)
	}
	if got := pdfInfo(t, moved); !got.Encrypted || got.Permissions != in.Permissions {
		t.Errorf("move: encrypted %v, permissions %d; want the input's lock and permissions %d", got.Encrypted, got.Permissions, in.Permissions)
	}
	for name, run := range map[string]func(string) error{
		"extract":              func(o string) error { return KeepPages(ctx, src, o, "2") },
		"delete":               func(o string) error { return RemovePages(ctx, src, o, "2") },
		"split":                func(o string) error { return Split(ctx, src, o, 1) },
		"merge, locked first":  func(o string) error { return Merge(ctx, []string{src, five(t)}, o) },
		"merge, locked second": func(o string) error { return Merge(ctx, []string{five(t), src}, o) },
	} {
		o := filepath.Join(d, name)
		if err := run(o); !IsLocked(err) {
			t.Errorf("%s: got %v, want the PDF refused as locked", name, err)
		}
		if _, err := os.Stat(o); err == nil {
			t.Errorf("%s: wrote %s without the owner's limits", name, o)
		}
	}
}

// show says a PDF has signatures exactly when a move would stop for them: a
// signature field that nobody signed is not a signature.
func TestReadInfoSignatures(t *testing.T) {
	for _, v := range signedVariants {
		if i, err := ReadInfo(context.Background(), signedPDF(t, v)); err != nil || !i.Signatures {
			t.Errorf("%s: signatures %v, %v; want true", v, i.Signatures, err)
		}
	}
	for _, v := range emptyFieldVariants {
		if i, err := ReadInfo(context.Background(), signedPDF(t, v)); err != nil || i.Signatures {
			t.Errorf("%s: signatures %v, %v; want false", v, i.Signatures, err)
		}
	}
}

// The page size of show is the first page as a reader shows it, as page
// list gives it: the crop box, after the page's rotation.
func TestReadInfoPageSizeIsWhatAReaderShows(t *testing.T) {
	cases := []struct {
		extra string
		want  string
	}{
		{"", "200x100"},
		{"/CropBox [10 10 110 60]", "100x50"},
		{"/CropBox [10 10 110 60] /Rotate 90", "50x100"},
	}
	for _, c := range cases {
		p := rawPDF(t, rawSpec{sizes: [][2]int{{200, 100}, {300, 300}}, pageExtra: map[int]string{1: c.extra}})
		i, err := ReadInfo(context.Background(), p)
		if err != nil || i.PageSize != c.want {
			t.Errorf("%q: page size %q, %v; want %s", c.extra, i.PageSize, err, c.want)
		}
	}
}

// failRecorder is a testing.TB that records a failure instead of ending the
// test, so a test can see whether a fuzz body fails.
type failRecorder struct {
	testing.TB
	failed bool
}

func (r *failRecorder) Errorf(string, ...any) { r.failed = true }
func (r *failRecorder) Fatalf(string, ...any) { r.failed = true }
func (r *failRecorder) Helper()               {}

// The fuzz body of a move fails on a panic that recoverPDF turned into an
// error, and not on an error the move returned on purpose.
func TestMoveFuzzBodyFailsOnARecoveredPanic(t *testing.T) {
	in := five(t)
	cases := map[string]struct {
		err  error
		fail bool
	}{
		"a recovered panic": {ErrStructure, true},
		"a refusal":         {ErrSigned, false},
	}
	for name, c := range cases {
		r := &failRecorder{TB: t}
		move := func(context.Context, string, string, string, int) (Move, error) { return Move{}, c.err }
		checkMoveBytes(r, move, in, filepath.Join(t.TempDir(), "out.pdf"), "1", 0)
		if r.failed != c.fail {
			t.Errorf("%s: failed %v, want %v", name, r.failed, c.fail)
		}
	}
}

// A split or an image extract that fails part of the way leaves the output
// folder as it was: missing when it was missing, with only its own files when
// it existed. The files appear only when every one is written.
func TestFolderWritesThatFailLeaveNothing(t *testing.T) {
	oldSplit, oldImages := splitFile, extractImagesFile
	t.Cleanup(func() { splitFile, extractImagesFile = oldSplit, oldImages })
	half := func(dir string) error {
		if err := os.WriteFile(filepath.Join(dir, "part_1.pdf"), []byte("%PDF-1.7\n"), 0o600); err != nil {
			return err
		}
		return errors.New("the writer broke")
	}
	splitFile = func(_ context.Context, _, dir string, _ int, _ *model.Configuration) error { return half(dir) }
	extractImagesFile = func(_ context.Context, _, dir string, _ []string, _ *model.Configuration) error { return half(dir) }
	ctx := context.Background()
	for name, run := range map[string]func(string) error{
		"split":   func(dir string) error { return Split(ctx, five(t), dir, 1) },
		"extract": func(dir string) error { return ToImage(ctx, five(t), dir, nil) },
	} {
		parent := t.TempDir()
		missing := filepath.Join(parent, "out")
		if err := run(missing); err == nil {
			t.Errorf("%s: no error", name)
		}
		if ents, _ := os.ReadDir(parent); len(ents) != 0 {
			t.Errorf("%s into a new folder: left %v", name, ents)
		}
		existing := filepath.Join(parent, "existing")
		if err := os.Mkdir(existing, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(existing, "keep.txt"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := run(existing); err == nil {
			t.Errorf("%s: no error", name)
		}
		if ents, _ := os.ReadDir(existing); len(ents) != 1 || ents[0].Name() != "keep.txt" {
			t.Errorf("%s into a folder with a file: it holds %v", name, ents)
		}
		if ents, _ := os.ReadDir(parent); len(ents) != 1 {
			t.Errorf("%s: left %v beside the folder", name, ents)
		}
	}
}

// A split that works writes its files into the folder, new or existing.
func TestSplitWritesIntoNewAndExistingFolders(t *testing.T) {
	parent := t.TempDir()
	for _, dir := range []string{filepath.Join(parent, "new", "pages"), parent} {
		if err := Split(context.Background(), five(t), dir, 2); err != nil {
			t.Fatal(err)
		}
		files, _ := ListDirFiles(dir)
		pdfs := 0
		for _, f := range files {
			if strings.HasSuffix(f, ".pdf") {
				pdfs++
			}
		}
		if pdfs != 3 {
			t.Errorf("%s holds %v; want 3 PDFs", dir, files)
		}
	}
}

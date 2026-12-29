package cli

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/out"
)

// resultsOf is data.results of an envelope, one map per input.
func resultsOf(t *testing.T, env map[string]any) []map[string]any {
	t.Helper()
	list, ok := dataOf(env)["results"].([]any)
	if !ok {
		t.Fatalf("no data.results in %v", env)
	}
	var rs []map[string]any
	for _, r := range list {
		rs = append(rs, r.(map[string]any))
	}
	return rs
}

func codeOf(r map[string]any) string {
	e, _ := r["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

// badImage is a PNG that ends after its signature: its format is known, and
// the image in it cannot be read.
func badImage(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("\x89PNG\r\n\x1a\nnot an image"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// One input that fails does not stop the others: each input has its own
// result, the good ones are written, and the run as a whole is not ok.
func TestImageBatchGoesOnAfterAFailure(t *testing.T) {
	dir := t.TempDir()
	a, bad, c := filepath.Join(dir, "a.png"), filepath.Join(dir, "bad.png"), filepath.Join(dir, "c.png")
	writePNG(t, a, 8, 8)
	badImage(t, bad)
	writePNG(t, c, 8, 8)
	to := filepath.Join(dir, "out")
	code, env := runFailure(t, []string{"image", "resize", a, bad, c, "--width", "4", "--to-dir", to, "-o", "json"})
	if code != out.ExitInvalid || env["ok"] != false || errOf(env)["code"] != "IMAGE_INVALID" {
		t.Fatalf("exit %d, ok %v, error %v; want exit 2, not ok, IMAGE_INVALID", code, env["ok"], errOf(env))
	}
	rs := resultsOf(t, env)
	if len(rs) != 3 {
		t.Fatalf("%d results, want 3: %v", len(rs), rs)
	}
	want := []struct {
		in     string
		ok     bool
		output string
		code   string
	}{
		{a, true, filepath.Join(to, "a.resized.png"), ""},
		{bad, false, "", "IMAGE_INVALID"},
		{c, true, filepath.Join(to, "c.resized.png"), ""},
	}
	for i, w := range want {
		r := rs[i]
		out, _ := r["output"].(string)
		if r["image"] != w.in || r["ok"] != w.ok || out != w.output || codeOf(r) != w.code {
			t.Errorf("result %d: %v, want image %s ok %v output %q code %q", i, r, w.in, w.ok, w.output, w.code)
		}
		if w.ok {
			if _, err := os.Stat(w.output); err != nil {
				t.Errorf("result %d: %s was not written: %v", i, w.output, err)
			}
		}
	}
	files, _ := dataOf(env)["files"].([]any)
	if len(files) != 2 || dataOf(env)["count"] != float64(2) {
		t.Errorf("files %v count %v, want the two written files", files, dataOf(env)["count"])
	}
}

// The exit code is the one of the first input that failed, in input order.
func TestBatchExitIsTheFirstFailureInInputOrder(t *testing.T) {
	dir := t.TempDir()
	missing, bad := filepath.Join(dir, "missing.png"), filepath.Join(dir, "bad.png")
	badImage(t, bad)
	to := filepath.Join(dir, "out")
	code, env := runFailure(t, []string{"image", "rotate", missing, bad, "--to-dir", to, "-o", "json"})
	if code != out.ExitNotFound || errOf(env)["code"] != "INPUT_NOT_FOUND" {
		t.Errorf("missing first: exit %d, error %v; want 3, INPUT_NOT_FOUND", code, errOf(env))
	}
	if rs := resultsOf(t, env); len(rs) != 2 || codeOf(rs[0]) != "INPUT_NOT_FOUND" || codeOf(rs[1]) != "IMAGE_INVALID" {
		t.Errorf("results %v", rs)
	}
	code, env = runFailure(t, []string{"image", "rotate", bad, missing, "--to-dir", to, "-o", "json"})
	if code != out.ExitInvalid || errOf(env)["code"] != "IMAGE_INVALID" {
		t.Errorf("bad first: exit %d, error %v; want 2, IMAGE_INVALID", code, errOf(env))
	}
}

// A run where every input went well is ok, and still lists each input.
func TestBatchThatWentWellListsEveryInput(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	writePNG(t, a, 8, 8)
	writePNG(t, b, 8, 8)
	for _, dry := range []bool{true, false} {
		args := []string{"image", "edit", "--grayscale", a, b, "--to-dir", filepath.Join(dir, "out"), "-o", "json"}
		if dry {
			args = append(args, "--dry-run")
		}
		code, env := runFailure(t, args)
		rs := resultsOf(t, env)
		if code != 0 || env["ok"] != true || len(rs) != 2 || rs[0]["ok"] != true || rs[1]["output"] != filepath.Join(dir, "out", "b.edited.png") {
			t.Errorf("dry run %v: exit %d, results %v", dry, code, rs)
		}
	}
}

// The note of a dry run counts the files it would write in plain words.
func TestBatchDryRunNoteCountsFiles(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	writePNG(t, a, 8, 8)
	writePNG(t, b, 8, 8)
	for _, c := range []struct {
		inputs []string
		note   string
	}{{[]string{a}, "would write 1 file"}, {[]string{a, b}, "would write 2 files"}} {
		args := append([]string{"image", "edit", "--grayscale", "--to-dir", filepath.Join(dir, "out"), "--dry-run", "-o", "json"}, c.inputs...)
		_, env := runFailure(t, args)
		data, _ := env["data"].(map[string]any)
		if data["note"] != c.note {
			t.Errorf("%d inputs: note %q, want %q", len(c.inputs), data["note"], c.note)
		}
	}
}

// A missing file, a glob that matches nothing and a folder without images
// are each one failed input; the other inputs still run.
func TestBatchInputsThatAreNotThere(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	writePNG(t, a, 8, 8)
	empty := filepath.Join(dir, "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	glob := filepath.Join(dir, "*.gif")
	code, env := runFailure(t, []string{"image", "compress", glob, a, empty, "--to-dir", filepath.Join(dir, "out"), "-o", "json"})
	rs := resultsOf(t, env)
	if code != out.ExitNotFound || len(rs) != 3 {
		t.Fatalf("exit %d, results %v", code, rs)
	}
	if rs[0]["image"] != glob || codeOf(rs[0]) != "INPUT_NOT_FOUND" || rs[1]["ok"] != true || rs[2]["image"] != empty || codeOf(rs[2]) != "INPUT_NOT_FOUND" {
		t.Errorf("results %v", rs)
	}
}

// An output that exists stops the whole batch before anything is written:
// the choice is made once, before any write.
func TestBatchRefusesAsAWholeWhenAnOutputExists(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	writePNG(t, a, 8, 8)
	writePNG(t, b, 8, 8)
	to := filepath.Join(dir, "out")
	if err := os.Mkdir(to, 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(to, "b.rotated.png"), 2, 2)
	code, env := runFailure(t, []string{"image", "rotate", a, b, "--to-dir", to, "-o", "json"})
	if code != out.ExitExists || errOf(env)["code"] != "OUTPUT_EXISTS" {
		t.Errorf("exit %d, error %v; want 8, OUTPUT_EXISTS", code, errOf(env))
	}
	if _, err := os.Stat(filepath.Join(to, "a.rotated.png")); err == nil {
		t.Error("a.rotated.png was written although the batch was refused")
	}
}

// Two inputs that would write the same file are refused before any write:
// the second would replace the first.
func TestBatchRefusesTwoInputsWithOneOutput(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	writePNG(t, a, 8, 8)
	jpg := filepath.Join(dir, "a.jpg")
	if code := runCaptured(t, []string{"image", "convert", a, "--to", jpg, "-o", "json"}); code != 0 {
		t.Fatalf("convert exit %d", code)
	}
	code, env := runFailure(t, []string{"image", "convert", a, jpg, "-o", "json"})
	if code != out.ExitInvalid || errOf(env)["code"] != "USAGE" {
		t.Errorf("exit %d, error %v; want 2, USAGE", code, errOf(env))
	}
	if _, err := os.Stat(filepath.Join(dir, "a.converted.png")); err == nil {
		t.Error("a.converted.png was written although the batch was refused")
	}
}

// A batch never writes over a file it also reads in the same run, also
// with --overwrite: a folder or a glob that holds both a.png and
// a.resized.png is refused with USAGE before any write, and both files stay.
func TestBatchRefusesToReplaceAFileItReads(t *testing.T) {
	for _, form := range []string{"folder", "glob", "files", "dry run"} {
		t.Run(form, func(t *testing.T) {
			dir := t.TempDir()
			a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "a.resized.png")
			writePNG(t, a, 8, 8)
			writePNG(t, b, 6, 6)
			args := []string{"image", "resize", dir}
			switch form {
			case "glob":
				args = []string{"image", "resize", filepath.Join(dir, "*.png")}
			case "files":
				args = []string{"image", "resize", a, b}
			case "dry run":
				args = append(args, "--dry-run")
			}
			args = append(args, "--width", "4", "--overwrite", "--yes", "-o", "json")
			code, env := runFailure(t, args)
			if code != out.ExitInvalid || errOf(env)["code"] != "USAGE" {
				t.Errorf("exit %d, error %v; want 2, USAGE", code, errOf(env))
			}
			if w := pngWidth(t, a); w != 8 {
				t.Errorf("a.png is %d wide, want 8", w)
			}
			if w := pngWidth(t, b); w != 6 {
				t.Errorf("a.resized.png is %d wide, want 6: it was replaced", w)
			}
			if _, err := os.Stat(filepath.Join(dir, "a.resized.resized.png")); err == nil {
				t.Error("a.resized.resized.png was written although the batch was refused")
			}
		})
	}
	// The same folder without the earlier output runs as before.
	dir := t.TempDir()
	writePNG(t, filepath.Join(dir, "a.png"), 8, 8)
	if code := runCaptured(t, []string{"image", "resize", dir, "--width", "4", "-o", "json"}); code != 0 {
		t.Fatalf("a folder without an earlier output: exit %d", code)
	}
	if w := pngWidth(t, filepath.Join(dir, "a.resized.png")); w != 4 {
		t.Errorf("a.resized.png is %d wide, want 4", w)
	}
}

func mkdirs(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := os.MkdirAll(filepath.Join(dir, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func pngWidth(t *testing.T, path string) int {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c, err := png.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	return c.Width
}

// refusedAsOneOutput runs args and wants the batch refused with USAGE
// before any write: two of its inputs would write one file.
func refusedAsOneOutput(t *testing.T, args []string, notWritten ...string) {
	t.Helper()
	code, env := runFailure(t, append(args, "-o", "json"))
	if code != out.ExitInvalid || errOf(env)["code"] != "USAGE" {
		t.Errorf("%v: exit %d, error %v; want 2, USAGE", args, code, errOf(env))
	}
	for _, p := range notWritten {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s was written although the batch was refused", p)
		}
	}
}

// Two outputs whose names differ only in case are one file where the file
// system ignores case (macOS and Windows by default), and two files
// elsewhere.
func TestBatchOutputsThatDifferOnlyInCase(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "one", "Photo.png"), filepath.Join(dir, "two", "photo.png")
	mkdirs(t, dir, "one", "two")
	writePNG(t, a, 8, 8)
	writePNG(t, b, 8, 8)
	to := filepath.Join(dir, "out")
	args := []string{"image", "rotate", a, b, "--to-dir", to}
	if !foldsCase {
		if code := runCaptured(t, append(args, "-o", "json")); code != 0 {
			t.Errorf("two names on a system that keeps case apart: exit %d", code)
		}
		return
	}
	refusedAsOneOutput(t, args, filepath.Join(to, "Photo.rotated.png"), filepath.Join(to, "photo.rotated.png"))
}

// Two outputs in one folder named two ways (a folder and a symbolic link to
// it) are one file.
func TestBatchOutputsThroughALinkedFolder(t *testing.T) {
	dir := t.TempDir()
	real, alias := filepath.Join(dir, "real"), filepath.Join(dir, "alias")
	a := filepath.Join(real, "a.png")
	mkdirs(t, dir, "real")
	writePNG(t, a, 8, 8)
	if err := os.Symlink(real, alias); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	refusedAsOneOutput(t, []string{"image", "rotate", a, filepath.Join(alias, "a.png")}, filepath.Join(real, "a.rotated.png"))
}

// Two outputs that exist and are one file under two names (a hard link) are
// one file, also with --overwrite.
func TestBatchOutputsThatAreOneExistingFile(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "one", "a.png"), filepath.Join(dir, "two", "a.png")
	mkdirs(t, dir, "one", "two")
	writePNG(t, a, 8, 8)
	writePNG(t, b, 8, 8)
	first := filepath.Join(dir, "one", "a.rotated.png")
	writePNG(t, first, 4, 4)
	if err := os.Link(first, filepath.Join(dir, "two", "a.rotated.png")); err != nil {
		t.Skip("no hard links here:", err)
	}
	refusedAsOneOutput(t, []string{"image", "rotate", a, b, "--overwrite"})
	if w := pngWidth(t, first); w != 4 {
		t.Errorf("%s was replaced although the batch was refused", first)
	}
}

// Text output has one line per input: its state, the input and what was
// written or what went wrong.
func TestBatchTextHasOneLinePerInput(t *testing.T) {
	dir := t.TempDir()
	a, bad := filepath.Join(dir, "a.png"), filepath.Join(dir, "bad.png")
	writePNG(t, a, 8, 8)
	badImage(t, bad)
	to := filepath.Join(dir, "out")
	_, text := runText(t, []string{"image", "rotate", a, bad, "--to-dir", to})
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "ok") || !strings.Contains(lines[0], a) || !strings.Contains(lines[0], filepath.Join(to, "a.rotated.png")) ||
		!strings.HasPrefix(lines[1], "failed") || !strings.Contains(lines[1], bad) || !strings.Contains(lines[1], "IMAGE_INVALID") {
		t.Errorf("text:\n%s", text)
	}
}

func TestPDFShowGoesOnAfterAFailure(t *testing.T) {
	dir := t.TempDir()
	good, missing, bad := filepath.Join(dir, "good.pdf"), filepath.Join(dir, "missing.pdf"), filepath.Join(dir, "bad.pdf")
	pdfOf(t, good, 20)
	if err := os.WriteFile(bad, []byte("%PDF-1.7\nnot a pdf\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, env := runFailure(t, []string{"document", "pdf", "show", good, missing, bad, "-o", "json"})
	rs := resultsOf(t, env)
	if code != out.ExitNotFound || len(rs) != 3 {
		t.Fatalf("exit %d, results %v", code, rs)
	}
	if rs[0]["document"] != good || rs[0]["ok"] != true || codeOf(rs[1]) != "INPUT_NOT_FOUND" || rs[2]["ok"] != false || codeOf(rs[2]) == "" {
		t.Errorf("results %v", rs)
	}
	if files, _ := dataOf(env)["files"].([]any); len(files) != 1 {
		t.Errorf("files %v, want the one PDF that was read", files)
	}
}

func TestFileHashGoesOnAfterAFailure(t *testing.T) {
	dir := t.TempDir()
	a, missing, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "missing.txt"), filepath.Join(dir, "b.txt")
	_ = os.WriteFile(a, []byte("abc"), 0o644)
	_ = os.WriteFile(b, []byte("abd"), 0o644)
	code, env := runFailure(t, []string{"file", "hash", a, missing, b, "-o", "json"})
	rs := resultsOf(t, env)
	if code != out.ExitNotFound || len(rs) != 3 || rs[0]["file"] != a || rs[0]["ok"] != true || codeOf(rs[1]) != "INPUT_NOT_FOUND" || rs[2]["ok"] != true {
		t.Fatalf("exit %d, results %v", code, rs)
	}
	if files, _ := dataOf(env)["files"].([]any); len(files) != 2 {
		t.Errorf("files %v, want the two sums", files)
	}
}

// Exactly the commands that take several inputs answer data.results, each
// with one result per input, and `schema` says which they are.
func TestEveryCommandWithSeveralInputsAnswersResults(t *testing.T) {
	dir := t.TempDir()
	png := filepath.Join(dir, "a.png")
	writePNG(t, png, 8, 8)
	pdf := filepath.Join(dir, "a.pdf")
	pdfOf(t, pdf, 20)
	missing := filepath.Join(dir, "missing")
	to := func(name string) []string { return []string{"--to-dir", filepath.Join(dir, name)} }
	runs := map[string][]string{
		"image compress":     append([]string{png, missing}, to("compress")...),
		"image resize":       append([]string{png, missing, "--width", "4"}, to("resize")...),
		"image convert":      append([]string{png, missing}, to("convert")...),
		"image crop":         append([]string{png, missing, "--width", "2", "--height", "2"}, to("crop")...),
		"image rotate":       append([]string{png, missing}, to("rotate")...),
		"image edit":         append([]string{png, missing, "--grayscale"}, to("edit")...),
		"image strip":        append([]string{png, missing}, to("strip")...),
		"document pdf show":  {pdf, missing},
		"document pdf check": {pdf, missing},
		"file hash":          {png, missing},
		"file show":          {png, missing},
	}
	var want []string
	for path, args := range runs {
		want = append(want, path)
		_, env := runFailure(t, append(append(strings.Fields(path), args...), "-o", "json"))
		if rs := resultsOf(t, env); len(rs) != 2 || rs[0]["ok"] != true || codeOf(rs[1]) != "INPUT_NOT_FOUND" {
			t.Errorf("%s: results %v", path, rs)
		}
	}
	_, env := runFailure(t, []string{"schema", "-o", "json"})
	var got []string
	for _, c := range dataOf(env)["commands"].([]any) {
		c := c.(map[string]any)
		if c["results"] == true {
			got = append(got, c["path"].(string))
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("schema marks %v with results, want %v", got, want)
	}
	// The help of each says so.
	for _, path := range want {
		leaf, _, err := newRoot().Find(strings.Fields(path))
		if err != nil || !strings.Contains(leaf.Long, "its own result") {
			t.Errorf("%s: the help does not say each input gets its own result: %q", path, leaf.Long)
		}
	}
}

// The text of pdf show follows input order: a failed input stands where it
// was given, between the PDFs that were read.
func TestPDFShowTextFollowsInputOrder(t *testing.T) {
	dir := t.TempDir()
	a, missing, b := filepath.Join(dir, "a.pdf"), filepath.Join(dir, "missing.pdf"), filepath.Join(dir, "b.pdf")
	pdfOf(t, a, 30)
	pdfOf(t, b, 30)
	_, text := runText(t, []string{"document", "pdf", "show", a, missing, b})
	ia, im, ib := strings.Index(text, a+"  PDF"), strings.Index(text, missing+"  failed"), strings.Index(text, b+"  PDF")
	if ia < 0 || im < 0 || ib < 0 || !(ia < im && im < ib) {
		t.Errorf("want a.pdf, then missing.pdf, then b.pdf:\n%s", text)
	}
}

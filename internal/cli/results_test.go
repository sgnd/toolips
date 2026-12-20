package cli

import (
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
		"image compress":    append([]string{png, missing}, to("compress")...),
		"image resize":      append([]string{png, missing, "--width", "4"}, to("resize")...),
		"image convert":     append([]string{png, missing}, to("convert")...),
		"image crop":        append([]string{png, missing, "--width", "2", "--height", "2"}, to("crop")...),
		"image rotate":      append([]string{png, missing}, to("rotate")...),
		"image edit":        append([]string{png, missing, "--grayscale"}, to("edit")...),
		"image strip":       append([]string{png, missing}, to("strip")...),
		"document pdf show": {pdf, missing},
		"file hash":         {png, missing},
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

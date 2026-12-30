package cli

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/toolips/internal/netx/netxtest"
	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pdfx"
	"golang.org/x/image/bmp"
)

func TestExecuteVersionList(t *testing.T) {
	Version = "test"
	code := runCaptured(t, []string{"version", "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	code = runCaptured(t, []string{"list", "-o", "json"})
	if code != 0 {
		t.Fatalf("list exit %d", code)
	}
}

func TestImageResizeDryRun(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.png")
	writePNG(t, src, 30, 30)
	code := runCaptured(t, []string{"image", "resize", src, "--width", "10", "--dry-run", "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestImageBatchGlobAndDir(t *testing.T) {
	dir := t.TempDir()
	writePNG(t, filepath.Join(dir, "a.png"), 16, 16)
	writePNG(t, filepath.Join(dir, "b.png"), 16, 16)
	_ = os.WriteFile(filepath.Join(dir, "skip.txt"), []byte("nope"), 0o644)

	outDir := filepath.Join(dir, "out")
	code := runCaptured(t, []string{
		"image", "edit", "--grayscale", filepath.Join(dir, "*.png"),
		"--to-dir", outDir, "-o", "json",
	})
	if code != 0 {
		t.Fatalf("glob exit %d", code)
	}
	ents, err := os.ReadDir(outDir)
	if err != nil || len(ents) != 2 {
		t.Fatalf("glob outdir=%v err=%v", ents, err)
	}

	outDir2 := filepath.Join(dir, "out2")
	code = runCaptured(t, []string{"image", "edit", "--grayscale", dir, "--to-dir", outDir2, "-o", "json"})
	if code != 0 {
		t.Fatalf("dir exit %d", code)
	}
	ents, err = os.ReadDir(outDir2)
	if err != nil || len(ents) != 2 {
		t.Fatalf("dir outdir=%v err=%v", ents, err)
	}
}

// An argument that names a file that exists is that file, also when its
// name holds [, * or ?; only an argument that names no file is read as a
// glob. A file whose name the glob would also match stays out.
func TestAFileNameWithGlobCharactersIsThatFile(t *testing.T) {
	names := [][2]string{{"photo [1].png", "photo 1.png"}, {"a*b.png", "axb.png"}, {"a?.png", "a1.png"}}
	if runtime.GOOS == "windows" {
		names = names[:1] // Windows takes no * or ? in a file name
	}
	for _, n := range names {
		for _, beside := range []bool{false, true} {
			t.Run(n[0]+" beside="+strconv.FormatBool(beside), func(t *testing.T) {
				dir := t.TempDir()
				name := filepath.Join(dir, n[0])
				writePNG(t, name, 8, 8)
				if beside {
					writePNG(t, filepath.Join(dir, n[1]), 6, 6)
				}
				code, env := runFailure(t, []string{"file", "hash", name, "-o", "json"})
				if code != 0 {
					t.Fatalf("file hash: exit %d, error %v", code, errOf(env))
				}
				files, _ := dataOf(env)["files"].([]any)
				if len(files) != 1 || files[0].(map[string]any)["file"] != name {
					t.Errorf("file hash read %v, want only %s", files, name)
				}
				if code := runCaptured(t, []string{"image", "resize", name, "--width", "4", "-o", "json"}); code != 0 {
					t.Fatalf("image resize: exit %d", code)
				}
				stem := strings.TrimSuffix(n[0], ".png")
				if w := pngWidth(t, filepath.Join(dir, stem+".resized.png")); w != 4 {
					t.Errorf("%s.resized.png is %d wide, want 4", stem, w)
				}
				if beside {
					if _, err := os.Stat(filepath.Join(dir, strings.TrimSuffix(n[1], ".png")+".resized.png")); err == nil {
						t.Errorf("%s was read too", n[1])
					}
				}
			})
		}
	}
}

// The folder part of a glob that names a folder that exists is that folder:
// only the last part is matched. A folder part that names no folder is
// still a pattern.
func TestTheFolderOfAGlobIsTakenAsNamed(t *testing.T) {
	dir := t.TempDir()
	mkdirs(t, dir, "photos [2024]", "photos 2", "photos 4")
	writePNG(t, filepath.Join(dir, "photos [2024]", "a.png"), 8, 8)
	writePNG(t, filepath.Join(dir, "photos 2", "b.png"), 6, 6)
	writePNG(t, filepath.Join(dir, "photos 4", "c.png"), 4, 4)
	hashed := func(arg string) []string {
		t.Helper()
		code, env := runFailure(t, []string{"file", "hash", arg, "-o", "json"})
		if code != 0 {
			t.Fatalf("file hash %s: exit %d, error %v", arg, code, errOf(env))
		}
		var got []string
		files, _ := dataOf(env)["files"].([]any)
		for _, f := range files {
			rel, _ := filepath.Rel(dir, f.(map[string]any)["file"].(string))
			got = append(got, filepath.ToSlash(rel))
		}
		return got
	}
	if got := hashed(filepath.Join(dir, "photos [2024]", "*.png")); strings.Join(got, " ") != "photos [2024]/a.png" {
		t.Errorf("a folder that exists: read %v, want only photos [2024]/a.png", got)
	}
	if got := hashed(filepath.Join(dir, "photos [24]", "*.png")); strings.Join(got, " ") != "photos 2/b.png photos 4/c.png" {
		t.Errorf("a folder part that names no folder: read %v, want the folders it matches", got)
	}
	// Only the leading part exists: it is taken as named, and the rest is
	// matched inside it.
	mkdirs(t, dir, filepath.Join("photos [2024]", "sub1"), filepath.Join("photos 2", "sub1"))
	writePNG(t, filepath.Join(dir, "photos [2024]", "sub1", "d.png"), 8, 8)
	writePNG(t, filepath.Join(dir, "photos 2", "sub1", "other.png"), 6, 6)
	if got := hashed(filepath.Join(dir, "photos [2024]", "sub*", "*.png")); strings.Join(got, " ") != "photos [2024]/sub1/d.png" {
		t.Errorf("a leading folder that exists: read %v, want only photos [2024]/sub1/d.png", got)
	}
	if code := runCaptured(t, []string{"image", "resize", filepath.Join(dir, "photos [2024]", "*.png"), "--width", "2", "-o", "json"}); code != 0 {
		t.Fatalf("image resize: exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "photos 2", "b.resized.png")); err == nil {
		t.Error("photos 2/b.png was resized too")
	}
}

func TestImageVerbsWrite(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.png")
	writePNG(t, src, 32, 24)

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"compress", []string{"image", "compress", src, "--quality", "60", "--to", filepath.Join(dir, "c.jpg"), "-o", "json"}, filepath.Join(dir, "c.jpg")},
		{"convert", []string{"image", "convert", src, "--format", "gif", "--to", filepath.Join(dir, "c.gif"), "-o", "json"}, filepath.Join(dir, "c.gif")},
		{"crop", []string{"image", "crop", src, "--x", "2", "--y", "2", "--width", "10", "--height", "8", "--to", filepath.Join(dir, "crop.png"), "-o", "json"}, filepath.Join(dir, "crop.png")},
		{"rotate", []string{"image", "rotate", src, "--degrees", "180", "--to", filepath.Join(dir, "rot.png"), "-o", "json"}, filepath.Join(dir, "rot.png")},
		{"watermark", []string{"image", "edit", src, "--watermark", "toolips", "--to", filepath.Join(dir, "wm.png"), "-o", "json"}, filepath.Join(dir, "wm.png")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code := runCaptured(t, tc.args)
			if code != 0 {
				t.Fatalf("exit %d", code)
			}
			if _, err := os.Stat(tc.want); err != nil {
				t.Fatalf("missing output: %v", err)
			}
		})
	}
}

func TestPDFCLIPack(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "a.png")
	writePNG(t, img, 24, 24)

	pdf1 := filepath.Join(dir, "one.pdf")
	pdf2 := filepath.Join(dir, "two.pdf")
	code := runCaptured(t, []string{"image", "merge", img, "--to", pdf1, "-o", "json"})
	if code != 0 {
		t.Fatalf("from-image exit %d", code)
	}
	code = runCaptured(t, []string{"image", "merge", img, "--to", pdf2, "-o", "json"})
	if code != 0 {
		t.Fatalf("second image merge exit %d", code)
	}

	merged := filepath.Join(dir, "merged.pdf")
	code = runCaptured(t, []string{"document", "pdf", "merge", pdf1, pdf2, "--to", merged, "-o", "json"})
	if code != 0 {
		t.Fatalf("merge exit %d", code)
	}
	if st, err := os.Stat(merged); err != nil || st.Size() == 0 {
		t.Fatalf("merged missing: %v", err)
	}

	code = runCaptured(t, []string{"document", "pdf", "merge", pdf1, pdf2, "--to", filepath.Join(dir, "dry.pdf"), "--dry-run", "-o", "json"})
	if code != 0 {
		t.Fatalf("merge dry-run exit %d", code)
	}

	splitDir := filepath.Join(dir, "pages")
	code = runCaptured(t, []string{"document", "pdf", "split", merged, "--to-dir", splitDir, "--span", "1", "-o", "json"})
	if code != 0 {
		t.Fatalf("split exit %d", code)
	}
	ents, err := os.ReadDir(splitDir)
	if err != nil || len(ents) < 2 {
		t.Fatalf("split out=%v err=%v", ents, err)
	}

	compressed := filepath.Join(dir, "c.pdf")
	code = runCaptured(t, []string{"document", "pdf", "compress", merged, "--to", compressed, "-o", "json"})
	if code != 0 {
		t.Fatalf("compress exit %d", code)
	}

	rotated := filepath.Join(dir, "r.pdf")
	code = runCaptured(t, []string{"document", "pdf", "rotate", pdf1, "--degrees", "90", "--to", rotated, "-o", "json"})
	if code != 0 {
		t.Fatalf("rotate exit %d", code)
	}

	wm := filepath.Join(dir, "wm.pdf")
	code = runCaptured(t, []string{"document", "pdf", "edit", pdf1, "--watermark", "DRAFT", "--to", wm, "-o", "json"})
	if code != 0 {
		t.Fatalf("watermark exit %d", code)
	}

	code = runCaptured(t, []string{"document", "pdf", "edit", pdf1, "-o", "json"})
	if code != out.ExitInvalid {
		t.Fatalf("edit without a change want exit %d got %d", out.ExitInvalid, code)
	}

	imgDir := filepath.Join(dir, "imgs")
	code = runCaptured(t, []string{"document", "pdf", "image", "extract", pdf1, "--to-dir", imgDir, "-o", "json"})
	if code != 0 {
		t.Fatalf("to-image exit %d", code)
	}
}

func runCaptured(t *testing.T, args []string) int {
	t.Helper()
	var buf bytes.Buffer
	old := out.P
	out.P = &out.Printer{Format: "json", Version: Version, Start: time.Now(), W: &buf}
	defer func() { out.P = old }()
	code := executeArgs(args)
	if code == 0 && buf.Len() > 0 {
		var env out.Envelope
		if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
			t.Fatalf("json: %v body=%s", err, buf.String())
		}
		if !env.OK {
			t.Fatalf("envelope not ok: %s", buf.String())
		}
	}
	return code
}

func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{10, 20, 30, 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestMissingInputIsNotFound(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.pdf")
	cases := [][]string{
		{"document", "pdf", "merge", missing, missing, "-o", "json"},
		{"document", "pdf", "split", missing, "--dry-run", "-o", "json"},
		{"document", "pdf", "compress", missing, "-o", "json"},
		{"image", "merge", missing, "-o", "json"},
	}
	for _, args := range cases {
		if code := runCaptured(t, args); code != out.ExitNotFound {
			t.Errorf("%v: exit %d, want %d", args, code, out.ExitNotFound)
		}
	}
}

func TestPDFVerbsWrite(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	writePNG(t, img, 40, 40)
	a := filepath.Join(dir, "a.pdf")
	b := filepath.Join(dir, "b.pdf")
	for _, p := range []string{a, b} {
		if code := runCaptured(t, []string{"image", "merge", img, img, "--to", p, "-o", "json"}); code != 0 {
			t.Fatalf("from-image exit %d", code)
		}
	}

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"merge", []string{"document", "pdf", "merge", a, b, "--to", filepath.Join(dir, "m.pdf")}, filepath.Join(dir, "m.pdf")},
		{"split", []string{"document", "pdf", "split", a, "--to-dir", filepath.Join(dir, "split")}, filepath.Join(dir, "split")},
		{"compress", []string{"document", "pdf", "compress", a, "--to", filepath.Join(dir, "c.pdf")}, filepath.Join(dir, "c.pdf")},
		{"rotate", []string{"document", "pdf", "rotate", a, "--degrees", "180", "--to", filepath.Join(dir, "r.pdf")}, filepath.Join(dir, "r.pdf")},
		{"watermark", []string{"document", "pdf", "edit", a, "--watermark", "DRAFT", "--to", filepath.Join(dir, "w.pdf")}, filepath.Join(dir, "w.pdf")},
		{"to-image", []string{"document", "pdf", "image", "extract", a, "--to-dir", filepath.Join(dir, "imgs")}, filepath.Join(dir, "imgs")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dryArgs := append(append([]string{}, c.args...), "--dry-run", "-o", "json")
			if code := runCaptured(t, dryArgs); code != 0 {
				t.Fatalf("dry-run exit %d", code)
			}
			if _, err := os.Stat(c.want); err == nil {
				t.Fatalf("dry-run wrote %s", c.want)
			}
			if code := runCaptured(t, append(c.args, "-o", "json")); code != 0 {
				t.Fatalf("exit %d", code)
			}
			if _, err := os.Stat(c.want); err != nil {
				t.Fatalf("missing output %s: %v", c.want, err)
			}
		})
	}
}

// runFailure runs args and returns the exit code and the error envelope.
func runFailure(t *testing.T, args []string) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	old := out.P
	out.P = &out.Printer{Format: "json", Version: Version, Start: time.Now(), W: &buf}
	defer func() { out.P = old }()
	code := executeArgs(args)
	var env map[string]any
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("%v: json: %v body=%s", args, err, buf.String())
	}
	return code, env
}

func closedPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()
	return port
}

func TestErrorEnvelope(t *testing.T) {
	port := closedPort(t)
	cases := []struct {
		args []string
		exit int
		code string
	}{
		{[]string{"bogus"}, out.ExitInvalid, "USAGE"},
		{[]string{"document", "pdf", "merge", "only-one.pdf"}, out.ExitInvalid, "USAGE"},
		{[]string{"image", "resize", "--nope"}, out.ExitInvalid, "USAGE"},
		{[]string{"document", "pdf", "nope"}, out.ExitInvalid, "USAGE"},
		{[]string{"completion", "nosh"}, out.ExitInvalid, "USAGE"},
		{[]string{"network", "tls", "check", "127.0.0.1", "--port", port, "--timeout", "2s"}, out.ExitUnreachable, "HOST_UNREACHABLE"},
		{[]string{"network", "http", "show", "http://127.0.0.1:" + port}, out.ExitUnreachable, "HOST_UNREACHABLE"},
		{[]string{"network", "http", "show", "ftp://127.0.0.1/"}, out.ExitInvalid, "USAGE"},
		{[]string{"network", "domain", "list", "example.com", "--api", "http://127.0.0.1:" + port + "/"}, out.ExitUnreachable, "HOST_UNREACHABLE"},
	}
	for _, c := range cases {
		code, env := runFailure(t, append(c.args, "-o", "json"))
		if code != c.exit {
			t.Errorf("%v: exit %d, want %d", c.args, code, c.exit)
		}
		e, _ := env["error"].(map[string]any)
		if env["ok"] != false || e == nil || e["code"] != c.code || e["hint"] == "" {
			t.Errorf("%v: envelope %v, want ok=false code=%s with hint", c.args, env, c.code)
		}
		if _, ok := env["meta"].(map[string]any); !ok {
			t.Errorf("%v: no meta", c.args)
		}
	}
}

func TestPDFErrorIsRootCause(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.pdf")
	if err := os.WriteFile(bad, []byte("not a pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, env := runFailure(t, []string{"document", "pdf", "compress", bad, "-o", "json"})
	e, _ := env["error"].(map[string]any)
	msg, _ := e["message"].(string)
	if code != out.ExitInvalid || e["code"] != "PDF_INVALID" || strings.Contains(msg, ": ") || msg == "" {
		t.Errorf("exit %d, error %v", code, e)
	}
}

func TestRefuseOverwriteUnlessOverwrite(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	writePNG(t, img, 8, 8)
	pdf := filepath.Join(dir, "out.pdf")
	if code := runCaptured(t, []string{"image", "merge", img, "--to", pdf}); code != 0 {
		t.Fatalf("first write exit %d", code)
	}
	for _, extra := range [][]string{nil, {"--dry-run"}} {
		args := append([]string{"image", "merge", img, "--to", pdf, "-o", "json"}, extra...)
		code, env := runFailure(t, args)
		e, _ := env["error"].(map[string]any)
		if code != out.ExitExists || e["code"] != "OUTPUT_EXISTS" {
			t.Errorf("%v: exit %d, error %v", extra, code, e)
		}
	}
	if code := runCaptured(t, []string{"image", "merge", img, "--to", pdf, "--overwrite"}); code != 0 {
		t.Fatalf("--force exit %d", code)
	}

	// A batch with one existing output writes nothing at all.
	outDir := filepath.Join(dir, "gray")
	writePNG(t, filepath.Join(dir, "q.png"), 8, 8)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	taken := filepath.Join(outDir, "q.edited.png")
	writePNG(t, taken, 2, 2)
	code, _ := runFailure(t, []string{"image", "edit", "--grayscale", img, filepath.Join(dir, "q.png"), "--to-dir", outDir, "-o", "json"})
	if code != out.ExitExists {
		t.Fatalf("batch exit %d", code)
	}
	if ents, _ := os.ReadDir(outDir); len(ents) != 1 {
		t.Errorf("batch wrote %d files before stopping, want none", len(ents)-1)
	}
}

func TestPDFShow(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	writePNG(t, img, 20, 10)
	pdf := filepath.Join(dir, "a.pdf")
	if code := runCaptured(t, []string{"image", "merge", img, img, "--to", pdf}); code != 0 {
		t.Fatalf("from-image exit %d", code)
	}
	var buf bytes.Buffer
	old := out.P
	out.P = &out.Printer{Format: "json", Version: Version, Start: time.Now(), W: &buf}
	code := executeArgs([]string{"document", "pdf", "show", pdf, "-o", "json"})
	out.P = old
	if code != 0 {
		t.Fatalf("exit %d: %s", code, buf.String())
	}
	var env struct {
		Data struct {
			Files []struct {
				Pages     int    `json:"pages"`
				PageSize  string `json:"page_size"`
				Encrypted bool   `json:"encrypted"`
			} `json:"files"`
		} `json:"data"`
	}
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil || len(env.Data.Files) != 1 {
		t.Fatalf("decode: %v %s", err, buf.String())
	}
	if f := env.Data.Files[0]; f.Pages != 2 || f.PageSize == "" || f.Encrypted {
		t.Errorf("info = %+v", f)
	}
}

func TestPDFEncryptDecrypt(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	writePNG(t, img, 8, 8)
	pdf := filepath.Join(dir, "a.pdf")
	if code := runCaptured(t, []string{"image", "merge", img, "--to", pdf}); code != 0 {
		t.Fatalf("from-image exit %d", code)
	}
	pw := filepath.Join(dir, "pw.txt")
	bad := filepath.Join(dir, "bad.txt")
	_ = os.WriteFile(pw, []byte("open sesame\n"), 0o600)
	_ = os.WriteFile(bad, []byte("wrong\n"), 0o600)
	locked := filepath.Join(dir, "locked.pdf")

	if code, _ := runFailure(t, []string{"document", "pdf", "encrypt", pdf, "--to", locked, "-o", "json"}); code != out.ExitInvalid {
		t.Errorf("no --password-file: exit %d", code)
	}
	if code := runCaptured(t, []string{"document", "pdf", "encrypt", pdf, "--password-file", pw, "--to", locked, "-o", "json"}); code != 0 {
		t.Fatalf("protect exit %d", code)
	}
	if code, _ := runFailure(t, []string{"document", "pdf", "decrypt", locked, "--password-file", bad, "--to", filepath.Join(dir, "x.pdf"), "-o", "json"}); code != out.ExitUnreachable {
		t.Errorf("wrong password: exit %d", code)
	}
	if code := runCaptured(t, []string{"document", "pdf", "decrypt", locked, "--password-file", pw, "--to", filepath.Join(dir, "open.pdf"), "-o", "json"}); code != 0 {
		t.Errorf("unlock exit %d", code)
	}
}

// pdf show on a PDF that encrypt locked shows what it can without the
// password: its version, size and that it is encrypted and locked, and says
// how to read the rest. It is no failure.
func TestPDFShowLocked(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	writePNG(t, img, 8, 8)
	pdf := filepath.Join(dir, "a.pdf")
	if code := runCaptured(t, []string{"image", "merge", img, "--to", pdf}); code != 0 {
		t.Fatalf("from-image exit %d", code)
	}
	pw := filepath.Join(dir, "pw.txt")
	_ = os.WriteFile(pw, []byte("open sesame\n"), 0o600)
	locked := filepath.Join(dir, "locked.pdf")
	if code := runCaptured(t, []string{"document", "pdf", "encrypt", pdf, "--password-file", pw, "--to", locked, "-o", "json"}); code != 0 {
		t.Fatalf("encrypt exit %d", code)
	}
	code, env := runFailure(t, []string{"document", "pdf", "show", locked, "-o", "json"})
	if code != 0 || env["ok"] != true {
		t.Fatalf("json: exit %d, %v", code, env)
	}
	f := dataOf(env)["files"].([]any)[0].(map[string]any)
	if f["encrypted"] != true || f["locked"] != true || f["version"] == "" || f["size_bytes"].(float64) <= 0 {
		t.Errorf("file %v; want encrypted and locked, with version and size", f)
	}
	code, so, se := runTextErr(t, []string{"document", "pdf", "show", locked})
	if code != 0 || se != "" || !strings.Contains(so, "encrypted true, locked with a password") || !strings.Contains(so, "document pdf decrypt") {
		t.Errorf("text: exit %d, stdout:\n%s\nstderr:\n%s", code, so, se)
	}
}

func TestPDFPageExtractDelete(t *testing.T) {
	dir := t.TempDir()
	var imgs []string
	for _, n := range []int{10, 20, 30} {
		p := filepath.Join(dir, strconv.Itoa(n)+".png")
		writePNG(t, p, n, n)
		imgs = append(imgs, p)
	}
	src := filepath.Join(dir, "three.pdf")
	if code := runCaptured(t, append([]string{"image", "merge", "--to", src}, imgs...)); code != 0 {
		t.Fatalf("from-image exit %d", code)
	}
	info := func(p string) pdfx.Info {
		t.Helper()
		i, err := pdfx.ReadInfo(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		return i
	}

	kept := filepath.Join(dir, "kept.pdf")
	if code := runCaptured(t, []string{"document", "pdf", "page", "extract", src, "--pages", "3,1", "--to", kept}); code != 0 {
		t.Fatalf("keep exit %d", code)
	}
	if i := info(kept); i.Pages != 2 || i.PageSize != "30x30" {
		t.Errorf("keep 3,1: %d pages, first %s; want 2 pages, first 30x30", i.Pages, i.PageSize)
	}
	removed := filepath.Join(dir, "removed.pdf")
	if code := runCaptured(t, []string{"document", "pdf", "page", "delete", src, "--pages", "1", "--to", removed}); code != 0 {
		t.Fatalf("remove exit %d", code)
	}
	if i := info(removed); i.Pages != 2 || i.PageSize != "20x20" {
		t.Errorf("remove 1: %d pages, first %s; want 2 pages, first 20x20", i.Pages, i.PageSize)
	}
	for _, verb := range []string{"extract", "delete"} {
		args := []string{"document", "pdf", "page", verb, src, "-o", "json"}
		if code, _ := runFailure(t, args); code != out.ExitInvalid {
			t.Errorf("%s without --pages: exit %d, want usage", verb, code)
		}
	}
}

func TestPDFEditNumber(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	writePNG(t, img, 100, 100)
	src := filepath.Join(dir, "a.pdf")
	if code := runCaptured(t, []string{"image", "merge", img, img, "--to", src}); code != 0 {
		t.Fatalf("from-image exit %d", code)
	}
	dst := filepath.Join(dir, "n.pdf")
	if code := runCaptured(t, []string{"document", "pdf", "edit", src, "--number", "--number-text", "%p of %P", "--number-position", "br", "--to", dst}); code != 0 {
		t.Fatalf("number exit %d", code)
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatal(err)
	}
	if code, _ := runFailure(t, []string{"document", "pdf", "edit", src, "--number", "--number-position", "middle", "-o", "json"}); code != out.ExitInvalid {
		t.Errorf("bad position: exit %d", code)
	}
}

func TestImageReadsWebPAndBMP(t *testing.T) {
	dir := t.TempDir()
	webp, err := os.ReadFile(filepath.Join("..", "imgx", "testdata", "gopher.webp"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "g.webp"), webp, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "b.bmp"))
	if err != nil {
		t.Fatal(err)
	}
	if err := bmp.Encode(f, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	outDir := filepath.Join(dir, "out")
	if code := runCaptured(t, []string{"image", "edit", "--grayscale", dir, "--to-dir", outDir, "-o", "json"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"b.edited.png", "g.edited.png"} {
		if _, err := os.Stat(filepath.Join(outDir, want)); err != nil {
			t.Errorf("missing %s: %v", want, err)
		}
	}
}

func TestImageStrip(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.png")
	writePNG(t, src, 8, 8)
	if code := runCaptured(t, []string{"image", "strip", src, "-o", "json"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.stripped.png")); err != nil {
		t.Fatal(err)
	}
	// The result names what was removed: here a text chunk.
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("Comment\x00secret")
	ch := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	ch = append(ch, "tEXt"...)
	ch = append(ch, body...)
	ch = binary.BigEndian.AppendUint32(ch, crc32.ChecksumIEEE(ch[4:]))
	withText := filepath.Join(dir, "t.png")
	_ = os.WriteFile(withText, append(append(append([]byte{}, raw[:33]...), ch...), raw[33:]...), 0o644)
	_, env := runFailure(t, []string{"image", "strip", withText, "-o", "json"})
	data, _ := env["data"].(map[string]any)
	rs, _ := data["results"].([]any)
	if len(rs) != 1 || rs[0].(map[string]any)["note"] != "removed text" {
		t.Errorf("results %v, want the note \"removed text\"", rs)
	}
	webp, err := os.ReadFile(filepath.Join("..", "imgx", "testdata", "gopher.webp"))
	if err != nil {
		t.Fatal(err)
	}
	w := filepath.Join(dir, "g.webp")
	_ = os.WriteFile(w, webp, 0o644)
	if code, _ := runFailure(t, []string{"image", "strip", w, "-o", "json"}); code != out.ExitInvalid {
		t.Errorf("webp: exit %d, want 2", code)
	}
}

func TestPDFTooLarge(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	writePNG(t, img, 8, 8)
	pdf := filepath.Join(dir, "a.pdf")
	if code := runCaptured(t, []string{"image", "merge", img, "--to", pdf}); code != 0 {
		t.Fatalf("from-image exit %d", code)
	}
	old := pdfx.Limits
	pdfx.Limits.InputBytes = 100
	defer func() { pdfx.Limits = old }()
	code, env := runFailure(t, []string{"document", "pdf", "show", pdf, "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if code != out.ExitInvalid || e["code"] != "PDF_TOO_LARGE" {
		t.Errorf("exit %d, error %v", code, e)
	}
}

func TestFileHashAndCheck(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("abc"), 0o644)
	if code := runCaptured(t, []string{"file", "hash", dir, "-o", "json"}); code != 0 {
		t.Fatalf("sum exit %d", code)
	}
	if code, _ := runFailure(t, []string{"file", "hash", dir, "--algo", "crc32", "-o", "json"}); code != out.ExitInvalid {
		t.Errorf("bad algo: exit %d", code)
	}
	sums := filepath.Join(dir, "sums.txt")
	_ = os.WriteFile(sums, []byte("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  a.txt\n"), 0o644)
	if code := runCaptured(t, []string{"file", "check", "--sum-file", sums, "-o", "json"}); code != 0 {
		t.Errorf("verify exit %d", code)
	}
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("abd"), 0o644)
	code, env := runFailure(t, []string{"file", "check", "--sum-file", sums, "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if code != out.ExitFailed || e["code"] != "HASH_MISMATCH" {
		t.Errorf("mismatch: exit %d, error %v", code, e)
	}
}

func TestJWTShow(t *testing.T) {
	dir := t.TempDir()
	tok := filepath.Join(dir, "tok.txt")
	_ = os.WriteFile(tok, []byte("eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiI0MiJ9.c2ln\n"), 0o600)
	if code := runCaptured(t, []string{"security", "jwt", "show", tok, "-o", "json"}); code != 0 {
		t.Errorf("exit %d", code)
	}
	bad := filepath.Join(dir, "bad.txt")
	_ = os.WriteFile(bad, []byte("not-a-jwt\n"), 0o600)
	if code, _ := runFailure(t, []string{"security", "jwt", "show", bad, "-o", "json"}); code != out.ExitInvalid {
		t.Errorf("bad token: exit %d", code)
	}
	if code, _ := runFailure(t, []string{"security", "jwt", "show", filepath.Join(dir, "none"), "-o", "json"}); code != out.ExitNotFound {
		t.Errorf("missing file: exit %d", code)
	}
}

func TestPDFEditSheets(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	writePNG(t, img, 50, 70)
	src := filepath.Join(dir, "a.pdf")
	if code := runCaptured(t, []string{"image", "merge", img, img, img, img, "--to", src}); code != 0 {
		t.Fatalf("from-image exit %d", code)
	}
	if code := runCaptured(t, []string{"document", "pdf", "edit", src, "--nup", "2", "--paper", "Letter", "--to", filepath.Join(dir, "n.pdf"), "-o", "json"}); code != 0 {
		t.Errorf("nup exit %d", code)
	}
	if code := runCaptured(t, []string{"document", "pdf", "edit", src, "--booklet", "2", "--to", filepath.Join(dir, "b.pdf"), "-o", "json"}); code != 0 {
		t.Errorf("booklet exit %d", code)
	}
	for _, args := range [][]string{
		{"document", "pdf", "edit", src, "--nup", "5"},
		{"document", "pdf", "edit", src, "--booklet", "3"},
		{"document", "pdf", "edit", src, "--nup", "2", "--paper", "A3"},
		{"document", "pdf", "edit", src, "--nup", "2", "--booklet", "2"},
		{"document", "pdf", "edit", src, "--paper", "A4"},
	} {
		if code, _ := runFailure(t, append(args, "-o", "json")); code != out.ExitInvalid {
			t.Errorf("%v: exit %d, want usage", args, code)
		}
	}
}

// failingDNS is a local DNS server that answers every question with
// SERVFAIL (netxtest.StartFailing).
func failingDNS(t *testing.T) string {
	t.Helper()
	addr, stop, err := netxtest.StartFailing()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	return addr
}

// A DNS server whose port is closed is HOST_UNREACHABLE: the system reports
// the refusal at once, so the long --timeout is never reached. Windows does
// not report a closed UDP port to the socket (it would wait for the
// timeout), so the test runs elsewhere.
func TestDNSShowClosedPort(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not report a closed UDP port")
	}
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := pc.LocalAddr().String()
	pc.Close() // nothing listens there now
	code, env := runFailure(t, []string{"network", "dns", "show", "example.test", "--server", addr, "--timeout", "1m", "-o", "json"})
	if e := errOf(env); code != out.ExitUnreachable || e["code"] != "HOST_UNREACHABLE" {
		t.Errorf("closed port: exit %d error %v, want exit 4 HOST_UNREACHABLE", code, e)
	}
}

// TestDNSShowCLI covers the command's wiring and its error mapping. What the
// records mean is tested in secx (TestCheckDNS) with a fake resolver.
func TestDNSShowCLI(t *testing.T) {
	code, env := runFailure(t, []string{"network", "dns", "show", "example.test", "--server", failingDNS(t), "--timeout", "1m", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if code != out.ExitUnreachable || e["code"] != "HOST_UNREACHABLE" {
		t.Errorf("failing server: exit %d error %v, want exit 4 HOST_UNREACHABLE", code, e)
	}
	data, _ := env["data"].(map[string]any)
	if data["domain"] != "example.test" {
		t.Errorf("result should still name the domain: %v", data)
	}

	code, env = runFailure(t, []string{"network", "dns", "show", "-o", "json"})
	if e, _ := env["error"].(map[string]any); code != out.ExitInvalid || e["code"] != "USAGE" {
		t.Errorf("no domain: exit %d error %v", code, e)
	}
}

// `document pdf compress` says the size before and after, in the note of
// its answer, so a person sees whether the copy is smaller.
func TestPDFCompressSaysTheSizes(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	writePNG(t, img, 40, 40)
	a := filepath.Join(dir, "a.pdf")
	if code := runCaptured(t, []string{"image", "merge", img, "--to", a, "-o", "json"}); code != 0 {
		t.Fatalf("from-image exit %d", code)
	}
	c := filepath.Join(dir, "c.pdf")
	code, env := runFailure(t, []string{"document", "pdf", "compress", a, "--to", c, "-o", "json"})
	before, _ := os.Stat(a)
	after, _ := os.Stat(c)
	note, _ := dataOf(env)["note"].(string)
	if code != 0 || before == nil || after == nil ||
		!strings.Contains(note, strconv.FormatInt(before.Size(), 10)+" bytes") || !strings.Contains(note, strconv.FormatInt(after.Size(), 10)+" bytes") {
		t.Errorf("exit %d, note %q; want both sizes", code, note)
	}
}

package cli

import (
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"rsc.io/qr"
)

func TestQRCreateWritesPNGOfTheRightSize(t *testing.T) {
	out := filepath.Join(t.TempDir(), "q.png")
	code, env := runFailure(t, []string{"image", "qr", "create", "https://toolips.efolusi.com", "--to", out, "--scale", "5", "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := qr.Encode("https://toolips.efolusi.com", qr.M)
	want := (c.Size + 2*4) * 5 // 4 modules of quiet zone on each side
	if b := img.Bounds(); b.Dx() != want || b.Dy() != want {
		t.Errorf("image is %dx%d, want %dx%d", b.Dx(), b.Dy(), want, want)
	}
	// the top-left finder pattern starts at module (0,0): black, inside the quiet zone offset
	if r, _, _, _ := img.At(4*5+1, 4*5+1).RGBA(); r != 0 {
		t.Error("first finder module is not black")
	}
	if r, _, _, _ := img.At(1, 1).RGBA(); r == 0 {
		t.Error("quiet zone is not white")
	}
}

func TestQRCreateLevelChangesTheCode(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	runFailure(t, []string{"image", "qr", "create", "hello world", "--to", a, "--level", "L", "-o", "json"})
	runFailure(t, []string{"image", "qr", "create", "hello world", "--to", b, "--level", "H", "-o", "json"})
	ba, _ := os.ReadFile(a)
	bb, _ := os.ReadFile(b)
	if len(ba) == 0 || string(ba) == string(bb) {
		t.Error("level L and H gave the same image")
	}
}

func TestQRCreateReadsStdin(t *testing.T) {
	out := filepath.Join(t.TempDir(), "s.png")
	in := filepath.Join(t.TempDir(), "in.txt")
	if err := os.WriteFile(in, []byte("from stdin\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	old := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = old }()
	if code, env := runFailure(t, []string{"image", "qr", "create", "-", "--to", out, "-o", "json"}); code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	if fi, err := os.Stat(out); err != nil || fi.Size() == 0 {
		t.Errorf("no image from stdin: %v", err)
	}
}

func TestQRCreateErrors(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "e.png")
	cases := []struct {
		name string
		args []string
		exit int
		code string
	}{
		{"bad level", []string{"image", "qr", "create", "x", "--to", out, "--level", "Z"}, 2, "USAGE"},
		{"bad scale", []string{"image", "qr", "create", "x", "--to", out, "--scale", "0"}, 2, "USAGE"},
		{"too long", []string{"image", "qr", "create", strings.Repeat("x", 4000), "--to", out}, 2, "QR_TOO_LONG"},
		{"empty", []string{"image", "qr", "create", "", "--to", out}, 2, "USAGE"},
	}
	for _, c := range cases {
		code, env := runFailure(t, append(c.args, "-o", "json"))
		e, _ := env["error"].(map[string]any)
		if code != c.exit || e["code"] != c.code {
			t.Errorf("%s: exit %d code %v", c.name, code, e["code"])
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a failed run left a file")
	}
}

func TestQRCreateDryRunAndOverwrite(t *testing.T) {
	out := filepath.Join(t.TempDir(), "d.png")
	if code, _ := runFailure(t, []string{"image", "qr", "create", "x", "--to", out, "--dry-run", "-o", "json"}); code != 0 {
		t.Fatalf("dry run exit %d", code)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("dry run wrote the file")
	}
	runFailure(t, []string{"image", "qr", "create", "x", "--to", out, "-o", "json"})
	code, env := runFailure(t, []string{"image", "qr", "create", "y", "--to", out, "-o", "json"})
	if e, _ := env["error"].(map[string]any); code != 8 || e["code"] != "OUTPUT_EXISTS" {
		t.Errorf("overwrite: exit %d %v", code, e)
	}
	if code, _ := runFailure(t, []string{"image", "qr", "create", "y", "--to", out, "--overwrite", "-o", "json"}); code != 0 {
		t.Errorf("--overwrite exit %d", code)
	}
}

// --scale takes 1 and qrMaxScale, the ends of its range, and refuses 0 and
// one more than qrMaxScale.
func TestQRCreateScaleEdges(t *testing.T) {
	out := filepath.Join(t.TempDir(), "s.png")
	for scale, want := range map[int]int{1: 0, qrMaxScale: 0, 0: 2, qrMaxScale + 1: 2} {
		code, env := runFailure(t, []string{"image", "qr", "create", "x", "--scale", strconv.Itoa(scale), "--to", out, "--dry-run", "-o", "json"})
		if code != want {
			t.Errorf("--scale %d: exit %d %v, want %d", scale, code, env["error"], want)
		}
	}
}

// A big code at a big --scale would make an image of hundreds of MB.
func TestQRCreateCapsImageSide(t *testing.T) {
	text := strings.Repeat("toolips ", 250) // 2000 bytes: a version 30-ish code
	c, err := qr.Encode(text, qr.L)
	if err != nil {
		t.Fatal(err)
	}
	modules := c.Size + 2*qrQuietZone
	under := qrMaxSide / modules // the largest scale that fits
	if under < 1 || under >= qrMaxScale {
		t.Fatalf("test text gives scale %d; pick a bigger text", under)
	}
	out := filepath.Join(t.TempDir(), "big.png")

	code, env := runFailure(t, []string{"image", "qr", "create", text, "--level", "L", "--scale", strconv.Itoa(under), "--to", out, "--dry-run", "-o", "json"})
	if code != 0 {
		t.Errorf("scale %d (%d px) refused: exit %d %v", under, under*modules, code, env["error"])
	}
	code, env = runFailure(t, []string{"image", "qr", "create", text, "--level", "L", "--scale", strconv.Itoa(under + 1), "--to", out, "--dry-run", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if code != 2 || e["code"] != "USAGE" || !strings.Contains(e["message"].(string), "8192") {
		t.Errorf("scale %d (%d px) not refused: exit %d %v", under+1, (under+1)*modules, code, e)
	}
}

// replacedAsAWhole runs a write onto out, an existing file with a second
// name (a hard link), and wants out replaced by a new file: the second name
// keeps the old content. A write into the old file would change both.
func replacedAsAWhole(t *testing.T, out string, args []string) {
	t.Helper()
	old := []byte("old content")
	if err := os.WriteFile(out, old, 0o644); err != nil {
		t.Fatal(err)
	}
	second := out + ".second"
	if err := os.Link(out, second); err != nil {
		t.Skip("no hard links here:", err)
	}
	if code := runCaptured(t, append(args, "--overwrite", "-o", "json")); code != 0 {
		t.Fatalf("%v: exit %d", args, code)
	}
	if b, _ := os.ReadFile(second); string(b) != string(old) {
		t.Errorf("%v wrote into the existing file; want a new file renamed into place", args)
	}
	if b, _ := os.ReadFile(out); string(b) == string(old) {
		t.Errorf("%v did not replace %s", args, out)
	}
}

func TestQRCreateWritesANewFile(t *testing.T) {
	out := filepath.Join(t.TempDir(), "q.png")
	replacedAsAWhole(t, out, []string{"image", "qr", "create", "x", "--to", out})
}

func TestImageStripWritesANewFile(t *testing.T) {
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in.png"), filepath.Join(dir, "out.png")
	writePNG(t, in, 4, 4)
	replacedAsAWhole(t, out, []string{"image", "strip", in, "--to", out})
}

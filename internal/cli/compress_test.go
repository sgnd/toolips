package cli

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeClearPNG writes a 64x64 picture of white at alpha 0, fully
// transparent, without compression, so that compress makes it smaller.
func writeClearPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for i := range img.Pix {
		if i%4 != 3 {
			img.Pix[i] = 255
		}
	}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeNoiseJPEG writes a picture of random pixels as a JPEG at quality q.
func writeNoiseJPEG(t *testing.T, path string, q int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	r := rand.New(rand.NewSource(1))
	r.Read(img.Pix)
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: q}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeNoisePNG writes an opaque picture of random pixels as a PNG, which
// JPEG makes smaller.
func writeNoisePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewSource(1))
	r.Read(img.Pix)
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func size(t *testing.T, path string) int64 {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st.Size()
}

func decode(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return img
}

// A picture with transparent pixels stays a PNG: it keeps its
// transparency, and the result is not larger than the input.
func TestCompressKeepsTransparency(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "clear.png")
	writeClearPNG(t, in)
	code, env := runFailure(t, []string{"image", "compress", in, "-o", "json"})
	want := filepath.Join(dir, "clear.compressed.png")
	rs := resultsOf(t, env)
	if code != 0 || len(rs) != 1 || rs[0]["output"] != want {
		t.Fatalf("exit %d, results %v; want %s written", code, rs, want)
	}
	if _, _, _, a := decode(t, want).At(0, 0).RGBA(); a != 0 {
		t.Errorf("alpha of the first pixel is %d, want 0 (transparent)", a)
	}
	if size(t, want) > size(t, in) {
		t.Errorf("output %d bytes, input %d", size(t, want), size(t, in))
	}
}

// An opaque picture becomes a JPEG at --quality.
func TestCompressMakesAnOpaquePictureAJPEG(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "photo.png")
	writeNoisePNG(t, in, 64, 64)
	if code := runCaptured(t, []string{"image", "compress", in, "-o", "json"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	f, err := os.Open(filepath.Join(dir, "photo.compressed.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, format, err := image.DecodeConfig(f); err != nil || format != "jpeg" {
		t.Errorf("format %q, %v; want jpeg", format, err)
	}
}

// With --to, the file named gets the smaller of the result and the input:
// here the input, byte for byte, and the result says so.
func TestCompressKeepsTheOriginalWhenItIsSmaller(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "small.jpg")
	writeNoiseJPEG(t, in, 30)
	to := filepath.Join(dir, "again.jpg")
	code, env := runFailure(t, []string{"image", "compress", in, "--quality", "95", "--to", to, "-o", "json"})
	rs := resultsOf(t, env)
	if code != 0 || len(rs) != 1 {
		t.Fatalf("exit %d, results %v", code, rs)
	}
	a, _ := os.ReadFile(in)
	b, _ := os.ReadFile(to)
	if !bytes.Equal(a, b) {
		t.Errorf("output is %d bytes, not the input's %d", len(b), len(a))
	}
	if rs[0]["note"] == nil || rs[0]["note"] == "" {
		t.Errorf("the result does not say the original was kept: %v", rs[0])
	}
}

// When the person asks for a JPEG of a transparent picture, the
// transparent pixels are white, not black.
func TestCompressToJPEGPutsTransparencyOnWhite(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "clear.png")
	writeClearPNG(t, in)
	to := filepath.Join(dir, "clear.jpg")
	if code := runCaptured(t, []string{"image", "compress", in, "--to", to, "-o", "json"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	c := color.GrayModel.Convert(decode(t, to).At(0, 0)).(color.Gray)
	if c.Y < 240 {
		t.Errorf("first pixel is gray %d, want white", c.Y)
	}
}

// A transparent a.png and an a.jpg in one folder write two files.
func TestCompressMixedFolderDoesNotClash(t *testing.T) {
	dir := t.TempDir()
	writeClearPNG(t, filepath.Join(dir, "a.png"))
	writeNoiseJPEG(t, filepath.Join(dir, "a.jpg"), 90)
	code, env := runFailure(t, []string{"image", "compress", dir, "--to-dir", filepath.Join(dir, "out"), "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d, error %v", code, env["error"])
	}
	for _, f := range []string{"a.compressed.png", "a.compressed.jpg"} {
		if _, err := os.Stat(filepath.Join(dir, "out", f)); err != nil {
			t.Errorf("%s not written: %v", f, err)
		}
	}
}

// Without --to, a result that is not smaller than its input is not
// written, in any format: the original stays the answer, and the result
// says so. Nothing is written, and data.files lists nothing.
func TestCompressWithoutToNeverWritesALargerResult(t *testing.T) {
	dir := t.TempDir()
	jpg := filepath.Join(dir, "small.jpg")
	writeNoiseJPEG(t, jpg, 30)
	gifPath := filepath.Join(dir, "tiny.gif")
	pal := image.NewPaletted(image.Rect(0, 0, 4, 4), color.Palette{color.Transparent, color.Black})
	var g bytes.Buffer
	if err := gif.Encode(&g, pal, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gifPath, g.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(dir, "out")
	code, env := runFailure(t, []string{"image", "compress", jpg, gifPath, "--quality", "95", "--to-dir", to, "-o", "json"})
	rs := resultsOf(t, env)
	if code != 0 || len(rs) != 2 {
		t.Fatalf("exit %d, results %v", code, rs)
	}
	for _, r := range rs {
		if r["ok"] != true || r["output"] != nil || !strings.Contains(fmt.Sprint(r["note"]), "kept the original") {
			t.Errorf("result %v: want ok, no output, a note that the original was kept", r)
		}
	}
	if files, _ := dataOf(env)["files"].([]any); len(files) != 0 {
		t.Errorf("files %v, want none", files)
	}
	if ents, _ := os.ReadDir(to); len(ents) != 0 {
		t.Errorf("%s holds %d files, want none", to, len(ents))
	}
}

// --dry-run says what the real run does: an input that compressing would
// not make smaller lists no output, and one that it would lists its output.
// The dry run writes nothing.
func TestCompressDryRunMatchesTheRealRun(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.jpg")
	writeNoiseJPEG(t, small, 30)
	clear := filepath.Join(dir, "clear.png")
	writeClearPNG(t, clear)
	to := filepath.Join(dir, "out")
	args := []string{"image", "compress", small, clear, "--quality", "95", "--to-dir", to, "-o", "json"}

	code, dry := runFailure(t, append(args, "--dry-run"))
	if code != 0 {
		t.Fatalf("dry run exit %d, error %v", code, dry["error"])
	}
	if _, err := os.Stat(to); !os.IsNotExist(err) {
		t.Fatalf("the dry run made %s: %v", to, err)
	}
	code, real := runFailure(t, args)
	if code != 0 {
		t.Fatalf("real run exit %d, error %v", code, real["error"])
	}
	wantOut := map[string]any{small: nil, clear: filepath.Join(to, "clear.compressed.png")}
	for name, env := range map[string]map[string]any{"dry run": dry, "real run": real} {
		rs := resultsOf(t, env)
		if len(rs) != 2 {
			t.Fatalf("%s: results %v", name, rs)
		}
		for _, r := range rs {
			if r["output"] != wantOut[fmt.Sprint(r["image"])] {
				t.Errorf("%s: %v has output %v, want %v", name, r["image"], r["output"], wantOut[fmt.Sprint(r["image"])])
			}
		}
		files, _ := dataOf(env)["files"].([]any)
		if len(files) != 1 || files[0] != wantOut[clear] {
			t.Errorf("%s: files %v, want [%s]", name, files, wantOut[clear])
		}
	}
	if r := resultsOf(t, dry)[0]; !strings.Contains(fmt.Sprint(r["note"]), "would keep the original") {
		t.Errorf("dry run note for the kept input: %v", r["note"])
	}
}

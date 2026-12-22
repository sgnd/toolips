package imgx_test

import (
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"bytes"
	"encoding/binary"
	"errors"
	"github.com/sgnd/toolips/internal/imgx"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
	"hash/crc32"
	"strings"
)

func TestResizeRotateCropGrayscale(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.png")
	writePNG(t, src, 40, 20)

	img, format, err := imgx.Open(src)
	if err != nil || format != imgx.FormatPNG {
		t.Fatalf("open: %v %v", err, format)
	}

	resized, err := imgx.Resize(img, 20, 0)
	if err != nil || resized.Bounds().Dx() != 20 || resized.Bounds().Dy() != 10 {
		t.Fatalf("resize got %v", resized.Bounds())
	}

	rot, err := imgx.Rotate(img, 90)
	if err != nil {
		t.Fatal(err)
	}
	if rot.Bounds().Dx() != 20 || rot.Bounds().Dy() != 40 {
		t.Fatalf("rotate got %v", rot.Bounds())
	}

	cropped, err := imgx.Crop(img, 5, 5, 10, 8)
	if err != nil {
		t.Fatal(err)
	}
	if cropped.Bounds().Dx() != 10 || cropped.Bounds().Dy() != 8 {
		t.Fatalf("crop got %v", cropped.Bounds())
	}

	gray := imgx.Grayscale(img)
	out := filepath.Join(dir, "gray.png")
	if err := imgx.Save(out, gray, imgx.FormatPNG, 0); err != nil {
		t.Fatal(err)
	}
	wm := imgx.Watermark(img, "toolips")
	jpg := filepath.Join(dir, "out.jpg")
	if err := imgx.Save(jpg, wm, imgx.FormatJPEG, 70); err != nil {
		t.Fatal(err)
	}
}

func TestParseFormat(t *testing.T) {
	if _, err := imgx.ParseFormat("webp"); err == nil {
		t.Fatal("expected webp error")
	}
	f, err := imgx.ParseFormat("jpeg")
	if err != nil || f != imgx.FormatJPEG {
		t.Fatalf("got %v %v", f, err)
	}
}

func TestRotateCropErrors(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	if _, err := imgx.Rotate(img, 45); err == nil {
		t.Fatal("expected rotate error")
	}
	if _, err := imgx.Crop(img, 0, 0, 20, 20); err == nil {
		t.Fatal("expected crop bounds error")
	}
}

func TestConvertGIFCompress(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.png")
	writePNG(t, src, 12, 12)
	img, _, err := imgx.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	gifPath := filepath.Join(dir, "out.gif")
	if err := imgx.Save(gifPath, img, imgx.FormatGIF, 0); err != nil {
		t.Fatal(err)
	}
	got, format, err := imgx.Open(gifPath)
	if err != nil || format != imgx.FormatGIF {
		t.Fatalf("gif open: %v %v", err, format)
	}
	jpg := filepath.Join(dir, "out.jpg")
	if err := imgx.Save(jpg, imgx.Compress(got, 60), imgx.FormatJPEG, 60); err != nil {
		t.Fatal(err)
	}
}

func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{200, 100, 50, 255})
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

func TestParseAndExtFormat(t *testing.T) {
	ok := map[string]imgx.Format{"jpg": imgx.FormatJPEG, ".JPEG": imgx.FormatJPEG, "png": imgx.FormatPNG, "gif": imgx.FormatGIF}
	for in, want := range ok {
		got, err := imgx.ParseFormat(in)
		if err != nil || got != want {
			t.Errorf("ParseFormat(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"webp", "bmp", ""} {
		if _, err := imgx.ParseFormat(in); err == nil {
			t.Errorf("ParseFormat(%q) accepted", in)
		}
	}
	if f, err := imgx.ExtFormat("/a/b.PNG"); err != nil || f != imgx.FormatPNG {
		t.Errorf("ExtFormat = %q, %v", f, err)
	}
}

func TestDefaultOut(t *testing.T) {
	got := imgx.DefaultOut(filepath.Join("dir", "a.png"), "_small", imgx.FormatJPEG)
	if want := filepath.Join("dir", "a_small.jpg"); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestRotateAndCropBounds(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for deg, want := range map[int]image.Point{0: {4, 2}, 90: {2, 4}, 180: {4, 2}, 270: {2, 4}, -90: {2, 4}} {
		r, err := imgx.Rotate(img, deg)
		if err != nil || r.Bounds().Size() != want {
			t.Errorf("Rotate %d = %v, %v; want %v", deg, r.Bounds().Size(), err, want)
		}
	}
	if _, err := imgx.Rotate(img, 45); err == nil {
		t.Error("Rotate 45 accepted")
	}
	if _, err := imgx.Crop(img, 2, 0, 4, 2); err == nil {
		t.Error("crop outside bounds accepted")
	}
}

// TestOpenRejectsHugeDeclaredSize writes a tiny PNG whose header claims
// 20000x20000 pixels; Open must refuse it before allocating.
func TestOpenRejectsHugeDeclaredSize(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	// IHDR data starts at byte 16: width, height (big endian), then CRC at 29.
	binary.BigEndian.PutUint32(b[16:], 20000)
	binary.BigEndian.PutUint32(b[20:], 20000)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	path := filepath.Join(t.TempDir(), "bomb.png")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := imgx.Open(path); err == nil || !strings.Contains(err.Error(), "megapixel") {
		t.Fatalf("got %v, want megapixel limit error", err)
	}
}

// gifWithScreen is a GIF of one pixel whose header declares a screen of
// w x h pixels. DecodeConfig reports the screen; decoding allocates only the
// one-pixel frame, so the size check can be tried at its edge cheaply.
func gifWithScreen(t *testing.T, w, h uint16) string {
	t.Helper()
	var buf bytes.Buffer
	if err := gif.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1)), nil); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	binary.LittleEndian.PutUint16(b[6:], w)
	binary.LittleEndian.PutUint16(b[8:], h)
	path := filepath.Join(t.TempDir(), "screen.gif")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The pixel limit lets an image of exactly MaxPixels through and refuses
// one pixel row more, and an image with no width or no height.
func TestOpenPixelLimitEdges(t *testing.T) {
	if _, _, err := imgx.Open(gifWithScreen(t, 10000, 10000)); err != nil {
		t.Errorf("10000x10000, exactly the limit: %v", err)
	}
	for _, c := range []struct{ w, h uint16 }{{10000, 10001}, {0, 10}, {10, 0}} {
		if _, _, err := imgx.Open(gifWithScreen(t, c.w, c.h)); err == nil || !strings.Contains(err.Error(), "megapixel") {
			t.Errorf("%dx%d: got %v, want the megapixel limit error", c.w, c.h, err)
		}
	}
}

func TestOpenReadsWebPBMPTIFF(t *testing.T) {
	dir := t.TempDir()
	src := image.NewRGBA(image.Rect(0, 0, 6, 4))
	files := map[string]func(*os.File) error{
		"a.bmp":  func(f *os.File) error { return bmp.Encode(f, src) },
		"a.tiff": func(f *os.File) error { return tiff.Encode(f, src, nil) },
	}
	for name, enc := range files {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := enc(f); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	cases := map[string]imgx.Format{
		filepath.Join(dir, "a.bmp"):              "bmp",
		filepath.Join(dir, "a.tiff"):             "tiff",
		filepath.Join("testdata", "gopher.webp"): "webp",
	}
	for path, want := range cases {
		img, format, err := imgx.Open(path)
		if err != nil || format != want || img.Bounds().Empty() {
			t.Errorf("Open(%s) = %v, %q, %v", path, img != nil, format, err)
		}
		if imgx.Writable(format) != imgx.FormatPNG {
			t.Errorf("Writable(%q) = %q, want png", format, imgx.Writable(format))
		}
	}
	if imgx.Writable(imgx.FormatJPEG) != imgx.FormatJPEG {
		t.Error("Writable changed jpg")
	}
}

// A write that fails leaves no output file, not an empty or partial one.
func TestSaveThatFailsLeavesNoFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "out.bmp")
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	if err := imgx.Save(p, img, imgx.Format("bmp"), 0); err == nil {
		t.Fatal("saving as bmp worked; want an error")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("a failed save left %v", ents)
	}
}

// TargetSize is the size Resize makes, refused before any pixel is made
// when it is over MaxPixels: a flag value alone could ask for gigabytes.
// A side left at 0 follows the shape and is at least 1 pixel.
func TestTargetSize(t *testing.T) {
	ok := []struct{ ow, oh, w, h, wantW, wantH int }{
		{40, 20, 20, 0, 20, 10},
		{40, 20, 0, 5, 10, 5},
		{1, 1, 10000, 10000, 10000, 10000}, // exactly the cap
		{1000, 1, 1, 0, 1, 1},              // the other side rounds to 0
		{1, 1000, 0, 1, 1, 1},
	}
	for _, c := range ok {
		w, h, err := imgx.TargetSize(c.ow, c.oh, c.w, c.h)
		if err != nil || w != c.wantW || h != c.wantH {
			t.Errorf("TargetSize(%d, %d, %d, %d) = %d, %d, %v; want %d, %d", c.ow, c.oh, c.w, c.h, w, h, err, c.wantW, c.wantH)
		}
	}
	tooLarge := []struct{ ow, oh, w, h int }{
		{1, 1, 10001, 10000},
		{1, 1, 60000, 0},
		{1, 10000, 20000, 0},
		{1, 1, 4000000000, 4000000000},
		{1, 1, 0, 9000000000000000000},
		{100000000, 1, 0, 2},
	}
	for _, c := range tooLarge {
		if _, _, err := imgx.TargetSize(c.ow, c.oh, c.w, c.h); !errors.Is(err, imgx.ErrTooLarge) {
			t.Errorf("TargetSize(%d, %d, %d, %d): err %v, want ErrTooLarge", c.ow, c.oh, c.w, c.h, err)
		}
	}
}

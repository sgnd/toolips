// Package imgx provides pure-Go image compress, resize, convert, crop,
// rotate, watermark and grayscale. It reads JPG, PNG, GIF, WebP, BMP and
// TIFF, and writes JPG, PNG and GIF.
package imgx

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"github.com/sgnd/toolips/internal/filex"
)

// Format is an output image format.
type Format string

const (
	FormatJPEG Format = "jpg"
	FormatPNG  Format = "png"
	FormatGIF  Format = "gif"
)

// Writable returns f when toolips can write it, else PNG. WebP, BMP and
// TIFF input then gets a lossless output by default.
func Writable(f Format) Format {
	switch f {
	case FormatJPEG, FormatPNG, FormatGIF:
		return f
	default:
		return FormatPNG
	}
}

// MaxPixels caps width x height before decoding (100 megapixels, about
// 400 MB as RGBA). A small file can declare a huge size and exhaust memory.
const MaxPixels = 100_000_000

// Open decodes an image file.
func Open(path string) (image.Image, Format, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, "", err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, "", fmt.Errorf("image is %dx%d, over the %d megapixel limit", cfg.Width, cfg.Height, MaxPixels/1_000_000)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	img, format, err := image.Decode(f)
	if err != nil {
		return nil, "", err
	}
	return img, normalizeFormat(format), nil
}

func normalizeFormat(s string) Format {
	switch strings.ToLower(s) {
	case "jpeg", "jpg":
		return FormatJPEG
	case "png":
		return FormatPNG
	case "gif":
		return FormatGIF
	default:
		return Format(strings.ToLower(s))
	}
}

// ParseFormat maps a user string to a Format.
func ParseFormat(s string) (Format, error) {
	switch strings.ToLower(strings.TrimPrefix(s, ".")) {
	case "jpg", "jpeg":
		return FormatJPEG, nil
	case "png":
		return FormatPNG, nil
	case "gif":
		return FormatGIF, nil
	default:
		if why := NotWritten(s); why != "" {
			return "", fmt.Errorf("%s; use jpg, png or gif", why)
		}
		return "", fmt.Errorf("unsupported format %q (use jpg, png or gif)", s)
	}
}

// NotWritten says why toolips does not write the picture format that s (a name
// or a file extension) names, or is "" for one it writes or does not know.
func NotWritten(s string) string {
	switch strings.ToLower(strings.TrimPrefix(s, ".")) {
	case "webp":
		return "WebP is read but not written"
	case "bmp":
		return "BMP is read but not written"
	case "tif", "tiff":
		return "TIFF is read but not written"
	case "heic", "heif":
		return "HEIC is neither read nor written"
	case "avif":
		return "AVIF is neither read nor written"
	}
	return ""
}

// SaveQuality is the JPEG quality Save writes.
const SaveQuality = 85

// Save writes img to path in the given format, JPEG at SaveQuality.
// The image is written to a temporary file beside path and renamed to path
// only when it is whole, so a write that fails leaves no file.
func Save(path string, img image.Image, format Format) error {
	return filex.Write(path, filex.Mode, func(w io.Writer) error { return encode(w, img, format, SaveQuality) })
}

func encode(w io.Writer, img image.Image, format Format, quality int) error {
	switch format {
	case FormatJPEG:
		if quality <= 0 {
			quality = 85
		}
		return jpeg.Encode(w, onWhite(img), &jpeg.Options{Quality: quality})
	case FormatPNG:
		return png.Encode(w, img)
	case FormatGIF:
		return gif.Encode(w, img, nil)
	default:
		return fmt.Errorf("unsupported format %q", format)
	}
}

// opaque says whether every pixel of img is opaque. A picture that cannot
// say counts as not opaque.
func opaque(img image.Image) bool {
	o, ok := img.(interface{ Opaque() bool })
	return ok && o.Opaque()
}

// onWhite is img with its transparent pixels put on white, for JPEG, which
// has no transparency: the encoder would make them black.
func onWhite(img image.Image) image.Image {
	if opaque(img) {
		return img
	}
	b := img.Bounds()
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, image.White, image.Point{}, draw.Src)
	draw.Draw(dst, b, img, b.Min, draw.Over)
	return dst
}

// HasTransparency says whether the picture at path has a pixel that is not
// opaque. A picture whose colour model cannot hold transparency (gray,
// YCbCr, CMYK) is not decoded.
func HasTransparency(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	cfg, _, err := image.DecodeConfig(f)
	f.Close()
	if err != nil {
		return false, err
	}
	switch cfg.ColorModel {
	case color.GrayModel, color.Gray16Model, color.YCbCrModel, color.CMYKModel:
		return false, nil
	}
	img, _, err := Open(path)
	if err != nil {
		return false, err
	}
	return !opaque(img), nil
}

// CompressResult says what compressing an input writes.
type CompressResult struct {
	// Kept: the result is not smaller than the input, so the input is kept:
	// out is a copy of it (Copied), or nothing is written.
	Kept, Copied bool
	// Larger: the result is written although it is larger than the input
	// (the format out names is not the input's, so the input cannot be it).
	Larger bool
}

// CompressPlan is what PlanCompress decided, with the bytes it made. It
// writes nothing until Write.
type CompressPlan struct {
	CompressResult
	in   string
	data []byte
}

// Writes says whether Write writes out.
func (p CompressPlan) Writes() bool { return !p.Kept || p.Copied }

// PlanCompress makes the picture of in in format, as small as that format
// makes it: JPEG at quality, PNG at its best compression, GIF as Save
// writes it. It writes nothing. A result that is not smaller than the
// input is never written in its place. When named is false (the caller
// chose out's name), nothing is written then (Kept). When named is true
// (the person named out), out gets the smaller of the two: a copy of in
// when format is in's own (Kept, Copied); else the result, which is the
// format out names (Larger when it is larger).
func PlanCompress(in string, format Format, quality int, named bool) (CompressPlan, error) {
	img, inFormat, err := Open(in)
	if err != nil {
		return CompressPlan{}, err
	}
	var b bytes.Buffer
	if format == FormatPNG {
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, img)
	} else {
		err = encode(&b, img, format, quality)
	}
	if err != nil {
		return CompressPlan{}, err
	}
	st, err := os.Stat(in)
	if err != nil {
		return CompressPlan{}, err
	}
	p := CompressPlan{in: in, data: b.Bytes()}
	if int64(b.Len()) >= st.Size() {
		switch {
		case !named:
			p.Kept = true
			return p, nil
		case format == inFormat:
			p.Kept, p.Copied = true, true
			return p, nil
		}
	}
	p.Larger = int64(b.Len()) > st.Size()
	return p, nil
}

// Write writes what the plan decided to out: the result, a copy of the
// input, or nothing.
func (p CompressPlan) Write(out string) error {
	switch {
	case p.Copied:
		return copyFile(p.in, out)
	case p.Kept:
		return nil
	}
	return filex.Write(out, filex.Mode, func(w io.Writer) error {
		_, err := w.Write(p.data)
		return err
	})
}

// copyFile writes the bytes of in to out.
func copyFile(in, out string) error {
	f, err := os.Open(in)
	if err != nil {
		return err
	}
	defer f.Close()
	return filex.Write(out, filex.Mode, func(w io.Writer) error {
		_, err := io.Copy(w, f)
		return err
	})
}

// ErrTooLarge is a result picture over MaxPixels.
var ErrTooLarge = errors.New("the picture would be too large")

// TargetSize is the size Resize makes of an ow x oh picture: width and
// height, where a side of 0 follows the shape (and is at least 1 pixel).
// A size over MaxPixels is ErrTooLarge, found before any pixel is made.
func TargetSize(ow, oh, width, height int) (int, int, error) {
	if width > MaxPixels || height > MaxPixels {
		return 0, 0, tooLarge(int64(width), int64(height))
	}
	// Each value and side here is at most MaxPixels, so ow*h and oh*w fit.
	w, h := int64(width), int64(height)
	if w <= 0 {
		w = int64(ow) * h / int64(oh)
	}
	if h <= 0 {
		h = int64(oh) * w / int64(ow)
	}
	w, h = max(w, 1), max(h, 1)
	// A side that the shape works out can be far over the limit; check
	// each side before their product, which could overflow.
	if w > MaxPixels || h > MaxPixels || w*h > MaxPixels {
		return 0, 0, tooLarge(w, h)
	}
	return int(w), int(h), nil
}

func tooLarge(w, h int64) error {
	return fmt.Errorf("%w: %dx%d is over the limit of %d megapixels", ErrTooLarge, w, h, MaxPixels/1_000_000)
}

// Resize scales to width/height (see TargetSize).
func Resize(img image.Image, width, height int) (image.Image, error) {
	b := img.Bounds()
	if width <= 0 && height <= 0 {
		return img, nil
	}
	w, h, err := TargetSize(b.Dx(), b.Dy(), width, height)
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)
	return dst, nil
}

// Crop returns the rectangle (x,y,w,h) of img.
func Crop(img image.Image, x, y, w, h int) (image.Image, error) {
	b := img.Bounds()
	r := image.Rect(b.Min.X+x, b.Min.Y+y, b.Min.X+x+w, b.Min.Y+y+h)
	if !r.In(b) {
		return nil, fmt.Errorf("crop rectangle outside image bounds %v", b)
	}
	if sub, ok := img.(interface {
		SubImage(r image.Rectangle) image.Image
	}); ok {
		return sub.SubImage(r), nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), img, r.Min, draw.Src)
	return dst, nil
}

// Rotate turns the image clockwise by a multiple of 90 degrees.
func Rotate(img image.Image, degrees int) (image.Image, error) {
	degrees = ((degrees % 360) + 360) % 360
	switch degrees {
	case 0:
		return img, nil
	case 90:
		return rotate90(img), nil
	case 180:
		return rotate180(img), nil
	case 270:
		return rotate270(img), nil
	default:
		return nil, fmt.Errorf("rotation must be a multiple of 90 (got %d)", degrees)
	}
}

func rotate90(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(h-1-y, x, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

func rotate180(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(w-1-x, h-1-y, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

func rotate270(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(y, w-1-x, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// Grayscale converts to gray.
func Grayscale(img image.Image) image.Image {
	b := img.Bounds()
	dst := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			dst.Set(x-b.Min.X, y-b.Min.Y, color.GrayModel.Convert(img.At(x, y)))
		}
	}
	return dst
}

// Watermark draws text in the bottom-right corner.
func Watermark(img image.Image, text string) image.Image {
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	if text == "" {
		return dst
	}
	col := color.RGBA{255, 255, 255, 180}
	face := basicfont.Face7x13
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face,
	}
	adv := d.MeasureString(text)
	pad := 8
	d.Dot = fixed.P(b.Dx()-adv.Ceil()-pad, b.Dy()-pad)
	d.DrawString(text)
	return dst
}

// DefaultOut builds an output path beside inPath.
func DefaultOut(inPath, suffix string, format Format) string {
	dir := filepath.Dir(inPath)
	base := strings.TrimSuffix(filepath.Base(inPath), filepath.Ext(inPath))
	ext := string(format)
	if format == FormatJPEG {
		ext = "jpg"
	}
	return filepath.Join(dir, base+suffix+"."+ext)
}

// ExtFormat guesses format from a path extension.
func ExtFormat(path string) (Format, error) {
	return ParseFormat(filepath.Ext(path))
}

package imgx

import (
	"errors"
	"fmt"
	"image"
	"image/color"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/code128"
	"github.com/boombuler/barcode/ean"
)

// Barcode formats.
const (
	BarcodeCode128 = "code128"
	BarcodeEAN13   = "ean13"
)

// MaxCode128Len is the most characters a Code 128 barcode holds here.
const MaxCode128Len = 80

// barcodeQuiet is the light margin on each side, in modules (Code 128 and
// EAN-13 ask for at least 10 and 11).
const barcodeQuiet = 11

// ErrBarcodeText is a text the barcode format cannot hold.
var ErrBarcodeText = errors.New("barcode text")

// BarcodeModules encodes text and returns its bars, one bool a module,
// true for dark, without the margin. Code 128 takes 1 to 80 printable
// ASCII characters; EAN-13 takes 12 digits (the check digit is added) or
// 13 (the last must be the right check digit).
func BarcodeModules(text, format string) ([]bool, error) {
	var bc barcode.Barcode
	var err error
	switch format {
	case BarcodeCode128:
		if len(text) == 0 || len(text) > MaxCode128Len {
			return nil, fmt.Errorf("%w: Code 128 holds 1 to %d characters, the text has %d", ErrBarcodeText, MaxCode128Len, len(text))
		}
		for _, c := range []byte(text) {
			if c < 0x20 || c > 0x7e {
				return nil, fmt.Errorf("%w: Code 128 here takes printable ASCII only (letters, digits, space and punctuation)", ErrBarcodeText)
			}
		}
		bc, err = code128.Encode(text)
	case BarcodeEAN13:
		if len(text) != 12 && len(text) != 13 {
			return nil, fmt.Errorf("%w: EAN-13 takes 12 digits, or 13 with the check digit; the text has %d characters", ErrBarcodeText, len(text))
		}
		for _, c := range []byte(text) {
			if c < '0' || c > '9' {
				return nil, fmt.Errorf("%w: EAN-13 takes digits only", ErrBarcodeText)
			}
		}
		bc, err = ean.Encode(text)
		if err != nil {
			return nil, fmt.Errorf("%w: the last digit is not the check digit of the first 12", ErrBarcodeText)
		}
	default:
		return nil, fmt.Errorf("%w: format %q is not code128 or ean13", ErrBarcodeText, format)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBarcodeText, err)
	}
	b := bc.Bounds()
	mods := make([]bool, b.Dx())
	for x := range mods {
		r, _, _, _ := bc.At(b.Min.X+x, b.Min.Y).RGBA()
		mods[x] = r < 0x8000
	}
	return mods, nil
}

// BarcodeWidth is the width in pixels of a barcode of n modules at scale.
func BarcodeWidth(n, scale int) int { return (n + 2*barcodeQuiet) * scale }

// DrawBarcode draws the modules as black bars on white, scale pixels a
// module and height pixels high, with the light margin on both sides.
func DrawBarcode(mods []bool, scale, height int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, BarcodeWidth(len(mods), scale), height))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for i, d := range mods {
		if !d {
			continue
		}
		for x := (i + barcodeQuiet) * scale; x < (i+barcodeQuiet+1)*scale; x++ {
			for y := 0; y < height; y++ {
				img.SetGray(x, y, color.Gray{})
			}
		}
	}
	return img
}

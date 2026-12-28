package imgx

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"math"
	"math/bits"
	"strings"
	"unicode/utf8"

	"rsc.io/qr/coding"
)

// The QR reader reads clean codes as a program draws them: upright, dark
// on a light background, with a light border, not rotated, bent or
// damaged. It finds the code by its dark pixels, the module size by the
// top-left finder square, reads the format, and checks every error
// correction byte against the data. It corrects no error: a code whose
// check bytes do not match is refused.

var (
	// ErrNoQR is a picture where no QR code was found.
	ErrNoQR = errors.New("no QR code found")
	// ErrQRDamaged is a code whose check bytes do not match its data.
	ErrQRDamaged = errors.New("the QR code is damaged or not clean: its check bytes do not match")
	// ErrQRUnsupported is a code that uses a part the reader does not read.
	ErrQRUnsupported = errors.New("the QR code uses a mode this reader does not read")
)

// QR is a code ReadQR read.
type QR struct {
	Text    string
	Version int
	Level   string
	Mask    int
}

// ReadQR reads the one QR code of img.
func ReadQR(img image.Image) (QR, error) {
	m, err := sampleQR(img)
	if err != nil {
		return QR{}, err
	}
	return decodeQR(m)
}

// dark says whether the pixel at x, y is dark: its luminance on white is
// below one half.
func dark(img image.Image, x, y int) bool {
	p := nrgba(img, x, y)
	lum := (299*int(p.R) + 587*int(p.G) + 114*int(p.B)) / 1000
	lum = (lum*int(p.A) + 255*(255-int(p.A))) / 255
	return lum < 128
}

// sampleQR finds the code and reads its modules: m[y][x] is true for dark.
func sampleQR(img image.Image) ([][]bool, error) {
	b := img.Bounds()
	x0, y0, x1, y1 := b.Max.X, b.Max.Y, b.Min.X-1, b.Min.Y-1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if dark(img, x, y) {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	if x1 < x0 {
		return nil, fmt.Errorf("%w: the picture has no dark pixels", ErrNoQR)
	}
	// The top-left finder square starts at the corner: its top row is 7
	// modules of dark, as is its left column.
	run := 0
	for x := x0; x <= x1 && dark(img, x, y0); x++ {
		run++
	}
	col := 0
	for y := y0; y <= y1 && dark(img, x0, y); y++ {
		col++
	}
	w, h := x1-x0+1, y1-y0+1
	mod := float64(run) / 7
	if mod < 1 || math.Abs(float64(col-run)) > mod {
		return nil, fmt.Errorf("%w: no finder square in the top-left corner (an upright code on a light background is needed)", ErrNoQR)
	}
	n := int(math.Round(float64(w) / mod))
	if math.Abs(float64(w-h)) > mod || n < 21 || n > 177 || (n-17)%4 != 0 {
		return nil, fmt.Errorf("%w: the dark area is %dx%d pixels, not the square of a code", ErrNoQR, w, h)
	}
	mw, mh := float64(w)/float64(n), float64(h)/float64(n)
	m := make([][]bool, n)
	for y := range m {
		m[y] = make([]bool, n)
		for x := range m[y] {
			m[y][x] = dark(img, x0+int((float64(x)+0.5)*mw), y0+int((float64(y)+0.5)*mh))
		}
	}
	return m, nil
}

// formatBits is the 15 format bits as the code draws them, for level l and
// mask k (ISO/IEC 18004, 7.9): five bits, BCH check, and the fixed mask.
func formatBits(l coding.Level, k coding.Mask) uint32 {
	fb := uint32(l^1)<<13 | uint32(k)<<10
	rem := fb
	for i := 14; i >= 10; i-- {
		if rem&(1<<uint(i)) != 0 {
			rem ^= 0x537 << uint(i-10)
		}
	}
	return (fb | rem) ^ 0x5412
}

// readFormat reads the format bits from both copies and takes the level
// and mask whose bits are nearest, at most 3 bits away.
func readFormat(m [][]bool) (coding.Level, coding.Mask, error) {
	n := len(m)
	var a, b uint32
	for i := 0; i < 15; i++ {
		var y, x int
		switch {
		case i < 6:
			y, x = i, 8
		case i < 8:
			y, x = i+1, 8
		case i < 9:
			y, x = 8, 7
		default:
			y, x = 8, 14-i
		}
		if m[y][x] {
			a |= 1 << uint(i)
		}
		if i < 8 {
			y, x = 8, n-1-i
		} else {
			y, x = n-1-(14-i), 8
		}
		if m[y][x] {
			b |= 1 << uint(i)
		}
	}
	best, bl, bm := 16, coding.Level(0), coding.Mask(0)
	for l := coding.L; l <= coding.H; l++ {
		for k := coding.Mask(0); k < 8; k++ {
			f := formatBits(l, k)
			if d := min(bits.OnesCount32(f^a), bits.OnesCount32(f^b)); d < best {
				best, bl, bm = d, l, k
			}
		}
	}
	if best > 3 {
		return 0, 0, fmt.Errorf("%w: the format bits cannot be read", ErrNoQR)
	}
	return bl, bm, nil
}

// decodeQR reads the modules m of a code.
func decodeQR(m [][]bool) (QR, error) {
	n := len(m)
	v := coding.Version((n - 17) / 4)
	l, k, err := readFormat(m)
	if err != nil {
		return QR{}, err
	}
	p, err := coding.NewPlan(v, l, k)
	if err != nil {
		return QR{}, fmt.Errorf("%w: %v", ErrNoQR, err)
	}
	raw := make([]byte, p.DataBytes+p.CheckBytes)
	fixed, wrong := 0, 0
	for y, row := range p.Pixel {
		for x, pix := range row {
			switch pix.Role() {
			case coding.Position, coding.Alignment, coding.Timing:
				fixed++
				if m[y][x] != (pix&coding.Black != 0) {
					wrong++
				}
			case coding.Data, coding.Check:
				if m[y][x] != (pix&coding.Invert != 0) {
					o := pix.Offset()
					raw[o/8] |= 1 << (7 - o%8)
				}
			}
		}
	}
	if wrong*20 > fixed {
		return QR{}, fmt.Errorf("%w: the finder, timing and alignment patterns do not match a version %d code", ErrNoQR, v)
	}
	data := raw[:p.DataBytes]
	var check coding.Bits
	check.Append(data)
	check.AddCheckBytes(v, l)
	if !bytes.Equal(check.Bytes(), raw) {
		return QR{}, ErrQRDamaged
	}
	text, err := qrSegments(data, int(v))
	if err != nil {
		return QR{}, err
	}
	return QR{Text: text, Version: int(v), Level: l.String(), Mask: int(k)}, nil
}

// bitReader reads bits from the front of a byte slice.
type bitReader struct {
	b   []byte
	pos int
}

func (r *bitReader) left() int { return len(r.b)*8 - r.pos }

func (r *bitReader) read(n int) (int, bool) {
	if n > r.left() {
		return 0, false
	}
	v := 0
	for range n {
		v = v<<1 | int(r.b[r.pos/8]>>(7-r.pos%8)&1)
		r.pos++
	}
	return v, true
}

const qrAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:"

// qrSegments reads the data bytes of a version v code: numeric,
// alphanumeric and byte segments, and ECI headers, which it skips. Bytes
// that are not valid UTF-8 are read as ISO-8859-1, the standard's default.
func qrSegments(data []byte, v int) (string, error) {
	class := 0
	switch {
	case v >= 27:
		class = 2
	case v >= 10:
		class = 1
	}
	short := fmt.Errorf("%w: a segment is longer than the data", ErrQRDamaged)
	r := &bitReader{b: data}
	var out []byte
	for r.left() >= 4 {
		mode, _ := r.read(4)
		switch mode {
		case 0: // terminator
			return text(out), nil
		case 1: // numeric
			count, ok := r.read([3]int{10, 12, 14}[class])
			if !ok {
				return "", short
			}
			for count > 0 {
				digits, width := min(count, 3), [4]int{0, 4, 7, 10}[min(count, 3)]
				d, ok := r.read(width)
				if !ok || d >= int(math.Pow10(digits)) {
					return "", short
				}
				out = fmt.Appendf(out, "%0*d", digits, d)
				count -= digits
			}
		case 2: // alphanumeric
			count, ok := r.read([3]int{9, 11, 13}[class])
			if !ok {
				return "", short
			}
			for ; count >= 2; count -= 2 {
				d, ok := r.read(11)
				if !ok || d >= 45*45 {
					return "", short
				}
				out = append(out, qrAlphabet[d/45], qrAlphabet[d%45])
			}
			if count == 1 {
				d, ok := r.read(6)
				if !ok || d >= 45 {
					return "", short
				}
				out = append(out, qrAlphabet[d])
			}
		case 4: // byte
			count, ok := r.read([3]int{8, 16, 16}[class])
			if !ok || count*8 > r.left() {
				return "", short
			}
			for range count {
				c, _ := r.read(8)
				out = append(out, byte(c))
			}
		case 7: // ECI: an assignment number of 8, 16 or 24 bits
			first, ok := r.read(8)
			more := 0
			switch {
			case first&0x80 == 0:
			case first&0xc0 == 0x80:
				more = 8
			case first&0xe0 == 0xc0:
				more = 16
			default:
				ok = false
			}
			if _, ok2 := r.read(more); !ok || !ok2 {
				return "", short
			}
		default:
			return "", fmt.Errorf("%w (mode %d: kanji, structured append or FNC1)", ErrQRUnsupported, mode)
		}
	}
	return text(out), nil
}

// text is b as a string: as it is when it is UTF-8, else as ISO-8859-1.
func text(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var s strings.Builder
	for _, c := range b {
		s.WriteRune(rune(c))
	}
	return s.String()
}

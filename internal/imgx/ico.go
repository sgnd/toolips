package imgx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"slices"

	xdraw "golang.org/x/image/draw"
)

// MaxIconSize is the largest side of a picture in an ICO file.
const MaxIconSize = 256

// icoWork is the side a larger picture is scaled to first: four times the
// largest icon, enough for a sharp result.
const icoWork = 4 * MaxIconSize

// ErrIconSize is a size an ICO file cannot hold.
var ErrIconSize = errors.New("icon size")

// EncodeICO writes src as an ICO file with one picture of each size, each
// stored as PNG (read by Windows Vista and later and by every browser). A
// picture that is not square is fitted inside and centred on a clear
// background.
func EncodeICO(w io.Writer, src image.Image, sizes []int) error {
	sizes = slices.Clone(sizes)
	slices.Sort(sizes)
	sizes = slices.Compact(sizes)
	if len(sizes) == 0 {
		return fmt.Errorf("%w: give at least one size", ErrIconSize)
	}
	for _, s := range sizes {
		if s < 1 || s > MaxIconSize {
			return fmt.Errorf("%w: %d is outside 1 to %d", ErrIconSize, s, MaxIconSize)
		}
	}
	sb := src.Bounds()
	if side := max(sb.Dx(), sb.Dy()); side > icoWork {
		// One pass down to a working size, so each icon size does not read
		// every pixel of a large picture again.
		w, h := max(1, sb.Dx()*icoWork/side), max(1, sb.Dy()*icoWork/side)
		small := image.NewNRGBA(image.Rect(0, 0, w, h))
		xdraw.CatmullRom.Scale(small, small.Bounds(), src, sb, xdraw.Src, nil)
		src, sb = small, small.Bounds()
	}
	pngs := make([][]byte, len(sizes))
	for i, s := range sizes {
		w, h := s, s
		if sb.Dx() > sb.Dy() {
			h = max(1, int(math.Round(float64(s)*float64(sb.Dy())/float64(sb.Dx()))))
		} else if sb.Dy() > sb.Dx() {
			w = max(1, int(math.Round(float64(s)*float64(sb.Dx())/float64(sb.Dy()))))
		}
		dst := image.NewNRGBA(image.Rect(0, 0, s, s))
		x0, y0 := (s-w)/2, (s-h)/2
		xdraw.CatmullRom.Scale(dst, image.Rect(x0, y0, x0+w, y0+h), src, sb, xdraw.Src, nil)
		var buf bytes.Buffer
		if err := png.Encode(&buf, dst); err != nil {
			return err
		}
		pngs[i] = buf.Bytes()
	}
	head := make([]byte, 6+16*len(sizes))
	binary.LittleEndian.PutUint16(head[2:], 1) // type 1: icon
	binary.LittleEndian.PutUint16(head[4:], uint16(len(sizes)))
	offset := len(head)
	for i, s := range sizes {
		e := head[6+16*i:]
		e[0], e[1] = byte(s%256), byte(s%256)    // 0 stands for 256
		binary.LittleEndian.PutUint16(e[4:], 1)  // colour planes
		binary.LittleEndian.PutUint16(e[6:], 32) // bits per pixel
		binary.LittleEndian.PutUint32(e[8:], uint32(len(pngs[i])))
		binary.LittleEndian.PutUint32(e[12:], uint32(offset))
		offset += len(pngs[i])
	}
	if _, err := w.Write(head); err != nil {
		return err
	}
	for _, p := range pngs {
		if _, err := w.Write(p); err != nil {
			return err
		}
	}
	return nil
}

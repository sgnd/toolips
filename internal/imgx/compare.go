package imgx

import (
	"image"
	"image/color"
)

// Comparison is what Compare found between two pictures.
type Comparison struct {
	SameSize  bool
	Different int // pixels where one channel differs by more than the threshold
	MaxDelta  int // the largest difference of one channel, 0 to 255
	Diff      *image.NRGBA
}

// nrgba is the pixel at x, y in 8-bit non-premultiplied RGBA.
func nrgba(img image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
}

// Compare compares a and b pixel by pixel, in 8-bit RGBA without
// premultiplied alpha. A pixel differs when one of its four channels
// differs by more than threshold. Pictures of another size are not
// compared pixel by pixel. With diff it also draws the differing pixels in
// red over a pale copy of a.
func Compare(a, b image.Image, threshold int, diff bool) Comparison {
	ab, bb := a.Bounds(), b.Bounds()
	if ab.Dx() != bb.Dx() || ab.Dy() != bb.Dy() {
		return Comparison{}
	}
	c := Comparison{SameSize: true}
	if diff {
		c.Diff = image.NewNRGBA(image.Rect(0, 0, ab.Dx(), ab.Dy()))
	}
	for y := 0; y < ab.Dy(); y++ {
		for x := 0; x < ab.Dx(); x++ {
			pa, pb := nrgba(a, ab.Min.X+x, ab.Min.Y+y), nrgba(b, bb.Min.X+x, bb.Min.Y+y)
			d := max(absDiff(pa.R, pb.R), absDiff(pa.G, pb.G), absDiff(pa.B, pb.B), absDiff(pa.A, pb.A))
			c.MaxDelta = max(c.MaxDelta, d)
			if d > threshold {
				c.Different++
			}
			if c.Diff == nil {
				continue
			}
			if d > threshold {
				c.Diff.SetNRGBA(x, y, color.NRGBA{255, 0, 0, 255})
				continue
			}
			gray := (299*int(pa.R) + 587*int(pa.G) + 114*int(pa.B)) / 1000
			gray = gray * int(pa.A) / 255
			pale := uint8(255 - (255-gray)/4)
			c.Diff.SetNRGBA(x, y, color.NRGBA{pale, pale, pale, 255})
		}
	}
	return c
}

func absDiff(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

package imgx

import (
	"image"
	"math"
	"sort"
)

// Swatch is one colour of a palette and its share of the pixels counted.
type Swatch struct {
	R, G, B uint8
	Share   float64
}

// paletteSample is about the most pixels Palette looks at; a larger
// picture is read at a step, so a 100 megapixel photo takes about as long
// as a 4 megapixel one.
const paletteSample = 4_000_000

// Palette is the n colours that cover the most pixels of img. Each pixel
// is put in one of 4096 boxes (16 steps of red, green and blue); a box's
// colour is the average of its pixels. Pixels with alpha below one half
// are not counted. Ties go to the box with the lower number, so the result
// is the same on every run.
func Palette(img image.Image, n int) (swatches []Swatch, counted int) {
	b := img.Bounds()
	step := 1
	if px := b.Dx() * b.Dy(); px > paletteSample {
		step = int(math.Ceil(math.Sqrt(float64(px) / paletteSample)))
	}
	type box struct{ n, r, g, b int }
	var boxes [4096]box
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			p := nrgba(img, x, y)
			if p.A < 128 {
				continue
			}
			i := int(p.R>>4)<<8 | int(p.G>>4)<<4 | int(p.B>>4)
			boxes[i].n++
			boxes[i].r += int(p.R)
			boxes[i].g += int(p.G)
			boxes[i].b += int(p.B)
			counted++
		}
	}
	idx := make([]int, 0, len(boxes))
	for i := range boxes {
		if boxes[i].n > 0 {
			idx = append(idx, i)
		}
	}
	sort.SliceStable(idx, func(x, y int) bool { return boxes[idx[x]].n > boxes[idx[y]].n })
	swatches = []Swatch{}
	for _, i := range idx[:min(n, len(idx))] {
		bx := boxes[i]
		swatches = append(swatches, Swatch{
			R: uint8((bx.r + bx.n/2) / bx.n), G: uint8((bx.g + bx.n/2) / bx.n), B: uint8((bx.b + bx.n/2) / bx.n),
			Share: float64(bx.n) / float64(counted),
		})
	}
	return swatches, counted
}

package imgx_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"golang.org/x/image/draw"
	"rsc.io/qr"
	"rsc.io/qr/coding"

	"github.com/sgnd/toolips/internal/imgx"
)

// drawCode draws a code as image qr create does: black modules on white,
// with a 4-module border, scale pixels a module.
func drawCode(black func(x, y int) bool, size, scale int) *image.Gray {
	n := (size + 8) * scale
	img := image.NewGray(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			mx, my := x/scale-4, y/scale-4
			v := uint8(255)
			if black(mx, my) {
				v = 0
			}
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	return img
}

func TestReadQRRoundTrip(t *testing.T) {
	cases := []struct {
		text  string
		level qr.Level
		scale int
	}{
		{"HELLO", qr.L, 1},
		{"0123456789012345", qr.H, 3},
		{"https://toolips.efolusi.com/docs?a=1&b=2", qr.M, 4},
		{"WIFI:T:WPA;S:home;P:secret;;", qr.Q, 2},
		{"héllo wörld, 日本", qr.M, 5},
		{strings.Repeat("toolips ", 120), qr.L, 1}, // version 20 and up: 16-bit byte counts
	}
	for _, c := range cases {
		code, err := qr.Encode(c.text, c.level)
		if err != nil {
			t.Fatal(err)
		}
		img := drawCode(code.Black, code.Size, c.scale)
		got, err := imgx.ReadQR(img)
		if err != nil {
			t.Fatalf("%.20q: %v", c.text, err)
		}
		if got.Text != c.text {
			t.Errorf("read %.30q, want %.30q", got.Text, c.text)
		}
		if got.Level != "LMQH"[c.level:c.level+1] || got.Version != (code.Size-17)/4 {
			t.Errorf("%.20q: level %s version %d, want %v and %d", c.text, got.Level, got.Version, c.level, (code.Size-17)/4)
		}
	}
}

// Other generators pick any of the eight masks; rsc.io/qr always takes 0.
func TestReadQREveryMask(t *testing.T) {
	for m := coding.Mask(0); m < 8; m++ {
		p, err := coding.NewPlan(7, coding.Q, m) // version 7 has version bits
		if err != nil {
			t.Fatal(err)
		}
		c, err := p.Encode(coding.Alpha("MASK TEST "), coding.Num("12345"), coding.String("mixed"))
		if err != nil {
			t.Fatal(err)
		}
		got, err := imgx.ReadQR(drawCode(c.Black, c.Size, 2))
		if err != nil {
			t.Fatalf("mask %d: %v", m, err)
		}
		if got.Text != "MASK TEST 12345mixed" || got.Mask != int(m) {
			t.Errorf("mask %d: read %q with mask %d", m, got.Text, got.Mask)
		}
	}
}

// A picture scaled by a factor that is not whole still reads.
func TestReadQRScaledPicture(t *testing.T) {
	code, _ := qr.Encode("scaled", qr.M)
	src := drawCode(code.Black, code.Size, 4)
	n := src.Bounds().Dx() * 7 / 4
	dst := image.NewRGBA(image.Rect(0, 0, n, n))
	draw.NearestNeighbor.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	got, err := imgx.ReadQR(dst)
	if err != nil || got.Text != "scaled" {
		t.Fatalf("read %q, %v", got.Text, err)
	}
}

func TestReadQRRefuses(t *testing.T) {
	code, _ := qr.Encode("damage me", qr.L)
	damaged := drawCode(func(x, y int) bool {
		if x == code.Size-3 && y == code.Size-3 { // one data module flipped
			return !code.Black(x, y)
		}
		return code.Black(x, y)
	}, code.Size, 2)
	blank := image.NewGray(image.Rect(0, 0, 50, 50))
	for i := range blank.Pix {
		blank.Pix[i] = 255
	}
	square := image.NewGray(image.Rect(0, 0, 50, 50)) // all dark: no finder square
	// The code turned a quarter: the finder squares are in other corners.
	turned := drawCode(func(x, y int) bool { return code.Black(y, code.Size-1-x) }, code.Size, 2)
	cases := []struct {
		name string
		img  image.Image
		want error
	}{
		{"one module flipped", damaged, imgx.ErrQRDamaged},
		{"white picture", blank, imgx.ErrNoQR},
		{"black picture", square, imgx.ErrNoQR},
		{"turned", turned, imgx.ErrNoQR},
	}
	for _, c := range cases {
		if _, err := imgx.ReadQR(c.img); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

func FuzzReadQR(f *testing.F) {
	code, _ := qr.Encode("fuzz", qr.M)
	var b bytes.Buffer
	_ = png.Encode(&b, drawCode(code.Black, code.Size, 1))
	f.Add(b.Bytes())
	f.Fuzz(func(t *testing.T, data []byte) {
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width*cfg.Height > 1<<16 {
			return
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return
		}
		_, _ = imgx.ReadQR(img) // must not panic
	})
}

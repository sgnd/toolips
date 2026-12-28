package imgx

import (
	"errors"
	"testing"
)

func TestQRSegments(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		v    int
		want string
		err  error
	}{
		// mode 0001 numeric, count 3 (10 bits), 123 in 10 bits, terminator
		{"numeric", []byte{0b00010000, 0b00001100, 0b01111011, 0b00000000}, 1, "123", nil},
		// mode 0100 byte, count 1, 'A'
		{"byte", []byte{0b01000000, 0b00010100, 0b00010000}, 1, "A", nil},
		// ECI 0111 with designator 26 (UTF-8), then byte mode 'A'
		{"eci", []byte{0b01110001, 0b10100100, 0b00000001, 0b01000001, 0b00000000}, 1, "A", nil},
		// byte 0xE9 alone is not UTF-8: read as ISO-8859-1
		{"latin-1", []byte{0b01000000, 0b00011110, 0b10010000}, 1, "é", nil},
		// mode 1000 kanji
		{"kanji", []byte{0b10000000}, 1, "", ErrQRUnsupported},
		// byte mode that claims 255 bytes
		{"too long", []byte{0b01001111, 0b11110000}, 1, "", ErrQRDamaged},
		// numeric 999 is fine, 1000 cannot be 3 digits
		{"bad digits", []byte{0b00010000, 0b00001111, 0b11111000}, 1, "", ErrQRDamaged},
	}
	for _, c := range cases {
		got, err := qrSegments(c.data, c.v)
		if !errors.Is(err, c.err) || got != c.want {
			t.Errorf("%s: %q, %v; want %q, %v", c.name, got, err, c.want, c.err)
		}
	}
}

func FuzzQRSegments(f *testing.F) {
	f.Add([]byte{0b00010000, 0b00001100, 0b01111011, 0}, 1)
	f.Add([]byte{0b01000000, 0b00010100, 0b00010000}, 30)
	f.Add([]byte{0b01110001, 0b10100100, 0b00000001, 0b01000001, 0}, 12)
	f.Fuzz(func(t *testing.T, data []byte, v int) {
		if v < 1 || v > 40 || len(data) > 4096 {
			return
		}
		s, err := qrSegments(data, v)
		if err == nil && len(s) > 4*len(data) {
			t.Fatalf("%d bytes of text from %d bytes of data", len(s), len(data))
		}
	})
}

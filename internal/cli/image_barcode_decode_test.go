package cli

import (
	"fmt"
	"image"
	"strings"
)

// The decoders in this file are the test's own reading of the two
// symbologies, from their standards (ISO/IEC 15417 for Code 128, ISO/IEC
// 15420 for EAN-13), so the barcode module is checked from outside.

// code128Widths are the bar and space widths of the 107 Code 128 symbols,
// in modules, from the standard's table; 106 is the stop symbol.
var code128Widths = []string{
	"212222", "222122", "222221", "121223", "121322", "131222", "122213", "122312", "132212", "221213",
	"221312", "231212", "112232", "122132", "122231", "113222", "123122", "123221", "223211", "221132",
	"221231", "213212", "223112", "312131", "311222", "321122", "321221", "312212", "322112", "322211",
	"212123", "212321", "232121", "111323", "131123", "131321", "112313", "132113", "132311", "211313",
	"231113", "231311", "112133", "112331", "132131", "113123", "113321", "133121", "313121", "211331",
	"231131", "213113", "213311", "213131", "311123", "311321", "331121", "312113", "312311", "332111",
	"314111", "221411", "431111", "111224", "111422", "121124", "121421", "141122", "141221", "112214",
	"112412", "122114", "122411", "142112", "142211", "241211", "221114", "413111", "241112", "134111",
	"111242", "121142", "121241", "114212", "124112", "124211", "411212", "421112", "421211", "212141",
	"214121", "412121", "111143", "111341", "131141", "114113", "114311", "411113", "411311", "113141",
	"114131", "311141", "411131", "211412", "211214", "211232", "2331112",
}

// runs is the widths of the bars and spaces of the middle row of img, from
// the first dark pixel to the last, in modules of scale pixels.
func runs(img image.Image, scale int) []int {
	b := img.Bounds()
	y := b.Min.Y + b.Dy()/2
	dark := func(x int) bool { r, _, _, _ := img.At(x, y).RGBA(); return r < 0x8000 }
	x0, x1 := b.Min.X, b.Max.X-1
	for x0 <= x1 && !dark(x0) {
		x0++
	}
	for x1 >= x0 && !dark(x1) {
		x1--
	}
	var out []int
	for x := x0; x <= x1; {
		d, n := dark(x), 0
		for x <= x1 && dark(x) == d {
			x++
			n++
		}
		out = append(out, n/scale)
	}
	return out
}

func widths(r []int) string {
	var b strings.Builder
	for _, w := range r {
		b.WriteByte(byte('0' + w))
	}
	return b.String()
}

// decodeCode128 reads the symbols, checks the check symbol and turns the
// values into text through code sets A, B and C.
func decodeCode128(img image.Image, scale int) (string, error) {
	r := runs(img, scale)
	if len(r) < 6*3+7 || (len(r)-7)%6 != 0 {
		return "", fmt.Errorf("%d bars and spaces", len(r))
	}
	var vals []int
	for i := 0; i < len(r)-7; i += 6 {
		w := widths(r[i : i+6])
		v := -1
		for j, p := range code128Widths[:106] {
			if p == w {
				v = j
			}
		}
		if v < 0 {
			return "", fmt.Errorf("unknown symbol %s", w)
		}
		vals = append(vals, v)
	}
	if widths(r[len(r)-7:]) != code128Widths[106] {
		return "", fmt.Errorf("no stop symbol")
	}
	sum := vals[0]
	for i, v := range vals[1 : len(vals)-1] {
		sum += (i + 1) * v
	}
	if sum%103 != vals[len(vals)-1] {
		return "", fmt.Errorf("check symbol %d, want %d", vals[len(vals)-1], sum%103)
	}
	set := map[int]byte{103: 'A', 104: 'B', 105: 'C'}[vals[0]]
	if set == 0 {
		return "", fmt.Errorf("start symbol %d", vals[0])
	}
	var out strings.Builder
	for _, v := range vals[1 : len(vals)-1] {
		switch {
		case v == 99 && set != 'C':
			set = 'C'
		case v == 100 && set != 'B':
			set = 'B'
		case v == 101 && set != 'A':
			set = 'A'
		case set == 'C':
			fmt.Fprintf(&out, "%02d", v)
		case set == 'B' && v < 96:
			out.WriteByte(byte(v + 32))
		case set == 'A' && v < 64:
			out.WriteByte(byte(v + 32))
		case set == 'A' && v < 96:
			out.WriteByte(byte(v - 64))
		default:
			return "", fmt.Errorf("value %d in set %c", v, set)
		}
	}
	return out.String(), nil
}

// The EAN-13 digit patterns, as widths: L (odd parity), G (even) and R.
var (
	eanL      = []string{"3211", "2221", "2122", "1411", "1132", "1231", "1114", "1312", "1213", "3112"}
	eanG      = []string{"1123", "1222", "2212", "1141", "2311", "1321", "4111", "2131", "3121", "2113"}
	eanParity = []string{"LLLLLL", "LLGLGG", "LLGGLG", "LLGGGL", "LGLLGG", "LGGLLG", "LGGGLL", "LGLGLG", "LGLGGL", "LGGLGL"}
)

// decodeEAN13 reads the 13 digits and checks the check digit.
func decodeEAN13(img image.Image, scale int) (string, error) {
	r := runs(img, scale)
	if len(r) != 3+24+5+24+3 {
		return "", fmt.Errorf("%d bars and spaces", len(r))
	}
	if widths(r[:3]) != "111" || widths(r[27:32]) != "11111" || widths(r[56:]) != "111" {
		return "", fmt.Errorf("guard bars missing")
	}
	var digits, parity strings.Builder
	find := func(w string, tables ...[]string) (int, int) {
		for t, tab := range tables {
			for d, p := range tab {
				if p == w {
					return d, t
				}
			}
		}
		return -1, -1
	}
	for i := 0; i < 6; i++ {
		d, t := find(widths(r[3+4*i:7+4*i]), eanL, eanG)
		if d < 0 {
			return "", fmt.Errorf("left digit %d unreadable", i)
		}
		digits.WriteByte(byte('0' + d))
		parity.WriteByte("LG"[t])
	}
	for i := 0; i < 6; i++ {
		d, _ := find(widths(r[32+4*i:36+4*i]), eanL) // R is L with bars and spaces swapped: same widths
		if d < 0 {
			return "", fmt.Errorf("right digit %d unreadable", i)
		}
		digits.WriteByte(byte('0' + d))
	}
	first := -1
	for d, p := range eanParity {
		if p == parity.String() {
			first = d
		}
	}
	if first < 0 {
		return "", fmt.Errorf("parity %s", parity.String())
	}
	code := fmt.Sprintf("%d%s", first, digits.String())
	sum := 0
	for i, c := range code[:12] {
		w := 1
		if i%2 == 1 {
			w = 3
		}
		sum += w * int(c-'0')
	}
	if (10-sum%10)%10 != int(code[12]-'0') {
		return "", fmt.Errorf("check digit of %s", code)
	}
	return code, nil
}

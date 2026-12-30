package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pixelHash is the SHA-256 of a picture's size and 8-bit RGBA pixels, so a
// golden picture is compared by its pixels, not by the bytes of its PNG.
func pixelHash(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	b := img.Bounds()
	_ = binary.Write(h, binary.BigEndian, [2]int32{int32(b.Dx()), int32(b.Dy())})
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			h.Write([]byte{c.R, c.G, c.B, c.A})
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func readPNG(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// hugePNG is a one-pixel PNG whose header claims 20000x20000 pixels.
func hugePNG(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	binary.BigEndian.PutUint32(b[16:], 20000)
	binary.BigEndian.PutUint32(b[20:], 20000)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func savePicture(t *testing.T, path string, img image.Image) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustOK(t *testing.T, args ...string) map[string]any {
	t.Helper()
	code, env := runFailure(t, append(args, "-o", "json"))
	if code != 0 {
		t.Fatalf("%v: exit %d: %v", args, code, env)
	}
	return dataOf(env)
}

func TestImageCompare(t *testing.T) {
	dir := t.TempDir()
	a, b, small := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png"), filepath.Join(dir, "s.png")
	pa := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	for i := range pa.Pix {
		pa.Pix[i] = 200
	}
	pb := image.NewNRGBA(pa.Rect)
	copy(pb.Pix, pa.Pix)
	pb.SetNRGBA(2, 3, color.NRGBA{200, 190, 200, 200}) // a difference of 10
	pb.SetNRGBA(7, 7, color.NRGBA{0, 200, 200, 200})   // a difference of 200
	savePicture(t, a, pa)
	savePicture(t, b, pb)
	writePNG(t, small, 4, 4)

	d := mustOK(t, "image", "compare", a, a)
	if d["same"] != true || d["different_pixels"] != 0.0 {
		t.Errorf("a picture and itself: %v", d)
	}
	d = mustOK(t, "image", "compare", a, b)
	if d["same"] != false || d["different_pixels"] != 2.0 || d["max_difference"] != 200.0 || d["different_percent"] != 2.0 {
		t.Errorf("two pixels changed: %v", d)
	}
	d = mustOK(t, "image", "compare", a, b, "--threshold", "10")
	if d["different_pixels"] != 1.0 {
		t.Errorf("--threshold 10 counts a difference of 10 as the same: %v", d)
	}
	d = mustOK(t, "image", "compare", a, small)
	if d["same_size"] != false || d["same"] != false || d["size_b"] != "4x4" {
		t.Errorf("other sizes: %v", d)
	}
	diff := filepath.Join(dir, "diff.png")
	d = mustOK(t, "image", "compare", a, b, "--to", diff)
	if d["diff"] != diff {
		t.Errorf("diff not named: %v", d)
	}
	img := readPNG(t, diff)
	if c := color.NRGBAModel.Convert(img.At(7, 7)).(color.NRGBA); c != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("a differing pixel is %v, want red", c)
	}
	if got, want := pixelHash(t, diff), "524509f4a42d2e5b"; got != want {
		t.Errorf("diff picture hash %s, want %s", got, want)
	}
}

func TestImageExtrasErrors(t *testing.T) {
	dir := t.TempDir()
	ok, huge, csvFile := filepath.Join(dir, "ok.png"), filepath.Join(dir, "huge.png"), filepath.Join(dir, "d.csv")
	writePNG(t, ok, 30, 30)
	hugePNG(t, huge)
	if err := os.WriteFile(csvFile, []byte("a,1\nb,-2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		args []string
		code string
		exit int
		msg  string
	}{
		// The 100 megapixel limit holds for every command that reads a picture.
		{[]string{"image", "compare", ok, huge}, "IMAGE_INVALID", 2, "megapixel"},
		{[]string{"image", "qr", "read", huge}, "IMAGE_INVALID", 2, "megapixel"},
		{[]string{"image", "icon", "create", huge, "--to", filepath.Join(dir, "h.ico")}, "IMAGE_INVALID", 2, "megapixel"},
		{[]string{"image", "color", "extract", huge}, "IMAGE_INVALID", 2, "megapixel"},
		{[]string{"image", "compare", ok, filepath.Join(dir, "none.png")}, "INPUT_NOT_FOUND", 3, ""},
		{[]string{"image", "compare", ok, ok, "--threshold", "255"}, "USAGE", 2, "threshold"},
		{[]string{"image", "qr", "read", ok}, "IMAGE_INVALID", 2, "no QR code"},
		{[]string{"image", "barcode", "create", "x", "--kind", "upc"}, "USAGE", 2, "code128 or ean13"},
		{[]string{"image", "barcode", "create", "12345", "--kind", "ean13"}, "USAGE", 2, "12 digits"},
		{[]string{"image", "barcode", "create", "4006381333932", "--kind", "ean13"}, "USAGE", 2, "check digit"},
		{[]string{"image", "barcode", "create", "héllo"}, "USAGE", 2, "printable ASCII"},
		{[]string{"image", "barcode", "create", strings.Repeat("A", 81)}, "USAGE", 2, "1 to 80"},
		{[]string{"image", "barcode", "create", strings.Repeat("A", 80), "--scale", "100"}, "USAGE", 2, "8192"},
		{[]string{"image", "barcode", "create", "x", "--height", "0"}, "USAGE", 2, "--height"},
		{[]string{"image", "icon", "create", ok, "--sizes", "16,300"}, "USAGE", 2, "--sizes"},
		{[]string{"image", "chart", "create", csvFile, "--kind", "pie", "--to", filepath.Join(dir, "p.svg")}, "CSV_INVALID", 2, "negative"},
		{[]string{"image", "chart", "create", csvFile, "--to", filepath.Join(dir, "c.gif")}, "USAGE", 2, ".svg or .png"},
		{[]string{"image", "chart", "create", csvFile, "--width", "50"}, "USAGE", 2, "--width"},
		{[]string{"image", "chart", "create", csvFile, "--kind", "area"}, "USAGE", 2, "--kind"},
		{[]string{"image", "chart", "create", ok, "--to", filepath.Join(dir, "x.svg")}, "CSV_INVALID", 2, ""},
		{[]string{"image", "color", "convert", "#12345"}, "USAGE", 2, "hex"},
		{[]string{"image", "color", "convert", "rgb(300, 0, 0)"}, "USAGE", 2, "outside"},
		{[]string{"image", "color", "extract", ok, "--colors", "33"}, "USAGE", 2, "--colors"},
	}
	for _, c := range cases {
		code, env := runFailure(t, append(c.args, "-o", "json"))
		e := errOf(env)
		if code != c.exit || e["code"] != c.code || !strings.Contains(e["message"].(string), c.msg) {
			t.Errorf("%v: exit %d, %v; want %d %s with %q", c.args, code, e, c.exit, c.code, c.msg)
		}
	}
}

func TestQRCreateThenRead(t *testing.T) {
	dir := t.TempDir()
	for i, text := range []string{"https://toolips.efolusi.com", "0123456789", "WIFI:T:WPA;S:home;P:secret;;", "ünïcode ✓"} {
		for _, level := range []string{"L", "H"} {
			p := filepath.Join(dir, level+string(rune('a'+i))+".png")
			mustOK(t, "image", "qr", "create", text, "--level", level, "--scale", "3", "--to", p)
			d := mustOK(t, "image", "qr", "read", p)
			if d["text"] != text || d["level"] != level {
				t.Errorf("read %v, want %q at level %s", d, text, level)
			}
		}
	}
}

func TestBarcodeCreateThenDecode(t *testing.T) {
	dir := t.TempDir()
	cases := []struct{ text, kind, want, hash string }{
		{"Toolips-2026", "code128", "Toolips-2026", "bfb4a3c059409d70"},
		{"123456789012", "code128", "123456789012", ""}, // digits take code set C
		{"AB 12 cd!", "code128", "AB 12 cd!", ""},
		{"590123412345", "ean13", "5901234123457", "aa1677d87480e656"}, // check digit 7 added
		{"4006381333931", "ean13", "4006381333931", ""},
	}
	for i, c := range cases {
		p := filepath.Join(dir, string(rune('a'+i))+".png")
		mustOK(t, "image", "barcode", "create", c.text, "--kind", c.kind, "--scale", "3", "--height", "40", "--to", p)
		img := readPNG(t, p)
		var got string
		var err error
		if c.kind == "ean13" {
			got, err = decodeEAN13(img, 3)
		} else {
			got, err = decodeCode128(img, 3)
		}
		if err != nil || got != c.want {
			t.Errorf("%s %q: decoded %q, %v", c.kind, c.text, got, err)
		}
		if img.Bounds().Dy() != 40 {
			t.Errorf("%q: height %d, want 40", c.text, img.Bounds().Dy())
		}
		if c.hash != "" {
			if h := pixelHash(t, p); h != c.hash {
				t.Errorf("%q: pixel hash %s, want %s", c.text, h, c.hash)
			}
		}
	}
}

// readICO reads the directory of an ICO file and decodes each PNG in it.
func readICO(t *testing.T, path string) map[int]image.Image {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 6 || binary.LittleEndian.Uint16(b[2:]) != 1 {
		t.Fatalf("not an icon file")
	}
	n := int(binary.LittleEndian.Uint16(b[4:]))
	out := map[int]image.Image{}
	for i := 0; i < n; i++ {
		e := b[6+16*i:]
		side := int(e[0])
		if side == 0 {
			side = 256
		}
		size, off := binary.LittleEndian.Uint32(e[8:]), binary.LittleEndian.Uint32(e[12:])
		img, err := png.Decode(bytes.NewReader(b[off : off+size]))
		if err != nil {
			t.Fatalf("picture %d: %v", i, err)
		}
		if img.Bounds().Dx() != side || img.Bounds().Dy() != side {
			t.Errorf("entry says %d, picture is %v", side, img.Bounds())
		}
		out[side] = img
	}
	return out
}

func TestIconCreate(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "logo.png")
	wide := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for i := range wide.Pix {
		wide.Pix[i] = 255
	}
	savePicture(t, src, wide)
	d := mustOK(t, "image", "icon", "create", src)
	ico := filepath.Join(dir, "logo.ico")
	if files := d["files"].([]any); len(files) != 1 || files[0] != ico {
		t.Fatalf("default output: %v", d)
	}
	icons := readICO(t, ico)
	for _, s := range []int{16, 32, 48, 64, 128, 256} {
		if icons[s] == nil {
			t.Errorf("no %d pixel picture", s)
		}
	}
	// A wide picture is centred: the top rows of the square are clear.
	if _, _, _, a := icons[32].At(16, 0).RGBA(); a != 0 {
		t.Error("the top row of a wide picture is not clear")
	}
	if _, _, _, a := icons[32].At(16, 16).RGBA(); a == 0 {
		t.Error("the middle of a wide picture is clear")
	}
	// A picture over 1024 pixels is first scaled down once; it still fills
	// the icon and keeps its colour.
	big := filepath.Join(dir, "big.png")
	writePNG(t, big, 1500, 1500)
	mustOK(t, "image", "icon", "create", big, "--sizes", "16", "--to", filepath.Join(dir, "big.ico"))
	if c := color.NRGBAModel.Convert(readICO(t, filepath.Join(dir, "big.ico"))[16].At(8, 8)).(color.NRGBA); c != (color.NRGBA{10, 20, 30, 255}) {
		t.Errorf("a large picture's icon is %v, want its colour", c)
	}
	mustOK(t, "image", "icon", "create", src, "--sizes", "48,16,16", "--to", filepath.Join(dir, "two.ico"))
	if icons := readICO(t, filepath.Join(dir, "two.ico")); len(icons) != 2 {
		t.Errorf("--sizes 48,16,16 gave %d pictures, want 2", len(icons))
	}
}

func TestChartCreate(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "sales.csv")
	if err := os.WriteFile(data, []byte("month,sales\nJan,10\nFeb,25\nMar,<15>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _ := runFailure(t, []string{"image", "chart", "create", data, "--to", filepath.Join(dir, "x.svg"), "-o", "json"}); code != 2 {
		t.Errorf("a value that is not a number: exit %d, want 2", code)
	}
	if err := os.WriteFile(data, []byte("month,sales\nJan,10\nFeb,25\n<Mar&>,15\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svg := filepath.Join(dir, "sales.svg")
	mustOK(t, "image", "chart", "create", data, "--title", "Sales <2026>", "--to", svg)
	b, err := os.ReadFile(svg)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.HasPrefix(s, "<svg ") || strings.Count(s, "<polygon") < 4 || !strings.Contains(s, "&lt;Mar&amp;&gt;") || !strings.Contains(s, "Sales &lt;2026&gt;") {
		t.Errorf("SVG lacks bars or escaped text:\n%s", s)
	}
	for _, kind := range []struct{ name, hash string }{{"bar", "e663e0f323625382"}, {"line", "4662c83b84966baf"}, {"pie", "664ec1b453a7ffa6"}} {
		p := filepath.Join(dir, kind.name+".png")
		mustOK(t, "image", "chart", "create", data, "--kind", kind.name, "--width", "320", "--height", "200", "--to", p)
		if h := pixelHash(t, p); h != kind.hash {
			t.Errorf("%s chart: pixel hash %s, want %s", kind.name, h, kind.hash)
		}
	}
}

func TestColorConvertTable(t *testing.T) {
	// The expected values are worked out by hand from the formulas of CSS
	// Color 4 (hex, rgb, hsl) and the plain CMYK formula.
	cases := []struct{ in, hex, rgb, hsl, cmyk string }{
		{"#ff8800", "#ff8800", "rgb(255, 136, 0)", "hsl(32, 100%, 50%)", "cmyk(0%, 47%, 100%, 0%)"},
		{"f80", "#ff8800", "rgb(255, 136, 0)", "hsl(32, 100%, 50%)", "cmyk(0%, 47%, 100%, 0%)"},
		{"rgb(51, 102, 153)", "#336699", "rgb(51, 102, 153)", "hsl(210, 50%, 40%)", "cmyk(67%, 33%, 0%, 40%)"},
		{"hsl(120, 100%, 25%)", "#008000", "rgb(0, 128, 0)", "hsl(120, 100%, 25%)", "cmyk(100%, 0%, 100%, 50%)"},
		{"cmyk(0%, 0%, 0%, 100%)", "#000000", "rgb(0, 0, 0)", "hsl(0, 0%, 0%)", "cmyk(0%, 0%, 0%, 100%)"},
		{"cmyk(0, 0, 0, 0)", "#ffffff", "rgb(255, 255, 255)", "hsl(0, 0%, 100%)", "cmyk(0%, 0%, 0%, 0%)"},
		{"RGB(100%, 0%, 0%)", "#ff0000", "rgb(255, 0, 0)", "hsl(0, 100%, 50%)", "cmyk(0%, 100%, 100%, 0%)"},
		{"hsl(-120deg 100% 50%)", "#0000ff", "rgb(0, 0, 255)", "hsl(240, 100%, 50%)", "cmyk(100%, 100%, 0%, 0%)"},
		{"#ff000080", "#ff000080", "rgba(255, 0, 0, 0.502)", "hsla(0, 100%, 50%, 0.502)", "cmyk(0%, 100%, 100%, 0%)"},
		{"rgba(0, 0, 255, 0.5)", "#0000ff80", "rgba(0, 0, 255, 0.5)", "hsla(240, 100%, 50%, 0.5)", "cmyk(100%, 100%, 0%, 0%)"},
	}
	for _, c := range cases {
		d := mustOK(t, "image", "color", "convert", c.in)
		css := d["css"].(map[string]any)
		if d["hex"] != c.hex || css["rgb"] != c.rgb || css["hsl"] != c.hsl || d["cmyk_text"] != c.cmyk {
			t.Errorf("%s: %v %v %v %v; want %s %s %s %s", c.in, d["hex"], css["rgb"], css["hsl"], d["cmyk_text"], c.hex, c.rgb, c.hsl, c.cmyk)
		}
	}
}

func TestColorExtract(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "flag.png")
	img := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			switch {
			case y < 7:
				img.SetNRGBA(x, y, color.NRGBA{0xcc, 0x00, 0x00, 0xff}) // 70 red
			case x < 8:
				img.SetNRGBA(x, y, color.NRGBA{0xff, 0xff, 0xff, 0xff}) // 24 white
			default:
				img.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 0}) // 6 clear, not counted
			}
		}
	}
	savePicture(t, p, img)
	d := mustOK(t, "image", "color", "extract", p)
	cs := d["colors"].([]any)
	if len(cs) != 2 || d["pixels_counted"] != 94.0 {
		t.Fatalf("colours %v, counted %v", cs, d["pixels_counted"])
	}
	first, second := cs[0].(map[string]any), cs[1].(map[string]any)
	if first["hex"] != "#cc0000" || first["share"] != 74.5 || second["hex"] != "#ffffff" || second["share"] != 25.5 {
		t.Errorf("colours %v", cs)
	}
	if d := mustOK(t, "image", "color", "extract", p, "--colors", "1"); len(d["colors"].([]any)) != 1 {
		t.Errorf("--colors 1: %v", d)
	}
}

// A few different pixels in a large picture are not "0%" in the text: the
// share rounds to two decimals, so a share under 0.01% says so.
func TestImageCompareTextSmallShare(t *testing.T) {
	d := imageCompareOut{SameSize: true, Pixels: 120000, DifferentPixels: 2, DifferentPercent: 0, MaxDifference: 9}
	if got := d.Text(); strings.Contains(got, "(0%)") || !strings.Contains(got, "less than 0.01%") {
		t.Errorf("text %q; want less than 0.01%%", got)
	}
}

package imgx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var soi = []byte{0xFF, 0xD8}

// jpegOf joins the start of image marker and the given parts.
func jpegOf(parts ...[]byte) []byte {
	return slices.Concat(append([][]byte{soi}, parts...)...)
}

// segment is a JPEG segment whose length field is n, followed by body.
func segment(marker byte, n int, body []byte) []byte {
	s := []byte{0xFF, marker, byte(n >> 8), byte(n)}
	return append(s, body...)
}

// scan is the smallest start of scan; picture data follows it.
var scan = []byte{0xFF, 0xDA, 0, 2}

// eoi is the end of image marker.
var eoi = []byte{0xFF, 0xD9}

// exifGPS is an APP1 EXIF segment that holds a stand-in for location data.
var exifGPS = segment(0xE1, 18, []byte("Exif\x00\x00GPS-SECRET"))

// secondPicture is a picture followed by a second one with its own EXIF, as
// phones write them (a gain map, a depth map, a motion photo).
var secondPicture = jpegOf(scan, []byte{1}, eoi, jpegOf(exifGPS, scan, []byte{2}, eoi))

// metadataBetweenScans has EXIF, a comment and IPTC after its first scan, as
// a progressive picture may.
var metadataBetweenScans = jpegOf(scan, []byte{1}, exifGPS, segment(0xFE, 3, []byte{'c'}), segment(0xED, 2, nil), segment(0xC4, 3, []byte{9}), scan, []byte{2}, eoi)

// The JPEG parser refuses what is broken with an error, and passes what is
// whole without a change of its bytes.
func TestStripJPEGEdges(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      []byte
		want    []byte // nil: the input itself
		wantErr string
		removed []string
	}{
		{name: "start of image only", in: jpegOf(), wantErr: "no picture data"},
		{name: "a marker cut after its first byte", in: jpegOf([]byte{0xFF}), wantErr: "no picture data"},
		{name: "a length cut after its first byte", in: jpegOf([]byte{0xFF, 0xE0, 0}), wantErr: "no picture data"},
		{name: "no marker where one is due", in: jpegOf([]byte{0, 0, 0, 0}, scan), wantErr: "marker expected"},
		{name: "segment length zero", in: jpegOf(segment(0xE0, 0, nil), scan), wantErr: "bad segment length"},
		{name: "segment length one", in: jpegOf(segment(0xE0, 1, nil), scan), wantErr: "bad segment length"},
		{name: "segment length past the end", in: jpegOf(segment(0xE0, 16, []byte{1, 2})), wantErr: "bad segment length"},
		{name: "segment length far past the end", in: jpegOf(segment(0xE0, 0xFFFF, []byte{1, 2}), scan), wantErr: "bad segment length"},
		{name: "segment that ends at the end of the file", in: jpegOf(segment(0xE0, 4, []byte{1, 2})), wantErr: "no picture data"},
		{name: "smallest picture", in: jpegOf(scan)},
		{name: "segment of length two, without a body", in: jpegOf(segment(0xE0, 2, nil), scan)},
		{name: "picture data after the scan is copied", in: jpegOf(segment(0xDB, 3, []byte{7}), scan, []byte{1, 2, 3}, eoi)},
		{name: "stuffed bytes, restart markers and fill bytes stay picture data", in: jpegOf(scan, []byte{1, 0xFF, 0, 2, 0xFF, 0xD0, 3, 0xFF, 0xFF}, eoi)},
		{name: "picture data cut before its end is copied", in: jpegOf(scan, []byte{1, 2, 0xFF})},
		{name: "bytes after the end of the picture are left out", in: jpegOf(scan, []byte{1}, eoi, []byte("trailing")), want: jpegOf(scan, []byte{1}, eoi)},
		{name: "a second picture after the end is left out", in: secondPicture, want: jpegOf(scan, []byte{1}, eoi)},
		{
			name: "metadata between two scans is removed, tables stay", in: metadataBetweenScans,
			want: jpegOf(scan, []byte{1}, segment(0xC4, 3, []byte{9}), scan, []byte{2}, eoi), removed: []string{"exif", "comment", "iptc"},
		},
		{name: "a new start of image after a scan ends the picture", in: jpegOf(scan, []byte{1}, soi, exifGPS, scan), want: jpegOf(scan, []byte{1}, eoi)},
		{name: "segment length past the end after a scan", in: jpegOf(scan, []byte{1}, segment(0xFE, 16, []byte{1})), wantErr: "bad segment length"},
		{name: "the index of more pictures is removed", in: jpegOf(segment(0xE2, 6, []byte("MPF\x00")), scan), want: jpegOf(scan), removed: []string{"mpf"}},
		{name: "a colour profile stays", in: jpegOf(segment(0xE2, 14, []byte("ICC_PROFILE\x00")), scan)},
		{
			name: "comment and metadata removed", in: jpegOf(segment(0xFE, 3, []byte{'c'}), segment(0xED, 2, nil), segment(0xE1, 4, []byte("x\x00")), scan),
			want: jpegOf(scan), removed: []string{"comment", "iptc", "xmp"},
		},
		{
			name: "orientation 1 is upright, so no segment is kept for it", in: jpegOf(orientationSegment(1), scan),
			want: jpegOf(scan), removed: []string{"exif"},
		},
		{
			name: "orientation 6 is kept", in: jpegOf(orientationSegment(6), segment(0xFE, 2, nil), scan),
			want: jpegOf(orientationSegment(6), scan), removed: []string{"exif", "comment"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, res, err := stripJPEG(c.in)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("got %v, want an error with %q", err, c.wantErr)
				}
				if out != nil {
					t.Errorf("an error came with %d bytes of output", len(out))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := c.want
			if want == nil {
				want = c.in
			}
			if !bytes.Equal(out, want) {
				t.Errorf("output\n got % x\nwant % x", out, want)
			}
			if !slices.Equal(res.Removed, c.removed) {
				t.Errorf("removed %q, want %q", res.Removed, c.removed)
			}
		})
	}
}

// The orientation segment that a strip writes is itself a whole segment: a
// second strip reads it, keeps the orientation and gives the same bytes.
func TestStripJPEGTwiceGivesTheSameBytes(t *testing.T) {
	for o := 2; o <= 8; o++ {
		once, res, err := stripJPEG(jpegOf(orientationSegment(o), scan))
		if err != nil || res.Orientation != o {
			t.Fatalf("orientation %d: first strip %+v, %v", o, res, err)
		}
		if n := int(binary.BigEndian.Uint16(once[4:])); n != len(orientationSegment(o))-2 {
			t.Errorf("orientation %d: segment length field %d, segment holds %d", o, n, len(orientationSegment(o))-2)
		}
		twice, res, err := stripJPEG(once)
		if err != nil || res.Orientation != o || !bytes.Equal(twice, once) {
			t.Errorf("orientation %d: second strip %+v, %v, same bytes %v", o, res, err, bytes.Equal(twice, once))
		}
	}
}

// tiffOf is a TIFF block in byte order bo ("II" or "MM") whose first IFD sits
// at off, followed by rest (the IFD and anything after it).
func tiffOf(bo string, off uint32, rest ...byte) []byte {
	var order binary.ByteOrder = binary.LittleEndian
	if bo == "MM" {
		order = binary.BigEndian
	}
	t := append([]byte(bo), 0, 0, 0, 0, 0, 0)
	order.PutUint16(t[2:], 42)
	order.PutUint32(t[4:], off)
	return append(t, rest...)
}

// ifdOf is an IFD in little-endian order: its entry count, then the entries
// as tag and SHORT value pairs.
func ifdOf(count uint16, entries ...[2]uint16) []byte {
	b := binary.LittleEndian.AppendUint16(nil, count)
	for _, e := range entries {
		b = binary.LittleEndian.AppendUint16(b, e[0])
		b = append(b, 3, 0, 1, 0, 0, 0)
		b = binary.LittleEndian.AppendUint16(b, e[1])
		b = append(b, 0, 0)
	}
	return b
}

const orientationTag = 0x0112

// The orientation reader gives 1 to 8 when the tag holds one, and 0 for
// anything it cannot read, without reading past the block.
func TestExifOrientationEdges(t *testing.T) {
	for _, c := range []struct {
		name string
		in   []byte
		want int
	}{
		{"empty", nil, 0},
		{"shorter than a header", []byte("II\x2a\x00\x08\x00\x00"), 0},
		{"unknown byte order", append([]byte("XX\x00\x2a\x00\x00\x00\x08"), ifdOf(1, [2]uint16{orientationTag, 6})...), 0},
		{"header only", tiffOf("II", 8), 0},
		{"orientation 1", tiffOf("II", 8, ifdOf(1, [2]uint16{orientationTag, 1})...), 1},
		{"orientation 6, its entry ending at the end of the block", tiffOf("II", 8, ifdOf(1, [2]uint16{orientationTag, 6})...), 6},
		{"orientation 8", tiffOf("II", 8, ifdOf(1, [2]uint16{orientationTag, 8})...), 8},
		{"orientation 0 is not one", tiffOf("II", 8, ifdOf(1, [2]uint16{orientationTag, 0})...), 0},
		{"orientation 9 is not one", tiffOf("II", 8, ifdOf(1, [2]uint16{orientationTag, 9})...), 0},
		{"big-endian block", tiffOf("MM", 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, 3, 0, 0), 3},
		{"orientation in the second entry", tiffOf("II", 8, ifdOf(2, [2]uint16{0x010F, 7}, [2]uint16{orientationTag, 5})...), 5},
		{"an entry the count does not include", tiffOf("II", 8, ifdOf(0, [2]uint16{orientationTag, 6})...), 0},
		{"entry cut short", tiffOf("II", 8, ifdOf(1, [2]uint16{orientationTag, 6})[:6]...), 0},
		{"count larger than the entries", tiffOf("II", 8, ifdOf(3, [2]uint16{0x010F, 7})...), 0},
		{"IFD offset at the last byte", tiffOf("II", 8, 0), 0},
		{"IFD offset at the end", tiffOf("II", 8), 0},
		{"IFD offset far past the end", tiffOf("II", 0xFFFFFFF0, ifdOf(1, [2]uint16{orientationTag, 6})...), 0},
	} {
		if got := exifOrientation(c.in); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

// pngOf joins the PNG signature and the given parts.
func pngOf(parts ...[]byte) []byte {
	return slices.Concat(append([][]byte{pngMagic}, parts...)...)
}

// chunk is a PNG chunk with a right checksum.
func chunk(typ string, body []byte) []byte {
	c := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	c = append(append(c, typ...), body...)
	return binary.BigEndian.AppendUint32(c, crc32.ChecksumIEEE(c[4:]))
}

// chunkHead is the length and type of a chunk, without its body.
func chunkHead(n uint32, typ string) []byte {
	return append(binary.BigEndian.AppendUint32(nil, n), typ...)
}

func TestStripPNGEdges(t *testing.T) {
	iend := chunk("IEND", nil)
	badSum := chunk("tEXt", []byte("a\x00b"))
	badSum[len(badSum)-1] ^= 1
	for _, c := range []struct {
		name    string
		in      []byte
		want    []byte // nil: the input itself
		wantErr string
		removed []string
	}{
		{name: "signature only", in: pngOf(), wantErr: "no end chunk"},
		{name: "a chunk head cut short", in: pngOf([]byte{0, 0, 0, 0, 'I'}), wantErr: "no end chunk"},
		{name: "chunk length past the end", in: pngOf(chunkHead(64, "IHDR"), make([]byte, 8)), wantErr: "bad chunk length"},
		{name: "chunk length of the largest size", in: pngOf(chunkHead(0xFFFFFFFF, "IHDR"), make([]byte, 8)), wantErr: "bad chunk length"},
		{name: "a checksum cut short", in: pngOf(chunk("IEND", nil)[:11]), wantErr: "no end chunk"},
		{name: "bad checksum", in: pngOf(badSum, iend), wantErr: "bad checksum"},
		{name: "no end chunk", in: pngOf(chunk("IDAT", []byte{1})), wantErr: "no end chunk"},
		{name: "end chunk only", in: pngOf(iend)},
		{name: "chunks of length zero and one", in: pngOf(chunk("sRGB", nil), chunk("gAMA", []byte{1}), iend)},
		{
			name: "metadata removed, named once", in: pngOf(chunk("tEXt", []byte("a\x00b")), chunk("IDAT", []byte{1}), chunk("zTXt", nil), chunk("eXIf", []byte{2}), chunk("tIME", make([]byte, 7)), iend),
			want: pngOf(chunk("IDAT", []byte{1}), iend), removed: []string{"text", "exif", "time"},
		},
		{name: "bytes after the end chunk are left out", in: pngOf(iend, []byte("trailing")), want: pngOf(iend)},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, res, err := stripPNG(c.in)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("got %v, want an error with %q", err, c.wantErr)
				}
				if out != nil {
					t.Errorf("an error came with %d bytes of output", len(out))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := c.want
			if want == nil {
				want = c.in
			}
			if !bytes.Equal(out, want) {
				t.Errorf("output\n got % x\nwant % x", out, want)
			}
			if !slices.Equal(res.Removed, c.removed) {
				t.Errorf("removed %q, want %q", res.Removed, c.removed)
			}
		})
	}
}

// An empty file is neither JPEG nor PNG: it is refused as a format the strip
// does not handle, and nothing is written.
func TestStripRefusesAnEmptyFile(t *testing.T) {
	dir := t.TempDir()
	in, out := filepath.Join(dir, "a.jpg"), filepath.Join(dir, "b.jpg")
	if err := os.WriteFile(in, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var unsupported *UnsupportedError
	if _, err := Strip(in, out); !errors.As(err, &unsupported) {
		t.Errorf("got %v, want an UnsupportedError", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("an output was written")
	}
}

// stripSeeds are the inputs of the tables above, for the fuzzers to start
// from.
var stripSeeds = [][]byte{
	jpegOf(), jpegOf([]byte{0xFF}), jpegOf(scan), jpegOf(segment(0xE0, 0, nil), scan), jpegOf(segment(0xE0, 1, nil), scan),
	jpegOf(segment(0xE0, 2, nil), scan), jpegOf(segment(0xE0, 16, []byte{1, 2})), jpegOf(segment(0xE0, 4, []byte{1, 2})),
	jpegOf(orientationSegment(1), scan), jpegOf(orientationSegment(6), segment(0xFE, 2, nil), scan),
	secondPicture, metadataBetweenScans, jpegOf(scan, []byte{1, 0xFF, 0, 2, 0xFF, 0xD0, 3, 0xFF, 0xFF}, eoi),
	pngOf(), pngOf([]byte{0, 0, 0, 0, 'I'}), pngOf(chunkHead(64, "IHDR"), make([]byte, 8)), pngOf(chunk("IEND", nil)),
	pngOf(chunk("tEXt", []byte("a\x00b")), chunk("IDAT", []byte{1}), chunk("IEND", nil)),
}

// FuzzStripJPEG: the strip never panics, and what it gives is a JPEG that a
// second strip leaves as it is. The output grows only by the orientation
// segments it writes, one for each EXIF segment it removes.
func FuzzStripJPEG(f *testing.F) {
	for _, s := range stripSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if !bytes.HasPrefix(data, soi) {
			data = append(slices.Clone(soi), data...)
		}
		out, res, err := stripJPEG(data)
		if err != nil {
			return
		}
		exif := 0
		for _, r := range res.Removed {
			if r == "exif" {
				exif++
			}
		}
		if max := len(data) + exif*len(orientationSegment(8)); len(out) > max {
			t.Fatalf("output %d bytes from %d bytes with %d EXIF segments", len(out), len(data), exif)
		}
		again, _, err := stripJPEG(out)
		if err != nil || !bytes.Equal(again, out) {
			t.Fatalf("a second strip changed the output: %v", err)
		}
	})
}

// FuzzStripPNG: the strip never panics and never makes a file larger, and a
// second strip leaves its output as it is.
func FuzzStripPNG(f *testing.F) {
	for _, s := range stripSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if !bytes.HasPrefix(data, pngMagic) {
			data = append(slices.Clone(pngMagic), data...)
		}
		out, _, err := stripPNG(data)
		if err != nil {
			return
		}
		if len(out) > len(data) {
			t.Fatalf("output %d bytes from %d bytes", len(out), len(data))
		}
		again, _, err := stripPNG(out)
		if err != nil || !bytes.Equal(again, out) {
			t.Fatalf("a second strip changed the output: %v", err)
		}
	})
}

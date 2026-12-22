package imgx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"

	"github.com/sgnd/toolips/internal/filex"
)

// StripResult says what Strip removed from one file.
type StripResult struct {
	Removed     []string `json:"removed"`
	Orientation int      `json:"orientation,omitempty"` // kept so the photo stays upright
}

// Strip copies in to out without metadata, byte for byte otherwise, so the
// picture is not re-encoded. JPEG loses EXIF, XMP (APP1), IPTC (APP13),
// comments and the index of further pictures (MPF, APP2), keeping only the
// EXIF orientation; what follows the end of the first picture is left out.
// PNG loses text, eXIf and time chunks and what follows its end chunk. Other
// formats are refused, because they would need re-encoding.
func Strip(in, out string) (StripResult, error) {
	data, err := os.ReadFile(in)
	if err != nil {
		return StripResult{}, err
	}
	var res StripResult
	var clean []byte
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8}):
		clean, res, err = stripJPEG(data)
	case bytes.HasPrefix(data, pngMagic):
		clean, res, err = stripPNG(data)
	default:
		return res, &UnsupportedError{Msg: fmt.Sprintf("strip works on JPG and PNG only; convert %s first", filepath.Base(in))}
	}
	if err != nil {
		return res, err
	}
	if res.Removed == nil {
		res.Removed = []string{}
	}
	return res, filex.Write(out, filex.Mode, func(w io.Writer) error {
		_, err := w.Write(clean)
		return err
	})
}

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// stripJPEG copies the segments of the first picture of a JPEG without its
// metadata, wherever it sits: before the first scan, where the EXIF
// orientation is kept, and between the scans. The picture data of each scan
// is copied as it is. The picture ends at its end of image marker; what
// follows (a second picture with its own metadata, as phones write them, or
// any other bytes) is left out. A marker after a scan that is not a table, a
// scan or metadata also ends the picture.
func stripJPEG(data []byte) ([]byte, StripResult, error) {
	var res StripResult
	var b bytes.Buffer
	b.Write(data[:2])
	i := 2
	scanned := false // a scan was copied: what follows sits between scans
	for i < len(data) {
		if !scanned && i+4 > len(data) {
			break
		}
		if data[i] != 0xFF || i+1 == len(data) {
			return nil, res, errors.New("broken JPEG: marker expected")
		}
		marker := data[i+1]
		if scanned && !betweenScans(marker) {
			b.Write([]byte{0xFF, 0xD9})
			return b.Bytes(), res, nil
		}
		if i+4 > len(data) {
			return nil, res, errors.New("broken JPEG: bad segment length")
		}
		n := int(binary.BigEndian.Uint16(data[i+2:]))
		end := i + 2 + n
		if n < 2 || end > len(data) {
			return nil, res, errors.New("broken JPEG: bad segment length")
		}
		seg := data[i:end]
		name := metadataName(marker, seg[4:])
		switch {
		case name == "exif" && !scanned:
			res.Removed = append(res.Removed, name)
			if o := exifOrientation(seg[10:]); o > 1 {
				res.Orientation = o
				b.Write(orientationSegment(o))
			}
		case name != "":
			res.Removed = append(res.Removed, name)
		case scanned && marker >= 0xE0:
			// An application segment after a scan tells a reader nothing
			// about the picture: left out.
		default:
			b.Write(seg)
		}
		i = end
		if marker == 0xDA { // start of scan: its picture data follows
			scanned = true
			j := scanEnd(data, i)
			b.Write(data[i:j])
			i = j
		}
	}
	if scanned {
		// The file ends inside the picture data, without an end of image
		// marker: copied as it is.
		return b.Bytes(), res, nil
	}
	return nil, res, errors.New("broken JPEG: no picture data")
}

// betweenScans says whether marker may follow a scan inside one picture: a
// further scan, a table, a restart interval, the line count, or metadata
// (which the strip leaves out). The end of image and anything else end the
// picture.
func betweenScans(marker byte) bool {
	switch marker {
	case 0xDA, 0xC4, 0xDB, 0xCC, 0xDD, 0xDC, 0xFE:
		return true
	}
	return marker >= 0xE0 && marker <= 0xEF
}

// metadataName names the metadata that a segment with marker and payload p
// holds, or is "" for a segment that is not metadata. An APP2 segment that
// indexes further pictures (MPF) counts as metadata: the strip leaves those
// pictures out.
func metadataName(marker byte, p []byte) string {
	switch marker {
	case 0xE1: // EXIF or XMP
		if bytes.HasPrefix(p, []byte("Exif\x00\x00")) {
			return "exif"
		}
		return "xmp"
	case 0xE2:
		if bytes.HasPrefix(p, []byte("MPF\x00")) {
			return "mpf"
		}
	case 0xED:
		return "iptc"
	case 0xFE:
		return "comment"
	}
	return ""
}

// scanEnd is the index of the first marker at or after i that ends the
// picture data of a scan, or len(data) when the data runs to the end. In
// picture data 0xFF is followed by 0x00 (a stuffed byte), a restart marker
// (0xD0 to 0xD7) or another 0xFF (a fill byte); anything else is a marker.
func scanEnd(data []byte, i int) int {
	for ; i+1 < len(data); i++ {
		if data[i] != 0xFF {
			continue
		}
		next := data[i+1]
		if next == 0x00 || next == 0xFF || (next >= 0xD0 && next <= 0xD7) {
			if next != 0xFF {
				i++
			}
			continue
		}
		return i
	}
	return len(data)
}

// exifOrientation reads tag 0x0112 from IFD0 of a TIFF-format EXIF block.
func exifOrientation(t []byte) int {
	if len(t) < 8 {
		return 0
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	off := int(bo.Uint32(t[4:]))
	if off+2 > len(t) {
		return 0
	}
	count := int(bo.Uint16(t[off:]))
	for k := 0; k < count; k++ {
		e := off + 2 + k*12
		if e+12 > len(t) {
			return 0
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			if o := int(bo.Uint16(t[e+8:])); o >= 1 && o <= 8 {
				return o
			}
			return 0
		}
	}
	return 0
}

// orientationSegment is an APP1 EXIF segment holding only the orientation.
func orientationSegment(o int) []byte {
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, // header, IFD0 at 8
		1, 0, // one entry
		0x12, 0x01, 3, 0, 1, 0, 0, 0, byte(o), 0, 0, 0, // orientation, SHORT, 1
		0, 0, 0, 0} // no next IFD
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	return append(seg, payload...)
}

var pngDrop = map[string]string{"tEXt": "text", "zTXt": "text", "iTXt": "text", "eXIf": "exif", "tIME": "time"}

func stripPNG(data []byte) ([]byte, StripResult, error) {
	var res StripResult
	var b bytes.Buffer
	b.Write(pngMagic)
	seen := map[string]bool{}
	i := len(pngMagic)
	for i+12 <= len(data) {
		n := int(binary.BigEndian.Uint32(data[i:]))
		end := i + 12 + n
		if n < 0 || end > len(data) {
			return nil, res, errors.New("broken PNG: bad chunk length")
		}
		typ := string(data[i+4 : i+8])
		chunk := data[i:end]
		if crc32.ChecksumIEEE(chunk[4:8+n]) != binary.BigEndian.Uint32(chunk[8+n:]) {
			return nil, res, fmt.Errorf("broken PNG: bad checksum in %s", typ)
		}
		if name, drop := pngDrop[typ]; drop {
			if !seen[name] {
				res.Removed = append(res.Removed, name)
				seen[name] = true
			}
		} else {
			b.Write(chunk)
		}
		i = end
		if typ == "IEND" {
			return b.Bytes(), res, nil
		}
	}
	return nil, res, errors.New("broken PNG: no end chunk")
}

// UnsupportedError means the file is in a format the operation does not
// handle, as opposed to a file that is damaged.
type UnsupportedError struct{ Msg string }

func (e *UnsupportedError) Error() string { return e.Msg }

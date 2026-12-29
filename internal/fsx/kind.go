// Package fsx looks at files and folders: what a file holds by its first
// bytes, and a rename that never replaces what is at the new name.
package fsx

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"os"
	"strings"
	"unicode/utf8"
)

// signature is a file kind known by bytes at an offset.
type signature struct {
	at    int
	magic string
	kind  string
	mime  string
	// more checks the structure behind a short magic, so a text file that
	// starts with the same letters is not named by them.
	more func(head []byte) bool
}

// signatures are checked in order; the first that matches wins.
var signatures = []signature{
	{0, "%PDF-", "pdf", "application/pdf", nil},
	{0, "\x89PNG\r\n\x1a\n", "png", "image/png", nil},
	{0, "\xff\xd8\xff", "jpeg", "image/jpeg", nil},
	{0, "GIF87a", "gif", "image/gif", nil},
	{0, "GIF89a", "gif", "image/gif", nil},
	{8, "WEBP", "webp", "image/webp", nil},
	{8, "WAVE", "wav", "audio/wav", nil},
	{0, "II*\x00", "tiff", "image/tiff", nil},
	{0, "MM\x00*", "tiff", "image/tiff", nil},
	{0, "\x00\x00\x01\x00", "ico", "image/vnd.microsoft.icon", nil},
	{0, "BM", "bmp", "image/bmp", bmpHeader},
	{30, "mimetypeapplication/epub+zip", "epub", "application/epub+zip", nil},
	{30, "[Content_Types].xml", "office", "application/vnd.openxmlformats-officedocument", nil},
	{0, "PK\x03\x04", "zip", "application/zip", nil},
	{0, "PK\x05\x06", "zip", "application/zip", nil},
	{0, "\x1f\x8b", "gzip", "application/gzip", nil},
	{0, "7z\xbc\xaf\x27\x1c", "7z", "application/x-7z-compressed", nil},
	{0, "Rar!\x1a\x07", "rar", "application/vnd.rar", nil},
	{0, "\xfd7zXZ\x00", "xz", "application/x-xz", nil},
	{0, "\x28\xb5\x2f\xfd", "zstd", "application/zstd", nil},
	{0, "BZh", "bzip2", "application/x-bzip2", nil},
	{257, "ustar", "tar", "application/x-tar", nil},
	{0, "SQLite format 3\x00", "sqlite", "application/vnd.sqlite3", nil},
	{0, "age-encryption.org/v1\n", "age", "application/x-age-encrypted", nil},
	{0, "\x7fELF", "elf", "application/x-executable", nil},
	{0, "\xcf\xfa\xed\xfe", "mach-o", "application/x-mach-binary", nil},
	{0, "\xce\xfa\xed\xfe", "mach-o", "application/x-mach-binary", nil},
	{0, "\xca\xfe\xba\xbe", "mach-o", "application/x-mach-binary", nil},
	{0, "MZ", "exe", "application/vnd.microsoft.portable-executable", peHeader},
	{0, "\x00asm", "wasm", "application/wasm", nil},
	{4, "ftyp", "mp4", "video/mp4", nil},
	{0, "OggS", "ogg", "audio/ogg", nil},
	{0, "fLaC", "flac", "audio/flac", nil},
	{0, "ID3", "mp3", "audio/mpeg", nil},
	{0, "-----BEGIN ", "pem", "application/x-pem-file", nil},
}

// Kind is what a file holds, judged by its first bytes only.
type Kind struct {
	Name string `json:"kind"`
	MIME string `json:"mime"`
}

// KindOf reads up to 512 bytes of the file and names its kind; a file no
// signature knows is named by net/http's sniffer (text, HTML, XML or
// "data").
func KindOf(path string) (Kind, error) {
	f, err := os.Open(path)
	if err != nil {
		return Kind{}, err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return Kind{}, err
	}
	return kindOf(head[:n]), nil
}

func kindOf(head []byte) Kind {
	if len(head) == 0 {
		return Kind{"empty", "application/x-empty"}
	}
	for _, s := range signatures {
		if len(head) >= s.at+len(s.magic) && bytes.Equal(head[s.at:s.at+len(s.magic)], []byte(s.magic)) && (s.more == nil || s.more(head)) {
			return Kind{s.kind, s.mime}
		}
	}
	mime := http.DetectContentType(head)
	// net/http names anything that starts with "BM" a BMP; the table above
	// has already found it is not one.
	if strings.HasPrefix(mime, "image/bmp") && plainText(head) {
		mime = "text/plain; charset=utf-8"
	}
	name := "data"
	switch base, _, _ := strings.Cut(mime, ";"); {
	case strings.HasPrefix(base, "text/html"):
		name = "html"
	case strings.HasPrefix(base, "text/xml"):
		name = "xml"
	case strings.HasPrefix(base, "text/"):
		name = "text"
	}
	return Kind{name, mime}
}

// bmpHeader: the reserved bytes 6 to 9 are zero and the size of the
// header that follows the file header is one that BMP defines.
func bmpHeader(h []byte) bool {
	if len(h) < 18 || binary.LittleEndian.Uint32(h[6:]) != 0 {
		return false
	}
	switch binary.LittleEndian.Uint32(h[14:]) {
	case 12, 16, 40, 52, 56, 64, 108, 124:
		return true
	}
	return false
}

// peHeader: the offset at 0x3c points at "PE\x00\x00" within the bytes read.
func peHeader(h []byte) bool {
	if len(h) < 0x40 {
		return false
	}
	off := int(binary.LittleEndian.Uint32(h[0x3c:]))
	return off >= 0x40 && off+4 <= len(h) && string(h[off:off+4]) == "PE\x00\x00"
}

// plainText says whether head is UTF-8 with no control characters other
// than tab, line ends and form feed.
func plainText(head []byte) bool {
	if !utf8.Valid(head) {
		return false
	}
	for _, c := range head {
		if c < 0x20 && c != '\t' && c != '\n' && c != '\r' && c != '\f' || c == 0x7f {
			return false
		}
	}
	return true
}

// Package fsx looks at files and folders: what a file holds by its first
// bytes, and a rename that never replaces what is at the new name.
package fsx

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"strings"
)

// signature is a file kind known by bytes at an offset.
type signature struct {
	at    int
	magic string
	kind  string
	mime  string
}

// signatures are checked in order; the first that matches wins.
var signatures = []signature{
	{0, "%PDF-", "pdf", "application/pdf"},
	{0, "\x89PNG\r\n\x1a\n", "png", "image/png"},
	{0, "\xff\xd8\xff", "jpeg", "image/jpeg"},
	{0, "GIF87a", "gif", "image/gif"},
	{0, "GIF89a", "gif", "image/gif"},
	{8, "WEBP", "webp", "image/webp"},
	{8, "WAVE", "wav", "audio/wav"},
	{0, "II*\x00", "tiff", "image/tiff"},
	{0, "MM\x00*", "tiff", "image/tiff"},
	{0, "\x00\x00\x01\x00", "ico", "image/vnd.microsoft.icon"},
	{0, "BM", "bmp", "image/bmp"},
	{30, "mimetypeapplication/epub+zip", "epub", "application/epub+zip"},
	{30, "[Content_Types].xml", "office", "application/vnd.openxmlformats-officedocument"},
	{0, "PK\x03\x04", "zip", "application/zip"},
	{0, "PK\x05\x06", "zip", "application/zip"},
	{0, "\x1f\x8b", "gzip", "application/gzip"},
	{0, "7z\xbc\xaf\x27\x1c", "7z", "application/x-7z-compressed"},
	{0, "Rar!\x1a\x07", "rar", "application/vnd.rar"},
	{0, "\xfd7zXZ\x00", "xz", "application/x-xz"},
	{0, "\x28\xb5\x2f\xfd", "zstd", "application/zstd"},
	{0, "BZh", "bzip2", "application/x-bzip2"},
	{257, "ustar", "tar", "application/x-tar"},
	{0, "SQLite format 3\x00", "sqlite", "application/vnd.sqlite3"},
	{0, "age-encryption.org/v1\n", "age", "application/x-age-encrypted"},
	{0, "\x7fELF", "elf", "application/x-executable"},
	{0, "\xcf\xfa\xed\xfe", "mach-o", "application/x-mach-binary"},
	{0, "\xce\xfa\xed\xfe", "mach-o", "application/x-mach-binary"},
	{0, "\xca\xfe\xba\xbe", "mach-o", "application/x-mach-binary"},
	{0, "MZ", "exe", "application/vnd.microsoft.portable-executable"},
	{0, "\x00asm", "wasm", "application/wasm"},
	{4, "ftyp", "mp4", "video/mp4"},
	{0, "OggS", "ogg", "audio/ogg"},
	{0, "fLaC", "flac", "audio/flac"},
	{0, "ID3", "mp3", "audio/mpeg"},
	{0, "-----BEGIN ", "pem", "application/x-pem-file"},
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
		if len(head) >= s.at+len(s.magic) && bytes.Equal(head[s.at:s.at+len(s.magic)], []byte(s.magic)) {
			return Kind{s.kind, s.mime}
		}
	}
	mime := http.DetectContentType(head)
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

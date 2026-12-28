package markupx

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/sgnd/toolips/internal/webx"
)

// Limits of ebook read: the most files in the archive, the most bytes one
// XML file (container, package) and one chapter may unpack to, the most
// chapters, the most bytes of text written in all, and the most bytes all
// chapters may unpack to together.
const (
	MaxEPUBFiles    = 10_000
	maxEPUBXML      = 4 << 20
	MaxChapterBytes = 16 << 20
	MaxChapters     = 2000
	MaxBookText     = 64 << 20
	maxBookUnpacked = 256 << 20
	maxDescription  = 4096
)

// ErrEPUB is a file that cannot be read as an EPUB book; its text says
// why.
var ErrEPUB = errors.New("epub")

type epubError struct{ msg string }

func (e epubError) Error() string        { return e.msg }
func (e epubError) Is(target error) bool { return target == ErrEPUB }

// Book is what an EPUB book holds: its details, and its chapters in
// reading order.
type Book struct {
	Title       string    `json:"title"`
	Authors     []string  `json:"authors"`
	Language    string    `json:"language,omitempty"`
	Publisher   string    `json:"publisher,omitempty"`
	Date        string    `json:"date,omitempty"`
	Identifier  string    `json:"identifier,omitempty"`
	Description string    `json:"description,omitempty"`
	Version     string    `json:"epub_version,omitempty"`
	Encrypted   bool      `json:"encrypted,omitempty"`
	Chapters    []Chapter `json:"chapters"`
	// Text is the book's text as Markdown, chapter after chapter; only
	// when it was asked for.
	Text    string `json:"text,omitempty"`
	TextCut bool   `json:"text_cut,omitempty"`
}

// Chapter is one document of the reading order: its path in the archive,
// its first heading and its number of words.
type Chapter struct {
	Path    string `json:"path"`
	Heading string `json:"heading,omitempty"`
	Words   int    `json:"words"`
	Missing bool   `json:"missing,omitempty"`
}

type opfPackage struct {
	Version  string `xml:"version,attr"`
	Metadata struct {
		Title       []string `xml:"title"`
		Creator     []string `xml:"creator"`
		Language    []string `xml:"language"`
		Publisher   []string `xml:"publisher"`
		Date        []string `xml:"date"`
		Identifier  []string `xml:"identifier"`
		Description []string `xml:"description"`
	} `xml:"metadata"`
	Manifest []struct {
		ID   string `xml:"id,attr"`
		Href string `xml:"href,attr"`
		Type string `xml:"media-type,attr"`
	} `xml:"manifest>item"`
	Spine []struct {
		IDRef string `xml:"idref,attr"`
	} `xml:"spine>itemref"`
}

// ReadEPUB reads the EPUB book r holds (size bytes long). With text, the
// chapters are also written as Markdown into Book.Text. Nothing is written
// to disk: every file is read from the archive by its name.
func ReadEPUB(r io.ReaderAt, size int64, text bool) (*Book, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, epubError{"this is not an EPUB book: " + err.Error()}
	}
	if len(zr.File) > MaxEPUBFiles {
		return nil, epubError{fmt.Sprintf("the book holds %d files; at most %d are read", len(zr.File), MaxEPUBFiles)}
	}
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[f.Name] = f
	}
	opfPath, err := rootFile(files)
	if err != nil {
		return nil, err
	}
	raw, err := readEntry(files, opfPath, maxEPUBXML)
	if errors.Is(err, errMissing) {
		return nil, epubError{"the package file " + opfPath + " that META-INF/container.xml names is not in the book"}
	}
	if err != nil {
		return nil, err
	}
	var pkg opfPackage
	if err := xml.Unmarshal(raw, &pkg); err != nil {
		return nil, epubError{"the package file " + opfPath + " cannot be read: " + err.Error()}
	}
	b := bookOf(&pkg)
	_, b.Encrypted = files["META-INF/encryption.xml"]
	if b.Encrypted {
		b.Encrypted = encryptsContent(files)
	}
	return b, readChapters(b, &pkg, files, path.Dir(opfPath), text)
}

func bookOf(pkg *opfPackage) *Book {
	m := pkg.Metadata
	firstOf := func(v []string) string {
		for _, s := range v {
			if s = strings.Join(strings.Fields(s), " "); s != "" {
				return s
			}
		}
		return ""
	}
	b := &Book{Title: firstOf(m.Title), Authors: []string{}, Language: firstOf(m.Language), Publisher: firstOf(m.Publisher),
		Date: firstOf(m.Date), Identifier: firstOf(m.Identifier), Description: firstOf(m.Description), Version: pkg.Version, Chapters: []Chapter{}}
	for _, c := range m.Creator {
		if c = strings.Join(strings.Fields(c), " "); c != "" {
			b.Authors = append(b.Authors, c)
		}
	}
	b.Description = cutText(b.Description, maxDescription)
	return b
}

func readChapters(b *Book, pkg *opfPackage, files map[string]*zip.File, dir string, text bool) error {
	hrefs := map[string]string{}
	for _, it := range pkg.Manifest {
		hrefs[it.ID] = it.Href
	}
	if len(pkg.Spine) > MaxChapters {
		return epubError{fmt.Sprintf("the book has %d chapters; at most %d are read", len(pkg.Spine), MaxChapters)}
	}
	var all strings.Builder
	unpacked := 0
	// A spine may name one document many times; it is read and listed once.
	seen := map[string]bool{}
	for _, ref := range pkg.Spine {
		href, ok := hrefs[ref.IDRef]
		if !ok {
			continue
		}
		name := entryName(dir, href)
		if seen[name] {
			continue
		}
		seen[name] = true
		c := Chapter{Path: name}
		raw, err := readEntry(files, name, MaxChapterBytes)
		if errors.Is(err, errMissing) {
			c.Missing = true
			b.Chapters = append(b.Chapters, c)
			continue
		}
		if err != nil {
			return err
		}
		if unpacked += len(raw); unpacked > maxBookUnpacked {
			return epubError{fmt.Sprintf("the chapters unpack to more than %d MiB", maxBookUnpacked>>20)}
		}
		doc, err := webx.Parse(raw)
		if err != nil {
			return epubError{"the chapter " + name + " cannot be read"}
		}
		md := webx.MarkdownDocument(doc)
		if hs := webx.Extract(doc, nil).Headings; len(hs) > 0 {
			c.Heading = hs[0].Text
		}
		c.Words = Words(doc)
		b.Chapters = append(b.Chapters, c)
		if !text || b.TextCut || strings.TrimSpace(md) == "" {
			continue
		}
		if all.Len()+len(md)+1 > MaxBookText {
			b.TextCut = true
			continue
		}
		if all.Len() > 0 {
			all.WriteString("\n")
		}
		all.WriteString(md)
	}
	b.Text = all.String()
	return nil
}

// cutText is s cut to at most limit bytes on a UTF-8 boundary, with "..."
// after it when it was cut.
func cutText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

// entryName is the archive name of href, relative to the package file's
// folder dir: percent escapes decoded, the fragment left out, and the path
// cleaned. A name that climbs out of the archive's top finds no file.
func entryName(dir, href string) string {
	if u, err := url.Parse(href); err == nil {
		href = u.Path
	}
	return path.Clean(path.Join(dir, href))
}

var errMissing = errors.New("missing")

// readEntry reads the file name of the archive, at most limit bytes
// unpacked.
func readEntry(files map[string]*zip.File, name string, limit int64) ([]byte, error) {
	f, ok := files[name]
	if !ok {
		return nil, errMissing
	}
	rc, err := f.Open()
	if err != nil {
		return nil, epubError{name + " cannot be read: " + err.Error()}
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, epubError{name + " cannot be read: " + err.Error()}
	}
	if int64(len(b)) > limit {
		return nil, epubError{fmt.Sprintf("%s unpacks to more than %d MiB", name, limit>>20)}
	}
	return b, nil
}

// rootFile is the path of the package file that META-INF/container.xml
// names.
func rootFile(files map[string]*zip.File) (string, error) {
	raw, err := readEntry(files, "META-INF/container.xml", maxEPUBXML)
	if errors.Is(err, errMissing) {
		return "", epubError{"this is not an EPUB book: it has no META-INF/container.xml"}
	}
	if err != nil {
		return "", err
	}
	var c struct {
		Rootfiles []struct {
			Path string `xml:"full-path,attr"`
			Type string `xml:"media-type,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.Unmarshal(raw, &c); err != nil {
		return "", epubError{"META-INF/container.xml cannot be read: " + err.Error()}
	}
	for _, r := range c.Rootfiles {
		if r.Path != "" && (r.Type == "" || r.Type == "application/oebps-package+xml") {
			return path.Clean(r.Path), nil
		}
	}
	return "", epubError{"META-INF/container.xml names no package file"}
}

// encryptsContent says whether META-INF/encryption.xml covers more than
// fonts (which books obfuscate without DRM).
func encryptsContent(files map[string]*zip.File) bool {
	raw, err := readEntry(files, "META-INF/encryption.xml", maxEPUBXML)
	if err != nil {
		return true
	}
	var e struct {
		Data []struct {
			Method struct {
				Algorithm string `xml:"Algorithm,attr"`
			} `xml:"EncryptionMethod"`
			URI struct {
				URI string `xml:"URI,attr"`
			} `xml:"CipherData>CipherReference"`
		} `xml:"EncryptedData"`
	}
	if xml.Unmarshal(raw, &e) != nil {
		return true
	}
	for _, d := range e.Data {
		font := strings.Contains(d.Method.Algorithm, "obfuscation") || strings.Contains(d.Method.Algorithm, "obfuscation-font")
		ext := strings.ToLower(path.Ext(d.URI.URI))
		if !font && ext != ".ttf" && ext != ".otf" && ext != ".woff" && ext != ".woff2" {
			return true
		}
	}
	return false
}

package markupx

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sgnd/toolips/internal/webx"
)

// golden compares got with testdata/name; TOOLIPS_GOLDEN=update writes it.
func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if os.Getenv("TOOLIPS_GOLDEN") == "update" {
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s:\n%s\nwant:\n%s", name, got, want)
	}
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// pageHTML is the fixture page of internal/webx.
func pageHTML(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../webx/testdata/page.html")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMarkdownToHTMLGolden(t *testing.T) {
	b, err := MarkdownToHTML(read(t, "doc.md"), true, "")
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "doc.html", string(b))
}

func TestMarkdownToHTMLFragmentAndTitle(t *testing.T) {
	b, err := MarkdownToHTML([]byte("# Hi\n\ntext\n"), false, "")
	if err != nil || string(b) != "<h1>Hi</h1>\n<p>text</p>\n" {
		t.Errorf("fragment = %q, %v", b, err)
	}
	b, err = MarkdownToHTML([]byte("# Hi\n"), true, `<x> & "y"`)
	if err != nil || !strings.Contains(string(b), "<title>&lt;x&gt; &amp; &#34;y&#34;</title>") {
		t.Errorf("title not escaped: %s, %v", b, err)
	}
}

// No Markdown, however it is written, makes HTML that runs code.
func TestMarkdownToHTMLHasNoScript(t *testing.T) {
	for _, src := range []string{
		"<script>alert(1)</script>",
		"<img src=x onerror=alert(1)>",
		"[a](javascript:alert(1))",
		"[a](JaVaScRiPt:alert(1))",
		"[a](  javascript:alert(1))",
		"[a](java\tscript:alert(1))",
		"[a](&#106;avascript:alert(1))",
		"[a](vbscript:x)",
		"![a](javascript:alert(1))",
		"<javascript:alert(1)>",
		"[a]: javascript:alert(1)\n\n[a]",
		"<a href=\"javascript:x\">a</a>",
		"<iframe src=x></iframe>",
		"<style>*{}</style>",
		"[a](data:text/html;base64,PHNjcmlwdD4=)",
		"<div\nonmouseover=x>",
		"``` onload=x\ncode\n```",
		"*<svg/onload=alert(1)>*",
	} {
		b, err := MarkdownToHTML([]byte(src), true, "")
		if err != nil {
			t.Errorf("%q: %v", src, err)
			continue
		}
		if err := CheckSafe(b); err != nil {
			t.Errorf("%q gave %s", src, b)
		}
		low := strings.ToLower(string(b))
		if strings.Contains(low, "<script") || strings.Contains(low, `href="javascript:`) || strings.Contains(low, `src="javascript:`) || strings.Contains(low, " onerror") || strings.Contains(low, " onload=") {
			t.Errorf("%q gave %s", src, b)
		}
	}
}

func TestCheckSafeFindsEachKind(t *testing.T) {
	for _, h := range []string{
		"<script>x</script>", `<a href="javascript:x">`, `<a href=" JAVA&#x09;SCRIPT:x">`, `<p onclick="x">`,
		`<img src="vbscript:x">`, `<iframe>`, `<a href="data:text/html,x">`, `<form action=x>`,
	} {
		if err := CheckSafe([]byte(h)); !errors.Is(err, ErrUnsafe) {
			t.Errorf("CheckSafe(%q) = %v, want ErrUnsafe", h, err)
		}
	}
	if err := CheckSafe([]byte(`<p><a href="https://example.com">x</a><img src="data:image/png;base64,AA=="></p>`)); err != nil {
		t.Errorf("safe HTML refused: %v", err)
	}
}

func TestFormatMarkdownGolden(t *testing.T) {
	s, err := FormatMarkdown(read(t, "doc.md"))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "doc.formatted.md", s)
	again, err := FormatMarkdown([]byte(s))
	if err != nil || again != s {
		t.Errorf("format is not stable:\n%s\nthen:\n%s", s, again)
	}
}

// Each of these is in the style format writes, so it comes back as it is.
func TestFormatMarkdownKeepsWhatItReads(t *testing.T) {
	for name, src := range map[string]string{
		"language":              "```sh\nls\n```\n",
		"language c++":          "```c++\nx\n```\n",
		"language c#":           "```c#\nx\n```\n",
		"language with a dash":  "```objective-c\nx\n```\n",
		"language with a dot":   "```asp.net\nx\n```\n",
		"language with a _":     "```my_lang\nx\n```\n",
		"language with a comma": "```rust,ignore\nx\n```\n",
		"no language":           "```\nx\n```\n",
		"fence in the code":     "````md\n```\n````\n",
		"code in a list":        "- a\n\n  ```sh\n  ls\n  ```\n",
		"code in a quote":       "> ```sh\n> ls\n> ```\n",
		"table alignment":       "| a | b | c | d |\n| :--- | :---: | ---: | --- |\n| 1 | 2 | 3 | 4 |\n",
		"pipe in a cell's code": "| a | b |\n| --- | --- |\n| `x\\|y` | z |\n",
		"task list":             "- [ ] a\n- [x] b\n",
		"brackets, not a task":  "- \\[ \\] a\n",
		"list start":            "3. a\n4. b\n",
		"nested lists":          "- a\n\n  - b\n\n    - c\n",
		"link title":            "[a](https://e.example/ \"The \\\"A\\\" & more\")\n",
		"image alt and title":   "![a pic](p.png \"T\")\n",
		"line break":            "a  \nb\n",
		"line break in a quote": "> a  \n> b\n",
		"backticks in code":     "`` `a` ``\n",
		"dash as text":          "\\- a\n",
		"plus as text":          "\\+ a\n",
		"number as text":        "1\\. a\n",
		"number, bracket":       "12\\) a\n",
		"dash in a list":        "- \\- a\n",
		"rule as text":          "\\---\n",
		"mark on a later line":  "a  \n\\- b  \n2\\. c  \n\\===\n",
		"table line as text":    "a  \n\\:---\n",
		"tildes as text":        "\\~\\~a\\~\\~ and \\~\\~\\~\n",
		"! before a link":       "a\\![b](/c)\n",
		"! before other text":   "Hi! [b](/c) and *yes*!\n",
		"numbers and signs":     "-5 and +5 or 1.5\n",
		"backslash before pipe": "| a |\n| --- |\n| `x\\\\|y` |\n",
		"front matter":          "---\ntitle: a - b\nlist:\n  - x\n\n# note\n---\n\n# T\n",
		"front matter, dots":    "---\ntitle: a\n...\n\nT\n",
		"front matter, TOML":    "+++\ntitle = 1\n+++\n\nT\n",
		"front matter, BOM":     "\ufeff---\ntitle: a\n---\n\nT\n",
		"front matter, spaces":  "---  \n# c\ntitle: a\n--- \n\nT\n",
		"front matter alone":    "---\ntitle: a\n---\n",
		"rules, no front":       "---\n\na\n\n---\n",
		"entity as text":        "\\&copy; is a name\n",
	} {
		got, err := FormatMarkdown([]byte(src))
		if err != nil || got != src {
			t.Errorf("%s: got %q, %v; want it unchanged: %q", name, got, err, src)
		}
	}
}

// Other ways to write the same end in the one style, and the result
// formatted again is the same text.
func TestFormatMarkdownFences(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"tildes":               {"~~~js\nx\n~~~\n", "```js\nx\n```\n"},
		"long fence":           {"`````go\nx\n`````\n", "```go\nx\n```\n"},
		"space before":         {"```   sh\nx\n```\n", "```sh\nx\n```\n"},
		"more words":           {"```js title=\"a.js\"\nx\n```\n", "```js\nx\n```\n"},
		"not closed":           {"```sh\nx\n", "```sh\nx\n```\n"},
		"indented code":        {"    x\n", "```\nx\n```\n"},
		"backtick in the word": {"~~~ a`b\nx\n~~~\n", "```\nx\n```\n"},
		"backticks by number":  {"~~~ &#96;&#96;&#96;\nx\n~~~\n", "```\nx\n```\n"},
		"markup in the word":   {"~~~ <script>\nx\n~~~\n", "```\nx\n```\n"},
		"raw attribute":        {"```{=html}\n<b>\n```\n", "```\n<b>\n```\n"},
		"backslash line break": {"a\\\nb\n", "a  \nb\n"},
		"front matter, CRLF":   {"---\r\na: 1\r\n---\r\n# T\r\n", "---\na: 1\n---\n\n# T\n"},
		"rule, then text":      {"---\n* a\n\n---\n* b\n", "---\n\n- a\n\n---\n\n- b\n"},
		"plus signs, no key":   {"+++\na\n+++\n", "+++ a +++\n"},
		"front matter, open":   {"---\n* a\n", "---\n\n- a\n"},
		"front matter, later":  {"a\n\n---\nb: 1\n\n---\n", "a\n\n---\n\nb: 1\n\n---\n"},
		"two line breaks":      {"a<br><br>b\n", "a\n\nb\n"},
	} {
		got, err := FormatMarkdown([]byte(tc.src))
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v; want %q", name, got, err, tc.want)
			continue
		}
		if again, err := FormatMarkdown([]byte(got)); err != nil || again != got {
			t.Errorf("%s: a second format gave %q, %v; want %q", name, again, err, got)
		}
	}
}

func TestFormatMarkdownEmpty(t *testing.T) {
	if s, err := FormatMarkdown([]byte("  \n\n")); err != nil || s != "" {
		t.Errorf("empty = %q, %v", s, err)
	}
}

func TestFormatHTMLGolden(t *testing.T) {
	doc, err := webx.Parse(pageHTML(t))
	if err != nil {
		t.Fatal(err)
	}
	b, err := FormatHTML(doc, "  ", false)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "page.formatted.html", string(b))
	b, err = FormatHTML(doc, "", true)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "page.min.html", string(b))
	if bytes.Contains(b, []byte("<!--")) {
		t.Error("--minify kept a comment")
	}
}

// Formatting again gives the same text: the formatter reads its own output
// as it wrote it.
func TestFormatHTMLIsStable(t *testing.T) {
	doc, _ := webx.Parse(pageHTML(t))
	first, _ := FormatHTML(doc, "  ", false)
	doc2, _ := webx.Parse(first)
	second, _ := FormatHTML(doc2, "  ", false)
	if !bytes.Equal(first, second) {
		t.Errorf("not stable:\n%s\nthen:\n%s", first, second)
	}
}

func TestFormatHTMLKeepsPre(t *testing.T) {
	doc, _ := webx.Parse([]byte("<pre>  a\n    b</pre><p>x   y\n z</p>"))
	b, _ := FormatHTML(doc, "  ", false)
	if !strings.Contains(string(b), "<pre>  a\n    b</pre>") || !strings.Contains(string(b), "<p>x y z</p>") {
		t.Errorf("got:\n%s", b)
	}
}

func TestReadMessage(t *testing.T) {
	m, err := ReadMessage(read(t, "message.eml"), true)
	if err != nil {
		t.Fatal(err)
	}
	if m.Subject != "Quarterly report ✓" || m.From != "Ann Example <ann@example.com>" {
		t.Errorf("header: %+v", m.Headers)
	}
	if m.TextFrom != "text/plain" || m.Text != "Hello Bob,\n\nthe report is attached. Café.\n" {
		t.Errorf("text from %s: %q", m.TextFrom, m.Text)
	}
	if m.Parts != 6 || len(m.Attachments) != 2 {
		t.Fatalf("parts %d, attachments %+v", m.Parts, m.Attachments)
	}
	a := m.Attachments[0]
	if a.Name != "report.csv" || a.Type != "text/csv" || string(a.Data()) != "month,sales\nJan,10\n" || a.Size != 19 {
		t.Errorf("attachment %+v %q", a, a.Data())
	}
	if m.Attachments[1].Name != "../../escape.sh" {
		t.Errorf("the name as the message gives it should be kept: %q", m.Attachments[1].Name)
	}
}

func TestReadMessageHTMLOnly(t *testing.T) {
	msg := "From: a@example.com\r\nContent-Type: text/html; charset=iso-8859-1\r\n\r\n<p>Caf\xe9 <a href=\"javascript:x\">here</a></p>\r\n"
	m, err := ReadMessage([]byte(msg), false)
	if err != nil {
		t.Fatal(err)
	}
	if m.TextFrom != "text/html" || m.Text != "Café here\n" {
		t.Errorf("text from %s: %q", m.TextFrom, m.Text)
	}
}

func TestReadMessageErrors(t *testing.T) {
	nest := "From: a@example.com\nContent-Type: multipart/mixed; boundary=b0\n\n"
	for i := 1; i <= 20; i++ {
		nest += "--b" + strconv.Itoa(i-1) + "\nContent-Type: multipart/mixed; boundary=b" + strconv.Itoa(i) + "\n\n"
	}
	many := "From: a@example.com\nContent-Type: multipart/mixed; boundary=b\n\n" + strings.Repeat("--b\nContent-Type: text/plain\n\nx\n", MaxParts+1) + "--b--\n"
	for name, in := range map[string]string{
		"no header": "just text\n",
		"nested":    nest,
		"many":      many,
	} {
		if _, err := ReadMessage([]byte(in), false); !errors.Is(err, ErrMessage) {
			t.Errorf("%s: %v, want ErrMessage", name, err)
		}
	}
}

// epub builds an EPUB book in memory from name and content pairs.
func epub(t testing.TB, files ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for i := 0; i+1 < len(files); i += 2 {
		w, err := zw.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(files[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const container = `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`

const opf = `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:title>A Small Book</dc:title><dc:creator>Ann Example</dc:creator><dc:creator>Bob Example</dc:creator><dc:language>en</dc:language><dc:identifier>urn:uuid:1234</dc:identifier></metadata>
<manifest><item id="c1" href="text/one.xhtml" media-type="application/xhtml+xml"/><item id="c2" href="text/two%20b.xhtml" media-type="application/xhtml+xml"/><item id="c3" href="../../outside.xhtml" media-type="application/xhtml+xml"/></manifest>
<spine><itemref idref="c1"/><itemref idref="c2"/><itemref idref="c3"/><itemref idref="none"/></spine></package>`

func smallBook(t testing.TB) []byte {
	return epub(t, "mimetype", "application/epub+zip", "META-INF/container.xml", container, "OEBPS/content.opf", opf,
		"OEBPS/text/one.xhtml", `<html><body><h1>One</h1><p>First chapter text.</p><script>alert(1)</script></body></html>`,
		"OEBPS/text/two b.xhtml", `<html><body><h2>Two</h2><p>Second <a href="one.xhtml">back</a>.</p></body></html>`,
		"outside.xhtml", `<p>never read</p>`)
}

func TestReadEPUB(t *testing.T) {
	raw := smallBook(t)
	b, err := ReadEPUB(bytes.NewReader(raw), int64(len(raw)), true)
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "A Small Book" || strings.Join(b.Authors, ",") != "Ann Example,Bob Example" || b.Language != "en" || b.Version != "3.0" || b.Encrypted {
		t.Errorf("details: %+v", b)
	}
	if len(b.Chapters) != 3 {
		t.Fatalf("chapters: %+v", b.Chapters)
	}
	if c := b.Chapters[0]; c.Path != "OEBPS/text/one.xhtml" || c.Heading != "One" || c.Words != 4 {
		t.Errorf("chapter 1: %+v", c)
	}
	if c := b.Chapters[1]; c.Path != "OEBPS/text/two b.xhtml" || c.Heading != "Two" {
		t.Errorf("chapter 2: %+v", c)
	}
	// A path that climbs out of the archive finds no file, though a file of
	// that last name is in the archive.
	if c := b.Chapters[2]; c.Path != "../outside.xhtml" || !c.Missing {
		t.Errorf("chapter 3: %+v", c)
	}
	golden(t, "book.md", b.Text)
}

func TestReadEPUBErrors(t *testing.T) {
	big := epub(t, "META-INF/container.xml", container, "OEBPS/content.opf",
		strings.Replace(opf, "<spine>", "<spine>"+strings.Repeat(`<itemref idref="c1"/>`, MaxChapters+1), 1))
	for name, raw := range map[string][]byte{
		"not zip":      []byte("hello"),
		"no container": epub(t, "mimetype", "application/epub+zip"),
		"no rootfile":  epub(t, "META-INF/container.xml", `<container><rootfiles></rootfiles></container>`),
		"bad opf":      epub(t, "META-INF/container.xml", container, "OEBPS/content.opf", "<package><metadata>"),
		"no opf":       epub(t, "META-INF/container.xml", container),
		"chapters":     big,
	} {
		if _, err := ReadEPUB(bytes.NewReader(raw), int64(len(raw)), false); !errors.Is(err, ErrEPUB) {
			t.Errorf("%s: %v, want ErrEPUB", name, err)
		}
	}
}

// A chapter that unpacks beyond its cap is refused, not read whole.
func TestReadEPUBChapterCap(t *testing.T) {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, f := range [][2]string{{"META-INF/container.xml", container}, {"OEBPS/content.opf", opf}} {
		w, _ := zw.Create(f[0])
		_, _ = w.Write([]byte(f[1]))
	}
	w, _ := zw.Create("OEBPS/text/one.xhtml")
	chunk := bytes.Repeat([]byte("a"), 1<<20)
	for i := 0; i <= MaxChapterBytes>>20; i++ {
		_, _ = w.Write(chunk)
	}
	_ = zw.Close()
	_, err := ReadEPUB(bytes.NewReader(b.Bytes()), int64(b.Len()), false)
	if !errors.Is(err, ErrEPUB) || !strings.Contains(err.Error(), "unpacks to more than") {
		t.Errorf("err = %v", err)
	}
}

func TestReadEPUBEncrypted(t *testing.T) {
	enc := `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/><CipherData><CipherReference URI="OEBPS/text/one.xhtml"/></CipherData></EncryptedData></encryption>`
	font := `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OEBPS/font.otf"/></CipherData></EncryptedData></encryption>`
	for want, e := range map[bool]string{true: enc, false: font} {
		raw := epub(t, "META-INF/container.xml", container, "META-INF/encryption.xml", e, "OEBPS/content.opf", opf)
		b, err := ReadEPUB(bytes.NewReader(raw), int64(len(raw)), false)
		if err != nil || b.Encrypted != want {
			t.Errorf("encrypted = %v, %v; want %v", b.Encrypted, err, want)
		}
	}
}

// Raw HTML in the Markdown is never passed through (goldmark without
// WithUnsafe): block and inline HTML are left out.
func TestMarkdownToHTMLOmitsRawHTML(t *testing.T) {
	for _, src := range []string{"<div>block</div>\n", "a <span onclick=\"x\">b</span> c\n", "<script>alert(1)</script>\n"} {
		b, err := MarkdownToHTML([]byte(src), false, "")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "<div") || strings.Contains(string(b), "<span") || strings.Contains(string(b), "<script") || !strings.Contains(string(b), "raw HTML omitted") {
			t.Errorf("%q gave %q", src, b)
		}
	}
}

// Each scheme that may run code is dropped from links and pictures; http,
// https, mailto and relative addresses stay.
func TestMarkdownToHTMLDropsUnsafeSchemes(t *testing.T) {
	for _, u := range []string{"javascript:alert(1)", "vbscript:msgbox(1)", "file:///etc/passwd", "data:text/html,x", "data:application/xhtml+xml,x"} {
		for _, src := range []string{"[a](" + u + ")", "![a](" + u + ")", "<" + u + ">"} {
			b, err := MarkdownToHTML([]byte(src), false, "")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), `="`+u) {
				t.Errorf("%q kept the address: %s", src, b)
			}
		}
	}
	for _, u := range []string{"https://example.com/a", "http://example.com/", "mailto:a@example.com", "docs/a.md"} {
		b, _ := MarkdownToHTML([]byte("[a]("+u+")"), false, "")
		if !strings.Contains(string(b), `href="`+u+`"`) {
			t.Errorf("%q dropped: %s", u, b)
		}
	}
	// A picture in data:image (png, gif, jpeg, webp) is kept: goldmark lets it
	// through as a picture, which runs no code.
	if b, _ := MarkdownToHTML([]byte("![a](data:image/png;base64,AA==)"), false, ""); !strings.Contains(string(b), `src="data:image/png`) {
		t.Errorf("data:image picture dropped: %s", b)
	}
}

// A spine that names one document many times reads and lists it once, and
// its text is in the book once.
func TestReadEPUBReadsEachSpineItemOnce(t *testing.T) {
	spine := `<spine><itemref idref="c1"/><itemref idref="c1"/><itemref idref="c2"/><itemref idref="c1"/></spine>`
	repeated := strings.Replace(opf, opf[strings.Index(opf, "<spine>"):strings.Index(opf, "</spine>")+len("</spine>")], spine, 1)
	raw := epub(t, "META-INF/container.xml", container, "OEBPS/content.opf", repeated,
		"OEBPS/text/one.xhtml", `<html><body><h1>One</h1><p>First chapter text.</p></body></html>`,
		"OEBPS/text/two b.xhtml", `<html><body><h2>Two</h2><p>Second.</p></body></html>`)
	b, err := ReadEPUB(bytes.NewReader(raw), int64(len(raw)), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Chapters) != 2 || b.Chapters[0].Heading != "One" || b.Chapters[1].Heading != "Two" {
		t.Errorf("chapters: %+v", b.Chapters)
	}
	if n := strings.Count(b.Text, "First chapter text."); n != 1 {
		t.Errorf("the chapter text is in the book %d times:\n%s", n, b.Text)
	}
}

// A long description is cut on a character boundary, never inside one.
func TestReadEPUBCutsTheDescriptionOnACharacter(t *testing.T) {
	desc := strings.Repeat("a", maxDescription-1) + "é and more"
	withDesc := strings.Replace(opf, "</metadata>", "<dc:description>"+desc+"</dc:description></metadata>", 1)
	raw := epub(t, "META-INF/container.xml", container, "OEBPS/content.opf", withDesc)
	b, err := ReadEPUB(bytes.NewReader(raw), int64(len(raw)), false)
	if err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(b.Description) || b.Description != strings.Repeat("a", maxDescription-1)+"..." {
		t.Errorf("description cut to %q (valid UTF-8: %v)", b.Description[len(b.Description)-8:], utf8.ValidString(b.Description))
	}
	if got := cutText("héllo", 2); got != "h..." {
		t.Errorf("cutText = %q", got)
	}
}

// Reading a message for its text keeps no attachment in memory: the parts
// are read as streams, and an attachment is only counted.
func TestReadMessageStreamsTheAttachments(t *testing.T) {
	const size = 8 << 20
	blob := bytes.Repeat([]byte{0xa5}, size)
	enc := base64.StdEncoding.EncodeToString(blob)
	var b strings.Builder
	b.WriteString("From: a@example.com\r\nTo: b@example.com\r\nSubject: big\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=XX\r\n\r\n--XX\r\nContent-Type: text/plain\r\n\r\nhello\r\n" +
		"--XX\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=big.bin\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n")
	for i := 0; i < len(enc); i += 76 {
		b.WriteString(enc[i:min(i+76, len(enc))] + "\r\n")
	}
	b.WriteString("--XX--\r\n")
	raw := []byte(b.String())

	allocated := func(withData bool) (uint64, *Message) {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		m, err := ReadMessage(raw, withData)
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Fatal(err)
		}
		return after.TotalAlloc - before.TotalAlloc, m
	}
	streamed, m := allocated(false)
	if len(m.Attachments) != 1 || m.Attachments[0].Size != size || m.Attachments[0].Data() != nil || strings.TrimSpace(m.Text) != "hello" {
		t.Fatalf("message without data: %+v", m.Attachments)
	}
	kept, m := allocated(true)
	if len(m.Attachments[0].Data()) != size {
		t.Fatalf("message with data keeps %d bytes", len(m.Attachments[0].Data()))
	}
	if streamed > size/4 || kept < size {
		t.Errorf("allocated %d bytes without data and %d with; want under %d without", streamed, kept, size/4)
	}
}

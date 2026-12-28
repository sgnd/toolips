package markupx

import (
	"bytes"
	"testing"
)

// Any Markdown converts without a panic, and the HTML is safe.
func FuzzMarkdownToHTML(f *testing.F) {
	for _, s := range []string{"# a", "[a](javascript:x)", "<script>x</script>", "| a |\n|---|\n| b |", "> - [ ] x", "~~a~~ **b** *c*", "```\nx\n```"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		h, err := MarkdownToHTML(b, true, "")
		if err != nil {
			t.Fatalf("%q: %v", b, err)
		}
		if err := CheckSafe(h); err != nil {
			t.Fatalf("%q gave unsafe HTML %s", b, h)
		}
		if _, err := FormatMarkdown(b); err != nil {
			t.Fatalf("format %q: %v", b, err)
		}
	})
}

// Any bytes read as a message give a message or ErrMessage, never a panic.
func FuzzReadMessage(f *testing.F) {
	f.Add([]byte("From: a@example.com\nContent-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: text/plain\nContent-Transfer-Encoding: base64\n\naGk=\n--b--\n"))
	f.Add([]byte("From: a@example.com\nContent-Type: text/html; charset=latin1\nContent-Transfer-Encoding: quoted-printable\n\n<p>=E9</p>"))
	f.Add([]byte("From: a\n\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := ReadMessage(b, true)
		if err != nil {
			return
		}
		if len(m.Text) > MaxBodyText || m.Parts > MaxParts {
			t.Fatalf("over a cap: %d bytes of text, %d parts", len(m.Text), m.Parts)
		}
	})
}

// Any container and package file give a book or ErrEPUB, never a panic.
func FuzzReadEPUB(f *testing.F) {
	f.Add([]byte(container), []byte(opf))
	f.Add([]byte(`<container><rootfiles><rootfile full-path="../x"/></rootfiles></container>`), []byte(`<package><spine><itemref idref="a"/></spine></package>`))
	f.Fuzz(func(t *testing.T, c, o []byte) {
		raw := epub(t, "META-INF/container.xml", string(c), "OEBPS/content.opf", string(o),
			"OEBPS/text/one.xhtml", "<h1>One</h1>")
		b, err := ReadEPUB(bytes.NewReader(raw), int64(len(raw)), true)
		if err != nil {
			return
		}
		if len(b.Chapters) > MaxChapters || len(b.Text) > MaxBookText {
			t.Fatalf("over a cap: %d chapters", len(b.Chapters))
		}
	})
}

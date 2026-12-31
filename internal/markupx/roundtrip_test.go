package markupx

import (
	"html"
	"math/rand/v2"
	"net/url"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"

	"github.com/sgnd/toolips/internal/webx"
)

// The pieces of the generated pages. The texts and addresses hold what
// Markdown reads as marks; xx:y is an address that no page here links to.
var (
	pageTags = []string{
		"p", "div", "b", "i", "del", "s", "code", "pre", "blockquote", "h2", "span", "marquee", "a", "ul", "ol", "table",
	}
	pageTexts = []string{
		"a", " ", "a b", "[x](xx:y)", "![x](xx:y)", "<xx:y>", "<u>x</u>", "[x]: xx:y", "[x]", "(xx:y)", "`", "``", "```", "\\",
		"a\\", "!", "~", "~~~", "|", "a|b", "- ", "1. ", "---", "===", "+ a", "# a", "> a", "*", "**", "_", "&lt;u&gt;", "&#60;",
		"&", "colon;", "\r", "\n", "    a", ":---", "\"", "[", "]", "](xx:y)", "`](xx:y)",
	}
	pageAddresses = []string{
		"a.html", "script", "b c", "/p?`", "/p?\\", "/p?`\\", "#f)", "?x=[y](xx:y)", "/p?&copy;", "xx&colon;y", "/p?\"z\"", "/p?|",
		"https://e.example/(a)", "https://e.example/?`\\", "https://e.example/&copy;", "mailto:a@e.example", "xx:y",
	}
	pageTitles = []string{"", "", "T", "\"", "\\", "`", "[x](xx:y)", "](xx:y)", "|", "<u>", "&quot;"}
)

// maker writes a page from data: each byte picks the next piece.
type maker struct {
	data []byte
	b    strings.Builder
}

func (m *maker) pick(n int) int {
	if len(m.data) == 0 {
		return 0
	}
	v := int(m.data[0]) % n
	m.data = m.data[1:]
	return v
}

func (m *maker) from(list []string) string { return html.EscapeString(list[m.pick(len(list))]) }

func (m *maker) nodes(depth int) {
	for n := 1 + m.pick(4); n > 0 && len(m.data) > 0; n-- {
		kind := m.pick(10)
		switch {
		case kind < 4 || depth > 5:
			m.b.WriteString(m.from(pageTexts))
		case kind == 4:
			m.b.WriteString(`<img src="` + m.from(pageAddresses) + `" alt="` + m.from(pageTexts) + `" title="` + m.from(pageTitles) + `">`)
		case kind == 5:
			m.b.WriteString([]string{"<br>", "<hr>", "<!-- c -->", `<input type="checkbox">`}[m.pick(4)])
		default:
			m.element(pageTags[m.pick(len(pageTags))], depth)
		}
	}
}

func (m *maker) element(tag string, depth int) {
	open, end := "<"+tag+">", "</"+tag+">"
	switch tag {
	case "a":
		open = `<a href="` + m.from(pageAddresses) + `" title="` + m.from(pageTitles) + `">`
	case "ul", "ol":
		open, end = open+"<li>", "</li>"+end
	case "table":
		open, end = open+"<tr><td>", "</td></tr>"+end
	}
	m.b.WriteString(open)
	m.nodes(depth + 1)
	if tag == "table" && m.pick(2) == 1 {
		m.b.WriteString("</td><td>")
		m.nodes(depth + 1)
	}
	m.b.WriteString(end)
}

// written are the elements that Markdown has a mark for, and the ones every
// parsed page has.
var written = map[string]bool{
	"html": true, "head": true, "body": true, "p": true, "h2": true, "ul": true, "ol": true, "li": true, "input": true,
	"a": true, "img": true, "strong": true, "em": true, "del": true, "code": true, "pre": true, "blockquote": true,
	"table": true, "thead": true, "tbody": true, "tr": true, "th": true, "td": true, "hr": true, "br": true,
}

// addresses are those of the links and images of a page, percent-encoding
// undone, and names are its elements.
func addresses(t *testing.T, page string) (links, images, names map[string]bool) {
	t.Helper()
	doc, err := webx.Parse([]byte(page))
	if err != nil {
		t.Skip("the page nests too deep for the parser")
	}
	links, images, names = map[string]bool{}, map[string]bool{}, map[string]bool{}
	for n := range doc.Descendants() {
		if n.Type != xhtml.ElementNode {
			continue
		}
		names[n.Data] = true
		for _, a := range n.Attr {
			v, err := url.PathUnescape(a.Val)
			if err != nil {
				v = a.Val
			}
			switch n.Data + " " + a.Key {
			case "a href":
				links[v] = true
			case "img src":
				images[v] = true
			}
		}
	}
	return links, images, names
}

// A page written as Markdown and read back has no link, image or element
// that the page did not have as one: its texts, titles and addresses stay
// what they are. Each seed is a page; a normal test run reads them all.
func FuzzHTMLToMarkdownAddsNothing(f *testing.F) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		seed := make([]byte, 8+r.IntN(60))
		for i := range seed {
			seed[i] = byte(r.IntN(256))
		}
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		m := &maker{data: data[:min(len(data), 400)]}
		for len(m.data) > 0 {
			m.nodes(0)
		}
		page := m.b.String()
		links, images, _ := addresses(t, page)
		doc, err := webx.Parse([]byte(page))
		if err != nil {
			t.Fatal(err)
		}
		md := webx.MarkdownDocument(doc)
		back, err := render([]byte(md), false)
		if err != nil {
			t.Fatal(err)
		}
		gotLinks, gotImages, names := addresses(t, string(back))
		for a := range gotLinks {
			if !links[a] || a == "xx:y" {
				t.Errorf("a new link to %q\npage: %s\nMarkdown:\n%s", a, page, md)
			}
		}
		for a := range gotImages {
			if !images[a] || a == "xx:y" {
				t.Errorf("a new image %q\npage: %s\nMarkdown:\n%s", a, page, md)
			}
		}
		for n := range names {
			if !written[n] {
				t.Errorf("a new element <%s>\npage: %s\nMarkdown:\n%s", n, page, md)
			}
		}
	})
}

// Package webx reads web pages: their main text as Markdown, their links,
// headings and meta data, the facts a page check looks at, robots.txt and
// sitemaps. It parses only; fetching is internal/secx's job.
package webx

import (
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// maxDepth is the deepest element the converter walks into; the content of
// deeper elements is left out.
const maxDepth = 256

// skipped are the elements whose content is never text of the page.
var skipped = map[atom.Atom]bool{
	atom.Head: true, atom.Script: true, atom.Style: true, atom.Noscript: true,
	atom.Template: true, atom.Svg: true, atom.Math: true, atom.Iframe: true,
	atom.Object: true, atom.Embed: true, atom.Canvas: true, atom.Select: true,
	atom.Button: true, atom.Input: true, atom.Textarea: true, atom.Dialog: true,
}

// aroundMain are the elements left out when the converter falls back to
// the whole body: navigation and other parts around the main content.
var aroundMain = map[atom.Atom]bool{
	atom.Nav: true, atom.Aside: true, atom.Footer: true, atom.Header: true, atom.Form: true,
}

// Markdown writes the main content of doc as Markdown: the first <main>,
// else the first <article>, else the element with role="main", else the
// body without its navigation, header, footer, side parts and forms. base
// resolves relative links and images; a link that is not http, https or
// mailto keeps its text only.
func Markdown(doc *html.Node, base *url.URL) string {
	root, whole := MainContent(doc)
	m := &mdWriter{base: base, whole: whole}
	m.block(root, 0)
	return strings.TrimSpace(m.b.String()) + "\n"
}

// MarkdownDocument writes all of doc's body as Markdown, as for a file on
// disk: navigation, header, footer, side parts and forms are kept (their
// buttons and fields are not), and a relative link or image keeps its
// relative address; an absolute one must be http, https or mailto.
func MarkdownDocument(doc *html.Node) string {
	root := doc
	if b := first(doc, func(n *html.Node) bool { return n.DataAtom == atom.Body }); b != nil {
		root = b
	}
	m := &mdWriter{}
	m.block(root, 0)
	return strings.TrimSpace(m.b.String()) + "\n"
}

// MainContent is the node Markdown converts, and whether it is the whole
// body (or the document when there is no body).
func MainContent(doc *html.Node) (*html.Node, bool) {
	for _, find := range []func(*html.Node) bool{
		func(n *html.Node) bool { return n.DataAtom == atom.Main },
		func(n *html.Node) bool { return n.DataAtom == atom.Article },
		func(n *html.Node) bool { return attr(n, "role") == "main" },
	} {
		if n := first(doc, find); n != nil {
			return n, false
		}
	}
	if b := first(doc, func(n *html.Node) bool { return n.DataAtom == atom.Body }); b != nil {
		return b, true
	}
	return doc, true
}

// first is the first element under n, in document order, that match
// accepts; it does not look inside skipped elements.
func first(n *html.Node, match func(*html.Node) bool) *html.Node {
	var found *html.Node
	walk(n, 0, func(c *html.Node, _ int) bool {
		if found != nil {
			return false
		}
		if c.Type == html.ElementNode && match(c) {
			found = c
			return false
		}
		return !(c.Type == html.ElementNode && skipped[c.DataAtom] && c.DataAtom != atom.Head)
	})
	return found
}

// walk calls visit for n and, while visit says so, for its children, down
// to maxDepth levels.
func walk(n *html.Node, depth int, visit func(*html.Node, int) bool) {
	if depth > maxDepth || !visit(n, depth) {
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, depth+1, visit)
	}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val
		}
	}
	return ""
}

// mdWriter builds the Markdown. Blocks are separated by a blank line; the
// prefix is what each new line of the current block starts with (list
// indents and quote marks).
type mdWriter struct {
	b      strings.Builder
	base   *url.URL
	whole  bool
	prefix string
	last   string          // the prefix of the block written last
	inline strings.Builder // the text of the block being built
	inPre  bool
}

// flush ends the block being built: its text, each line with the prefix.
func (m *mdWriter) flush() {
	t := strings.TrimSpace(m.inline.String())
	m.inline.Reset()
	if t == "" {
		return
	}
	m.para(t)
}

// para writes t as a block: a blank line before it, and the prefix in front
// of each line.
func (m *mdWriter) para(t string) {
	if m.b.Len() > 0 {
		// The blank line between two blocks keeps the quote marks both
		// blocks share.
		shared := m.prefix
		if len(m.last) < len(shared) {
			shared = m.last
		}
		m.b.WriteString("\n" + strings.TrimRight(shared, " ") + "\n")
	}
	m.last = m.prefix
	for i, line := range strings.Split(t, "\n") {
		if i > 0 {
			m.b.WriteString("\n")
		}
		m.b.WriteString(m.prefix + line)
	}
}

func (m *mdWriter) children(n *html.Node, depth int) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		m.node(c, depth+1)
	}
}

// block converts n and its children as one or more blocks.
func (m *mdWriter) block(n *html.Node, depth int) {
	m.children(n, depth)
	m.flush()
}

func (m *mdWriter) node(n *html.Node, depth int) {
	if depth > maxDepth {
		return
	}
	switch n.Type {
	case html.TextNode:
		if m.inPre {
			m.inline.WriteString(n.Data)
			return
		}
		m.text(n.Data)
		return
	case html.ElementNode:
	default:
		m.children(n, depth)
		return
	}
	a := n.DataAtom
	if skipped[a] || (m.whole && aroundMain[a]) || hasAttr(n, "hidden") {
		return
	}
	switch a {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		m.flush()
		level := int(n.Data[1] - '0')
		if t := m.inlineOf(n, depth); t != "" {
			m.para(strings.Repeat("#", level) + " " + oneLine(t))
		}
	case atom.P, atom.Div, atom.Section, atom.Article, atom.Main, atom.Header,
		atom.Footer, atom.Nav, atom.Aside, atom.Figure, atom.Figcaption, atom.Address,
		atom.Details, atom.Summary, atom.Dl, atom.Dt, atom.Dd, atom.Form, atom.Fieldset, atom.Center:
		m.flush()
		m.children(n, depth)
		m.flush()
	case atom.Br:
		m.inline.WriteString("\n")
	case atom.Hr:
		m.flush()
		m.para("---")
	case atom.Pre:
		m.flush()
		m.inPre = true
		m.children(n, depth)
		m.inPre = false
		code := strings.Trim(m.inline.String(), "\n")
		m.inline.Reset()
		fence := "```"
		for strings.Contains(code, fence) {
			fence += "`"
		}
		m.para(fence + "\n" + code + "\n" + fence)
	case atom.Blockquote:
		m.flush()
		old := m.prefix
		m.prefix += "> "
		m.children(n, depth)
		m.flush()
		m.prefix = old
	case atom.Ul, atom.Ol:
		m.flush()
		m.list(n, depth)
	case atom.Table:
		m.flush()
		m.table(n, depth)
	case atom.A:
		t := m.inlineOf(n, depth)
		href := m.link(attr(n, "href"))
		switch {
		case t == "" && href == "":
		case href == "":
			m.inline.WriteString(t)
		case t == "":
			m.apart()
			m.inline.WriteString("<" + href + ">")
		default:
			m.apart()
			m.inline.WriteString("[" + oneLine(t) + "](" + href + ")")
		}
	case atom.Img:
		if src := m.link(attr(n, "src")); src != "" && !strings.HasPrefix(src, "mailto:") {
			m.apart()
			m.inline.WriteString("![" + escape(oneLine(attr(n, "alt"))) + "](" + src + ")")
		}
	case atom.Strong, atom.B:
		m.wrap(n, depth, "**")
	case atom.Em, atom.I:
		m.wrap(n, depth, "*")
	case atom.Del, atom.S:
		m.wrap(n, depth, "~~")
	case atom.Code, atom.Kbd, atom.Samp:
		if m.inPre {
			m.children(n, depth)
			return
		}
		t := strings.TrimSpace(textOf(n))
		if t == "" {
			return
		}
		tick := "`"
		for strings.Contains(t, tick) {
			tick += "`"
		}
		m.inline.WriteString(tick + oneLine(t) + tick)
	default:
		m.children(n, depth)
	}
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return true
		}
	}
	return false
}

// text adds a text node: runs of white space become one space, and the
// characters Markdown would read as marks are escaped.
func (m *mdWriter) text(s string) {
	if s == "" {
		return
	}
	words := strings.Join(strings.Fields(s), " ")
	if words == "" || isSpace(s[0]) {
		m.space()
	}
	if words == "" {
		return
	}
	m.inline.WriteString(escape(words))
	if isSpace(s[len(s)-1]) {
		m.space()
	}
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

// space adds one space unless the text built so far ends with one.
func (m *mdWriter) space() {
	t := m.inline.String()
	if t != "" && !strings.HasSuffix(t, " ") && !strings.HasSuffix(t, "\n") {
		m.inline.WriteString(" ")
	}
}

// apart adds a space when the text built so far ends with a link or an
// image, so the next one does not run into it.
func (m *mdWriter) apart() {
	if t := m.inline.String(); strings.HasSuffix(t, ")") || strings.HasSuffix(t, ">") {
		m.space()
	}
}

// inlineOf is the inline Markdown of n's children, built apart from the
// current block.
func (m *mdWriter) inlineOf(n *html.Node, depth int) string {
	saved := m.inline.String()
	m.inline.Reset()
	m.children(n, depth)
	t := strings.TrimSpace(m.inline.String())
	m.inline.Reset()
	m.inline.WriteString(saved)
	return t
}

func (m *mdWriter) wrap(n *html.Node, depth int, mark string) {
	if t := m.inlineOf(n, depth); t != "" {
		m.inline.WriteString(mark + t + mark)
	}
}

// list writes the items of a ul or ol as one block, a nested list
// indented under its item.
func (m *mdWriter) list(n *html.Node, depth int) {
	num := 1
	if s, err := strconv.Atoi(attr(n, "start")); err == nil && s >= 0 && s < 1e9 {
		num = s
	}
	var items []string
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || c.DataAtom != atom.Li {
			continue
		}
		mark := "- "
		if n.DataAtom == atom.Ol {
			mark = strconv.Itoa(num) + ". "
			num++
		}
		sub := &mdWriter{base: m.base, whole: m.whole}
		sub.block(c, depth+1)
		item := strings.TrimSpace(sub.b.String())
		if item == "" {
			continue
		}
		lines := strings.Split(item, "\n")
		pad := strings.Repeat(" ", len(mark))
		for i := range lines {
			switch {
			case i == 0:
				lines[i] = mark + lines[i]
			case lines[i] != "":
				lines[i] = pad + lines[i]
			}
		}
		items = append(items, strings.Join(lines, "\n"))
	}
	if len(items) > 0 {
		m.para(strings.Join(items, "\n"))
	}
}

// table writes a table as a pipe table; the first row is the header.
func (m *mdWriter) table(n *html.Node, depth int) {
	var rows [][]string
	walk(n, depth, func(c *html.Node, d int) bool {
		if c.Type != html.ElementNode {
			return false
		}
		if c.DataAtom == atom.Table && c != n {
			return false // a table inside a cell is read as its text
		}
		if c.DataAtom != atom.Tr {
			return true
		}
		var row []string
		for cell := c.FirstChild; cell != nil; cell = cell.NextSibling {
			if cell.Type == html.ElementNode && (cell.DataAtom == atom.Td || cell.DataAtom == atom.Th) {
				t := m.inlineOf(cell, d+1)
				row = append(row, oneLine(t))
			}
		}
		if len(row) > 0 {
			rows = append(rows, row)
		}
		return false
	})
	if len(rows) == 0 {
		return
	}
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	var b strings.Builder
	for i, r := range rows {
		for len(r) < cols {
			r = append(r, "")
		}
		b.WriteString("| " + strings.Join(r, " | ") + " |")
		if i == 0 {
			b.WriteString("\n|" + strings.Repeat(" --- |", cols))
		}
		if i < len(rows)-1 {
			b.WriteString("\n")
		}
	}
	m.para(b.String())
}

// link is ref resolved against the base: an absolute http, https or mailto
// URL, or "" for any other scheme or one that cannot be read. Spaces and
// parentheses are percent-encoded so the URL cannot end the Markdown link.
func (m *mdWriter) link(ref string) string {
	return Resolve(m.base, ref)
}

// Resolve is ref resolved against base, as link writes it: http, https and
// mailto only, else "". With base nil (a file on disk), a relative ref (a
// path, a query or a fragment, without a scheme or host) stays relative.
func Resolve(base *url.URL, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	switch u.Scheme {
	case "":
		if base != nil || u.Host != "" {
			return ""
		}
	case "http", "https":
		if u.Host == "" {
			return ""
		}
	case "mailto":
	default:
		return ""
	}
	return linkMarks.Replace(u.String())
}

// linkMarks are encoded in a URL so it cannot end the Markdown link.
var linkMarks = strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E", "|", "%7C", "\n", "", "\r", "", "\t", "")

// textOf is all the text under n, skipped elements left out.
func textOf(n *html.Node) string {
	var b strings.Builder
	walk(n, 0, func(c *html.Node, _ int) bool {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
		return !(c.Type == html.ElementNode && skipped[c.DataAtom])
	})
	return b.String()
}

// oneLine is s with every run of white space, line breaks too, as one
// space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// mdMarks are escaped in text so a page's words cannot become Markdown
// marks, links or HTML.
var mdMarks = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`",
	"[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`, "|", `\|`)

func escape(s string) string { return mdMarks.Replace(s) }

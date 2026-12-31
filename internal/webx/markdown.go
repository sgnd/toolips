// Package webx reads web pages: their main text as Markdown, their links,
// headings and meta data, the facts a page check looks at, robots.txt and
// sitemaps. It parses only; fetching is internal/secx's job.
package webx

import (
	"bytes"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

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
// buttons and fields are not), links and images keep their titles, and a
// relative link or image keeps its relative address; an absolute one must be
// http, https or mailto.
func MarkdownDocument(doc *html.Node) string {
	root := doc
	if b := first(doc, func(n *html.Node) bool { return n.DataAtom == atom.Body }); b != nil {
		root = b
	}
	m := &mdWriter{titles: true}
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
	titles bool   // links and images keep their title
	inCell bool   // the text is a table cell: one line, its pipes escaped
	inDel  bool   // the text is struck through
	inLink bool   // the text is the text of a link: no link inside it
	target string // the end of a link that each block gets: "](address)"
	prefix string
	last   string // the prefix of the block written last
	inline []byte // the text of the block being built
	code   int    // the length of inline just after a code span was written
}

// write adds s to the text of the block being built.
func (m *mdWriter) write(s string) { m.inline = append(m.inline, s...) }

// endsWith says whether the text of the block being built ends with s.
func (m *mdWriter) endsWith(s string) bool { return bytes.HasSuffix(m.inline, []byte(s)) }

// sub is a writer for a part built apart, such as a list item, with the
// settings of m.
func (m *mdWriter) sub() *mdWriter {
	return &mdWriter{base: m.base, whole: m.whole, titles: m.titles, inCell: m.inCell, inLink: m.inLink, target: m.target}
}

// flush ends the block being built: its text, each line with the prefix.
func (m *mdWriter) flush() {
	t := strings.TrimSpace(string(m.inline))
	m.inline, m.code = nil, 0
	if t == "" {
		return
	}
	if m.target != "" {
		m.para("[" + oneLine(t) + m.target)
		return
	}
	// Two breaks in a row end the paragraph: the first needs no spaces.
	t = strings.ReplaceAll(t, "  \n\n", "\n\n")
	if !m.inCell { // a cell never starts a line
		t = lineMark.ReplaceAllString(t, `\$1`)
		t = numberMark.ReplaceAllString(t, `$1\$2`)
	}
	m.para(t)
}

// lineMark and numberMark are text that Markdown reads as a mark only where
// a line starts: a list item, a rule, the line under a heading, the line
// under a table header; and the number of a list item. The marks this
// writer makes itself do not match.
var (
	lineMark   = regexp.MustCompile(`(?m)^([-+](?: |$)|[-:][-: ]*$|=+ *$)`)
	numberMark = regexp.MustCompile(`(?m)^(\d{1,9})([.)](?: |$))`)
)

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
		if line == "" {
			m.b.WriteString(strings.TrimRight(m.prefix, " "))
			continue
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
		m.text(n.Data)
		return
	case html.ElementNode:
	default:
		m.children(n, depth)
		return
	}
	a := n.DataAtom
	if isTaskBox(n) && !hasAttr(n, "hidden") {
		mark := "[ ] "
		if hasAttr(n, "checked") {
			mark = "[x] "
		}
		m.write(mark)
		return
	}
	if skipped[a] || (m.whole && aroundMain[a]) || hasAttr(n, "hidden") {
		return
	}
	switch a {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		m.flush()
		level := int(n.Data[1] - '0')
		if t := m.inlineOf(n, depth); t != "" {
			t = oneLine(t)
			if m.target != "" {
				t = "[" + t + m.target
			}
			if !m.inCell { // a cell holds no heading
				t = strings.Repeat("#", level) + " " + t
			}
			m.para(t)
		}
	case atom.P, atom.Div, atom.Section, atom.Article, atom.Main, atom.Header,
		atom.Footer, atom.Nav, atom.Aside, atom.Figure, atom.Figcaption, atom.Address,
		atom.Details, atom.Summary, atom.Dl, atom.Dt, atom.Dd, atom.Form, atom.Fieldset, atom.Center:
		m.flush()
		m.children(n, depth)
		m.flush()
	case atom.Br:
		m.lineBreak()
	case atom.Hr:
		m.flush()
		m.para("---")
	case atom.Pre:
		if m.inCell {
			m.space()
			m.codeSpan(m.preText(n, depth))
			return
		}
		m.flush()
		code := strings.Trim(m.preText(n, depth), "\n")
		fence := strings.Repeat("`", max(3, longestTicks(code)+1))
		m.para(fence + codeLanguage(n) + "\n" + code + "\n" + fence)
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
		if m.inCell {
			m.children(n, depth)
			return
		}
		m.flush()
		m.table(n, depth)
	case atom.Td, atom.Th: // of a table inside a cell
		m.children(n, depth)
		m.space()
	case atom.A:
		address := Resolve(m.base, attr(n, "href"))
		href := escapeEntities(address)
		if m.inLink || href == "" {
			// Markdown has no link inside a link: it would read the outer
			// one as text. The inner one keeps its text only.
			m.children(n, depth)
			return
		}
		m.inLink = true
		defer func() { m.inLink = false }()
		target := "](" + href + m.title(n) + ")"
		if hasBlock(n) {
			// Markdown has no link around blocks: each block in it gets one.
			m.flush()
			before := m.b.Len()
			m.target = target
			m.block(n, depth)
			m.target = ""
			if m.b.Len() > before {
				return
			}
		}
		t := m.inlineOf(n, depth)
		m.apart()
		switch {
		case t == "" && href == address && isAbsolute(address):
			m.write("<" + href + ">")
		default:
			if m.endsWith("!") { // else the link is an image
				m.inline = append(m.inline[:len(m.inline)-1], `\!`...)
			}
			m.write("[" + oneLine(t) + target)
		}
	case atom.Img:
		if src := escapeEntities(Resolve(m.base, attr(n, "src"))); src != "" && !strings.HasPrefix(src, "mailto:") {
			m.apart()
			m.write("![" + escape(oneLine(attr(n, "alt"))) + "](" + src + m.title(n) + ")")
		}
	case atom.Strong, atom.B:
		m.wrap(n, depth, "**")
	case atom.Em, atom.I:
		m.wrap(n, depth, "*")
	case atom.Del, atom.S:
		if m.inDel { // four tildes would start a code block
			m.children(n, depth)
			return
		}
		m.inDel = true
		m.wrap(n, depth, "~~")
		m.inDel = false
	case atom.Code, atom.Kbd, atom.Samp:
		m.codeSpan(textOf(n))
	default:
		m.children(n, depth)
	}
}

// ownLine are the elements that stand on a line of their own.
var ownLine = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Section: true, atom.Article: true, atom.Figure: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true,
	atom.Ul: true, atom.Ol: true, atom.Li: true, atom.Dl: true, atom.Dt: true, atom.Dd: true,
	atom.Table: true, atom.Tr: true, atom.Blockquote: true, atom.Pre: true, atom.Hr: true,
	atom.Main: true, atom.Header: true, atom.Footer: true, atom.Nav: true, atom.Aside: true,
	atom.Figcaption: true, atom.Address: true, atom.Details: true, atom.Summary: true,
	atom.Form: true, atom.Fieldset: true, atom.Center: true,
}

// preText is the text of the code block pre: its text as it is, a line end
// for each br, and each block element (ownLine) on lines of its own. Marks
// such as bold and links are left out: in code they would be text.
func (m *mdWriter) preText(pre *html.Node, depth int) string {
	var b strings.Builder
	apart := false // the next text starts a line
	write := func(s string) {
		if apart && b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") && !strings.HasPrefix(s, "\n") {
			b.WriteByte('\n')
		}
		apart = false
		b.WriteString(s)
	}
	var add func(n *html.Node, depth int)
	add = func(n *html.Node, depth int) {
		a := n.DataAtom
		switch {
		case depth > maxDepth:
			return
		case n.Type == html.TextNode:
			// A line may end in a carriage return, written as an entity.
			if s := lineEnds.Replace(n.Data); s != "" {
				write(s)
			}
			return
		case n.Type == html.ElementNode && (skipped[a] || (m.whole && aroundMain[a]) || hasAttr(n, "hidden")):
			return
		case a == atom.Br:
			if apart {
				write("")
			}
			b.WriteByte('\n')
			return
		}
		apart = apart || ownLine[a]
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			add(c, depth+1)
		}
		apart = apart || ownLine[a]
	}
	for c := pre.FirstChild; c != nil; c = c.NextSibling {
		add(c, depth+1)
	}
	return b.String()
}

var lineEnds = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// longestTicks is the length of the longest run of backticks in s.
func longestTicks(s string) int {
	longest, run := 0, 0
	for i := range len(s) {
		if s[i] != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	return longest
}

// codeSpan writes text as a code span.
func (m *mdWriter) codeSpan(text string) {
	t := oneLine(text)
	if t == "" {
		return
	}
	tick := strings.Repeat("`", longestTicks(t)+1)
	if strings.HasPrefix(t, "`") || strings.HasSuffix(t, "`") {
		t = " " + t + " " // Markdown takes one space off each end
	}
	if m.inCell {
		t = strings.ReplaceAll(t, "|", `\|`)
	}
	// Two code spans with nothing between would join their backticks.
	if m.code > 0 && m.code == len(m.inline) {
		m.space()
	}
	m.write(tick + t + tick)
	m.code = len(m.inline)
}

// codeLanguage is the language of the code block pre: NAME of a class
// language-NAME or lang-NAME on the code inside it, or on pre itself; ""
// when no class names one that can stand after a fence (isLanguage).
func codeLanguage(pre *html.Node) string {
	var nodes []*html.Node
	for c := pre.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.DataAtom == atom.Code {
			nodes = append(nodes, c)
		}
	}
	for _, n := range append(nodes, pre) {
		classes := strings.FieldsFunc(attr(n, "class"), func(r rune) bool { return r < unicode.MaxASCII && isSpace(byte(r)) })
		for _, class := range classes {
			name, ok := strings.CutPrefix(class, "language-")
			if !ok {
				name, ok = strings.CutPrefix(class, "lang-")
			}
			if ok && isLanguage(name) {
				return name
			}
		}
	}
	return ""
}

// isLanguage says whether s is a language name that is safe after a fence:
// letters, digits and + # - . _ , : / @ only. A backtick would break the
// fence, a space would start more words, and braces and = are marks to some
// readers ("{=html}" makes the code raw HTML in Pandoc).
func isLanguage(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("+#-._,:/@", r)
	})
}

// isTaskBox says whether n is the check box of a task list item: the first
// thing in a li, or in the paragraph a li starts with.
func isTaskBox(n *html.Node) bool {
	if n.DataAtom != atom.Input || !strings.EqualFold(attr(n, "type"), "checkbox") || !isFirst(n) {
		return false
	}
	p := n.Parent
	if p.DataAtom == atom.P && isFirst(p) {
		p = p.Parent
	}
	return p.DataAtom == atom.Li
}

// isFirst says whether n has a parent and only white space before it there.
func isFirst(n *html.Node) bool {
	for c := n.PrevSibling; c != nil; c = c.PrevSibling {
		if c.Type != html.TextNode || strings.TrimSpace(c.Data) != "" {
			return false
		}
	}
	return n.Parent != nil
}

// title is the title of the link or image n, as it stands after the
// address, or "" when it has none or titles are left out.
func (m *mdWriter) title(n *html.Node) string {
	t := oneLine(attr(n, "title"))
	if t == "" || !m.titles {
		return ""
	}
	return ` "` + escapeEntities(titleMarks.Replace(t)) + `"`
}

// titleMarks are escaped in a title so it cannot end early, end a table
// cell, start a code span, or read as a link or HTML.
var titleMarks = strings.NewReplacer("`", "\\`", "[", `\[`, "]", `\]`, `\`, `\\`, `"`, `\"`, "<", `\<`, ">", `\>`, "|", `\|`)

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return true
		}
	}
	return false
}

// text adds the text s: runs of white space become one space, and the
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
	m.write(escape(words))
	if isSpace(s[len(s)-1]) {
		m.space()
	}
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

// space adds one space unless the text built so far ends with one.
func (m *mdWriter) space() {
	if len(m.inline) > 0 && !m.endsWith(" ") && !m.endsWith("\n") {
		m.write(" ")
	}
}

// lineBreak breaks the line inside a block: two spaces before the line end,
// since Markdown reads a bare one as a space. Two breaks in a row make an
// empty line, and more make no more of them.
func (m *mdWriter) lineBreak() {
	switch {
	case len(m.inline) == 0:
		m.write("\n")
	case m.endsWith("\n\n"):
	case m.endsWith("\n"):
		m.write("\n")
	case m.endsWith(" "): // space leaves one at most
		m.write(" \n")
	default:
		m.write("  \n")
	}
}

// apart adds a space when the text built so far ends with a link or an
// image, so the next one does not run into it.
func (m *mdWriter) apart() {
	if m.endsWith(")") || m.endsWith(">") {
		m.space()
	}
}

// inlineOf is the inline Markdown of n's children, built apart from the
// current block.
func (m *mdWriter) inlineOf(n *html.Node, depth int) string {
	inline, code := m.inline, m.code
	m.inline, m.code = nil, 0
	m.children(n, depth)
	t := strings.TrimSpace(string(m.inline))
	m.inline, m.code = inline, code
	return t
}

func (m *mdWriter) wrap(n *html.Node, depth int, mark string) {
	if t := m.inlineOf(n, depth); t != "" {
		m.write(mark + t + mark)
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
		sub := m.sub()
		sub.block(c, depth+1)
		item := strings.TrimSpace(sub.b.String())
		if item == "" {
			continue
		}
		lines := strings.Split(item, "\n")
		if lines[0] == "---" {
			lines[0] = "***" // "- ---" is one rule, not a rule in an item
		}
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

// table writes a table as a pipe table; the first row is the header, and
// its cells say how each column is aligned.
func (m *mdWriter) table(n *html.Node, depth int) {
	var rows [][]string
	var rules []string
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
				sub := m.sub()
				sub.inCell = true
				sub.block(cell, d+1)
				row = append(row, oneLine(sub.b.String()))
				if len(rows) == 0 {
					rules = append(rules, columnRule(cell))
				}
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
	for len(rules) < cols {
		rules = append(rules, "---")
	}
	var b strings.Builder
	for i, r := range rows {
		for len(r) < cols {
			r = append(r, "")
		}
		b.WriteString("| " + strings.Join(r, " | ") + " |")
		if i == 0 {
			b.WriteString("\n| " + strings.Join(rules, " | ") + " |")
		}
		if i < len(rows)-1 {
			b.WriteString("\n")
		}
	}
	m.para(b.String())
}

// columnRule is the mark under a header cell: "---", with a colon on the
// side its align attribute or text-align style names, or on both for center.
func columnRule(cell *html.Node) string {
	align := attr(cell, "align")
	for _, decl := range strings.Split(attr(cell, "style"), ";") {
		if k, v, ok := strings.Cut(decl, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "text-align") {
			align = v
		}
	}
	switch strings.ToLower(strings.TrimSpace(align)) {
	case "left":
		return ":---"
	case "right":
		return "---:"
	case "center":
		return ":---:"
	}
	return "---"
}

// isAbsolute says whether address, a result of Resolve, has a scheme.
func isAbsolute(address string) bool {
	return strings.HasPrefix(address, "http://") || strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "mailto:")
}

// hasBlock says whether an element inside n stands on a line of its own.
func hasBlock(n *html.Node) bool {
	found := false
	walk(n, 0, func(c *html.Node, _ int) bool {
		found = found || (c != n && ownLine[c.DataAtom])
		return !found
	})
	return found
}

// Resolve is ref resolved against base: an http, https or mailto address,
// or "" for any other scheme or one that cannot be read. What could end a
// Markdown link is percent-encoded. With base nil (a file on disk), a
// relative ref (a path, a query or a fragment, without a scheme or host)
// stays relative.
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
var linkMarks = strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E", "|", "%7C", "\n", "", "\r", "", "\t", "", "`", "%60", `\`, "%5C")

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
	"[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`, "|", `\|`, "~", `\~`)

func escape(s string) string { return escapeEntities(mdMarks.Replace(s)) }

// entity is what Markdown reads as one character, such as &copy; or &#169;.
// In text, mdMarks has escaped the # already, so only names are left.
var entity = regexp.MustCompile(`&(#?[A-Za-z0-9]+;)`)

func escapeEntities(s string) string { return entity.ReplaceAllString(s, `\&$1`) }

package markupx

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// maxDepth is the deepest element FormatHTML indents; deeper elements are
// written on the line of their parent, as they are.
const maxDepth = 256

// blocks are the elements FormatHTML puts on lines of their own.
var blocks = map[atom.Atom]bool{
	atom.Html: true, atom.Head: true, atom.Body: true, atom.Title: true, atom.Meta: true, atom.Link: true,
	atom.Base: true, atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Template: true,
	atom.Main: true, atom.Header: true, atom.Footer: true, atom.Nav: true, atom.Section: true,
	atom.Article: true, atom.Aside: true, atom.Div: true, atom.P: true, atom.H1: true, atom.H2: true,
	atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true, atom.Ul: true, atom.Ol: true,
	atom.Li: true, atom.Dl: true, atom.Dt: true, atom.Dd: true, atom.Table: true, atom.Thead: true,
	atom.Tbody: true, atom.Tfoot: true, atom.Tr: true, atom.Td: true, atom.Th: true,
	atom.Caption: true, atom.Colgroup: true, atom.Col: true, atom.Blockquote: true, atom.Pre: true,
	atom.Figure: true, atom.Figcaption: true, atom.Form: true, atom.Fieldset: true, atom.Legend: true,
	atom.Hr: true, atom.Address: true, atom.Details: true, atom.Summary: true, atom.Dialog: true,
	atom.Select: true, atom.Option: true, atom.Optgroup: true, atom.Textarea: true, atom.Video: true,
	atom.Audio: true, atom.Source: true, atom.Picture: true, atom.Iframe: true, atom.Canvas: true,
	atom.Svg: true, atom.Math: true, atom.Menu: true, atom.Center: true,
}

// verbatim are the elements whose content FormatHTML writes as it is: white
// space in them is part of the content.
var verbatim = map[atom.Atom]bool{
	atom.Pre: true, atom.Textarea: true, atom.Script: true, atom.Style: true, atom.Svg: true, atom.Math: true,
}

// FormatHTML writes doc again: each block element on its own line, indented
// by indent per level, and every run of white space between words as one
// space; the content of pre, textarea, script, style, svg and math stays as
// it is. With minify it writes no line breaks or indents, and leaves out
// comments. The parser has already added the html, head and body elements
// a document without them gets.
func FormatHTML(doc *html.Node, indent string, minify bool) ([]byte, error) {
	f := &htmlFormatter{indent: indent, minify: minify}
	if minify {
		f.indent = ""
	}
	for c := doc.FirstChild; c != nil; c = c.NextSibling {
		if err := f.node(c, 0); err != nil {
			return nil, err
		}
	}
	if !minify {
		return f.b.Bytes(), nil
	}
	return append(bytes.TrimSpace(f.b.Bytes()), '\n'), nil
}

type htmlFormatter struct {
	b      bytes.Buffer
	indent string
	minify bool
}

// line writes s on a line of its own at depth.
func (f *htmlFormatter) line(depth int, s string) {
	if f.minify {
		f.b.WriteString(s)
		return
	}
	f.b.WriteString(strings.Repeat(f.indent, depth) + s + "\n")
}

func isBlock(n *html.Node) bool {
	switch n.Type {
	case html.ElementNode:
		return blocks[n.DataAtom]
	case html.CommentNode, html.DoctypeNode:
		return true
	}
	return false
}

func (f *htmlFormatter) node(n *html.Node, depth int) error {
	switch n.Type {
	case html.DoctypeNode:
		s, err := renderOne(n)
		if err != nil {
			return err
		}
		f.line(depth, s)
		return nil
	case html.CommentNode:
		if f.minify {
			return nil
		}
		s, err := renderOne(n)
		if err != nil {
			return err
		}
		f.line(depth, s)
		return nil
	case html.ElementNode:
	default:
		return nil
	}
	if verbatim[n.DataAtom] || depth >= maxDepth {
		s, err := renderOne(n)
		if err != nil {
			return err
		}
		f.line(depth, s)
		return nil
	}
	open, closing := tags(n)
	hasBlock := false
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		hasBlock = hasBlock || isBlock(c)
	}
	if !hasBlock {
		in, err := inline(n.FirstChild, nil)
		if err != nil {
			return err
		}
		f.line(depth, open+strings.TrimSpace(in)+closing)
		return nil
	}
	f.line(depth, open)
	for c := n.FirstChild; c != nil; {
		if isBlock(c) {
			if err := f.node(c, depth+1); err != nil {
				return err
			}
			c = c.NextSibling
			continue
		}
		end := c
		for end != nil && !isBlock(end) {
			end = end.NextSibling
		}
		in, err := inline(c, end)
		if err != nil {
			return err
		}
		if t := strings.TrimSpace(in); t != "" {
			f.line(depth+1, t)
		}
		c = end
	}
	if closing != "" {
		f.line(depth, closing)
	}
	return nil
}

// tags are the start and end tag of n; a void element has no end tag.
func tags(n *html.Node) (string, string) {
	var b strings.Builder
	b.WriteString("<" + n.Data)
	for _, a := range n.Attr {
		key := a.Key
		if a.Namespace != "" {
			key = a.Namespace + ":" + key
		}
		b.WriteString(" " + key + `="` + escapeAttr(a.Val) + `"`)
	}
	b.WriteString(">")
	if voids[n.DataAtom] {
		return b.String(), ""
	}
	return b.String(), "</" + n.Data + ">"
}

var voids = map[atom.Atom]bool{
	atom.Area: true, atom.Base: true, atom.Br: true, atom.Col: true, atom.Embed: true, atom.Hr: true,
	atom.Img: true, atom.Input: true, atom.Link: true, atom.Meta: true, atom.Source: true,
	atom.Track: true, atom.Wbr: true,
}

var attrEscaper = strings.NewReplacer("&", "&amp;", `"`, "&quot;", "\u00a0", "&nbsp;")

func escapeAttr(s string) string { return attrEscaper.Replace(s) }

// inline renders the nodes from c up to end (not included), every run of
// white space outside verbatim elements as one space.
func inline(c, end *html.Node) (string, error) {
	var b strings.Builder
	for ; c != end; c = c.NextSibling {
		s, err := renderOne(c)
		if err != nil {
			return "", err
		}
		if c.Type == html.ElementNode && verbatim[c.DataAtom] {
			b.WriteString(s)
			continue
		}
		b.WriteString(collapse(s))
	}
	return b.String(), nil
}

// collapse makes each run of white space in s one space.
func collapse(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	if space {
		b.WriteByte(' ')
	}
	return b.String()
}

func renderOne(n *html.Node) (string, error) {
	var b bytes.Buffer
	if err := html.Render(&b, n); err != nil {
		return "", err
	}
	return b.String(), nil
}

// Words counts the words of the text under n: each text node apart, so
// two blocks never join into one word; scripts, styles and templates are
// left out.
func Words(n *html.Node) int {
	if n.Type == html.ElementNode && (n.DataAtom == atom.Script || n.DataAtom == atom.Style || n.DataAtom == atom.Template || n.DataAtom == atom.Head) {
		return 0
	}
	if n.Type == html.TextNode {
		return len(strings.Fields(n.Data))
	}
	w := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w += Words(c)
	}
	return w
}

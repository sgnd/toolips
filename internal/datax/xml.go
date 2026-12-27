package datax

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// XML is read with encoding/xml in strict mode. It never fetches anything
// and knows only the five predefined entities; a DOCTYPE that declares an
// entity is refused before any is read, so neither an external entity
// (XXE) nor an expanding one ("billion laughs") can reach a parser.

// xmlNode is one node of a parsed XML document.
type xmlNode struct {
	kind     xmlKind
	name     string     // element: the name as written, with its prefix
	attrs    []xml.Attr // element: in the order written
	text     string     // text, comment, processing instruction, directive
	target   string     // processing instruction
	children []*xmlNode
}

type xmlKind int

const (
	xmlElement xmlKind = iota
	xmlText
	xmlComment
	xmlProcInst
	xmlDirective
)

var xmlEntityDecl = regexp.MustCompile(`<!ENTITY|<!ATTLIST`)

func xmlName(n xml.Name) string {
	if n.Space != "" {
		return n.Space + ":" + n.Local
	}
	return n.Local
}

// parseXML reads one XML document into a list of top-level nodes. Nesting
// deeper than MaxDepth is ErrTooComplex; an entity declaration is
// ErrUnsupported.
func parseXML(b []byte) ([]*xmlNode, error) {
	if err := invalidUTF8(b); err != nil {
		return nil, err
	}
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.Strict = true
	dec.CharsetReader = func(label string, _ io.Reader) (io.Reader, error) {
		return nil, fmt.Errorf("the encoding %q is not supported; only UTF-8 is", label)
	}
	at := func(msg string) error {
		line, col := lineCol(b, int(dec.InputOffset()))
		return &SyntaxError{Line: line, Column: col, Msg: msg}
	}
	var top []*xmlNode
	var stack []*xmlNode
	roots := 0
	add := func(n *xmlNode) {
		if len(stack) == 0 {
			top = append(top, n)
			return
		}
		p := stack[len(stack)-1]
		p.children = append(p.children, n)
	}
	for {
		tok, err := dec.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var se *xml.SyntaxError
			if errors.As(err, &se) {
				return nil, &SyntaxError{Line: se.Line, Msg: se.Msg}
			}
			return nil, at(err.Error())
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if len(stack) == 0 {
				roots++
				if roots > 1 {
					return nil, at("more than one root element")
				}
			}
			if len(stack)+1 > MaxDepth {
				return nil, fmt.Errorf("%w: it nests deeper than %d levels", ErrTooComplex, MaxDepth)
			}
			n := &xmlNode{kind: xmlElement, name: xmlName(t.Name)}
			seen := map[string]bool{}
			for _, a := range t.Attr {
				k := xmlName(a.Name)
				if seen[k] {
					return nil, at(fmt.Sprintf("the attribute %q is written twice in one element", k))
				}
				seen[k] = true
				n.attrs = append(n.attrs, a)
			}
			add(n)
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) == 0 || stack[len(stack)-1].name != xmlName(t.Name) {
				return nil, at(fmt.Sprintf("the end tag </%s> does not match the open element", xmlName(t.Name)))
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) == 0 {
				if len(bytes.TrimSpace(t)) > 0 {
					return nil, at("text outside the root element")
				}
				continue
			}
			add(&xmlNode{kind: xmlText, text: string(t)})
		case xml.Comment:
			add(&xmlNode{kind: xmlComment, text: string(t)})
		case xml.ProcInst:
			add(&xmlNode{kind: xmlProcInst, target: t.Target, text: string(t.Inst)})
		case xml.Directive:
			if xmlEntityDecl.Match(t) {
				return nil, fmt.Errorf("%w: the DOCTYPE declares an entity or attribute default; toolips reads no DTD", ErrUnsupported)
			}
			add(&xmlNode{kind: xmlDirective, text: string(t)})
		}
	}
	if len(stack) > 0 {
		return nil, at(fmt.Sprintf("the input ends before </%s>", stack[len(stack)-1].name))
	}
	if roots == 0 {
		return nil, at("no root element")
	}
	return top, nil
}

// CheckXML says whether b is one well-formed XML document within the
// limits.
func CheckXML(b []byte) error {
	_, err := parseXML(b)
	return err
}

// XMLStyle is how FormatXML writes: Indent spaces per level, or one line
// when Minify is set.
type XMLStyle struct {
	Indent int
	Minify bool
}

// FormatXML writes the document again, indented or on one line. Text that
// is only white space between elements is dropped; an element that mixes
// text and elements keeps its content as written.
func FormatXML(b []byte, s XMLStyle) ([]byte, error) {
	top, err := parseXML(b)
	if err != nil {
		return nil, err
	}
	w := xmlWriter{style: s}
	for _, n := range top {
		w.node(n, 0, false)
	}
	if s.Minify {
		w.buf.WriteByte('\n')
	}
	return w.buf.Bytes(), nil
}

type xmlWriter struct {
	buf   bytes.Buffer
	style XMLStyle
}

func (w *xmlWriter) newline(depth int) {
	if w.style.Minify {
		return
	}
	w.buf.WriteString(strings.Repeat(" ", depth*w.style.Indent))
}

func (w *xmlWriter) end(inline bool) {
	if !inline && !w.style.Minify {
		w.buf.WriteByte('\n')
	}
}

func escapeXML(s string, attr bool) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			if attr {
				b.WriteString("&quot;")
			} else {
				b.WriteRune(r)
			}
		case '\n', '\r', '\t':
			if attr {
				fmt.Fprintf(&b, "&#x%X;", r)
			} else {
				b.WriteRune(r)
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// mixed says whether an element holds text that is not only white space.
func mixed(n *xmlNode) bool {
	for _, c := range n.children {
		if c.kind == xmlText && strings.TrimSpace(c.text) != "" {
			return true
		}
	}
	return false
}

// node writes n. Inside an element with text (inline), nothing is added
// around the nodes, so the text stays as written.
func (w *xmlWriter) node(n *xmlNode, depth int, inline bool) {
	if !inline {
		w.newline(depth)
	}
	switch n.kind {
	case xmlText:
		w.buf.WriteString(escapeXML(n.text, false))
	case xmlComment:
		w.buf.WriteString("<!--" + n.text + "-->")
	case xmlProcInst:
		w.buf.WriteString("<?" + n.target)
		if n.text != "" {
			w.buf.WriteString(" " + n.text)
		}
		w.buf.WriteString("?>")
	case xmlDirective:
		w.buf.WriteString("<!" + n.text + ">")
	case xmlElement:
		w.buf.WriteString("<" + n.name)
		for _, a := range n.attrs {
			w.buf.WriteString(" " + xmlName(a.Name) + `="` + escapeXML(a.Value, true) + `"`)
		}
		kids := n.children
		if !mixed(n) {
			kids = nil
			for _, c := range n.children {
				if c.kind != xmlText {
					kids = append(kids, c)
				}
			}
		}
		if len(kids) == 0 {
			w.buf.WriteString("/>")
			break
		}
		w.buf.WriteByte('>')
		if inline || mixed(n) {
			for _, c := range kids {
				w.node(c, depth+1, true)
			}
		} else {
			w.end(false)
			for _, c := range kids {
				w.node(c, depth+1, false)
			}
			w.newline(depth)
		}
		w.buf.WriteString("</" + n.name + ">")
	}
	w.end(inline)
}

// ParseXML reads an XML document as a value: the root element is an
// object with one key, its name. An element with attributes or child
// elements is an object: attributes as "@name", children by name (a name
// used more than once becomes a list, in order) and its text as "#text".
// An element with only text is that text; an empty one is "". Comments,
// processing instructions and the DOCTYPE are left out.
func ParseXML(b []byte) (*Value, error) {
	top, err := parseXML(b)
	if err != nil {
		return nil, err
	}
	root := &Value{Kind: Object}
	for _, n := range top {
		if n.kind == xmlElement {
			root.set(n.name, xmlValue(n))
		}
	}
	return root, nil
}

func xmlValue(n *xmlNode) *Value {
	var text strings.Builder
	var elems []*xmlNode
	for _, c := range n.children {
		switch c.kind {
		case xmlText:
			text.WriteString(c.text)
		case xmlElement:
			elems = append(elems, c)
		}
	}
	t := text.String()
	if len(elems) > 0 || len(n.attrs) > 0 {
		t = strings.TrimSpace(t)
	}
	if len(n.attrs) == 0 && len(elems) == 0 {
		return &Value{Kind: String, Text: t}
	}
	v := &Value{Kind: Object}
	for _, a := range n.attrs {
		v.set("@"+xmlName(a.Name), &Value{Kind: String, Text: a.Value})
	}
	lists := map[string]*Value{} // the names used more than once
	for _, e := range elems {
		item := xmlValue(e)
		if l, ok := lists[e.name]; ok {
			l.Items = append(l.Items, item)
			continue
		}
		if i, ok := v.index[e.name]; ok {
			l := &Value{Kind: Array, Items: []*Value{v.Vals[i], item}}
			v.Vals[i] = l
			lists[e.name] = l
			continue
		}
		v.set(e.name, item)
	}
	if t != "" {
		v.set("#text", &Value{Kind: String, Text: t})
	}
	return v
}

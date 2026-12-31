// Package markupx reads and writes the text document formats: Markdown,
// HTML, mail messages and EPUB books. It turns HTML into Markdown with the
// converter of internal/webx, and never runs or fetches anything a
// document names.
package markupx

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	ghtml "github.com/yuin/goldmark/v2/renderer/html"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/sgnd/toolips/internal/webx"
)

// ErrUnsafe is HTML written from Markdown that holds a script, an event
// handler or a javascript: URL. The renderer never writes one; this is the
// check that it did not.
var ErrUnsafe = errors.New("the HTML written holds a script, an event handler or a javascript: URL")

// render writes the HTML of the Markdown src: CommonMark with GitHub's
// tables and strikethrough. safe leaves out raw HTML in the Markdown and
// links whose scheme may run code (javascript:, vbscript:, file:, and data:
// other than pictures). Without safe, for FormatMarkdown, it reads GitHub's
// task lists too, so their check boxes are not text.
func render(src []byte, safe bool) ([]byte, error) {
	exts := []parser.Extension{extension.NewTableParser(), extension.NewStrikethroughParser()}
	opts := []ghtml.Option{ghtml.WithExtensions(extension.NewTableHTMLRenderer(), extension.NewStrikethroughHTMLRenderer())}
	if !safe {
		exts = append(exts, extension.NewTaskListItemParser())
		opts = append(opts, ghtml.WithExtensions(extension.NewTaskListItemHTMLRenderer()), ghtml.WithUnsafe())
	}
	var b bytes.Buffer
	if err := ghtml.New(opts...).Render(&b, src, parser.New(parser.WithExtensions(exts...)).Parse(src)); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// MarkdownToHTML writes src (CommonMark with GitHub's tables and
// strikethrough) as HTML. Raw HTML in the Markdown is left out, and so is
// the address of a link or picture whose scheme may run code. With
// standalone, the result is a whole HTML5 document whose title is the
// first heading (or title when given); else the body's content only.
func MarkdownToHTML(src []byte, standalone bool, title string) ([]byte, error) {
	body, err := render(src, true)
	if err != nil {
		return nil, err
	}
	if err := CheckSafe(body); err != nil {
		return nil, err
	}
	if !standalone {
		return body, nil
	}
	if title == "" {
		title = firstHeading(body)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "<!DOCTYPE html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<title>%s</title>\n</head>\n<body>\n", html.EscapeString(title))
	b.Write(body)
	b.WriteString("</body>\n</html>\n")
	return b.Bytes(), nil
}

// firstHeading is the text of the first heading of the HTML body, or "".
func firstHeading(body []byte) string {
	node, err := webx.Parse(body)
	if err != nil {
		return ""
	}
	for _, h := range webx.Extract(node, nil).Headings {
		return h.Text
	}
	return ""
}

// FormatMarkdown writes src again in one style: ATX headings (#), - for
// list items, ``` fences with their language, * and ** for emphasis, pipe
// tables, and link reference definitions written in place. Front matter
// stays as it is. Raw HTML in the Markdown keeps its text only, and the marks
// in text are escaped.
func FormatMarkdown(src []byte) (string, error) {
	front, src := cutFrontMatter(src)
	body, err := render(src, false)
	if err != nil {
		return "", err
	}
	node, err := webx.Parse(body)
	if err != nil {
		return "", err
	}
	md := webx.MarkdownDocument(node)
	if md == "\n" {
		return front, nil
	}
	if front != "" {
		front += "\n"
	}
	return front + md, nil
}

// yamlKey and tomlKey are a line that sets a key in front matter.
var (
	yamlKey = regexp.MustCompile(`^[\pL\pN_"'][^:]*:(?:\s|$)`)
	tomlKey = regexp.MustCompile(`^[\pL\pN_"'][^=]*=`)
)

// cutFrontMatter splits src after its front matter: a first line --- (YAML)
// or +++ (TOML), up to the next line that is the same (or ... for YAML), its
// line ends written as \n. A byte order mark before it and spaces after a
// mark stay. A first line with an empty line after it is a rule; so is one
// that nothing closes, or with no line that sets a key before the close.
func cutFrontMatter(src []byte) (string, []byte) {
	open, rest, ok := bytes.Cut(src, []byte("\n"))
	mark := strings.TrimRight(strings.TrimPrefix(string(open), "\ufeff"), " \t\r")
	if !ok || (mark != "---" && mark != "+++") {
		return "", src
	}
	key, hasKey := yamlKey, false
	if mark == "+++" {
		key = tomlKey
	}
	var front strings.Builder
	front.WriteString(strings.TrimSuffix(string(open), "\r") + "\n")
	for first := true; len(rest) > 0; first = false {
		var b []byte
		b, rest, _ = bytes.Cut(rest, []byte("\n"))
		line := strings.TrimSuffix(string(b), "\r")
		if first && strings.TrimSpace(line) == "" {
			break
		}
		front.WriteString(line + "\n")
		if end := strings.TrimRight(line, " \t"); end == mark || (mark == "---" && end == "...") {
			if !hasKey {
				break
			}
			return front.String(), rest
		}
		hasKey = hasKey || key.MatchString(line)
	}
	return "", src
}

// CheckSafe returns ErrUnsafe when b, read as HTML, holds a script, style,
// frame, object or embed element, an on... attribute, or an address with
// the javascript:, vbscript: or data:text scheme.
func CheckSafe(b []byte) error {
	z := xhtml.NewTokenizer(bytes.NewReader(b))
	for {
		tt := z.Next()
		switch tt {
		case xhtml.ErrorToken:
			return nil
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			t := z.Token()
			switch t.DataAtom {
			case atom.Script, atom.Style, atom.Iframe, atom.Frame, atom.Object, atom.Embed, atom.Base, atom.Form:
				return ErrUnsafe
			}
			for _, a := range t.Attr {
				if strings.HasPrefix(strings.ToLower(a.Key), "on") || badURL(a.Val) {
					return ErrUnsafe
				}
			}
		}
	}
}

// badURL says whether v, as a browser reads an address, has a scheme that
// runs code.
func badURL(v string) bool {
	s := strings.Map(func(r rune) rune {
		if r <= ' ' || r == 0x7f {
			return -1
		}
		return r
	}, strings.ToLower(v))
	return strings.HasPrefix(s, "javascript:") || strings.HasPrefix(s, "vbscript:") || strings.HasPrefix(s, "data:text")
}

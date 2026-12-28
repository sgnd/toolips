package webx

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Caps on what one page lists; the rest is counted.
const (
	MaxLinks    = 1000
	MaxImages   = 1000
	MaxHeadings = 500
	maxText     = 2048 // bytes of one title, heading, alt or link text
)

// Parse reads body as HTML. The parser of x/net/html takes any bytes: a
// page that is not well formed is read the way a browser reads it. A body
// that is not UTF-8 is read as UTF-8; its other bytes are replaced.
func Parse(body []byte) (*html.Node, error) {
	if !utf8.Valid(body) {
		body = bytes.ToValidUTF8(body, []byte("\uFFFD"))
	}
	return html.Parse(bytes.NewReader(body))
}

// IsHTML says whether a response is a web page: its Content-Type is
// text/html or application/xhtml+xml, or, when it names none, its first
// bytes look like HTML.
func IsHTML(contentType string, body []byte) bool {
	if contentType == "" {
		contentType = http.DetectContentType(body)
	}
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
	return ct == "text/html" || ct == "application/xhtml+xml"
}

// Meta is the head of a page.
type Meta struct {
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Lang        string            `json:"lang"`
	Canonical   string            `json:"canonical"`
	Robots      string            `json:"robots"`
	Viewport    string            `json:"viewport"`
	OpenGraph   map[string]string `json:"open_graph"`
}

// Heading is one h1 to h6.
type Heading struct {
	Level int    `json:"level"`
	Text  string `json:"text"`
}

// Link is one a element with an http, https or mailto target.
type Link struct {
	URL  string `json:"url"`
	Text string `json:"text"`
	// Site says the target is on the page's own host.
	Site bool   `json:"site"`
	Rel  string `json:"rel,omitempty"`
}

// Image is one img element.
type Image struct {
	Src string `json:"src"`
	Alt string `json:"alt"`
	// NoAlt means the element has no alt attribute at all; alt="" marks an
	// image as decoration and is not a problem.
	NoAlt bool `json:"no_alt,omitempty"`
}

// Page is what Extract finds in a page.
type Page struct {
	Meta     Meta      `json:"meta"`
	Headings []Heading `json:"headings"`
	Links    []Link    `json:"links"`
	Images   []Image   `json:"images"`
	// Counts beyond the caps.
	HeadingsNotShown int `json:"headings_not_shown,omitempty"`
	LinksNotShown    int `json:"links_not_shown,omitempty"`
	ImagesNotShown   int `json:"images_not_shown,omitempty"`
	// Insecure counts the scripts, styles, images, frames and media of an
	// https page that load over http.
	Insecure int `json:"-"`
}

// Extract lists the meta data, headings, links and images of doc. base is
// the URL of the page; links and images are resolved against it (or the
// page's base element). A link is listed once.
func Extract(doc *html.Node, base *url.URL) Page {
	p := Page{Meta: Meta{OpenGraph: map[string]string{}}, Headings: []Heading{}, Links: []Link{}, Images: []Image{}}
	if b := first(doc, func(n *html.Node) bool { return n.DataAtom == atom.Base && attr(n, "href") != "" }); b != nil && base != nil {
		if u, err := base.Parse(attr(b, "href")); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			base = u
		}
	}
	seen := map[string]bool{}
	walk(doc, 0, func(n *html.Node, _ int) bool {
		if n.Type != html.ElementNode {
			return true
		}
		switch n.DataAtom {
		case atom.Html:
			p.Meta.Lang = cut(attr(n, "lang"))
		case atom.Title:
			if p.Meta.Title == "" {
				p.Meta.Title = cut(oneLine(textOf(n)))
			}
			return false
		case atom.Meta:
			p.meta(n)
		case atom.Link:
			rel := strings.ToLower(attr(n, "rel"))
			if hasWord(rel, "canonical") && p.Meta.Canonical == "" {
				p.Meta.Canonical = Resolve(base, attr(n, "href"))
			}
			if hasWord(rel, "stylesheet") {
				p.insecure(base, attr(n, "href"))
			}
		case atom.Script, atom.Iframe, atom.Audio, atom.Video, atom.Source, atom.Embed:
			p.insecure(base, attr(n, "src"))
			return n.DataAtom != atom.Script
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
			if len(p.Headings) == MaxHeadings {
				p.HeadingsNotShown++
			} else {
				p.Headings = append(p.Headings, Heading{Level: int(n.Data[1] - '0'), Text: cut(oneLine(textOf(n)))})
			}
		case atom.A:
			u := Resolve(base, attr(n, "href"))
			if u == "" || seen[u] {
				return true
			}
			seen[u] = true
			if len(p.Links) == MaxLinks {
				p.LinksNotShown++
				return true
			}
			p.Links = append(p.Links, Link{URL: u, Text: cut(oneLine(textOf(n))), Site: SameSite(base, u), Rel: cut(attr(n, "rel"))})
		case atom.Img:
			src := Resolve(base, attr(n, "src"))
			p.insecure(base, attr(n, "src"))
			if len(p.Images) == MaxImages {
				p.ImagesNotShown++
				return true
			}
			p.Images = append(p.Images, Image{Src: src, Alt: cut(oneLine(attr(n, "alt"))), NoAlt: !hasAttr(n, "alt")})
		case atom.Style, atom.Template, atom.Noscript:
			return false
		}
		return true
	})
	return p
}

func (p *Page) meta(n *html.Node) {
	content := cut(oneLine(attr(n, "content")))
	name := strings.ToLower(attr(n, "name"))
	switch name {
	case "description":
		p.Meta.Description = content
	case "robots":
		p.Meta.Robots = content
	case "viewport":
		p.Meta.Viewport = content
	}
	if prop := strings.ToLower(attr(n, "property")); strings.HasPrefix(prop, "og:") && len(p.Meta.OpenGraph) < 32 {
		p.Meta.OpenGraph[cut(prop)] = content
	}
}

// insecure counts ref when the page is https and ref loads over http.
func (p *Page) insecure(base *url.URL, ref string) {
	if base == nil || base.Scheme != "https" || ref == "" {
		return
	}
	if u, err := base.Parse(strings.TrimSpace(ref)); err == nil && u.Scheme == "http" {
		p.Insecure++
	}
}

// SameSite says whether the URL u is an http or https URL on the host of
// base (with its port, when one is written); case does not count.
func SameSite(base *url.URL, u string) bool {
	if base == nil {
		return false
	}
	t, err := url.Parse(u)
	return err == nil && (t.Scheme == "http" || t.Scheme == "https") && strings.EqualFold(t.Host, base.Host)
}

func hasWord(s, w string) bool {
	for _, f := range strings.Fields(s) {
		if f == w {
			return true
		}
	}
	return false
}

// cut is s up to maxText bytes, cut where a UTF-8 character starts.
func cut(s string) string {
	if len(s) <= maxText {
		return s
	}
	n := maxText
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// Check is what a page check finds; Problems says what to fix.
type Check struct {
	Title            string   `json:"title"`
	Description      string   `json:"description"`
	Lang             string   `json:"lang"`
	Canonical        string   `json:"canonical"`
	H1               int      `json:"h1"`
	Links            int      `json:"links"`
	Images           int      `json:"images"`
	ImagesWithoutAlt int      `json:"images_without_alt"`
	Insecure         int      `json:"insecure_resources"`
	Problems         []string `json:"problems"`
}

// CheckPage looks at a page the way a search engine and a browser do:
// its title, description, headings, language, viewport, images, resources
// over http on an https page, a noindex, and on https the security headers
// of the response. status is the HTTP status; header the response headers.
func CheckPage(doc *html.Node, base *url.URL, status int, header http.Header) Check {
	p := Extract(doc, base)
	c := Check{Title: p.Meta.Title, Description: p.Meta.Description, Lang: p.Meta.Lang,
		Canonical: p.Meta.Canonical, Links: len(p.Links) + p.LinksNotShown,
		Images: len(p.Images) + p.ImagesNotShown, Insecure: p.Insecure, Problems: []string{}}
	for _, h := range p.Headings {
		if h.Level == 1 {
			c.H1++
		}
	}
	for _, im := range p.Images {
		if im.NoAlt {
			c.ImagesWithoutAlt++
		}
	}
	add := func(format string, a ...any) { c.Problems = append(c.Problems, fmt.Sprintf(format, a...)) }
	if status < 200 || status > 299 {
		add("the page answered %d %s", status, http.StatusText(status))
	}
	switch n := utf8.RuneCountInString(c.Title); {
	case n == 0:
		add("no title")
	case n > 60:
		add("the title has %d characters; search results show about 60", n)
	}
	switch n := utf8.RuneCountInString(c.Description); {
	case n == 0:
		add("no meta description")
	case n > 160:
		add("the meta description has %d characters; search results show about 160", n)
	}
	if c.H1 != 1 {
		add("%d h1 headings; a page usually has one", c.H1)
	}
	if c.Lang == "" {
		add("no lang attribute on the html element")
	}
	if p.Meta.Viewport == "" {
		add("no viewport meta: phones show the page zoomed out")
	}
	if c.ImagesWithoutAlt > 0 {
		add("%d images without an alt attribute", c.ImagesWithoutAlt)
	}
	if c.Insecure > 0 {
		add("%d resources load over http on an https page", c.Insecure)
	}
	if hasWord(strings.ToLower(strings.ReplaceAll(p.Meta.Robots, ",", " ")), "noindex") ||
		hasWord(strings.ToLower(strings.ReplaceAll(header.Get("X-Robots-Tag"), ",", " ")), "noindex") {
		add("noindex: search engines are asked not to list the page")
	}
	if base != nil && base.Scheme == "https" {
		for _, h := range []string{"Strict-Transport-Security", "Content-Security-Policy", "X-Content-Type-Options"} {
			if header.Get(h) == "" {
				add("no %s header", h)
			}
		}
	}
	return c
}

package webx

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// maxSitemapEntries is the most loc entries read from one sitemap.
const maxSitemapEntries = 50000

// Sitemap is what one sitemap file lists: pages (urlset) or more sitemaps
// (sitemapindex).
type Sitemap struct {
	Pages    []string
	Sitemaps []string
}

// ErrSitemap is a file that is not a sitemap.
var ErrSitemap = errors.New("not a sitemap (urlset or sitemapindex)")

// ParseSitemap reads a sitemap (sitemaps.org 0.9). encoding/xml reads no
// DTD and expands no entity but the five of XML.
func ParseSitemap(body []byte) (Sitemap, error) {
	d := xml.NewDecoder(bytes.NewReader(body))
	var s Sitemap
	root := ""
	var inLoc bool
	var loc strings.Builder
	parent := ""
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return s, ErrSitemap
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if root == "" {
				root = t.Name.Local
				if root != "urlset" && root != "sitemapindex" {
					return s, ErrSitemap
				}
			}
			switch t.Name.Local {
			case "url", "sitemap":
				parent = t.Name.Local
			case "loc":
				inLoc = true
				loc.Reset()
			}
		case xml.CharData:
			if inLoc && loc.Len() < 4096 {
				loc.Write(t)
			}
		case xml.EndElement:
			if t.Name.Local != "loc" || !inLoc {
				continue
			}
			inLoc = false
			v := strings.TrimSpace(loc.String())
			if v == "" || len(s.Pages)+len(s.Sitemaps) >= maxSitemapEntries {
				continue
			}
			if root == "sitemapindex" && parent == "sitemap" {
				s.Sitemaps = append(s.Sitemaps, v)
			} else if root == "urlset" && parent == "url" {
				s.Pages = append(s.Pages, v)
			}
		}
	}
	if root == "" {
		return s, ErrSitemap
	}
	return s, nil
}

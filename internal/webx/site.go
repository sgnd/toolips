package webx

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// Limits of a site list.
const (
	MaxSitePages = 1000             // the most pages one list may ask for
	maxSitemaps  = 10               // sitemap files read, an index and its children
	maxDelay     = 10 * time.Second // the longest wait between requests
)

// Response is what a Getter answers for one URL.
type Response struct {
	Status      int
	URL         *url.URL // after redirects
	ContentType string
	Body        []byte
}

// Getter fetches one URL.
type Getter func(ctx context.Context, rawURL string) (Response, error)

// SitePage is one page of a site list. Status and Title are set when the
// page was fetched (a list from links), Error when that failed.
type SitePage struct {
	URL    string `json:"url"`
	Status int    `json:"status,omitempty"`
	Title  string `json:"title,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Site is what a site list finds.
type Site struct {
	Site string `json:"site"`
	// Source is "sitemap" when the pages come from the sitemap, "links"
	// when they were found by following the links of the start page.
	Source     string     `json:"source"`
	Robots     bool       `json:"robots_txt"`
	Pages      []SitePage `json:"pages"`
	Disallowed int        `json:"disallowed"`
	// NotListed counts the pages found beyond the limit.
	NotListed int `json:"not_listed"`
	Requests  int `json:"requests"`
	// Failed counts the requests that did not give a page: a page that
	// answered 400 or more, could not be fetched or was redirected to
	// another host, and a sitemap that robots.txt names but that cannot be
	// read. Each one is also in Problems.
	Failed   int      `json:"failed"`
	Problems []string `json:"problems"`
}

// fail notes a request that did not give what it should.
func (s *Site) fail(format string, a ...any) {
	s.Failed++
	s.Problems = append(s.Problems, fmt.Sprintf(format, a...))
}

// ErrDisallowed is a start page that robots.txt asks not to fetch.
var ErrDisallowed = errors.New("robots.txt asks not to fetch this page")

// Crawl lists the pages of one site.
type Crawl struct {
	Get   Getter
	Agent string        // the user agent robots.txt is read for
	Limit int           // the most pages listed
	Wait  time.Duration // the shortest wait between two requests
	// Sleep waits d or until ctx ends; nil is a real wait.
	Sleep func(ctx context.Context, d time.Duration) error
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// List reads the site of start: its robots.txt, then its sitemap (from
// robots.txt, else /sitemap.xml), and when that lists no page, the pages
// it reaches by following links from start, one request at a time. It asks
// only URLs of start's host, never one robots.txt disallows,
// and waits c.Wait (or the Crawl-delay of robots.txt, up to 10 s) between
// two requests.
func (c Crawl) List(ctx context.Context, start *url.URL) (Site, error) {
	if c.Sleep == nil {
		c.Sleep = sleep
	}
	root := &url.URL{Scheme: start.Scheme, Host: start.Host}
	s := Site{Site: root.String(), Pages: []SitePage{}, Problems: []string{}}
	wait := c.Wait
	get := func(u string) (Response, error) {
		if s.Requests > 0 {
			if err := c.Sleep(ctx, wait); err != nil {
				return Response{}, err
			}
		}
		s.Requests++
		return c.Get(ctx, u)
	}

	resp, err := get(root.JoinPath("robots.txt").String())
	if err != nil {
		return s, err
	}
	var robots Robots
	if resp.Status == 200 {
		s.Robots = true
		robots = ParseRobots(resp.Body, c.Agent)
		if robots.Delay > wait {
			wait = min(robots.Delay, maxDelay)
			if robots.Delay > maxDelay {
				s.Problems = append(s.Problems, fmt.Sprintf("robots.txt asks for %s between requests; this list waits %s", robots.Delay, maxDelay))
			}
		}
	}
	if !robots.Allowed(pathOf(start)) {
		return s, ErrDisallowed
	}

	pages := c.fromSitemaps(ctx, get, root, robots, &s)
	if err := ctx.Err(); err != nil {
		return s, err
	}
	if len(pages) > 0 {
		s.Source = "sitemap"
		for i, p := range pages {
			if i == c.Limit {
				s.NotListed = len(pages) - c.Limit
				break
			}
			s.Pages = append(s.Pages, SitePage{URL: p})
		}
		return s, nil
	}
	s.Source = "links"
	return s, c.fromLinks(ctx, get, start, robots, &s)
}

// fromSitemaps lists the pages of the sitemaps on root's site, in order,
// once each, only those robots allows.
func (c Crawl) fromSitemaps(ctx context.Context, get func(string) (Response, error), root *url.URL, robots Robots, s *Site) []string {
	var queue []string
	named := map[string]bool{} // named in robots.txt: a failure is a problem
	for _, m := range robots.Sitemaps {
		if SameSite(root, m) {
			queue = append(queue, m)
			named[m] = true
		}
	}
	if len(queue) == 0 {
		// The usual place: a site without a sitemap is no problem.
		queue = []string{root.JoinPath("sitemap.xml").String()}
	}
	seen := map[string]bool{}
	var pages []string
	for read := 0; len(queue) > 0 && read < maxSitemaps && ctx.Err() == nil; read++ {
		m := queue[0]
		queue = queue[1:]
		if seen[m] {
			continue
		}
		seen[m] = true
		resp, err := get(m)
		switch {
		case err != nil && named[m]:
			s.fail("the sitemap %s cannot be read: %v", m, err)
			continue
		case err == nil && resp.Status != 200 && named[m]:
			s.fail("the sitemap %s answered %d %s", m, resp.Status, http.StatusText(resp.Status))
			continue
		case err != nil || resp.Status != 200:
			continue
		}
		sm, err := ParseSitemap(resp.Body)
		if err != nil {
			s.Problems = append(s.Problems, fmt.Sprintf("%s is not a sitemap", m))
			continue
		}
		for _, child := range sm.Sitemaps {
			if SameSite(root, child) {
				queue = append(queue, child)
			}
		}
		for _, p := range sm.Pages {
			if !SameSite(root, p) || seen[p] {
				continue
			}
			seen[p] = true
			u, err := url.Parse(p)
			if err != nil {
				continue
			}
			if !robots.Allowed(pathOf(u)) {
				s.Disallowed++
				continue
			}
			pages = append(pages, p)
		}
	}
	return pages
}

// fromLinks fetches start, then the pages its links reach on the same
// site, breadth first, until c.Limit pages are listed.
func (c Crawl) fromLinks(ctx context.Context, get func(string) (Response, error), start *url.URL, robots Robots, s *Site) error {
	first := *start
	first.Fragment, first.RawFragment = "", ""
	queue := []string{first.String()}
	seen := map[string]bool{first.String(): true}
	for len(queue) > 0 && len(s.Pages) < c.Limit {
		u := queue[0]
		queue = queue[1:]
		resp, err := get(u)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if len(s.Pages) == 0 {
				return err
			}
			s.Pages = append(s.Pages, SitePage{URL: u, Error: err.Error()})
			s.fail("%s cannot be fetched: %v", u, err)
			continue
		}
		page := SitePage{URL: u, Status: resp.Status}
		if resp.URL != nil && !SameSite(start, resp.URL.String()) {
			page.Error = "redirected to another host: " + resp.URL.String()
			s.Pages = append(s.Pages, page)
			s.fail("%s is redirected to another host: %s", u, resp.URL)
			continue
		}
		if resp.Status >= 400 {
			s.fail("%s answered %d %s", u, resp.Status, http.StatusText(resp.Status))
		}
		if IsHTML(resp.ContentType, resp.Body) {
			doc, err := Parse(resp.Body)
			if err == nil {
				base := start
				if resp.URL != nil {
					base = resp.URL
				}
				p := Extract(doc, base)
				page.Title = p.Meta.Title
				for _, l := range p.Links {
					next, ok := pageURL(start, l.URL)
					if !ok || seen[next] {
						continue
					}
					seen[next] = true
					nu, _ := url.Parse(next)
					if !robots.Allowed(pathOf(nu)) {
						s.Disallowed++
						continue
					}
					queue = append(queue, next)
				}
			}
		}
		s.Pages = append(s.Pages, page)
	}
	s.NotListed = len(queue)
	return nil
}

// pageURL is link without its fragment, when it is on start's site.
func pageURL(start *url.URL, link string) (string, bool) {
	u, err := url.Parse(link)
	if err != nil || !SameSite(start, link) {
		return "", false
	}
	u.Fragment, u.RawFragment = "", ""
	return u.String(), true
}

// pathOf is the path and query of u, as robots.txt rules match them.
func pathOf(u *url.URL) string {
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return p
}

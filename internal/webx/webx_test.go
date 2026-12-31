package webx

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func mustURL(t testing.TB, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func parseFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The fixture page against Markdown written by hand.
func TestMarkdownOfThePage(t *testing.T) {
	doc, err := Parse(parseFile(t, "page.html"))
	if err != nil {
		t.Fatal(err)
	}
	got := Markdown(doc, mustURL(t, "https://site.test/dir/page"))
	want := string(parseFile(t, "page.md"))
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestMarkdownMainContent(t *testing.T) {
	base := mustURL(t, "https://site.test/")
	for name, tc := range map[string]struct{ in, want string }{
		"article":        {`<body><nav>Menu</nav><article><p>Story</p></article><p>Other</p></body>`, "Story\n"},
		"role main":      {`<body><div role="main"><p>Here</p></div><p>Other</p></body>`, "Here\n"},
		"body fallback":  {`<body><header>Top</header><nav>Menu</nav><p>Text</p><aside>Side</aside><footer>End</footer></body>`, "Text\n"},
		"hidden":         {`<main><p hidden>Gone</p><p>Shown</p></main>`, "Shown\n"},
		"script in body": {`<main><script>alert(1)</script><p>Only</p></main>`, "Only\n"},
		"text marks":     {`<main><p># not a heading &lt;b&gt; [x](y) _u_</p></main>`, `\# not a heading \<b\> \[x\](y) \_u\_` + "\n"},
		"fence in code":  {"<main><pre>a ``` b</pre></main>", "````\na ``` b\n````\n"},
		"empty link":     {`<main><a href="/x"></a></main>`, "<https://site.test/x>\n"},
		"bad scheme img": {`<main><img src="data:image/png;base64,AA" alt="x">t</main>`, "t\n"},
		"bold no space":  {`<main><p>foo<b>bar</b>baz</p></main>`, "foo**bar**baz\n"},
		"nothing":        {``, "\n"},
	} {
		doc, err := Parse([]byte(tc.in))
		if err != nil {
			t.Fatal(err)
		}
		if got := Markdown(doc, base); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

// A whole document keeps what Markdown can say, and a class or title from
// the page never ends the fence, the link or the cell it stands in.
func TestMarkdownDocumentKeepsTheParts(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"language":                 {`<pre><code class="hljs language-c++">x</code></pre>`, "```c++\nx\n```\n"},
		"language, lang-":          {`<pre><code class="lang-sh">x</code></pre>`, "```sh\nx\n```\n"},
		"language on pre":          {`<pre class="language-go">x</pre>`, "```go\nx\n```\n"},
		"other class":              {`<pre><code class="wide">x</code></pre>`, "```\nx\n```\n"},
		"empty language":           {`<pre><code class="language-">x</code></pre>`, "```\nx\n```\n"},
		"backtick in class":        {"<pre><code class=\"language-a```b\">x</code></pre>", "```\nx\n```\n"},
		"line end in class":        {"<pre><code class=\"language-a&#10;```&#10;#\">x</code></pre>", "```a\nx\n```\n"},
		"no-break space":           {`<pre><code class="language-a&nbsp;b">x</code></pre>`, "```\nx\n```\n"},
		"markup in class":          {`<pre><code class="language-<img>">x</code></pre>`, "```\nx\n```\n"},
		"align attribute":          {`<table><tr><th align="right">a</th><th style="color: red; text-align: center">b</th></tr><tr><td>1</td><td>2</td><td>3</td></tr></table>`, "| a | b |  |\n| ---: | :---: | --- |\n| 1 | 2 | 3 |\n"},
		"paragraphs in cell":       {`<table><tr><th>a</th></tr><tr><td><p>x</p><p>y</p></td></tr></table>`, "| a |\n| --- |\n| x y |\n"},
		"code block in cell":       {`<table><tr><th>a</th></tr><tr><td><pre><code class="language-sh">x|y</code></pre></td></tr></table>`, "| a |\n| --- |\n| `x\\|y` |\n"},
		"table in cell":            {`<table><tr><th>a</th></tr><tr><td><table><tr><td>x</td><td>y</td></tr></table></td></tr></table>`, "| a |\n| --- |\n| x y |\n"},
		"check boxes":              {`<ul><li><input type="checkbox"> a</li><li><p><input type="checkbox" checked> b</p></li></ul>`, "- [ ] a\n- [x] b\n"},
		"check box in text":        {`<ul><li>a <input type="checkbox"> b</li></ul>`, "- a b\n"},
		"title":                    {`<a href="/x" title='a "b" <i> | &amp;#39;'>t</a>`, `[t](/x "a \"b\" \<i\> \| \&#39;")` + "\n"},
		"backtick in title":        {"<a href=\"/x\" title=\"a`b\">t</a> <code>c</code>", "[t](/x \"a\\`b\") `c`\n"},
		"link in a link":           {`<a href="/1" title="[x](/3)"><marquee>a <a href="/2" title="T">b</a></marquee></a>`, `[a b](/1 "\[x\](/3)")` + "\n"},
		"table in a link":          {`<table><tr><td><a href="/1">a<table><tr><td><a href="/2">b</a></td></tr></table></a></td></tr></table>`, "| [ab](/1) |\n| --- |\n"},
		"links in a row":           {`<a href="/1">a</a><a href="/2">b</a>`, "[a](/1) [b](/2)\n"},
		"a div for each line":      {`<pre><div>[x](/y)</div><div>  b <b>c</b></div></pre>`, "```\n[x](/y)\n  b c\n```\n"},
		"div and line end":         {"<pre><code><div>a\n</div><div><br></div><div>b</div>\n<div>c</div></code></pre>", "```\na\n\nb\nc\n```\n"},
		"text before a div":        {`<pre>a<div>b</div>c<br>d</pre>`, "```\na\nb\nc\nd\n```\n"},
		"link in code":             {`<pre>a <a href="/x">b</a></pre>`, "```\na b\n```\n"},
		"divs in a cell":           {`<table><tr><td><pre><div>a</div><div>b</div></pre></td></tr></table>`, "| `a b` |\n| --- |\n"},
		"return in a quote":        {`<blockquote><pre>a&#13;b&#13;&#10;c</pre></blockquote>`, "> ```\n> a\n> b\n> c\n> ```\n"},
		"code spans in a row":      {`<code>a</code><code>b</code>`, "`a` `b`\n"},
		"mark inside a line":       {`<p>a - b 1. c --- d</p>`, "a - b 1. c --- d\n"},
		"marks in a cell":          {`<table><tr><td>- a</td><td>1. b</td></tr></table>`, "| - a | 1. b |\n| --- | --- |\n"},
		"span ends in a backslash": {"<code>a\\</code><code>`</code> <code>[x](xx:y)</code>", "`a\\` `` ` `` `[x](xx:y)`\n"},
		"empty part between spans": {`<code>a</code><b></b><code>b</code>`, "`a` `b`\n"},
		"ticks as text, then code": {"<p>`<code>a</code></p>", "\\``a`\n"},
		"! and a comment":          {`<p>a!<!-- c --><a href="/x">b</a></p>`, `a\![b](/x)` + "\n"},
		"! and an empty part":      {`<p>a!<i></i><a href="/x">b</a></p>`, `a\![b](/x)` + "\n"},
		"marks in an address":      {"<a href=\"/x?`\\\">t</a> <code>[x](xx:y)</code>", "[t](/x?%60%5C) `[x](xx:y)`\n"},
		"entity in an address":     {`<a href="xx&amp;colon;y">t</a> <img src="/i?&amp;copy;">`, `[t](xx\&colon;y) ![](/i?\&copy;)` + "\n"},
		"no text, relative":        {`<a href="script"></a>`, "[](script)\n"},
		"no text, absolute":        {`<a href="https://e.example/a"></a>`, "<https://e.example/a>\n"},
		"no text, with entity":     {`<a href="https://e.example/&amp;copy;"></a>`, `[](https://e.example/\&copy;)` + "\n"},
		"link around blocks":       {`<p>see</p><a href="a.html" title="T"><h2>A</h2><div>b<br>c</div><ul><li>d</li></ul></a>`, "see\n\n## [A](a.html \"T\")\n\n[b c](a.html \"T\")\n\n- [d](a.html \"T\")\n"},
		"link around no text":      {`<a href="a.html"><div></div></a>`, "[](a.html)\n"},
		"struck through twice":     {`<p><del><s>a</s></del></p>`, "~~a~~\n"},
		"rule in a list":           {`<ul><li><hr>a</li></ul>`, "- ***\n\n  a\n"},
		"line break":               {`<p>a <br>b</p>`, "a  \nb\n"},
	} {
		doc, err := Parse([]byte(tc.in))
		if err != nil {
			t.Fatal(err)
		}
		if got := MarkdownDocument(doc); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
	// The main text of a web page has no titles: they repeat the text.
	doc, _ := Parse([]byte(`<main><a href="/x" title="T">t</a></main>`))
	if got := Markdown(doc, mustURL(t, "https://site.test/")); got != "[t](https://site.test/x)\n" {
		t.Errorf("web page: got %q, want no title", got)
	}
}

func TestMarkdownStopsAtDepth(t *testing.T) {
	// x/net/html refuses more than 512 open elements; the walk stops at
	// maxDepth before that.
	in := "<main>" + strings.Repeat("<div>", 400) + "deep" + strings.Repeat("</div>", 400) + "<p>top</p></main>"
	doc, err := Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	got := Markdown(doc, nil)
	if strings.Contains(got, "deep") || !strings.Contains(got, "top") {
		t.Errorf("got %q; want the text past the depth left out and the rest kept", got)
	}
}

func TestResolve(t *testing.T) {
	base := mustURL(t, "https://site.test/a/b")
	for in, want := range map[string]string{
		"c":                     "https://site.test/a/c",
		"/x y":                  "https://site.test/x%20y",
		"//other.test/p":        "https://other.test/p",
		"http://h.test/(x)":     "http://h.test/%28x%29",
		"mailto:a@example.com":  "mailto:a@example.com",
		"javascript:alert(1)":   "",
		"ftp://h.test/f":        "",
		"data:text/html,hi":     "",
		"  ":                    "",
		"http:///nohost":        "",
		"https://h.test/a|b":    "https://h.test/a%7Cb",
		"https://h.test/\nline": "",
	} {
		if got := Resolve(base, in); got != want {
			t.Errorf("Resolve(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExtract(t *testing.T) {
	doc, err := Parse(parseFile(t, "page.html"))
	if err != nil {
		t.Fatal(err)
	}
	p := Extract(doc, mustURL(t, "https://site.test/dir/page"))
	m := p.Meta
	if m.Title != "Field notes" || m.Description != "Notes from the field, made up for a test." || m.Lang != "en" ||
		m.Canonical != "https://site.test/notes" || m.Viewport != "width=device-width" || m.OpenGraph["og:title"] != "Field notes" {
		t.Errorf("meta %+v", m)
	}
	wantHeadings := []Heading{{1, "Field notes"}, {2, "Lists"}}
	if !slices.Equal(p.Headings, wantHeadings) {
		t.Errorf("headings %+v, want %+v", p.Headings, wantHeadings)
	}
	wantLinks := []Link{
		{URL: "https://site.test/", Text: "Home", Site: true},
		{URL: "https://site.test/about", Text: "About", Site: true},
		{URL: "https://site.test/a%20b", Text: "relative link", Site: true},
		{URL: "https://other.example/x", Text: "far link"},
		{URL: "mailto:a@example.com", Text: "mail"},
	}
	if !slices.Equal(p.Links, wantLinks) {
		t.Errorf("links %+v, want %+v", p.Links, wantLinks)
	}
	wantImages := []Image{
		{Src: "https://site.test/dir/pic.png", Alt: "A picture"},
		{Src: "https://site.test/dir/deco.png"},
		{Src: "http://cdn.example/x.png", NoAlt: true},
	}
	if !slices.Equal(p.Images, wantImages) {
		t.Errorf("images %+v, want %+v", p.Images, wantImages)
	}
	if p.Insecure != 1 {
		t.Errorf("insecure %d, want 1", p.Insecure)
	}
}

func TestExtractCaps(t *testing.T) {
	var b strings.Builder
	for i := range MaxLinks + 5 {
		b.WriteString(`<a href="/p/` + strconv.Itoa(i) + `">l</a><a href="/p/0">again</a>`)
	}
	b.WriteString(`<title>` + strings.Repeat("é", 2000) + `</title>`)
	doc, _ := Parse([]byte(b.String()))
	p := Extract(doc, mustURL(t, "https://site.test/"))
	if len(p.Links) != MaxLinks || p.LinksNotShown != 5 {
		t.Errorf("%d links, %d not shown; want %d and 5 (a repeated link counts once)", len(p.Links), p.LinksNotShown, MaxLinks)
	}
	if len(p.Meta.Title) > maxText || !utf8.ValidString(p.Meta.Title) {
		t.Errorf("title of %d bytes, valid %t; want at most %d, cut on a character", len(p.Meta.Title), utf8.ValidString(p.Meta.Title), maxText)
	}
}

func TestCheckPage(t *testing.T) {
	doc, _ := Parse(parseFile(t, "page.html"))
	c := CheckPage(doc, mustURL(t, "https://site.test/dir/page"), 200, http.Header{"Strict-Transport-Security": {"max-age=1"}})
	want := []string{
		"1 images without an alt attribute",
		"1 resources load over http on an https page",
		"no Content-Security-Policy header",
		"no X-Content-Type-Options header",
	}
	if !slices.Equal(c.Problems, want) {
		t.Errorf("problems %q, want %q", c.Problems, want)
	}
	if c.H1 != 1 || c.Links != 5 || c.Images != 3 || c.ImagesWithoutAlt != 1 {
		t.Errorf("check %+v", c)
	}

	doc, _ = Parse([]byte(`<html><head><title>` + strings.Repeat("t", 61) + `</title><meta name="robots" content="NOINDEX, follow"></head><body><h1>a</h1><h1>b</h1></body></html>`))
	c = CheckPage(doc, mustURL(t, "http://site.test/"), 404, http.Header{})
	want = []string{
		"the page answered 404 Not Found",
		"the title has 61 characters; search results show about 60",
		"no meta description",
		"2 h1 headings; a page usually has one",
		"no lang attribute on the html element",
		"no viewport meta: phones show the page zoomed out",
		"noindex: search engines are asked not to list the page",
	}
	if !slices.Equal(c.Problems, want) {
		t.Errorf("problems %q, want %q", c.Problems, want)
	}
}

func TestIsHTML(t *testing.T) {
	for _, tc := range []struct {
		ct   string
		body string
		want bool
	}{
		{"text/html; charset=utf-8", "", true},
		{"application/xhtml+xml", "", true},
		{"TEXT/HTML", "", true},
		{"application/json", "<html>", false},
		{"", "<!doctype html><p>x", true},
		{"", "{\"a\":1}", false},
	} {
		if got := IsHTML(tc.ct, []byte(tc.body)); got != tc.want {
			t.Errorf("IsHTML(%q, %q) = %t", tc.ct, tc.body, got)
		}
	}
}

func TestParseNotUTF8(t *testing.T) {
	doc, err := Parse([]byte("<main><p>caf\xe9</p></main>"))
	if err != nil {
		t.Fatal(err)
	}
	if got := Markdown(doc, nil); got != "caf\uFFFD\n" {
		t.Errorf("got %q", got)
	}
}

func TestRobots(t *testing.T) {
	body := []byte(`# comment
User-agent: other
Disallow: /

User-agent: *
Disallow: /private
Allow: /private/open
Disallow: /*.pdf$
Disallow: /tmp*x
Crawl-delay: 2.5
Sitemap: https://site.test/sitemap.xml

User-agent: Toolips
User-agent: also
Disallow: /only-us
`)
	r := ParseRobots(body, "toolips")
	for path, want := range map[string]bool{"/": true, "/private": true, "/only-us/a": false} {
		if got := r.Allowed(path); got != want {
			t.Errorf("toolips %s: %t, want %t", path, got, want)
		}
	}
	r = ParseRobots(body, "someone")
	for path, want := range map[string]bool{
		"/":              true,
		"/private":       false,
		"/private/a":     false,
		"/private/open":  true,
		"/file.pdf":      false,
		"/file.pdf?x=1":  true,
		"/tmp/yx":        false,
		"/tmp/y":         true,
		"/robots.txt":    true,
		"":               true,
		"/only-us":       true,
		"/privateer?q=1": false,
	} {
		if got := r.Allowed(path); got != want {
			t.Errorf("* %q: %t, want %t", path, got, want)
		}
	}
	if r.Delay != 2500*time.Millisecond || !slices.Equal(r.Sitemaps, []string{"https://site.test/sitemap.xml"}) {
		t.Errorf("delay %s, sitemaps %q", r.Delay, r.Sitemaps)
	}
	if r := ParseRobots(nil, "toolips"); !r.Allowed("/anything") {
		t.Error("an empty robots.txt disallows")
	}
}

func TestParseSitemap(t *testing.T) {
	s, err := ParseSitemap([]byte(`<?xml version="1.0"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
<url><loc> https://site.test/a </loc></url><url><loc>https://site.test/b?x=1&amp;y=2</loc><lastmod>2026-12-01</lastmod></url></urlset>`))
	if err != nil || !slices.Equal(s.Pages, []string{"https://site.test/a", "https://site.test/b?x=1&y=2"}) || len(s.Sitemaps) != 0 {
		t.Errorf("%+v, %v", s, err)
	}
	s, err = ParseSitemap([]byte(`<sitemapindex><sitemap><loc>https://site.test/s1.xml</loc></sitemap></sitemapindex>`))
	if err != nil || !slices.Equal(s.Sitemaps, []string{"https://site.test/s1.xml"}) || len(s.Pages) != 0 {
		t.Errorf("%+v, %v", s, err)
	}
	for _, bad := range []string{``, `<html><body>no</body></html>`, `<urlset><url><loc>x`, `not xml`,
		`<!DOCTYPE urlset [<!ENTITY e "x">]><urlset><url><loc>&e;</loc></url></urlset>`} {
		if _, err := ParseSitemap([]byte(bad)); !errors.Is(err, ErrSitemap) {
			t.Errorf("%q: %v, want ErrSitemap", bad, err)
		}
	}
}

// fakeSite answers from a map of URL to response; it records each request.
type fakeSite struct {
	pages map[string]Response
	asked []string
}

func (f *fakeSite) get(_ context.Context, u string) (Response, error) {
	f.asked = append(f.asked, u)
	r, ok := f.pages[u]
	if !ok {
		r = Response{Status: 404}
	}
	if r.URL == nil {
		r.URL, _ = url.Parse(u)
	}
	return r, nil
}

func htmlPage(body string) Response {
	return Response{Status: 200, ContentType: "text/html", Body: []byte(body)}
}

func TestCrawlFromSitemap(t *testing.T) {
	f := &fakeSite{pages: map[string]Response{
		"https://site.test/robots.txt": {Status: 200, Body: []byte("User-agent: *\nDisallow: /private\nSitemap: https://site.test/index.xml\nSitemap: https://other.test/s.xml\n")},
		"https://site.test/index.xml":  {Status: 200, Body: []byte(`<sitemapindex><sitemap><loc>https://site.test/s1.xml</loc></sitemap><sitemap><loc>https://other.test/s2.xml</loc></sitemap></sitemapindex>`)},
		"https://site.test/s1.xml":     {Status: 200, Body: []byte(`<urlset><url><loc>https://site.test/</loc></url><url><loc>https://site.test/a</loc></url><url><loc>https://site.test/private/x</loc></url><url><loc>https://other.test/p</loc></url><url><loc>https://site.test/b</loc></url><url><loc>https://site.test/a</loc></url></urlset>`)},
	}}
	var waits []time.Duration
	c := Crawl{Get: f.get, Agent: "toolips", Limit: 2, Wait: time.Second, Sleep: func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}}
	s, err := c.List(context.Background(), mustURL(t, "https://site.test/start"))
	if err != nil {
		t.Fatal(err)
	}
	wantPages := []SitePage{{URL: "https://site.test/"}, {URL: "https://site.test/a"}}
	if s.Source != "sitemap" || !s.Robots || !slices.Equal(s.Pages, wantPages) || s.NotListed != 1 || s.Disallowed != 1 || s.Requests != 3 {
		t.Errorf("site %+v", s)
	}
	wantAsked := []string{"https://site.test/robots.txt", "https://site.test/index.xml", "https://site.test/s1.xml"}
	if !slices.Equal(f.asked, wantAsked) {
		t.Errorf("asked %q, want %q (never another host)", f.asked, wantAsked)
	}
	if !slices.Equal(waits, []time.Duration{time.Second, time.Second}) {
		t.Errorf("waits %v, want one second before each request after the first", waits)
	}
}

func TestCrawlFromLinks(t *testing.T) {
	f := &fakeSite{pages: map[string]Response{
		"https://site.test/robots.txt": {Status: 200, Body: []byte("User-agent: *\nDisallow: /no\nCrawl-delay: 30\n")},
		"https://site.test/":           htmlPage(`<title>Home</title><a href="/a#top">A</a><a href="/no/x">No</a><a href="https://other.test/">Other</a><a href="/b">B</a><a href="/a">A again</a>`),
		"https://site.test/a":          htmlPage(`<title>A</title><a href="/c">C</a>`),
		"https://site.test/b":          {Status: 200, ContentType: "application/pdf", Body: []byte("%PDF")},
	}}
	var waits []time.Duration
	c := Crawl{Get: f.get, Agent: "toolips", Limit: 3, Wait: time.Second, Sleep: func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}}
	s, err := c.List(context.Background(), mustURL(t, "https://site.test/"))
	if err != nil {
		t.Fatal(err)
	}
	want := []SitePage{
		{URL: "https://site.test/", Status: 200, Title: "Home"},
		{URL: "https://site.test/a", Status: 200, Title: "A"},
		{URL: "https://site.test/b", Status: 200},
	}
	if s.Source != "links" || !slices.Equal(s.Pages, want) || s.Disallowed != 1 || s.NotListed != 1 {
		t.Errorf("site %+v", s)
	}
	for _, u := range f.asked {
		if !strings.HasPrefix(u, "https://site.test/") || strings.HasPrefix(u, "https://site.test/no") {
			t.Errorf("asked %s", u)
		}
	}
	if len(waits) == 0 || waits[0] != maxDelay || len(s.Problems) != 1 {
		t.Errorf("waits %v, problems %q; want the crawl delay capped at %s and said", waits, s.Problems, maxDelay)
	}
}

func TestCrawlStartDisallowed(t *testing.T) {
	f := &fakeSite{pages: map[string]Response{
		"https://site.test/robots.txt": {Status: 200, Body: []byte("User-agent: *\nDisallow: /\n")},
	}}
	c := Crawl{Get: f.get, Agent: "toolips", Limit: 5, Sleep: func(context.Context, time.Duration) error { return nil }}
	if _, err := c.List(context.Background(), mustURL(t, "https://site.test/x")); !errors.Is(err, ErrDisallowed) {
		t.Errorf("err %v, want ErrDisallowed", err)
	}
	if len(f.asked) != 1 {
		t.Errorf("asked %q; want robots.txt only", f.asked)
	}
}

func TestCrawlStopsOnCancel(t *testing.T) {
	f := &fakeSite{pages: map[string]Response{}}
	ctx, cancel := context.WithCancel(context.Background())
	c := Crawl{Get: f.get, Agent: "toolips", Limit: 5, Sleep: func(ctx context.Context, _ time.Duration) error {
		cancel()
		return ctx.Err()
	}}
	if _, err := c.List(ctx, mustURL(t, "https://site.test/")); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v, want context.Canceled", err)
	}
}

func FuzzMarkdown(f *testing.F) {
	f.Add([]byte("<main><h1>x</h1><ul><li>a<ul><li>b</li></ul></li></ul><table><tr><td>1</td></tr></table></main>"))
	f.Add([]byte("<pre>```</pre><a href='//h/(x)'>[y]</a><blockquote><blockquote>q</blockquote></blockquote>"))
	f.Add([]byte("<html><body><nav>n</nav><p>t<br>u</p><img src=x alt=']('>"))
	f.Add([]byte("<pre><code class='language-a`b'>x</code></pre><table><tr><td><pre>a|b</pre></td></tr></table><ul><li><input type=checkbox>c</li></ul>"))
	base, _ := url.Parse("https://site.test/dir/")
	f.Fuzz(func(t *testing.T, in []byte) {
		doc, err := Parse(in)
		if err != nil {
			return
		}
		md := Markdown(doc, base)
		if !utf8.ValidString(md) {
			t.Fatalf("invalid UTF-8 from %q", in)
		}
		if strings.Contains(strings.ToLower(md), "<script") {
			t.Fatalf("a script tag in %q from %q", md, in)
		}
		_ = Extract(doc, base)
	})
}

// The longest matching rule decides; at equal length, allow wins, in
// either order. A * may match nothing, and a $ ends the path.
func TestRobotsMatchEdges(t *testing.T) {
	r := ParseRobots([]byte(`User-agent: *
Disallow: /page
Allow: /page
Allow: /open
Disallow: /open
Disallow: /private
Allow: /pri
Disallow: /a*b
Disallow: /*x*y
Disallow: /end$
`), "toolips")
	for path, want := range map[string]bool{
		"/page":      true,
		"/open":      true,
		"/private/x": false,
		"/pri":       true,
		"/ab":        false,
		"/a/b":       false,
		"/yx":        true,
		"/xy":        false,
		"/end":       false,
		"/end/end":   true,
		"/endx":      true,
	} {
		if got := r.Allowed(path); got != want {
			t.Errorf("%q: %t, want %t", path, got, want)
		}
	}
}

// A Crawl-delay counts only above 0 and under a day; a later line that
// does not count keeps the one before.
func TestRobotsCrawlDelayRange(t *testing.T) {
	for body, want := range map[string]time.Duration{
		"Crawl-delay: 5\nCrawl-delay: 0\n": 5 * time.Second,
		"Crawl-delay: 86400\n":             0,
		"Crawl-delay: 86399\n":             86399 * time.Second,
	} {
		if r := ParseRobots([]byte("User-agent: *\n"+body), "toolips"); r.Delay != want {
			t.Errorf("%q: delay %v, want %v", body, r.Delay, want)
		}
	}
}

// At most 50 Sitemap lines are kept, the first 50.
func TestRobotsKeeps50Sitemaps(t *testing.T) {
	var b strings.Builder
	for i := range 51 {
		b.WriteString("Sitemap: https://site.test/s" + strconv.Itoa(i+1) + ".xml\n")
	}
	r := ParseRobots([]byte(b.String()), "toolips")
	if len(r.Sitemaps) != 50 || r.Sitemaps[49] != "https://site.test/s50.xml" {
		t.Errorf("%d sitemaps, the last %q; want 50", len(r.Sitemaps), r.Sitemaps[len(r.Sitemaps)-1])
	}
}

// The first 10000 lines are read and the rest is not.
func TestRobotsReads10000Lines(t *testing.T) {
	var b strings.Builder
	b.WriteString("User-agent: *\n")
	for range 9998 {
		b.WriteString("# filler\n")
	}
	b.WriteString("Disallow: /last\nDisallow: /late\n")
	r := ParseRobots([]byte(b.String()), "toolips")
	if r.Allowed("/last") || !r.Allowed("/late") {
		t.Errorf("/last allowed %t, /late allowed %t; want line 10000 read and line 10001 not", r.Allowed("/last"), r.Allowed("/late"))
	}
}

func noSleep(context.Context, time.Duration) error { return nil }

// The wait between requests: the Crawl-delay when it is longer than
// c.Wait, up to 10 seconds; a delay of exactly 10 seconds is no problem.
func TestCrawlDelayLimits(t *testing.T) {
	for _, c := range []struct {
		delay    string
		wait     time.Duration
		want     time.Duration
		problems int
	}{
		{"10", time.Second, 10 * time.Second, 0},
		{"30", time.Second, 10 * time.Second, 1},
		{"30", 30 * time.Second, 30 * time.Second, 0},
	} {
		f := &fakeSite{pages: map[string]Response{
			"https://site.test/robots.txt": {Status: 200, Body: []byte("User-agent: *\nCrawl-delay: " + c.delay + "\n")},
			"https://site.test/":           htmlPage(`<title>Home</title>`),
		}}
		var waits []time.Duration
		cr := Crawl{Get: f.get, Agent: "toolips", Limit: 5, Wait: c.wait, Sleep: func(_ context.Context, d time.Duration) error {
			waits = append(waits, d)
			return nil
		}}
		s, err := cr.List(context.Background(), mustURL(t, "https://site.test/"))
		if err != nil || len(waits) == 0 || waits[0] != c.want || len(s.Problems) != c.problems {
			t.Errorf("delay %s, wait %v: waits %v, problems %q, %v; want %v and %d problems", c.delay, c.wait, waits, s.Problems, err, c.want, c.problems)
		}
		if c.problems == 1 && !strings.Contains(s.Problems[0], "this list waits 10s") {
			t.Errorf("problem %q", s.Problems[0])
		}
	}
}

// At most 10 sitemap files are read.
func TestCrawlReads10Sitemaps(t *testing.T) {
	robots := "User-agent: *\n"
	pages := map[string]Response{}
	for i := range 12 {
		m := "https://site.test/s" + strconv.Itoa(i+1) + ".xml"
		robots += "Sitemap: " + m + "\n"
		pages[m] = Response{Status: 200, Body: []byte(`<urlset><url><loc>https://site.test/p` + strconv.Itoa(i+1) + `</loc></url></urlset>`)}
	}
	pages["https://site.test/robots.txt"] = Response{Status: 200, Body: []byte(robots)}
	f := &fakeSite{pages: pages}
	s, err := Crawl{Get: f.get, Agent: "toolips", Limit: 100, Sleep: noSleep}.List(context.Background(), mustURL(t, "https://site.test/"))
	if err != nil || len(s.Pages) != 10 || s.Requests != 11 || s.Pages[9].URL != "https://site.test/p10" {
		t.Errorf("%d pages, %d requests, %v; want 10 pages from 10 sitemaps", len(s.Pages), s.Requests, err)
	}
}

// A robots.txt rule matches the path with its query, and a path without a
// query has none.
func TestCrawlRobotsSeesTheQuery(t *testing.T) {
	f := &fakeSite{pages: map[string]Response{
		"https://site.test/robots.txt":  {Status: 200, Body: []byte("User-agent: *\nDisallow: /*?\n")},
		"https://site.test/sitemap.xml": {Status: 200, Body: []byte(`<urlset><url><loc>https://site.test/a</loc></url><url><loc>https://site.test/p?x=1</loc></url></urlset>`)},
	}}
	s, err := Crawl{Get: f.get, Agent: "toolips", Limit: 10, Sleep: noSleep}.List(context.Background(), mustURL(t, "https://site.test/"))
	if err != nil || !slices.Equal(s.Pages, []SitePage{{URL: "https://site.test/a"}}) || s.Disallowed != 1 {
		t.Errorf("site %+v, %v", s, err)
	}
}

// failingSite answers like fakeSite, but fails the URLs in fail.
type failingSite struct {
	fakeSite
	fail map[string]bool
}

func (f *failingSite) get(ctx context.Context, u string) (Response, error) {
	if f.fail[u] {
		f.asked = append(f.asked, u)
		return Response{}, errors.New("connection reset")
	}
	return f.fakeSite.get(ctx, u)
}

// A start page that cannot be fetched fails the list; a later page that
// cannot is listed with its error.
func TestCrawlFetchErrors(t *testing.T) {
	f := &failingSite{fakeSite: fakeSite{pages: map[string]Response{}}, fail: map[string]bool{"https://site.test/": true}}
	if _, err := (Crawl{Get: f.get, Agent: "toolips", Limit: 5, Sleep: noSleep}).List(context.Background(), mustURL(t, "https://site.test/")); err == nil || err.Error() != "connection reset" {
		t.Errorf("start fails: %v, want its error", err)
	}
	f = &failingSite{fakeSite: fakeSite{pages: map[string]Response{
		"https://site.test/": htmlPage(`<a href="/a">A</a>`),
	}}, fail: map[string]bool{"https://site.test/a": true}}
	s, err := Crawl{Get: f.get, Agent: "toolips", Limit: 5, Sleep: noSleep}.List(context.Background(), mustURL(t, "https://site.test/"))
	want := []SitePage{{URL: "https://site.test/", Status: 200}, {URL: "https://site.test/a", Error: "connection reset"}}
	if err != nil || !slices.Equal(s.Pages, want) {
		t.Errorf("a later page fails: %+v, %v", s.Pages, err)
	}
}

// A page that redirects to another host is listed with that error and its
// links are not followed; links of a page redirected on the same site
// resolve against where it landed.
func TestCrawlFollowsWhereThePageLanded(t *testing.T) {
	away := htmlPage(`<a href="/never">x</a>`)
	away.URL = mustURL(t, "https://other.test/x")
	moved := htmlPage(`<a href="next">next</a>`)
	moved.URL = mustURL(t, "https://site.test/dir/")
	f := &fakeSite{pages: map[string]Response{
		"https://site.test/":      htmlPage(`<a href="/away">away</a><a href="/moved">moved</a>`),
		"https://site.test/away":  away,
		"https://site.test/moved": moved,
	}}
	s, err := Crawl{Get: f.get, Agent: "toolips", Limit: 10, Sleep: noSleep}.List(context.Background(), mustURL(t, "https://site.test/"))
	if err != nil || len(s.Pages) != 4 {
		t.Fatalf("pages %+v, %v", s.Pages, err)
	}
	if p := s.Pages[1]; p.URL != "https://site.test/away" || p.Error != "redirected to another host: https://other.test/x" {
		t.Errorf("redirected away: %+v", p)
	}
	if s.Pages[3].URL != "https://site.test/dir/next" || slices.Contains(f.asked, "https://site.test/never") {
		t.Errorf("pages %+v, asked %q", s.Pages, f.asked)
	}
}

// A link or a picture right after another keeps a space between them.
func TestMarkdownKeepsLinksApart(t *testing.T) {
	doc, err := Parse([]byte(`<p><a href="/a">A</a><img src="/p.png" alt="pic"><a href="/b">B</a></p>`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := Markdown(doc, mustURL(t, "https://site.test/")), "[A](https://site.test/a) ![pic](https://site.test/p.png) [B](https://site.test/b)\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Each request that gives no page is counted in Failed and named in
// Problems: a fetch that fails, a redirect to another host, a status of 400
// or more, and a sitemap robots.txt names that cannot be read. The usual
// /sitemap.xml missing is no problem.
func TestCrawlFailuresAreProblems(t *testing.T) {
	away, _ := url.Parse("https://other.test/x")
	f := &fakeSite{pages: map[string]Response{
		"https://site.test/robots.txt": {Status: 200, Body: []byte("Sitemap: https://site.test/gone.xml\nSitemap: https://site.test/down.xml\n")},
		"https://site.test/":           htmlPage(`<a href="/away">1</a><a href="/down">2</a><a href="/gone">3</a><a href="/ok">4</a>`),
		"https://site.test/away":       {Status: 200, URL: away},
		"https://site.test/ok":         htmlPage(`<title>OK</title>`),
	}}
	broken := errors.New("connection reset")
	get := func(ctx context.Context, u string) (Response, error) {
		if strings.HasSuffix(u, "/down") || strings.HasSuffix(u, "/down.xml") {
			f.asked = append(f.asked, u)
			return Response{}, broken
		}
		return f.get(ctx, u)
	}
	c := Crawl{Get: get, Agent: "toolips", Limit: 10, Sleep: func(context.Context, time.Duration) error { return nil }}
	s, err := c.List(context.Background(), mustURL(t, "https://site.test/"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"the sitemap https://site.test/gone.xml answered 404 Not Found",
		"the sitemap https://site.test/down.xml cannot be read: connection reset",
		"https://site.test/away is redirected to another host: https://other.test/x",
		"https://site.test/down cannot be fetched: connection reset",
		"https://site.test/gone answered 404 Not Found",
	}
	if !slices.Equal(s.Problems, want) || s.Failed != len(want) {
		t.Errorf("failed %d, problems %q\nwant %q", s.Failed, s.Problems, want)
	}

	// No sitemap at the usual place and every page fine: no problem.
	f = &fakeSite{pages: map[string]Response{"https://site.test/": htmlPage(`<title>Home</title>`)}}
	c.Get = f.get
	s, err = c.List(context.Background(), mustURL(t, "https://site.test/"))
	if err != nil || s.Failed != 0 || len(s.Problems) != 0 {
		t.Errorf("a clean site: failed %d, problems %q, %v", s.Failed, s.Problems, err)
	}
}

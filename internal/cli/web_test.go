package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sgnd/toolips/internal/out"
)

// The web commands against a fixture site on 127.0.0.1: no test uses the
// network.

// webSite serves the fixture page of internal/webx, a robots.txt, a
// sitemap and the error cases. hits counts every request.
func webSite(t *testing.T, withSitemap bool) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	page, err := os.ReadFile("../webx/testdata/page.html")
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	var s *httptest.Server
	mux := http.NewServeMux()
	html := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(body))
		}
	}
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		body := "User-agent: *\nDisallow: /private\n"
		if withSitemap {
			body += "Sitemap: " + s.URL + "/sitemap.xml\n"
		}
		_, _ = w.Write([]byte(body))
	})
	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		if !withSitemap {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<urlset><url><loc>` + s.URL + `/dir/page</loc></url><url><loc>` + s.URL + `/about</loc></url>` +
			`<url><loc>` + s.URL + `/private/x</loc></url><url><loc>http://other.invalid/p</loc></url></urlset>`))
	})
	mux.HandleFunc("/dir/page", html(string(page)))
	mux.HandleFunc("/", html(`<html lang="en"><head><title>Home</title></head><body><main><h1>Home</h1><a href="/about">About</a> <a href="/private/x">Private</a> <a href="http://other.invalid/">Away</a> <a href="/dir/page#notes">Notes</a></main></body></html>`))
	mux.HandleFunc("/about", html(`<title>About</title><main><p>About us.</p><a href="/">Home</a></main>`))
	mux.HandleFunc("/hop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/dir/page", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/away", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://other.invalid/x", http.StatusFound)
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) })
	mux.HandleFunc("/data.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"a":1}`))
	})
	mux.HandleFunc("/deep", html(strings.Repeat("<div>", 600)))
	mux.HandleFunc("/gone", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("<title>Gone</title><h1>Not here</h1>"))
	})
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	old := webWait
	webWait = time.Millisecond
	t.Cleanup(func() { webWait = old })
	return s, &hits
}

var elapsed = regexp.MustCompile(`in \d+ ms`)

// golden compares text, with the server's address as http://site.test,
// with testdata/web/NAME. TOOLIPS_GOLDEN=update writes the file instead.
func golden(t *testing.T, s *httptest.Server, name, text string) {
	t.Helper()
	text = elapsed.ReplaceAllString(strings.ReplaceAll(text, s.URL, "http://site.test"), "in N ms")
	p := filepath.Join("testdata", "web", name)
	if os.Getenv("TOOLIPS_GOLDEN") == "update" {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if text != string(want) {
		t.Errorf("%s:\n%s\nwant:\n%s", name, text, want)
	}
}

func TestWebPageReadText(t *testing.T) {
	s, _ := webSite(t, false)
	code, text := runText(t, []string{"web", "page", "read", s.URL + "/hop"})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, text)
	}
	golden(t, s, "page-read.txt", text)
}

func TestWebPageReadJSON(t *testing.T) {
	s, _ := webSite(t, false)
	code, env := runFailure(t, []string{"web", "page", "read", s.URL + "/dir/page", "-o", "json"})
	d := dataOf(env)
	if code != 0 || d["url"] != s.URL+"/dir/page" || d["title"] != "Field notes" || !strings.HasPrefix(d["markdown"].(string), "# Field *notes*\n") {
		t.Errorf("exit %d, data %v", code, d)
	}
}

func TestWebPageReadHidesUserinfo(t *testing.T) {
	s, _ := webSite(t, false)
	withUser := strings.Replace(s.URL, "http://", "http://ann:secret@", 1) + "/dir/page"
	code, env := runFailure(t, []string{"web", "page", "read", withUser, "-o", "json"})
	if d := dataOf(env); code != 0 || d["url"] != s.URL+"/dir/page" {
		t.Errorf("exit %d, url %v; want it without the user name and password", code, d["url"])
	}
}

func TestWebPageExtractText(t *testing.T) {
	s, _ := webSite(t, false)
	code, text := runText(t, []string{"web", "page", "extract", s.URL + "/dir/page"})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, text)
	}
	golden(t, s, "page-extract.txt", text)
}

func TestWebPageCheckText(t *testing.T) {
	s, _ := webSite(t, false)
	code, text := runText(t, []string{"web", "page", "check", s.URL + "/hop"})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, text)
	}
	golden(t, s, "page-check.txt", text)
	// A page that answers 404 is a finding, not a failure.
	code, env := runFailure(t, []string{"web", "page", "check", s.URL + "/gone", "-o", "json"})
	if p, _ := dataOf(env)["problems"].([]any); code != 0 || len(p) == 0 || p[0] != "the page answered 404 Not Found" {
		t.Errorf("gone: exit %d, data %v", code, dataOf(env))
	}
}

func TestWebSiteListFromSitemap(t *testing.T) {
	s, hits := webSite(t, true)
	code, text := runText(t, []string{"web", "site", "list", s.URL + "/"})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, text)
	}
	golden(t, s, "site-list-sitemap.txt", text)
	if hits.Load() != 2 {
		t.Errorf("%d requests, want 2 (robots.txt and the sitemap)", hits.Load())
	}
}

func TestWebSiteListFromLinks(t *testing.T) {
	s, _ := webSite(t, false)
	code, text := runText(t, []string{"web", "site", "list", s.URL + "/"})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, text)
	}
	golden(t, s, "site-list-links.txt", text)
}

// Each failure names its code, and the stops make no request.
func TestWebErrors(t *testing.T) {
	s, hits := webSite(t, false)
	for _, tc := range []struct {
		args []string
		code out.Code
	}{
		{[]string{"web", "page", "read", s.URL + "/away"}, out.CodeHTTPDenied},
		{[]string{"web", "page", "read", s.URL + "/loop"}, out.CodeHostUnreachable},
		{[]string{"web", "page", "read", s.URL + "/gone"}, out.CodeHTTPDenied},
		{[]string{"web", "page", "extract", s.URL + "/data.json"}, out.CodeDataUnsupp},
		{[]string{"web", "page", "read", s.URL + "/deep"}, out.CodeDataUnsupp},
		{[]string{"web", "page", "check", "ftp://example.com/"}, out.CodeUsage},
		{[]string{"web", "page", "read", "http://127.0.0.1:1/"}, out.CodeHostUnreachable},
		{[]string{"web", "site", "list", s.URL + "/private/x"}, out.CodeHTTPDenied},
		{[]string{"web", "site", "list", s.URL, "--max-pages", "0"}, out.CodeUsage},
		{[]string{"web", "site", "list", s.URL, "--max-pages", "1001"}, out.CodeUsage},
	} {
		code, env := runFailure(t, append(tc.args, "-o", "json"))
		if code != tc.code.Exit || errOf(env)["code"] != tc.code.Name {
			t.Errorf("%v: exit %d, error %v; want %s", tc.args, code, errOf(env), tc.code.Name)
		}
	}
	code, env := runFailure(t, []string{"web", "page", "read", s.URL + "/away", "-o", "json"})
	if msg, _ := errOf(env)["message"].(string); code == 0 || !strings.Contains(msg, "http://other.invalid/x") {
		t.Errorf("away: message %q; want it to name the target", msg)
	}

	// More pages than the default need a person's yes: an agent is
	// stopped before any request.
	before := hits.Load()
	asCaller(t, true)
	code, env = runFailure(t, []string{"web", "site", "list", s.URL, "--max-pages", "21", "-o", "json"})
	if code != out.CodeConfirmRequired.Exit || errOf(env)["code"] != out.CodeConfirmRequired.Name || hits.Load() != before {
		t.Errorf("exit %d, error %v, %d requests; want CONFIRM_REQUIRED and none", code, errOf(env), hits.Load()-before)
	}
	code, _ = runFailure(t, []string{"web", "site", "list", s.URL, "--max-pages", "21", "--yes", "-o", "json"})
	if code != 0 {
		t.Errorf("with --yes: exit %d", code)
	}
}

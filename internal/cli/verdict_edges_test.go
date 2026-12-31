package cli

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/webx"
)

// The edges of the web verdicts and of the output rules: a status of
// exactly 400, a list of exactly the most pages, a clean result, and the
// -o flag in the places a person may put it.

// badRequestSite answers every path with a web page and status 400.
func badRequestSite(t *testing.T) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("<title>Bad</title><h1>Bad request</h1>"))
	}))
	t.Cleanup(s.Close)
	return s
}

func TestWebPageReadStopsAtExactly400(t *testing.T) {
	s := badRequestSite(t)
	code, env := runFailure(t, []string{"web", "page", "read", s.URL + "/", "-o", "json"})
	if code != out.ExitDenied || errOf(env)["code"] != "HTTP_DENIED" {
		t.Errorf("exit %d, error %v; want HTTP_DENIED", code, errOf(env))
	}
}

func TestWebPageCheckFailsAtExactly400(t *testing.T) {
	s := badRequestSite(t)
	code, env := runFailure(t, []string{"web", "page", "check", s.URL + "/", "-o", "json"})
	if code != out.ExitDenied || env["ok"] != false || errOf(env)["code"] != "HTTP_DENIED" {
		t.Errorf("exit %d, ok %v, error %v; want HTTP_DENIED", code, env["ok"], errOf(env))
	}
}

// An answer that names no Content-Type and is no web page: an error status is
// named, with the code a page with that status gets, and a 200 is told in a
// sentence.
func TestWebPageWithoutAContentType(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Content-Type"] = nil // no header, also not a guessed one
		if r.URL.Path == "/boom" {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_, _ = w.Write([]byte("plain words"))
	}))
	defer s.Close()
	for _, c := range []struct {
		verb, path string
		exit       int
		code, msg  string
	}{
		{"check", "/boom", out.ExitDenied, "HTTP_DENIED", s.URL + "/boom answered 500 Internal Server Error"},
		{"read", "/boom", out.ExitDenied, "HTTP_DENIED", "the page answered 500 Internal Server Error"},
		{"extract", "/boom", out.ExitDenied, "HTTP_DENIED", "the page answered 500 Internal Server Error"},
		{"check", "/ok", out.ExitInvalid, "DATA_UNSUPPORTED", "the URL answered without a Content-Type, and what it sent is not a web page"},
		{"read", "/ok", out.ExitInvalid, "DATA_UNSUPPORTED", "the URL answered without a Content-Type, and what it sent is not a web page"},
		{"extract", "/ok", out.ExitInvalid, "DATA_UNSUPPORTED", "the URL answered without a Content-Type, and what it sent is not a web page"},
	} {
		code, env := runFailure(t, []string{"web", "page", c.verb, s.URL + c.path, "-o", "json"})
		if e := errOf(env); code != c.exit || e["code"] != c.code || e["message"] != c.msg {
			t.Errorf("%s %s: exit %d, error %v; want %s, %q", c.verb, c.path, code, e, c.code, c.msg)
		}
	}
}

func TestWebPageCheckCleanPageSaysNoProblems(t *testing.T) {
	text := pageCheckOut{URL: "https://site.test/", Status: 200}.Text()
	if !strings.Contains(text, "no problems found") {
		t.Errorf("a clean page with status 200 gives no verdict:\n%s", text)
	}
}

func TestWebPageExtractCountsItemsNotShown(t *testing.T) {
	p := pageExtractOut{URL: "https://site.test/", Page: webx.Page{
		Headings: []webx.Heading{{Level: 1, Text: "Top"}}, HeadingsNotShown: 2,
		Links: []webx.Link{{URL: "https://site.test/a", Site: true}}, LinksNotShown: 4,
		Images: []webx.Image{{Src: "a.png", Alt: "a"}}, ImagesNotShown: 6,
	}}
	text := p.Text()
	for _, want := range []string{"headings: 3\n", "links: 5\n", "images: 7\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

func TestSiteListAtExactlyTheLimit(t *testing.T) {
	s, _ := webSite(t, true)
	code, env := runFailure(t, []string{"web", "site", "list", s.URL + "/", "--max-pages", "1000", "--yes", "-o", "json"})
	if code != 0 {
		t.Errorf("--max-pages 1000: exit %d, error %v; want it accepted", code, errOf(env))
	}
}

func TestSiteListCleanListSaysNoProblems(t *testing.T) {
	text := siteListOut{Site: webx.Site{Site: "https://site.test", Source: "sitemap",
		Pages: []webx.SitePage{{URL: "https://site.test/"}}, Requests: 2}}.Text()
	if !strings.Contains(text, "no problems found") {
		t.Errorf("a full list with no problem gives no verdict:\n%s", text)
	}
	if strings.Contains(text, "not asked") || strings.Contains(text, "not listed") {
		t.Errorf("a list that left nothing out says it did:\n%s", text)
	}
}

func TestWebCommandsUseTheCommandContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	if ctxOf(cmd).Err() == nil {
		t.Error("a cancelled command context does not reach the web request")
	}
}

func TestSiteListHelpNamesTheWait(t *testing.T) {
	if long := webSiteList().Long; !strings.Contains(long, "at least 500ms between two") {
		t.Errorf("the help names no 500ms wait between requests:\n%s", long)
	}
}

func TestUsageErrorNamesItsCommand(t *testing.T) {
	code, env := runFailure(t, []string{"web", "site", "list", "-o", "json"})
	if code != out.CodeUsage.Exit || env["command"] != "web.site.list" {
		t.Errorf("exit %d, command %v; want USAGE from web.site.list", code, env["command"])
	}
}

func TestRootErrorNamesToolips(t *testing.T) {
	code, env := runFailure(t, []string{"--no-such-flag", "-o", "json"})
	if code != out.CodeUsage.Exit || env["command"] != "toolips" {
		t.Errorf("exit %d, command %v; want USAGE from toolips", code, env["command"])
	}
}

func TestOutputFlagRejectsUnknownFormat(t *testing.T) {
	code, env := runFailure(t, []string{"version", "-o", "yaml"})
	if code != out.CodeUsage.Exit || errOf(env)["code"] != out.CodeUsage.Name {
		t.Errorf("-o yaml: exit %d, error %v; want USAGE", code, errOf(env))
	}
}

func TestOutputFlagAsTheLastWord(t *testing.T) {
	code, env := runFailure(t, []string{"version", "-o"})
	if code != out.CodeUsage.Exit {
		t.Errorf("-o with no value: exit %d, error %v; want USAGE", code, errOf(env))
	}
}

func TestShortOutputFlagJoinedToItsValue(t *testing.T) {
	var so, se bytes.Buffer
	old := out.P
	out.P = &out.Printer{Format: "json", Version: Version, Start: time.Now(), W: &so, Err: &se}
	defer func() { out.P = old }()
	code := executeArgs([]string{"web", "site", "list", "-otext"})
	all := so.String() + se.String()
	if code != out.CodeUsage.Exit || strings.Contains(all, `"ok"`) || !strings.Contains(all, "USAGE") {
		t.Errorf("-otext on a usage error: exit %d, answer %q; want it as text", code, all)
	}
}

// A result that has a field of the input's name keeps that one, once; the
// same name deeper in the result is another field.
func TestInputFieldIsWrittenOnce(t *testing.T) {
	for _, c := range []struct {
		field string
		data  any
		want  string
	}{
		{"snippet", execOut{Snippet: "sums", Tier: "read", Steps: []stepRun{}}, `{"snippet":"sums","tier":"read","steps":[]}`},
		{"file", map[string]any{"files": []any{map[string]any{"file": "a"}}}, `{"file":["x"],"files":[{"file":"a"}]}`},
	} {
		b, err := inputOut{field: c.field, inputs: []string{"x"}, data: c.data}.MarshalJSON()
		if err != nil || string(b) != c.want {
			t.Errorf("got %s (%v); want %s", b, err, c.want)
		}
	}
}

func TestInputFieldOnAnEmptyResult(t *testing.T) {
	b, err := inputOut{field: "document", inputs: []string{"a.pdf"}, data: struct{}{}}.MarshalJSON()
	if err != nil || string(b) != `{"document":["a.pdf"]}` {
		t.Errorf("got %s (%v); want the input field on an empty result", b, err)
	}
}

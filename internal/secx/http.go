package secx

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/sgnd/toolips/internal/out"
)

// The limits of ShowHTTP.
const (
	httpTimeout  = 15 * time.Second // the whole request, redirects and body included
	maxRedirects = 4                // the fifth redirect stops the request
	maxBodyRead  = 64 << 10         // bytes of the body read, then dropped
)

// ErrURL means the URL given is not one ShowHTTP fetches: it must be http
// or https and name a host.
var ErrURL = errors.New("the URL must be http or https and name a host")

// HTTPResponse is what a URL answers: the redirects on the way, the final
// status and the headers of the final response.
type HTTPResponse struct {
	URL       string         `json:"url"`
	Redirects []HTTPRedirect `json:"redirects"`
	Status    int            `json:"status"`
	Headers   []HTTPHeader   `json:"headers"`
}

// HTTPRedirect is one redirect: its status and the URL it points to.
type HTTPRedirect struct {
	Status   int    `json:"status"`
	Location string `json:"location"`
}

// HTTPHeader is one value of a response header. A header sent twice is two
// entries, in the order the server sent them.
type HTTPHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func (h HTTPResponse) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", out.SafeText(h.URL))
	for _, r := range h.Redirects {
		fmt.Fprintf(&b, "  %-8s %d %s\n", "redirect", r.Status, out.SafeText(r.Location))
	}
	fmt.Fprintf(&b, "  %-8s %d %s\n", "status", h.Status, http.StatusText(h.Status))
	for _, hd := range h.Headers {
		fmt.Fprintf(&b, "  %-8s %s: %s\n", "header", out.SafeText(hd.Name), out.SafeText(hd.Value))
	}
	return b.String()
}

// leadingScheme matches a scheme at the start of a URL (RFC 3986, 3.1).
var leadingScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)

// HTTPURL is the URL ShowHTTP fetches for raw: https:// is added when raw
// does not start with a scheme. It answers ErrURL for another scheme or no
// host.
func HTTPURL(raw string) (string, error) {
	if !leadingScheme.MatchString(raw) {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw, fmt.Errorf("%w: %v", ErrURL, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return raw, ErrURL
	}
	return raw, nil
}

func httpClient(c *http.Client) *http.Client {
	if c == nil {
		return &http.Client{Timeout: httpTimeout}
	}
	cp := *c
	return &cp
}

// ShowHTTP fetches rawURL with a GET and follows up to maxRedirects
// redirects, also to other hosts. client gives the transport and the
// timeout; nil means the default 15 seconds. The URL in the result is the
// one fetched, also when the request fails.
func ShowHTTP(rawURL string, client *http.Client) (HTTPResponse, error) {
	u, err := HTTPURL(rawURL)
	res := HTTPResponse{URL: u, Redirects: []HTTPRedirect{}, Headers: []HTTPHeader{}}
	if err != nil {
		return res, err
	}
	c := httpClient(client)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects {
			return fmt.Errorf("stopped after %d redirects", maxRedirects)
		}
		res.Redirects = append(res.Redirects, HTTPRedirect{Status: req.Response.StatusCode, Location: req.URL.String()})
		return nil
	}
	resp, err := c.Get(u)
	if err != nil {
		return res, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyRead))

	res.Status = resp.StatusCode
	names := make([]string, 0, len(resp.Header))
	for name := range resp.Header {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, v := range resp.Header[name] {
			res.Headers = append(res.Headers, HTTPHeader{Name: name, Value: out.SafeText(v)})
		}
	}
	return res, nil
}

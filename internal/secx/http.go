package secx

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sgnd/toolips/internal/out"
)

// The limits of ShowHTTP.
const (
	httpTimeout    = 15 * time.Second // the whole request, redirects and body included
	maxRedirects   = 4                // the fifth redirect stops the request
	maxBodyRead    = 64 << 10         // bytes of the body read, then dropped
	maxHeaderBytes = 64 << 10         // bytes of response headers read; more stops the request
	maxHeaders     = 100              // header values shown; the rest are counted
	maxHeaderValue = 2048             // bytes of one header value shown; the rest is cut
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
	// HeadersNotShown counts the header values after the first maxHeaders.
	HeadersNotShown int `json:"headers_not_shown,omitempty"`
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
	// Cut means Value holds only the first maxHeaderValue bytes.
	Cut bool `json:"cut,omitempty"`
}

func (h HTTPResponse) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", out.SafeText(h.URL))
	for _, r := range h.Redirects {
		fmt.Fprintf(&b, "  %-8s %d %s\n", "redirect", r.Status, out.SafeText(r.Location))
	}
	fmt.Fprintf(&b, "  %-8s %d %s\n", "status", h.Status, http.StatusText(h.Status))
	for _, hd := range h.Headers {
		cut := ""
		if hd.Cut {
			cut = fmt.Sprintf(" (cut at %d bytes)", maxHeaderValue)
		}
		fmt.Fprintf(&b, "  %-8s %s: %s%s\n", "header", out.SafeText(hd.Name), out.SafeText(hd.Value), cut)
	}
	if h.HeadersNotShown > 0 {
		fmt.Fprintf(&b, "  %d more headers not shown (at most %d are)\n", h.HeadersNotShown, maxHeaders)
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
		return raw, fmt.Errorf("%w: %v", ErrURL, hideUserinfo(err))
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return raw, ErrURL
	}
	return raw, nil
}

// WithoutUserinfo is raw without the user name and password in front of its
// host. raw need not parse as a URL and may have no scheme.
func WithoutUserinfo(raw string) string {
	scheme := leadingScheme.FindString(raw)
	rest := raw[len(scheme):]
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	at := strings.LastIndex(rest[:end], "@")
	if at < 0 {
		return raw
	}
	return scheme + rest[at+1:]
}

// hideUserinfo takes the user name and password out of the URL that err
// names. Go's own errors keep the user name and print *** for the password.
func hideUserinfo(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		ue.URL = WithoutUserinfo(ue.URL)
	}
	return err
}

// httpTransport is the transport of ShowHTTP: the proxy from the
// environment, as the default transport has.
func httpTransport() *http.Transport {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Transport{
		MaxResponseHeaderBytes: maxHeaderBytes,
		Proxy:                  http.ProxyFromEnvironment,
		DialContext:            d.DialContext,
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    10 * time.Second,
		ExpectContinueTimeout:  time.Second,
	}
}

// httpClient is the client of ShowHTTP; a timeout of 0 means httpTimeout.
func httpClient(timeout time.Duration, tr *http.Transport) *http.Client {
	if timeout <= 0 {
		timeout = httpTimeout
	}
	return &http.Client{Timeout: timeout, Transport: tr}
}

// ShowHTTP fetches rawURL with a GET and follows up to maxRedirects
// redirects, also to other hosts. timeout bounds the whole request; 0 means
// httpTimeout. The URL in the result is the one fetched, also when the
// request fails. A user name and password in the URL are sent, and shown
// nowhere: not in the result, not in an error.
func ShowHTTP(rawURL string, timeout time.Duration) (HTTPResponse, error) {
	u, err := HTTPURL(rawURL)
	res := HTTPResponse{URL: WithoutUserinfo(u), Redirects: []HTTPRedirect{}, Headers: []HTTPHeader{}}
	if err != nil {
		return res, err
	}
	tr := httpTransport()
	defer tr.CloseIdleConnections()
	c := httpClient(timeout, tr)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects {
			return fmt.Errorf("stopped after %d redirects", maxRedirects)
		}
		res.Redirects = append(res.Redirects, HTTPRedirect{Status: req.Response.StatusCode, Location: WithoutUserinfo(req.URL.String())})
		return nil
	}
	resp, err := c.Get(u)
	if err != nil {
		return res, hideUserinfo(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyRead))

	res.Status = resp.StatusCode
	res.Headers, res.HeadersNotShown = shownHeaders(resp.Header)
	return res, nil
}

// shownHeaders lists the header values of h sorted by name, a header sent
// twice in the order the server sent it. It keeps the first maxHeaders
// values, cuts each to maxHeaderValue bytes, and counts the values it left
// out.
func shownHeaders(h http.Header) ([]HTTPHeader, int) {
	names := make([]string, 0, len(h))
	for name := range h {
		names = append(names, name)
	}
	sort.Strings(names)
	shown := []HTTPHeader{}
	left := 0
	for _, name := range names {
		for _, v := range h[name] {
			if len(shown) == maxHeaders {
				left++
				continue
			}
			v, cut := cutValue(v)
			shown = append(shown, HTTPHeader{Name: name, Value: out.SafeText(v), Cut: cut})
		}
	}
	return shown, left
}

// cutValue is v up to maxHeaderValue bytes, cut where a UTF-8 character
// starts, and whether it was cut.
func cutValue(v string) (string, bool) {
	if len(v) <= maxHeaderValue {
		return v, false
	}
	n := maxHeaderValue
	for n > 0 && !utf8.RuneStart(v[n]) {
		n--
	}
	return v[:n], true
}

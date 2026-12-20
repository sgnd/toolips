package secx

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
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

// errRedirectInside stops a redirect to a loopback, private, link-local or
// unspecified address when the URL named was not on one.
var errRedirectInside = errors.New("not following a redirect to a loopback, private or link-local address, because the URL named is not on one")

// internalAddr reports whether a is a loopback, private, link-local or
// unspecified address, IPv4 or IPv6.
func internalAddr(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() ||
		a.IsLinkLocalMulticast() || a.IsUnspecified()
}

// dialAllowed says whether ShowHTTP may connect to a. Before the first
// redirect it may connect anywhere: the person named the host. After it, it
// connects to an internal address only when the start was internal too.
func dialAllowed(a netip.Addr, redirected, startInternal bool) bool {
	return !redirected || startInternal || !internalAddr(a)
}

// redirectGuard holds the state dialAllowed needs during one ShowHTTP.
// The transport may dial from more than one goroutine, so both are atomic.
type redirectGuard struct {
	redirected    atomic.Bool // a redirect is being followed
	startInternal atomic.Bool // the URL named reached an internal address
}

// control runs for every connection the transport dials, with the address
// after name resolution.
func (g *redirectGuard) control(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	if !g.redirected.Load() {
		if internalAddr(a) {
			g.startInternal.Store(true)
		}
		return nil
	}
	if !dialAllowed(a, true, g.startInternal.Load()) {
		return errRedirectInside
	}
	return nil
}

// redirectTo checks the target of a redirect before it is followed: an
// address literal is checked here, a name when it is dialled.
func (g *redirectGuard) redirectTo(u *url.URL) error {
	if a, err := netip.ParseAddr(u.Hostname()); err == nil && !dialAllowed(a, true, g.startInternal.Load()) {
		return errRedirectInside
	}
	g.redirected.Store(true)
	return nil
}

// httpTransport is the transport of ShowHTTP: the proxy from the
// environment, as the default transport has, and g's check on every
// connection it dials.
func httpTransport(g *redirectGuard) *http.Transport {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, Control: g.control}
	return &http.Transport{
		MaxResponseHeaderBytes: maxHeaderBytes,
		Proxy:                  http.ProxyFromEnvironment,
		DialContext:            d.DialContext,
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    10 * time.Second,
		ExpectContinueTimeout:  time.Second,
	}
}

// httpClient is the client of ShowHTTP, with g's checks on the connections
// and the redirects; a timeout of 0 means httpTimeout. It lists each
// redirect it follows in res.
func httpClient(timeout time.Duration, g *redirectGuard, res *HTTPResponse) *http.Client {
	if timeout <= 0 {
		timeout = httpTimeout
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: httpTransport(g),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			if err := g.redirectTo(req.URL); err != nil {
				return err
			}
			res.Redirects = append(res.Redirects, HTTPRedirect{Status: req.Response.StatusCode, Location: WithoutUserinfo(req.URL.String())})
			return nil
		},
	}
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
	c := httpClient(timeout, &redirectGuard{}, &res)
	defer c.CloseIdleConnections()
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

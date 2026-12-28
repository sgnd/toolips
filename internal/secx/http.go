package secx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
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
	maxHeaderName  = 256              // bytes of one header name shown; the rest is cut
)

// ErrURL means the URL given is not one ShowHTTP fetches: it must be http
// or https and name a host.
var ErrURL = errors.New("the URL must be http or https and name a host")

// ErrURLUnreadable means the text given cannot be read as a URL. It holds no
// part of that text: part of a password could stand anywhere in it.
var ErrURLUnreadable = errors.New("the text given cannot be read as a URL (RFC 3986): a character in it is not allowed where it stands; a user name or password that holds /, ?, # or @ must be percent-encoded")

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
	// NameCut means Name holds only the first maxHeaderName bytes.
	NameCut bool `json:"name_cut,omitempty"`
}

func (h HTTPResponse) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", out.SafeText(h.URL))
	for _, r := range h.Redirects {
		fmt.Fprintf(&b, "  %-8s %d %s\n", "redirect", r.Status, out.SafeText(r.Location))
	}
	fmt.Fprintf(&b, "  %-8s %d %s\n", "status", h.Status, http.StatusText(h.Status))
	for _, hd := range h.Headers {
		fmt.Fprintf(&b, "  %-8s %s%s: %s%s\n", "header", out.SafeText(hd.Name), cutMark(hd.NameCut, maxHeaderName), out.SafeText(hd.Value), cutMark(hd.Cut, maxHeaderValue))
	}
	if h.HeadersNotShown > 0 {
		fmt.Fprintf(&b, "  %d more headers not shown (at most %d are)\n", h.HeadersNotShown, maxHeaders)
	}
	return b.String()
}

// cutMark is the mark after a text cut at n bytes, or "" when cut is false.
func cutMark(cut bool, n int) string {
	if !cut {
		return ""
	}
	return fmt.Sprintf(" (cut at %d bytes)", n)
}

// leadingScheme matches a scheme at the start of a URL (RFC 3986, 3.1).
var leadingScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)

// withScheme is raw with https:// in front when it does not start with a
// scheme.
func withScheme(raw string) string {
	if leadingScheme.MatchString(raw) {
		return raw
	}
	return "https://" + raw
}

// HTTPURL is the URL ShowHTTP fetches for raw: https:// is added when raw
// does not start with a scheme. It answers ErrURLUnreadable and "" when the
// text cannot be read as a URL, and ErrURL for another scheme or no host.
func HTTPURL(raw string) (string, error) {
	raw = withScheme(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return "", ErrURLUnreadable
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return raw, ErrURL
	}
	return raw, nil
}

// WithoutUserinfo is raw without the user name and password in front of its
// host. raw may have no scheme. When raw cannot be read as a URL it is "":
// part of a password could then stand anywhere in it.
func WithoutUserinfo(raw string) string {
	if _, err := url.Parse(withScheme(raw)); err != nil {
		return ""
	}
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

// errRedirectInside stops a redirect to an internal address when the first
// request was not answered from one.
var errRedirectInside = errors.New("not following a redirect to an internal address (loopback, private, link-local, unique local, CGNAT or 0.0.0.0/8, also inside an IPv6 address), because the first request was not answered from one")

// errRedirectToProxy stops a redirect to the host and port of a proxy in use
// when the first request was not answered from an internal address.
var errRedirectToProxy = errors.New("not following a redirect to the host and port of a proxy in use, because the first request was not answered from an internal address")

var (
	// cgnat is the shared address space of carrier-grade NAT (RFC 6598).
	cgnat = netip.MustParsePrefix("100.64.0.0/10")
	// thisNetwork is "this network" (RFC 1122), 0.0.0.0 and the rest.
	thisNetwork = netip.MustParsePrefix("0.0.0.0/8")
	// nat64 is the well-known NAT64 prefix (RFC 6052): the last four bytes
	// are an IPv4 address.
	nat64 = netip.MustParsePrefix("64:ff9b::/96")
	// nat64Local is the NAT64 prefix for local use (RFC 8215).
	nat64Local = netip.MustParsePrefix("64:ff9b:1::/48")
	// sixToFour is 6to4 (RFC 3056): bytes 2 to 5 are an IPv4 address.
	sixToFour = netip.MustParsePrefix("2002::/16")
	// v4Compatible is the IPv4-compatible form (RFC 4291, deprecated): the
	// last four bytes are an IPv4 address.
	v4Compatible = netip.MustParsePrefix("::/96")
)

// internalAddr reports whether a is a loopback, private (RFC 1918), unique
// local (fc00::/7), link-local, unspecified, "this network" (0.0.0.0/8) or
// CGNAT address, or a local-use NAT64 address. An IPv6 address that carries
// an IPv4 address (IPv4-mapped, NAT64, 6to4, IPv4-compatible) is internal
// when the IPv4 address it carries is.
func internalAddr(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if v4, ok := carriedIPv4(a); ok {
		return internalAddr(v4)
	}
	return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() ||
		a.IsLinkLocalMulticast() || a.IsUnspecified() || cgnat.Contains(a) ||
		thisNetwork.Contains(a) || nat64Local.Contains(a)
}

// carriedIPv4 is the IPv4 address that the IPv6 address a carries in the
// NAT64, 6to4 or IPv4-compatible form. :: and ::1 are not IPv4-compatible
// addresses: they are the unspecified and the loopback address.
func carriedIPv4(a netip.Addr) (netip.Addr, bool) {
	if !a.Is6() || a.IsUnspecified() || a.IsLoopback() {
		return netip.Addr{}, false
	}
	b := a.As16()
	switch {
	case nat64.Contains(a), v4Compatible.Contains(a):
		return netip.AddrFrom4([4]byte(b[12:16])), true
	case sixToFour.Contains(a):
		return netip.AddrFrom4([4]byte(b[2:6])), true
	}
	return netip.Addr{}, false
}

// connInternal reports whether the far end of a connection is an internal
// address. An address that cannot be read counts as not internal.
func connInternal(remote net.Addr) bool {
	ap, err := netip.ParseAddrPort(remote.String())
	return err == nil && internalAddr(ap.Addr())
}

// literalAddr is the address host names when it is an IP address literal,
// with or without a dot at the end, also in the short and numeric IPv4 forms
// that resolvers and proxies accept (127.1, 2130706433, 0x7f.0.0.1).
func literalAddr(host string) (netip.Addr, bool) {
	host = strings.TrimSuffix(host, ".")
	if a, err := netip.ParseAddr(host); err == nil {
		return a, true
	}
	parts := strings.Split(host, ".")
	if len(parts) > 4 {
		return netip.Addr{}, false
	}
	var v uint64
	for i, p := range parts {
		n, ok := inetPart(p)
		if !ok {
			return netip.Addr{}, false
		}
		if i < len(parts)-1 {
			if n > 255 {
				return netip.Addr{}, false
			}
			v |= n << (8 * (3 - i))
			continue
		}
		// The last part fills the bytes the parts before it leave.
		if n >= 1<<(8*(5-len(parts))) {
			return netip.Addr{}, false
		}
		v |= n
	}
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}), true
}

// inetPart is the number one part of an IPv4 address names, read as
// inet_aton reads it: hexadecimal after 0x or 0X, octal after a 0, decimal
// otherwise, digits only.
func inetPart(p string) (uint64, bool) {
	base, digits := 10, p
	switch {
	case len(p) > 2 && (p[:2] == "0x" || p[:2] == "0X"):
		base, digits = 16, p[2:]
	case len(p) > 1 && p[0] == '0':
		base, digits = 8, p[1:]
	}
	// With a base given, ParseUint takes no sign, no prefix and no _.
	n, err := strconv.ParseUint(digits, base, 32)
	return n, err == nil
}

// dialAllowed says whether ShowHTTP may connect to a. Before the first
// redirect it may connect anywhere: the person named the host. After it, it
// connects to an internal address only when the start was internal too.
func dialAllowed(a netip.Addr, redirected, startInternal bool) bool {
	return !redirected || startInternal || !internalAddr(a)
}

// redirectGuard holds the state of one ShowHTTP that decides which
// redirects it follows. The transport works from more than one goroutine,
// so mu guards the state.
//
// The start counts as internal when the connection that answered the first
// request is to an internal address. Through a proxy that connection is to
// the proxy, so then the start counts as internal only when the URL named is
// an internal address literal.
type redirectGuard struct {
	// proxy picks the proxy of a request; nil means no proxy.
	proxy func(*http.Request) (*url.URL, error)

	mu            sync.Mutex
	redirected    bool            // a redirect is being followed
	startProxied  bool            // the first request went through a proxy
	startInternal bool            // the start counts as internal
	viaProxy      bool            // the request in flight goes through a proxy
	proxies       map[string]bool // the hostPortKey of each proxy used
}

// proxyFor is the transport's proxy setting: g.proxy, and a note of the
// proxy it picks. The transport asks it once for each request, before it
// gets a connection for that request.
func (g *redirectGuard) proxyFor(req *http.Request) (*url.URL, error) {
	var u *url.URL
	var err error
	if g.proxy != nil {
		u, err = g.proxy(req)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.viaProxy = err == nil && u != nil
	if !g.viaProxy {
		return u, err
	}
	if g.proxies == nil {
		g.proxies = map[string]bool{}
	}
	g.proxies[urlKey(u)] = true
	if !g.redirected {
		g.startProxied = true
		a, ok := literalAddr(req.URL.Hostname())
		g.startInternal = ok && internalAddr(a)
	}
	return u, nil
}

// urlPort is the port of u, or the port its scheme connects to when u names
// none, as the transport reads it.
func urlPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	return map[string]string{"http": "80", "https": "443", "socks5": "1080", "socks5h": "1080"}[u.Scheme]
}

// hostPortKey is host:port in one spelling for each place: an address
// literal in its standard form (IPv4 for an IPv4-mapped one), a name in lower
// case and without a dot at the end, the port without zeros in front.
func hostPortKey(host, port string) string {
	if n, err := strconv.ParseUint(port, 10, 16); err == nil {
		port = strconv.FormatUint(n, 10)
	}
	if a, ok := literalAddr(host); ok {
		return net.JoinHostPort(a.Unmap().String(), port)
	}
	return net.JoinHostPort(strings.ToLower(strings.TrimSuffix(host, ".")), port)
}

// urlKey is the hostPortKey of the host and port u connects to.
func urlKey(u *url.URL) string {
	return hostPortKey(u.Hostname(), urlPort(u))
}

// isProxy reports whether address, a host:port, is a proxy in use.
func (g *redirectGuard) isProxy(address string) bool {
	host, port, err := net.SplitHostPort(address)
	return err == nil && g.proxies[hostPortKey(host, port)]
}

// isProxyTarget reports whether a request to u goes to the host and port of
// a proxy: one in use, or via, the proxy u itself goes through. A name that
// is not plain ASCII is turned into ASCII by the transport and the proxy
// before they use it, so such a name counts when its port is a proxy's.
func (g *redirectGuard) isProxyTarget(u, via *url.URL) bool {
	proxies := make([]string, 0, len(g.proxies)+1)
	for k := range g.proxies {
		proxies = append(proxies, k)
	}
	if via != nil {
		proxies = append(proxies, urlKey(via))
	}
	target := urlKey(u)
	_, port, _ := net.SplitHostPort(target)
	for _, k := range proxies {
		_, kPort, _ := net.SplitHostPort(k)
		if k == target || (!isASCII(u.Hostname()) && kPort == port) {
			return true
		}
	}
	return false
}

// isASCII reports whether s holds only ASCII characters.
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// gotConn takes the start from the connection that answers the first
// request, when no proxy made it.
func (g *redirectGuard) gotConn(info httptrace.GotConnInfo) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.redirected || g.startProxied {
		return
	}
	g.startInternal = connInternal(info.Conn.RemoteAddr())
}

// newRequest is the first request of a ShowHTTP: a GET of rawURL that
// reports its connection to gotConn.
func (g *redirectGuard) newRequest(rawURL string) (*http.Request, error) {
	ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{GotConn: g.gotConn})
	return http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
}

// control runs for every connection the transport dials to a server, with
// the address after name resolution. It marks nothing: an address may be
// tried and not answer.
func (g *redirectGuard) control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !dialAllowed(ap.Addr(), g.redirected, g.startInternal) {
		return errRedirectInside
	}
	return nil
}

// redirectTo checks the target of a redirect before it is followed. An
// address literal is checked here, which is also the check that holds
// through a proxy; a name is checked when it is dialled without one. The
// host and port of a proxy in use are refused here too, unless the start
// was internal.
func (g *redirectGuard) redirectTo(u *url.URL) error {
	var via *url.URL
	if g.proxy != nil {
		via, _ = g.proxy(&http.Request{URL: u})
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if a, ok := literalAddr(u.Hostname()); ok && !dialAllowed(a, true, g.startInternal) {
		return errRedirectInside
	}
	if !g.startInternal && g.isProxyTarget(u, via) {
		return errRedirectToProxy
	}
	g.redirected = true
	return nil
}

// proxyDialer is the dialer of httpTransport's connections to a proxy; the
// ones to a server copy it and add the check.
func proxyDialer() *net.Dialer {
	return &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
}

// httpTransport is the transport of ShowHTTP: g's proxy setting, and g's
// check on every connection it dials to a server. A connection to a proxy
// is not checked: the proxy is the person's setting. A connection counts as
// one to a proxy only while the request it is for goes through a proxy.
func httpTransport(g *redirectGuard) *http.Transport {
	toProxy := proxyDialer()
	toServer := *toProxy
	toServer.Control = g.control
	return &http.Transport{
		MaxResponseHeaderBytes: maxHeaderBytes,
		Proxy:                  g.proxyFor,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			g.mu.Lock()
			proxy := g.viaProxy && g.isProxy(address)
			g.mu.Unlock()
			if proxy {
				return toProxy.DialContext(ctx, network, address)
			}
			return toServer.DialContext(ctx, network, address)
		},
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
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
	g := &redirectGuard{proxy: http.ProxyFromEnvironment}
	c := httpClient(timeout, g, &res)
	defer c.CloseIdleConnections()
	req, err := g.newRequest(u)
	if err != nil {
		return res, hideUserinfo(err)
	}
	resp, err := c.Do(req)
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
// values, cuts each name to maxHeaderName bytes and each value to
// maxHeaderValue bytes, and counts the values it left out.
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
			n, nameCut := cutText(name, maxHeaderName)
			v, cut := cutText(v, maxHeaderValue)
			shown = append(shown, HTTPHeader{Name: n, Value: out.SafeText(v), Cut: cut, NameCut: nameCut})
		}
	}
	return shown, left
}

// cutText is v up to limit bytes, cut where a UTF-8 character starts, and
// whether it was cut.
func cutText(v string, limit int) (string, bool) {
	if len(v) <= limit {
		return v, false
	}
	n := limit
	for n > 0 && !utf8.RuneStart(v[n]) {
		n--
	}
	return v[:n], true
}

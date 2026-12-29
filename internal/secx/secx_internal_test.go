package secx

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTLSVersionNames(t *testing.T) {
	for v, want := range map[uint16]string{tls.VersionTLS13: "TLS1.3", tls.VersionTLS12: "TLS1.2", tls.VersionTLS11: "TLS1.1", tls.VersionTLS10: "TLS1.0", 0x1234: "0x1234"} {
		if got := tlsVersionName(v); got != want {
			t.Errorf("tlsVersionName(%x) = %s, want %s", v, got, want)
		}
	}
}

// Before the first redirect every address may be dialled: the person named
// the host. After it, an internal address only when the start was internal
// too.
func TestDialAllowed(t *testing.T) {
	cases := []struct {
		name                      string
		addr                      string
		redirected, startInternal bool
		want                      bool
	}{
		{"the URL named, loopback", "127.0.0.1", false, false, true},
		{"the URL named, private", "10.1.2.3", false, false, true},
		{"redirect from a public start to a public address", "192.0.2.1", true, false, true},
		{"redirect from a public start to a public IPv6 address", "2001:db8::1", true, false, true},
		{"redirect from a public start to loopback", "127.0.0.1", true, false, false},
		{"redirect from a public start to 127.8.9.10", "127.8.9.10", true, false, false},
		{"redirect from a public start to IPv6 loopback", "::1", true, false, false},
		{"redirect from a public start to 10.0.0.0/8", "10.1.2.3", true, false, false},
		{"redirect from a public start to 172.16.0.0/12", "172.31.0.1", true, false, false},
		{"redirect from a public start to 192.168.0.0/16", "192.168.1.1", true, false, false},
		{"redirect from a public start to IPv4 link-local", "169.254.169.254", true, false, false},
		{"redirect from a public start to IPv6 link-local", "fe80::1", true, false, false},
		{"redirect from a public start to IPv6 unique local", "fd00::1", true, false, false},
		{"redirect from a public start to 0.0.0.0", "0.0.0.0", true, false, false},
		{"redirect from a public start to ::", "::", true, false, false},
		{"redirect from a public start to IPv4-mapped loopback", "::ffff:127.0.0.1", true, false, false},
		{"redirect from a public start to CGNAT, first address", "100.64.0.0", true, false, false},
		{"redirect from a public start to CGNAT, last address", "100.127.255.255", true, false, false},
		{"redirect from a public start to IPv4-mapped CGNAT", "::ffff:100.100.1.1", true, false, false},
		{"redirect from a public start to just above CGNAT", "100.128.0.1", true, false, true},
		{"redirect from a public start to just below CGNAT", "100.63.255.255", true, false, true},
		{"redirect from a public start to 0.0.0.0/8", "0.1.2.3", true, false, false},
		{"redirect from a public start to the top of 0.0.0.0/8", "0.255.255.255", true, false, false},
		{"redirect from a public start to just above 0.0.0.0/8", "1.0.0.1", true, false, true},
		{"redirect from a public start to NAT64 of loopback", "64:ff9b::7f00:1", true, false, false},
		{"redirect from a public start to NAT64 of a private address", "64:ff9b::a01:203", true, false, false},
		{"redirect from a public start to NAT64 of a public address", "64:ff9b::c000:201", true, false, true},
		{"redirect from a public start to local-use NAT64", "64:ff9b:1::c000:201", true, false, false},
		{"redirect from a public start to 6to4 of loopback", "2002:7f00:1::1", true, false, false},
		{"redirect from a public start to 6to4 of a private address", "2002:c0a8:101::1", true, false, false},
		{"redirect from a public start to 6to4 of a public address", "2002:c000:201::1", true, false, true},
		{"redirect from a public start to IPv4-compatible loopback", "::127.0.0.1", true, false, false},
		{"redirect from a public start to IPv4-compatible private", "::10.0.0.1", true, false, false},
		{"redirect from a public start to IPv4-compatible public", "::192.0.2.1", true, false, true},
		{"redirect from a public start to a zoned NAT64 of loopback", "64:ff9b::7f00:1%eth0", true, false, false},
		{"redirect from a loopback start to loopback", "127.0.0.1", true, true, true},
		{"redirect from a private start to another private address", "192.168.1.1", true, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := dialAllowed(netip.MustParseAddr(c.addr), c.redirected, c.startInternal); got != c.want {
				t.Errorf("dialAllowed(%s, redirected %v, start internal %v) = %v, want %v", c.addr, c.redirected, c.startInternal, got, c.want)
			}
		})
	}
}

// An address literal is read the way resolvers and proxies read it, also in
// the short and numeric IPv4 forms; a host name is not an address.
func TestLiteralAddr(t *testing.T) {
	cases := []struct {
		host string
		want string // "" when host is not an address literal
	}{
		{"127.0.0.1", "127.0.0.1"},
		{"127.0.0.1.", "127.0.0.1"},
		{"::1", "::1"},
		{"::ffff:127.0.0.1", "::ffff:127.0.0.1"},
		{"127.1", "127.0.0.1"},
		{"10.1.258", "10.1.1.2"},
		{"10.255.1", "10.255.0.1"},
		{"2130706433", "127.0.0.1"},
		{"0x7f.0.0.1", "127.0.0.1"},
		{"0177.0.0.1", "127.0.0.1"},
		{"0x7f000001", "127.0.0.1"},
		{"0X7F.1", "127.0.0.1"},
		{"00177.0.0.01", "127.0.0.1"},
		{"0.0.0.0", "0.0.0.0"},
		{"0b1111111.0.0.1", ""},
		{"0o177.0.0.1", ""},
		{"0O177.0.0.1", ""},
		{"1_27.0.0.1", ""},
		{"0x7f_000001", ""},
		{"0_177.0.0.1", ""},
		{"08.0.0.1", ""},
		{"0x.0.0.1", ""},
		{"0xg.0.0.1", ""},
		{"+127.0.0.1", ""},
		{"127.0.0.-1", ""},
		{"example.com", ""},
		{"localhost", ""},
		{"1.2.3.4.5", ""},
		{"256.0.0.1", ""},
		{"1.2.65536", ""},
		{"4294967296", ""},
		{"127..1", ""},
		{"", ""},
	}
	for _, c := range cases {
		t.Run(c.host, func(t *testing.T) {
			a, ok := literalAddr(c.host)
			got := ""
			if ok {
				got = a.String()
			}
			if got != c.want {
				t.Errorf("literalAddr(%q) = %q, %v; want %q", c.host, got, ok, c.want)
			}
		})
	}
}

// freePort is a TCP port on 127.0.0.1 that nothing listens on.
func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()
	return port
}

// fetch makes the first request of a ShowHTTP with client c and guard g.
func fetch(t *testing.T, c *http.Client, g *redirectGuard, rawURL string) (*http.Response, error) {
	t.Helper()
	req, err := g.newRequest(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	return resp, err
}

// remoteConn is a connection that reports raddr as its far end, as a
// connection to a public server would.
type remoteConn struct {
	net.Conn
	raddr net.Addr
}

func (c remoteConn) RemoteAddr() net.Addr { return c.raddr }

// The start is taken from the connection that answers the first request.
// The dial hook gives the name in the URL two addresses, tried in turn: ::1,
// where nothing answers, then one that answers as a public address. A
// redirect from that start to an internal address is refused, named by an
// address literal or by a name. When the answering connection is to
// loopback, the same redirect is followed.
func TestRedirectGuardStartIsTheAnsweringConnection(t *testing.T) {
	inside := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer inside.Close()
	_, insidePort, _ := net.SplitHostPort(inside.Listener.Addr().String())
	var target string
	start := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusFound)
	}))
	defer start.Close()
	public := &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 80}
	unused := freePort(t)

	for _, c := range []struct {
		name     string
		target   string
		remote   net.Addr // the far end the answering connection reports; nil: its own
		followed bool
	}{
		{"a public start, redirect to 127.0.0.1", inside.URL + "/", public, false},
		{"a public start, redirect to a name of 127.0.0.1", "http://localhost:" + insidePort + "/", public, false},
		{"a loopback start, redirect to 127.0.0.1", inside.URL + "/", nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			target = c.target
			g := &redirectGuard{}
			client := httpClient(10*time.Second, g, &HTTPResponse{})
			tr := client.Transport.(*http.Transport)
			defer tr.CloseIdleConnections()
			dial := tr.DialContext
			tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				if address != "dual.example:80" {
					return dial(ctx, network, address)
				}
				if conn, err := dial(ctx, network, net.JoinHostPort("::1", unused)); err == nil {
					_ = conn.Close()
					t.Fatal("something answers on ::1; the test needs a port nothing listens on")
				}
				conn, err := dial(ctx, network, start.Listener.Addr().String())
				if err != nil || c.remote == nil {
					return conn, err
				}
				return remoteConn{conn, c.remote}, nil
			}
			resp, err := fetch(t, client, g, "http://dual.example/")
			if c.followed && (err != nil || resp.StatusCode != 200) {
				t.Errorf("err %v; want the redirect followed", err)
			}
			if !c.followed && !errors.Is(err, errRedirectInside) {
				t.Errorf("err %v; want errRedirectInside", err)
			}
		})
	}
}

// Trying an internal address that does not answer marks nothing.
func TestRedirectGuardTriedAddressMarksNothing(t *testing.T) {
	g := &redirectGuard{}
	if err := g.control("tcp", "[::1]:1", nil); err != nil {
		t.Fatalf("the URL named may be dialled anywhere: %v", err)
	}
	if err := g.control("tcp", "127.0.0.1:1", nil); err != nil {
		t.Fatalf("the URL named may be dialled anywhere: %v", err)
	}
	if err := g.redirectTo(&url.URL{Scheme: "http", Host: "127.0.0.1:8080"}); !errors.Is(err, errRedirectInside) {
		t.Errorf("redirect to 127.0.0.1 after only tries at internal addresses: %v, want errRedirectInside", err)
	}
}

// The far end of the connection that answered decides, also as an
// IPv4-mapped address; an address that cannot be read counts as public.
func TestConnInternal(t *testing.T) {
	for addr, want := range map[net.Addr]bool{
		&net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 80}:        true,
		&net.TCPAddr{IP: net.ParseIP("::ffff:127.0.0.1"), Port: 80}: true,
		&net.TCPAddr{IP: net.ParseIP("100.64.1.1"), Port: 80}:       true,
		&net.TCPAddr{IP: net.ParseIP("::1"), Port: 80}:              true,
		&net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 80}:       false,
		&net.UnixAddr{Name: "/tmp/sock", Net: "unix"}:               false,
	} {
		if got := connInternal(addr); got != want {
			t.Errorf("connInternal(%s) = %v, want %v", addr, got, want)
		}
	}
}

// The transport checks the address it dials after a redirect, after name
// resolution: a redirect from a public start cannot reach a loopback server,
// by address or by a name that resolves to one.
func TestRedirectGuardChecksTheDialledAddress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	get := func(g *redirectGuard, rawURL string) error {
		c := httpClient(5*time.Second, g, &HTTPResponse{})
		defer c.CloseIdleConnections()
		_, err := fetch(t, c, g, rawURL)
		return err
	}
	for _, u := range []string{srv.URL, "http://localhost:" + port} {
		public := &redirectGuard{redirected: true}
		if err := get(public, u); !errors.Is(err, errRedirectInside) {
			t.Errorf("%s after a redirect from a public start: err %v, want errRedirectInside", u, err)
		}
	}
	start := &redirectGuard{}
	if err := get(start, srv.URL); err != nil || !start.startInternal {
		t.Errorf("the URL named: err %v, start internal %v; want it fetched and the start marked internal", err, start.startInternal)
	}
	start.redirected = true
	if err := get(start, srv.URL); err != nil {
		t.Errorf("a redirect from a loopback start to loopback: %v", err)
	}
}

// proxyServer is a forward proxy that answers every request itself: a host
// in redirects gets a redirect to its value, any other host 200. It closes
// each connection, so every request dials the proxy again.
func proxyServer(t *testing.T, redirects map[string]string) *url.URL {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "close")
		if to, ok := redirects[r.URL.Host]; ok {
			http.Redirect(w, r, to, http.StatusFound)
		}
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// Through a proxy the dialled address is the proxy's, which may be internal:
// it marks nothing. The start counts as internal only when the URL named is
// an internal address literal, and a redirect is checked by its host: an
// internal address literal is refused, a name goes to the proxy.
func TestRedirectGuardThroughAProxy(t *testing.T) {
	proxy := proxyServer(t, map[string]string{
		"public.example":    "http://127.0.0.1:9/",
		"public-v6.example": "http://[::1]:9/",
		"public-short":      "http://127.1:9/",
		"public-cgnat":      "http://100.64.0.1/",
		"public-name":       "http://inside.example/",
		"10.0.0.5":          "http://127.0.0.1:9/",
		"192.0.2.10":        "http://127.0.0.1:9/",
	})
	for _, c := range []struct {
		name, url string
		followed  bool
	}{
		{"a public start, redirect to 127.0.0.1", "http://public.example/", false},
		{"a public start, redirect to ::1", "http://public-v6.example/", false},
		{"a public start, redirect to 127.1", "http://public-short/", false},
		{"a public start, redirect to CGNAT", "http://public-cgnat/", false},
		{"a public start, redirect to a name", "http://public-name/", true},
		{"a start at a public address literal, redirect to 127.0.0.1", "http://192.0.2.10/", false},
		{"a start at an internal address literal, redirect to 127.0.0.1", "http://10.0.0.5/", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := &redirectGuard{proxy: http.ProxyURL(proxy)}
			client := httpClient(5*time.Second, g, &HTTPResponse{})
			defer client.CloseIdleConnections()
			resp, err := fetch(t, client, g, c.url)
			if c.followed && (err != nil || resp.StatusCode != 200) {
				t.Errorf("err %v; want the redirect followed through the proxy", err)
			}
			if !c.followed && !errors.Is(err, errRedirectInside) {
				t.Errorf("err %v; want errRedirectInside", err)
			}
		})
	}
}

// notLocal is the proxy setting of ShowHTTP as Go reads it from the
// environment: every request goes to proxy, except one to localhost or a
// loopback address, which goes direct.
func notLocal(proxy *url.URL) func(*http.Request) (*url.URL, error) {
	return func(req *http.Request) (*url.URL, error) {
		h := req.URL.Hostname()
		if a, err := netip.ParseAddr(h); h == "localhost" || (err == nil && a.IsLoopback()) {
			return nil, nil
		}
		return proxy, nil
	}
}

// A redirect from a public start to the host and port of a proxy in use is
// refused, also when the proxy is named by a name and the redirect names it
// the same way; from an internal start it is followed.
func TestRedirectGuardRefusesTheProxyAddress(t *testing.T) {
	redirects := map[string]string{}
	proxy := proxyServer(t, redirects)
	_, port, _ := net.SplitHostPort(proxy.Host)
	redirects["public.example"] = "http://localhost:" + port + "/"
	redirects["public-tls.example"] = "https://localhost:" + port + "/"
	redirects["10.0.0.5"] = "http://localhost:" + port + "/"
	byName := &url.URL{Scheme: "http", Host: "localhost:" + port}
	for _, c := range []struct {
		name, start string
		followed    bool
	}{
		{"a public start, redirect to the proxy by its name", "http://public.example/", false},
		{"a public start, redirect to the proxy over https", "http://public-tls.example/", false},
		{"a start at an internal address literal, redirect to the proxy", "http://10.0.0.5/", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := &redirectGuard{proxy: notLocal(byName)}
			client := httpClient(5*time.Second, g, &HTTPResponse{})
			defer client.CloseIdleConnections()
			resp, err := fetch(t, client, g, c.start)
			if c.followed && (err != nil || resp.StatusCode != 200) {
				t.Errorf("err %v; want the redirect followed", err)
			}
			if !c.followed && !errors.Is(err, errRedirectToProxy) {
				t.Errorf("err %v; want errRedirectToProxy", err)
			}
		})
	}
}

// A connection counts as one to a proxy only while the request it is for
// goes through a proxy. After a redirect from a public start, a request that
// goes direct to the host and port of the proxy is checked as any other.
func TestRedirectGuardChecksADirectDialToTheProxyAddress(t *testing.T) {
	proxy := proxyServer(t, map[string]string{})
	_, port, _ := net.SplitHostPort(proxy.Host)
	g := &redirectGuard{proxy: notLocal(&url.URL{Scheme: "http", Host: "localhost:" + port})}
	tr := httpTransport(g)
	defer tr.CloseIdleConnections()
	dial := func(target string) error {
		t.Helper()
		if _, err := tr.Proxy(&http.Request{URL: &url.URL{Scheme: "http", Host: target}}); err != nil {
			t.Fatal(err)
		}
		conn, err := tr.DialContext(context.Background(), "tcp", "localhost:"+port)
		if err == nil {
			_ = conn.Close()
		}
		return err
	}
	if err := dial("public.example"); err != nil {
		t.Fatalf("the first request, through the proxy: %v", err)
	}
	g.redirected = true
	if err := dial("other.example"); err != nil {
		t.Errorf("a request through the proxy after a redirect: %v; want the proxy dialled", err)
	}
	if err := dial("localhost:" + port); !errors.Is(err, errRedirectInside) {
		t.Errorf("a direct request to the proxy's host and port after a redirect: %v; want errRedirectInside", err)
	}
}

// The host and port of a proxy are refused in each spelling that reaches
// the same place: any case, a dot at the end, the port of the scheme left
// out, zeros in front of the port, an address literal in another form, a
// name that is not plain ASCII on the proxy's port. The proxy a redirect
// target goes through counts too, also when it was not used before.
func TestRedirectGuardRefusesEachSpellingOfTheProxy(t *testing.T) {
	cases := []struct {
		name, used, via, target string // used: a proxy used before; via: the proxy the target goes through
		refused                 bool
	}{
		{"the same text", "http://proxy.example:3128", "", "http://proxy.example:3128/", true},
		{"upper case", "http://proxy.example:3128", "", "http://PROXY.Example:3128/", true},
		{"a dot at the end", "http://proxy.example:3128", "", "http://proxy.example.:3128/", true},
		{"the port of the scheme", "http://proxy.example", "", "http://proxy.example:80/", true},
		{"the port of the scheme left out", "http://proxy.example:443", "", "https://proxy.example/", true},
		{"zeros in front of the port", "http://proxy.example:3128", "", "http://proxy.example:03128/", true},
		{"a SOCKS proxy on its default port", "socks5://proxy.example", "", "http://proxy.example:1080/", true},
		{"an IPv6 literal in another form", "http://[2001:db8::1]:3128", "", "http://[2001:DB8:0::1]:3128/", true},
		{"an IPv4 literal in another form", "http://192.0.2.1:3128", "", "http://3221225985:3128/", true},
		{"an IPv4-mapped literal", "http://192.0.2.1:3128", "", "http://[::ffff:192.0.2.1]:3128/", true},
		{"a name not in ASCII on the proxy's port", "http://proxy.example:3128", "", "http://ｐｒｏｘｙ.example:3128/", true},
		{"the proxy the target goes through, not used before", "", "http://proxy.example:8080", "http://proxy.example:8080/", true},
		{"another port of the proxy's host", "http://proxy.example:3128", "", "http://proxy.example:3129/", false},
		{"another host on the proxy's port", "http://proxy.example:3128", "", "http://www.example:3128/", false},
		{"a name not in ASCII on another port", "http://proxy.example:3128", "", "http://ｐｒｏｘｙ.example:3129/", false},
		{"no proxy", "", "", "http://proxy.example:3128/", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := &redirectGuard{}
			if c.used != "" {
				used, _ := url.Parse(c.used)
				g.proxy = http.ProxyURL(used)
				if _, err := g.proxyFor(&http.Request{URL: &url.URL{Scheme: "https", Host: "start.example"}}); err != nil {
					t.Fatal(err)
				}
			}
			via, _ := url.Parse(c.via)
			g.proxy = func(*http.Request) (*url.URL, error) {
				if c.via == "" {
					return nil, nil
				}
				return via, nil
			}
			target, err := url.Parse(c.target)
			if err != nil {
				t.Fatal(err)
			}
			err = g.redirectTo(target)
			if c.refused != errors.Is(err, errRedirectToProxy) {
				t.Errorf("redirectTo(%s) = %v; want refused %v", c.target, err, c.refused)
			}
			g = &redirectGuard{startInternal: true, proxies: g.proxies, proxy: g.proxy}
			if err := g.redirectTo(target); err != nil {
				t.Errorf("redirectTo(%s) from an internal start = %v; want it followed", c.target, err)
			}
		})
	}
}

// A redirect to an address literal is checked before it is followed.
func TestRedirectGuardChecksTheRedirectTarget(t *testing.T) {
	g := &redirectGuard{}
	if err := g.redirectTo(&url.URL{Scheme: "http", Host: "10.0.0.1:8080"}); !errors.Is(err, errRedirectInside) {
		t.Errorf("redirect to 10.0.0.1 from a public start: %v, want errRedirectInside", err)
	}
	if err := g.redirectTo(&url.URL{Scheme: "http", Host: "[::1]"}); !errors.Is(err, errRedirectInside) {
		t.Errorf("redirect to ::1 from a public start: %v, want errRedirectInside", err)
	}
	for _, loc := range []string{"http://user:pw@127.0.0.1/", "https://127.0.0.1./", "http://[FE80::1%25en0]:8080/", "http://[::ffff:7f00:1]/", "HTTP://0X7F.1/"} {
		u, err := url.Parse(loc)
		if err != nil {
			t.Fatal(err)
		}
		if err := g.redirectTo(u); !errors.Is(err, errRedirectInside) {
			t.Errorf("redirect to %s from a public start: %v, want errRedirectInside", loc, err)
		}
	}
	if err := g.redirectTo(&url.URL{Scheme: "https", Host: "example.com"}); err != nil || !g.redirected {
		t.Errorf("redirect to a name: %v, redirected %v; want it followed and marked", err, g.redirected)
	}
	g = &redirectGuard{startInternal: true}
	if err := g.redirectTo(&url.URL{Scheme: "http", Host: "10.0.0.1"}); err != nil {
		t.Errorf("redirect to 10.0.0.1 from an internal start: %v", err)
	}
}

// The client of ShowHTTP asks the guard before it follows a redirect.
func TestHTTPClientChecksEachRedirect(t *testing.T) {
	res := &HTTPResponse{}
	c := httpClient(0, &redirectGuard{}, res)
	first := &http.Request{URL: &url.URL{Scheme: "https", Host: "example.com"}}
	inside := &http.Request{URL: &url.URL{Scheme: "http", Host: "10.0.0.1"}, Response: &http.Response{StatusCode: 302}}
	if err := c.CheckRedirect(inside, []*http.Request{first}); !errors.Is(err, errRedirectInside) || len(res.Redirects) != 0 {
		t.Errorf("redirect to 10.0.0.1 from a public start: err %v, redirects %v; want errRedirectInside and none listed", err, res.Redirects)
	}
}

// Without a client of its own, ShowHTTP gives the whole request 15 seconds.
func TestShowHTTPDefaultTimeout(t *testing.T) {
	if c := httpClient(0, &redirectGuard{}, &HTTPResponse{}); c.Timeout != 15*time.Second {
		t.Errorf("default timeout %v, want 15s", c.Timeout)
	}
}

// The text shows each redirect, the status and every header, and nothing
// that grades them.
func TestHTTPResponseText(t *testing.T) {
	res := HTTPResponse{
		URL:       "https://example.com",
		Redirects: []HTTPRedirect{{Status: 301, Location: "https://www.example.com/"}},
		Status:    200,
		Headers:   []HTTPHeader{{Name: "Content-Type", Value: "text/html"}, {Name: "X-Evil", Value: "a\x1b[2Jb"}},
	}
	txt := res.Text()
	for _, want := range []string{"https://example.com\n", "301 https://www.example.com/", "200 OK", "Content-Type: text/html"} {
		if !strings.Contains(txt, want) {
			t.Errorf("text lacks %q: %q", want, txt)
		}
	}
	if strings.Contains(txt, "\x1b") {
		t.Errorf("a control character reached the terminal: %q", txt)
	}
	if strings.Contains(strings.ToLower(txt), "grade") || strings.Contains(strings.ToLower(txt), "missing") {
		t.Errorf("text grades the headers: %q", txt)
	}
}

func TestTextRenderers(t *testing.T) {
	texts := []string{
		TLSResult{Host: "h", Port: "443", Error: "refused"}.Text(),
		TLSResult{OK: true, Host: "h", Port: "443", Protocol: "TLS1.3"}.Text(),
		HTTPResponse{}.Text(),
		CTResult{}.Text(),
	}
	for i, s := range texts {
		if !strings.HasSuffix(s, "\n") && s != "" {
			t.Errorf("text %d has no trailing newline: %q", i, s)
		}
	}
	if texts[0] != "" {
		t.Errorf("failed TLS text %q, want none: the error is printed once, as the error", texts[0])
	}
}

func TestCheckTLSClosedPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()
	if res := CheckTLS("127.0.0.1", port, time.Second); res.OK || res.Error == "" {
		t.Errorf("closed port: %+v", res)
	}
}

type fakeResolver struct {
	ips  []net.IPAddr
	mx   []*net.MX
	txt  map[string][]string
	fail error
	// failTXT fails the TXT lookup of one name only.
	failTXT map[string]error
}

func (f fakeResolver) LookupIPAddr(_ context.Context, _ string) ([]net.IPAddr, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	if len(f.ips) == 0 {
		return nil, &net.DNSError{Err: "no such host", IsNotFound: true}
	}
	return f.ips, nil
}

func (f fakeResolver) LookupMX(_ context.Context, _ string) ([]*net.MX, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	if len(f.mx) == 0 {
		return nil, &net.DNSError{Err: "no such host", IsNotFound: true}
	}
	return f.mx, nil
}

func (f fakeResolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	if err := f.failTXT[name]; err != nil {
		return nil, err
	}
	if t, ok := f.txt[name]; ok {
		return t, nil
	}
	return nil, &net.DNSError{Err: "no such host", IsNotFound: true}
}

func TestCheckDNS(t *testing.T) {
	good := fakeResolver{
		ips: []net.IPAddr{{IP: net.ParseIP("192.0.2.1")}, {IP: net.ParseIP("2001:db8::1")}},
		mx:  []*net.MX{{Host: "mx2.example.com.", Pref: 20}, {Host: "mx1.example.com.", Pref: 10}},
		txt: map[string][]string{
			"example.com":        {"v=spf1 mx -all", "other"},
			"_dmarc.example.com": {"v=DMARC1; p=reject"},
		},
	}
	res := CheckDNS("Example.com.", good, time.Second)
	if res.Error != "" || len(res.A) != 1 || len(res.AAAA) != 1 || res.MX[0].Host != "mx1.example.com" || len(res.SPF) != 1 {
		t.Fatalf("good = %+v", res)
	}
	if len(res.Problems) != 0 {
		t.Errorf("good domain has problems: %v", res.Problems)
	}

	weak := fakeResolver{
		ips: []net.IPAddr{{IP: net.ParseIP("192.0.2.1")}},
		txt: map[string][]string{
			"example.com":        {"v=spf1 a -all", "v=spf1 mx -all"},
			"_dmarc.example.com": {"v=DMARC1; p = none"},
		},
	}
	res = CheckDNS("example.com", weak, time.Second)
	got := strings.Join(res.Problems, "|")
	for _, want := range []string{"no MX", "2 SPF records", "p=none"} {
		if !strings.Contains(got, want) {
			t.Errorf("problems %q lack %q", got, want)
		}
	}

	res = CheckDNS("nope.example", fakeResolver{}, time.Second)
	if !res.NotFound || res.Error == "" {
		t.Errorf("missing domain = %+v", res)
	}
	res = CheckDNS("example.com", fakeResolver{fail: errors.New("connection refused")}, time.Second)
	if res.NotFound || res.Error == "" {
		t.Errorf("network failure = %+v", res)
	}
	if txt := (DNSCheck{Domain: "d", Problems: []string{"x\x1b[2J"}}).Text(); strings.Contains(txt, "\x1b") {
		t.Errorf("text not escaped: %q", txt)
	}
}

// Each finding of `network email check` says which record exists, what it
// says or what is missing; none says what could happen to the domain's mail.
func TestMailProblemsStateFacts(t *testing.T) {
	cases := []struct {
		name string
		d    DNSCheck
		want []string
	}{
		{"nothing published", DNSCheck{Domain: "example.com"}, []string{
			"no MX record at example.com",
			"no SPF record at example.com (no TXT record that starts with v=spf1)",
			"no DMARC record at _dmarc.example.com",
		}},
		{"two SPF records and p=none", DNSCheck{
			Domain: "example.com", MX: []MXHost{{Host: "mx.example.com", Pref: 10}},
			SPF: []string{"v=spf1 a -all", "v=spf1 mx -all"}, DMARC: "v=DMARC1; p = none",
		}, []string{
			"2 SPF records at example.com; RFC 7208 allows one, and an SPF check of the domain gives permerror",
			"the DMARC policy is p=none: the domain asks receivers for no specific action on mail that fails DMARC (RFC 7489, 6.3)",
		}},
		{"p=reject with sp=none", DNSCheck{
			Domain: "example.com", MX: []MXHost{{Host: "mx.example.com", Pref: 10}},
			SPF: []string{"v=spf1 mx -all"}, DMARC: "v=DMARC1; p=reject; sp=none",
		}, []string{}},
		{"one of each", DNSCheck{
			Domain: "example.com", MX: []MXHost{{Host: "mx.example.com", Pref: 10}},
			SPF: []string{"v=spf1 mx -all"}, DMARC: "v=DMARC1; p=reject",
		}, []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := mailProblems(c.d)
			if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("mailProblems = %q, want %q", got, c.want)
			}
		})
	}
	txt := DNSCheck{Domain: "example.com", MX: []MXHost{{Pref: 0}}}.MailText()
	if strings.Contains(txt, "no problems") || strings.Contains(txt, "on purpose") || !strings.Contains(txt, "null MX") {
		t.Errorf("mail text: %q", txt)
	}
	// The facts are a plain list in the form of the records above them.
	d := DNSCheck{Domain: "example.com", Problems: mailProblems(DNSCheck{Domain: "example.com"})}
	want := "example.com\n" +
		"  MX     -\n" +
		"  SPF    -\n" +
		"  DMARC  -\n" +
		"  fact   no MX record at example.com\n" +
		"  fact   no SPF record at example.com (no TXT record that starts with v=spf1)\n" +
		"  fact   no DMARC record at _dmarc.example.com\n"
	if got := d.MailText(); got != want {
		t.Errorf("mail text:\n%s\nwant:\n%s", got, want)
	}
}

// A DMARC lookup that fails is not "no DMARC record": the check fails as
// the other lookups do, and states no fact about DMARC. A DMARC name that
// does not exist is "no DMARC record", as before.
func TestCheckDNSDMARCLookupFailure(t *testing.T) {
	base := fakeResolver{
		ips: []net.IPAddr{{IP: net.ParseIP("192.0.2.1")}},
		mx:  []*net.MX{{Host: "mx.example.com.", Pref: 10}},
		txt: map[string][]string{"example.com": {"v=spf1 mx -all"}},
	}
	for name, fail := range map[string]error{
		"timeout":  &net.DNSError{Err: "i/o timeout", Name: "_dmarc.example.com", IsTimeout: true},
		"servfail": &net.DNSError{Err: "server misbehaving", Name: "_dmarc.example.com", IsTemporary: true},
	} {
		r := base
		r.failTXT = map[string]error{"_dmarc.example.com": fail}
		res := CheckDNS("example.com", r, time.Second)
		if res.Error == "" || res.Err == nil {
			t.Errorf("%s: no error: %+v", name, res)
		}
		for _, p := range res.Problems {
			if strings.Contains(p, "DMARC") {
				t.Errorf("%s: states %q", name, p)
			}
		}
	}
	res := CheckDNS("example.com", base, time.Second)
	if res.Error != "" || !slices.Contains(res.Problems, "no DMARC record at _dmarc.example.com") {
		t.Errorf("no DMARC name: %+v", res)
	}
}

func TestCheckDNSNullMX(t *testing.T) {
	r := fakeResolver{
		ips: []net.IPAddr{{IP: net.ParseIP("192.0.2.1")}},
		mx:  []*net.MX{{Host: ".", Pref: 0}},
		txt: map[string][]string{"example.com": {"v=spf1 -all"}, "_dmarc.example.com": {"v=DMARC1; p=reject"}},
	}
	res := CheckDNS("example.com", r, time.Second)
	if len(res.Problems) != 0 || !strings.Contains(res.Text(), "null MX") {
		t.Errorf("null MX: problems %v, text %q", res.Problems, res.Text())
	}
}

func jwtPart(v string) string { return base64.RawURLEncoding.EncodeToString([]byte(v)) }

func TestDecodeJWT(t *testing.T) {
	tok := jwtPart(`{"alg":"HS256","typ":"JWT"}`) + "." + jwtPart(`{"sub":"42","exp":1700000000,"iat":1690000000}`) + ".c2ln"
	now := time.Unix(1800000000, 0)
	j, err := DecodeJWT("Bearer "+tok+"\n", now)
	if err != nil {
		t.Fatal(err)
	}
	if j.Header["alg"] != "HS256" || j.Claims["sub"] != "42" || !j.Expired || !j.Signed || j.Verified {
		t.Errorf("decoded = %+v", j)
	}
	if j.Times["exp"] != "2023-11-14T22:13:20Z" {
		t.Errorf("exp = %s", j.Times["exp"])
	}
	if !strings.Contains(j.Text(), "signature not checked") {
		t.Error("text does not say the signature is not checked")
	}
	for _, bad := range []string{"", "a.b", "!!.e30.x", jwtPart("[1]") + ".e30.x"} {
		if _, err := DecodeJWT(bad, now); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// cutText cuts at the limit, back to where a UTF-8 character starts, and
// never past the start of the text, also when no byte up to the limit starts
// a character (a value a server sent that is not UTF-8).
func TestCutText(t *testing.T) {
	cases := []struct {
		v     string
		limit int
		want  string
		cut   bool
	}{
		{"abcd", 4, "abcd", false},
		{"abcde", 4, "abcd", true},
		{"a\u00e9", 2, "a", true},
		{strings.Repeat("\x80", 8), 4, "", true},
	}
	for _, c := range cases {
		got, cut := cutText(c.v, c.limit)
		if got != c.want || cut != c.cut {
			t.Errorf("cutText(%q, %d) = %q, %v; want %q, %v", c.v, c.limit, got, cut, c.want, c.cut)
		}
	}
}

// isASCII is false for any byte from 0x80 up, the first byte that is not
// ASCII.
func TestIsASCII(t *testing.T) {
	cases := map[string]bool{
		"example.com": true,
		"\x7f":        true,
		"\x80":        false,
		"b\u00fccher": false,
	}
	for s, want := range cases {
		if got := isASCII(s); got != want {
			t.Errorf("isASCII(%q) = %v, want %v", s, got, want)
		}
	}
}

// isProxy is true only for the host and port of a proxy in use.
func TestIsProxy(t *testing.T) {
	g := &redirectGuard{proxies: map[string]bool{"10.0.0.1:8080": true}}
	cases := map[string]bool{
		"10.0.0.1:8080": true,
		"10.0.0.2:8080": false,
		"10.0.0.1:80":   false,
		"10.0.0.1":      false,
	}
	for address, want := range cases {
		if got := g.isProxy(address); got != want {
			t.Errorf("isProxy(%q) = %v, want %v", address, got, want)
		}
	}
}

// The transport gives a TLS handshake 10 seconds.
func TestHTTPTransportHandshakeTimeout(t *testing.T) {
	if got := httpTransport(&redirectGuard{}).TLSHandshakeTimeout; got != 10*time.Second {
		t.Errorf("handshake timeout %v, want 10s", got)
	}
}

// A connection to a proxy gives up after 10 seconds and keeps alive every
// 30 seconds.
func TestProxyDialerTimes(t *testing.T) {
	d := proxyDialer()
	if d.Timeout != 10*time.Second || d.KeepAlive != 30*time.Second {
		t.Errorf("timeout %v keep-alive %v, want 10s and 30s", d.Timeout, d.KeepAlive)
	}
}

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
// the host. After it, an address on a loopback, private or link-local
// network, or an unspecified one, only when the start was on one too.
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

// The transport checks the address it dials, after name resolution: a
// redirect from a public start cannot reach a loopback server, by address
// or by a name that resolves to one.
func TestRedirectGuardChecksTheDialledAddress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	get := func(g *redirectGuard, rawURL string) error {
		tr := httpTransport(g)
		defer tr.CloseIdleConnections()
		resp, err := (&http.Client{Transport: tr, Timeout: 5 * time.Second}).Get(rawURL)
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}
	for _, u := range []string{srv.URL, "http://localhost:" + port} {
		public := &redirectGuard{}
		public.redirected.Store(true)
		if err := get(public, u); !errors.Is(err, errRedirectInside) {
			t.Errorf("%s after a redirect from a public start: err %v, want errRedirectInside", u, err)
		}
	}
	start := &redirectGuard{}
	if err := get(start, srv.URL); err != nil || !start.startInternal.Load() {
		t.Errorf("the URL named: err %v, start internal %v; want it fetched and the start marked internal", err, start.startInternal.Load())
	}
	start.redirected.Store(true)
	if err := get(start, srv.URL); err != nil {
		t.Errorf("a redirect from a loopback start to loopback: %v", err)
	}
}

// A redirect to an address literal is checked before it is followed, also
// where a proxy makes the connection.
func TestRedirectGuardChecksTheRedirectTarget(t *testing.T) {
	g := &redirectGuard{}
	if err := g.redirectTo(&url.URL{Scheme: "http", Host: "10.0.0.1:8080"}); !errors.Is(err, errRedirectInside) {
		t.Errorf("redirect to 10.0.0.1 from a public start: %v, want errRedirectInside", err)
	}
	if err := g.redirectTo(&url.URL{Scheme: "http", Host: "[::1]"}); !errors.Is(err, errRedirectInside) {
		t.Errorf("redirect to ::1 from a public start: %v, want errRedirectInside", err)
	}
	if err := g.redirectTo(&url.URL{Scheme: "https", Host: "example.com"}); err != nil || !g.redirected.Load() {
		t.Errorf("redirect to a name: %v, redirected %v; want it followed and marked", err, g.redirected.Load())
	}
	g = &redirectGuard{}
	g.startInternal.Store(true)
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
	if !strings.Contains(texts[0], "FAIL") {
		t.Errorf("failed TLS text: %q", texts[0])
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

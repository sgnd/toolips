package secx_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/toolips/internal/secx"
)

func TestCTSearchEscapesControls(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"issuer_name":"CA\u001b[31m","common_name":"evil.com","name_value":"evil.com","not_before":"2024-01-01","not_after":"2025-01-01","serial_number":"1"}]`))
	}))
	defer srv.Close()
	res := secx.SearchCT("evil.com", srv.Client(), srv.URL)
	if res.Error != "" || res.Count != 1 {
		t.Fatalf("%+v", res)
	}
	if strings.Contains(res.Entries[0].IssuerName, "\x1b") {
		t.Fatalf("raw ESC in issuer: %q", res.Entries[0].IssuerName)
	}
	if !strings.Contains(res.Entries[0].IssuerName, `\x1b`) {
		t.Fatalf("expected escaped ESC in %q", res.Entries[0].IssuerName)
	}
}

// redirector answers /r/N with a redirect to /r/N-1, and /r/0 with 200.
func redirector(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/r/"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if n > 0 {
			http.Redirect(w, r, "/r/"+strconv.Itoa(n-1), http.StatusFound)
			return
		}
		w.Header().Set("X-Test", "end")
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestShowHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("X-Two", "first")
		w.Header().Add("X-Two", "second")
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	res, err := secx.ShowHTTP(srv.URL+"/a", 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.URL != srv.URL+"/a" || res.Status != 404 || len(res.Redirects) != 0 {
		t.Fatalf("got %+v, want the URL, status 404 and no redirects", res)
	}
	var two []string
	var typ string
	for _, h := range res.Headers {
		switch h.Name {
		case "X-Two":
			two = append(two, h.Value)
		case "Content-Type":
			typ = h.Value
		}
	}
	if strings.Join(two, ",") != "first,second" || typ != "text/plain" {
		t.Errorf("headers = %+v, want both X-Two values in order and the content type", res.Headers)
	}
	for i := 1; i < len(res.Headers); i++ {
		if res.Headers[i-1].Name > res.Headers[i].Name {
			t.Errorf("headers are not sorted by name: %+v", res.Headers)
		}
	}
}

func TestShowHTTPFollowsRedirects(t *testing.T) {
	srv := redirector(t)
	res, err := secx.ShowHTTP(srv.URL+"/r/4", 0)
	if err != nil {
		t.Fatalf("4 redirects: %v", err)
	}
	if len(res.Redirects) != 4 || res.Status != 200 {
		t.Fatalf("got %+v, want 4 redirects and status 200", res)
	}
	for i, hop := range res.Redirects {
		want := srv.URL + "/r/" + strconv.Itoa(3-i)
		if hop.Status != http.StatusFound || hop.Location != want {
			t.Errorf("redirect %d = %+v, want 302 to %s", i, hop, want)
		}
	}
	if _, err := secx.ShowHTTP(srv.URL+"/r/5", 0); err == nil || !strings.Contains(err.Error(), "redirects") {
		t.Errorf("5 redirects: err %v, want the redirect limit", err)
	}
}

func TestShowHTTPFollowsARedirectToAnotherHost(t *testing.T) {
	other := redirector(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/r/0", http.StatusMovedPermanently)
	}))
	defer srv.Close()
	res, err := secx.ShowHTTP(srv.URL, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Redirects) != 1 || res.Redirects[0].Location != other.URL+"/r/0" || res.Redirects[0].Status != 301 || res.Status != 200 {
		t.Errorf("got %+v, want one 301 to the other host and status 200", res)
	}
}

func TestShowHTTPRefusesOtherSchemes(t *testing.T) {
	for _, raw := range []string{"ftp://example.com/", "file:///etc/hosts", "http://", "https:///path"} {
		if _, err := secx.ShowHTTP(raw, 0); !errors.Is(err, secx.ErrURL) {
			t.Errorf("%q: err %v, want ErrURL", raw, err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "ftp://example.com/", http.StatusFound)
	}))
	defer srv.Close()
	_, err := secx.ShowHTTP(srv.URL, 0)
	if err == nil || errors.Is(err, secx.ErrURL) {
		t.Errorf("redirect to ftp: err %v, want a fetch error", err)
	}
}

func TestHTTPURLAddsHTTPS(t *testing.T) {
	cases := map[string]string{
		"example.com":            "https://example.com",
		"example.com:8443/a?b=c": "https://example.com:8443/a?b=c",
		"http://example.com":     "http://example.com",
		"HTTP://example.com":     "HTTP://example.com",
		// A scheme counts only at the start: "://" later in the text is
		// part of the path or the query.
		"example.com/?u=http://x":   "https://example.com/?u=http://x",
		"example.com/a/http://b/c":  "https://example.com/a/http://b/c",
		"example.com#ftp://example": "https://example.com#ftp://example",
	}
	for in, want := range cases {
		if got, err := secx.HTTPURL(in); err != nil || got != want {
			t.Errorf("HTTPURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestShowHTTPHonoursTheTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	if _, err := secx.ShowHTTP(srv.URL, 100*time.Millisecond); err == nil {
		t.Error("a server that never answers gave no error")
	}
}

// The body is read up to a limit and dropped, so an endless body ends the
// request at once instead of at the timeout.
func TestShowHTTPReadsALimitedBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := []byte(strings.Repeat("x", 32<<10))
		for {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	start := time.Now()
	res, err := secx.ShowHTTP(srv.URL, 10*time.Second)
	if err != nil || res.Status != 200 {
		t.Fatalf("status %d, err %v", res.Status, err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("an endless body took %v; the read is not limited", d)
	}
}

// headerServer answers with n headers X-H-000, X-H-001, ... whose values are
// size bytes long.
func headerServer(t *testing.T, n, size int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := range n {
			w.Header().Set(fmt.Sprintf("X-H-%03d", i), strings.Repeat("v", size))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The response headers are read up to 64 KiB in all.
func TestShowHTTPReadsAtMost64KiBOfHeaders(t *testing.T) {
	if _, err := secx.ShowHTTP(headerServer(t, 28, 2000).URL, 0); err != nil {
		t.Errorf("56,000 bytes of headers: %v, want them read", err)
	}
	if _, err := secx.ShowHTTP(headerServer(t, 36, 2000).URL, 0); err == nil {
		t.Error("72,000 bytes of headers were read, want the request stopped")
	}
}

// At most 100 header values are shown; the result says how many were left
// out.
func TestShowHTTPShowsAtMost100Headers(t *testing.T) {
	res, err := secx.ShowHTTP(headerServer(t, 150, 8).URL, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Headers) != 100 || res.HeadersNotShown < 50 {
		t.Errorf("%d headers shown, %d not shown; want 100 and at least 50", len(res.Headers), res.HeadersNotShown)
	}
	if !strings.Contains(res.Text(), fmt.Sprintf("%d more headers not shown", res.HeadersNotShown)) {
		t.Errorf("the text does not say how many headers were left out (%d lines)", strings.Count(res.Text(), "\n"))
	}
	res, err = secx.ShowHTTP(headerServer(t, 3, 8).URL, 0)
	if err != nil || res.HeadersNotShown != 0 || strings.Contains(res.Text(), "not shown") {
		t.Errorf("a few headers: %d not shown, err %v, text %q", res.HeadersNotShown, err, res.Text())
	}
}

// A header value is shown up to 2048 bytes; a longer one is cut, and both
// the text and the JSON say so.
func TestShowHTTPCutsLongHeaderValues(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Long", strings.Repeat("a", 3000))
		w.Header().Set("X-Edge", strings.Repeat("b", 2048))
	}))
	defer srv.Close()
	res, err := secx.ShowHTTP(srv.URL, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]secx.HTTPHeader{}
	for _, h := range res.Headers {
		got[h.Name] = h
	}
	if h := got["X-Long"]; h.Value != strings.Repeat("a", 2048) || !h.Cut {
		t.Errorf("X-Long: %d bytes, cut %v; want 2048 and cut", len(h.Value), h.Cut)
	}
	if h := got["X-Edge"]; len(h.Value) != 2048 || h.Cut {
		t.Errorf("X-Edge: %d bytes, cut %v; want 2048, not cut", len(h.Value), h.Cut)
	}
	if !strings.Contains(res.Text(), "(cut at 2048 bytes)") {
		t.Error("the text does not mark the cut value")
	}
	body, _ := json.Marshal(res)
	if n := strings.Count(string(body), `"cut":true`); n != 1 || strings.Count(string(body), `"cut"`) != 1 {
		t.Errorf("the JSON marks %d values as cut, want only X-Long", n)
	}
}

// A header name is shown up to 256 bytes; a longer one is cut, and both the
// text and the JSON say so.
func TestShowHTTPCutsLongHeaderNames(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-"+strings.Repeat("n", 1000), "long")
		w.Header().Set("X-"+strings.Repeat("e", 254), "edge")
	}))
	defer srv.Close()
	res, err := secx.ShowHTTP(srv.URL, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]secx.HTTPHeader{}
	for _, h := range res.Headers {
		got[h.Value] = h
	}
	if h := got["long"]; h.Name != "X-N"+strings.Repeat("n", 253) || !h.NameCut || h.Cut {
		t.Errorf("long name: %d bytes, name cut %v, value cut %v; want 256, cut, value not cut", len(h.Name), h.NameCut, h.Cut)
	}
	if h := got["edge"]; len(h.Name) != 256 || h.NameCut {
		t.Errorf("256-byte name: %d bytes, cut %v; want 256, not cut", len(h.Name), h.NameCut)
	}
	if !strings.Contains(res.Text(), "X-N"+strings.Repeat("n", 253)+" (cut at 256 bytes): long\n") {
		t.Error("the text does not mark the cut name")
	}
	body, _ := json.Marshal(res)
	if n := strings.Count(string(body), `"name_cut":true`); n != 1 || strings.Count(string(body), `"name_cut"`) != 1 {
		t.Errorf("the JSON marks %d names as cut, want only the long one", n)
	}
}

// A URL's user name and password are used for the request and shown
// nowhere: not in the URL, not in a redirect, not in an error.
func TestShowHTTPHidesTheUserinfo(t *testing.T) {
	const pw = "pw-7Hq2xZ"
	var gotUser string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			gotUser, _, _ = r.BasicAuth()
			http.Redirect(w, r, "http://bob:"+pw+"@"+r.Host+"/end", http.StatusFound)
		}
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	res, err := secx.ShowHTTP("http://alice:"+pw+"@"+host+"/start", 0)
	if err != nil {
		t.Fatal(err)
	}
	if gotUser != "alice" {
		t.Errorf("the server got user %q, want the credentials sent", gotUser)
	}
	if res.URL != srv.URL+"/start" || len(res.Redirects) != 1 || res.Redirects[0].Location != srv.URL+"/end" {
		t.Errorf("url %q, redirects %+v; want both without user and password", res.URL, res.Redirects)
	}
	body, _ := json.Marshal(res)
	for _, s := range []string{string(body), res.Text()} {
		if strings.Contains(s, pw) || strings.Contains(s, "alice") || strings.Contains(s, "bob") {
			t.Errorf("the result shows the user or the password: %s", s)
		}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	_ = ln.Close()
	for _, raw := range []string{
		"http://alice:" + pw + "@" + closed + "/",     // the request fails
		"http://alice:" + pw + "@exa mple.com/",       // the URL does not parse
		"alice:" + pw + "@" + closed,                  // no scheme
		"ftp://alice:" + pw + "@example.com/",         // another scheme
		"http://alice:" + pw + "@" + host + "/%zz/x?", // a bad escape
	} {
		res, err := secx.ShowHTTP(raw, 2*time.Second)
		if err == nil {
			t.Errorf("%s: no error", res.URL)
			continue
		}
		for _, s := range []string{err.Error(), res.URL} {
			if strings.Contains(s, pw) || strings.Contains(s, "alice") {
				t.Errorf("shown: %q", s)
			}
		}
	}
}

func TestWithoutUserinfo(t *testing.T) {
	cases := map[string]string{
		"https://u:p@example.com/a@b?c=d@e": "https://example.com/a@b?c=d@e",
		"https://u@example.com":             "https://example.com",
		"u:p@example.com:8443/x":            "example.com:8443/x",
		"https://u:p@q@example.com#f@g":     "https://example.com#f@g",
		"https://example.com/a@b":           "https://example.com/a@b",
		"https://@example.com":              "https://example.com",
		"https:///a@b":                      "https:///a@b",
		"example.com?x=a@b":                 "example.com?x=a@b",
		"":                                  "",
		// A text that cannot be read as a URL is not shown at all.
		"https://u:pa/ss@example.com/": "",
		"https://u:pa?ss@example.com/": "",
		"https://u:pa#ss@example.com/": "",
		"u:pa/ss@example.com":          "",
		"http://exa mple.com/":         "",
	}
	for in, want := range cases {
		if got := secx.WithoutUserinfo(in); got != want {
			t.Errorf("WithoutUserinfo(%q) = %q, want %q", in, got, want)
		}
	}
}

// A URL that cannot be read is shown nowhere, neither in the result nor in
// the error; the error says in general words why it could not be read.
func TestShowHTTPDoesNotShowAURLItCannotRead(t *testing.T) {
	for _, raw := range []string{
		"https://alice:Qz7/kV2m@example.com/",
		"https://alice:Qz7?kV2m@example.com/",
		"https://alice:Qz7#kV2m@example.com/",
		"alice:Qz7/kV2m@example.com",
	} {
		res, err := secx.ShowHTTP(raw, time.Second)
		if !errors.Is(err, secx.ErrURLUnreadable) {
			t.Errorf("err %v, want ErrURLUnreadable", err)
			continue
		}
		body, _ := json.Marshal(res)
		for _, s := range []string{err.Error(), string(body), res.Text()} {
			if strings.Contains(s, "Qz7") || strings.Contains(s, "kV2m") || strings.Contains(s, "alice") || strings.Contains(s, "example.com") {
				t.Errorf("part of the URL is shown: %q", s)
			}
		}
		if res.URL != "" {
			t.Errorf("url %q, want none", res.URL)
		}
	}
}

func TestCTSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("output") != "json" {
			t.Errorf("missing output=json")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
		  {"issuer_name":"Test CA","common_name":"example.com","name_value":"example.com\nwww.example.com","not_before":"2024-01-01","not_after":"2025-01-01","serial_number":"1"},
		  {"issuer_name":"Test CA","common_name":"example.com","name_value":"example.com","not_before":"2024-01-01","not_after":"2025-01-01","serial_number":"1"}
		]`))
	}))
	defer srv.Close()

	res := secx.SearchCT("example.com", srv.Client(), srv.URL)
	if res.Error != "" {
		t.Fatal(res.Error)
	}
	if res.Count != 1 {
		t.Fatalf("dedupe failed: %+v", res)
	}
	if !strings.Contains(res.Text(), "example.com") {
		t.Fatalf("text=%q", res.Text())
	}
}

func TestCheckTLSSkipWithoutNetwork(t *testing.T) {
	if os.Getenv("TOOLIPS_NET_TEST") == "" {
		t.Skip("set TOOLIPS_NET_TEST=1 to run live TLS check")
	}
	res := secx.CheckTLS("example.com", "443", 10*time.Second)
	if !res.OK {
		t.Fatalf("%+v", res)
	}
	if res.DaysLeft < 0 {
		t.Fatalf("expired: %+v", res)
	}
}

func TestCheckTLSLocal(t *testing.T) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "toolips-test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leafCert, err := x509.ParseCertificate(leafDER)
	if err != nil {
		t.Fatal(err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	keyDER, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{tlsCert}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.(*tls.Conn).Handshake()
			_ = c.Close()
		}
	}()

	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(caCert)
	res := secx.CheckTLSWithRoots("127.0.0.1", port, 5*time.Second, roots)
	if !res.OK {
		t.Fatalf("%+v", res)
	}
	if res.Protocol == "" || res.DaysLeft < 0 {
		t.Fatalf("%+v", res)
	}
	if secx.CertSummary(leafCert) != "localhost" {
		t.Fatalf("dns=%s", secx.CertSummary(leafCert))
	}
}

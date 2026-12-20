package secx_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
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

	res, err := secx.ShowHTTP(srv.URL+"/a", srv.Client())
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
	res, err := secx.ShowHTTP(srv.URL+"/r/4", srv.Client())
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
	if _, err := secx.ShowHTTP(srv.URL+"/r/5", srv.Client()); err == nil || !strings.Contains(err.Error(), "redirects") {
		t.Errorf("5 redirects: err %v, want the redirect limit", err)
	}
}

func TestShowHTTPFollowsARedirectToAnotherHost(t *testing.T) {
	other := redirector(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/r/0", http.StatusMovedPermanently)
	}))
	defer srv.Close()
	res, err := secx.ShowHTTP(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Redirects) != 1 || res.Redirects[0].Location != other.URL+"/r/0" || res.Redirects[0].Status != 301 || res.Status != 200 {
		t.Errorf("got %+v, want one 301 to the other host and status 200", res)
	}
}

func TestShowHTTPRefusesOtherSchemes(t *testing.T) {
	for _, raw := range []string{"ftp://example.com/", "file:///etc/hosts", "http://", "https:///path"} {
		if _, err := secx.ShowHTTP(raw, nil); !errors.Is(err, secx.ErrURL) {
			t.Errorf("%q: err %v, want ErrURL", raw, err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "ftp://example.com/", http.StatusFound)
	}))
	defer srv.Close()
	_, err := secx.ShowHTTP(srv.URL, srv.Client())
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
	client := srv.Client()
	client.Timeout = 100 * time.Millisecond
	if _, err := secx.ShowHTTP(srv.URL, client); err == nil {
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
	client := srv.Client()
	client.Timeout = 10 * time.Second
	start := time.Now()
	res, err := secx.ShowHTTP(srv.URL, client)
	if err != nil || res.Status != 200 {
		t.Fatalf("status %d, err %v", res.Status, err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("an endless body took %v; the read is not limited", d)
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

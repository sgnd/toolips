package netx

import (
	"bufio"
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// mailServer is a scripted SMTP server for one connection at a time.
type mailServer struct {
	greeting string // the first line; "220 mail.test ESMTP" unless set
	starttls bool   // offer STARTTLS
	relay    bool   // take a recipient of any domain
	rcpt     string // the answer to a recipient it takes; "250 ok" unless set
	ext      int    // extra extensions EHLO names, EXT1 to EXTn
	cert     tls.Certificate

	mu    sync.Mutex
	lines []string // every command it read
	data  string   // the message it took
}

// serveMail starts s on a free local port and returns its address.
func serveMail(t *testing.T, s *mailServer) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			s.session(c)
		}
	}()
	return l.Addr().String()
}

func (s *mailServer) session(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	r, w := bufio.NewReader(c), c
	say := func(lines ...string) { _, _ = w.Write([]byte(strings.Join(lines, "\r\n") + "\r\n")) }
	g := s.greeting
	if g == "" {
		g = "220 mail.test ESMTP ready"
	}
	say(g)
	if !strings.HasPrefix(g, "220") {
		return
	}
	tlsOn := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		s.mu.Lock()
		s.lines = append(s.lines, line)
		s.mu.Unlock()
		verb := strings.ToUpper(strings.Fields(line + " x")[0])
		switch {
		case verb == "EHLO":
			ext := []string{"250-mail.test hello", "250-SIZE 10240000", "250-8BITMIME"}
			for i := range s.ext {
				ext = append(ext, "250-EXT"+strconv.Itoa(i+1))
			}
			if s.starttls && !tlsOn {
				ext = append(ext, "250-STARTTLS")
			}
			if tlsOn {
				ext = append(ext, "250-AUTH PLAIN LOGIN")
			}
			ext = append(ext, "250 PIPELINING")
			say(ext...)
		case verb == "STARTTLS":
			say("220 go ahead")
			tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{s.cert}})
			if tc.Handshake() != nil {
				return
			}
			r, w, tlsOn = bufio.NewReader(tc), tc, true
		case verb == "MAIL":
			say("250 ok")
		case verb == "RCPT":
			if s.relay || strings.Contains(line, "@mail.test") || strings.Contains(line, "@ok.test") {
				say(cmp.Or(s.rcpt, "250 ok"))
			} else {
				say("550 relay not permitted")
			}
		case verb == "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.data = b.String()
			s.mu.Unlock()
			say("250 ok queued as ABC123")
		case verb == "RSET":
			say("250 ok")
		case verb == "QUIT":
			say("221 bye")
			return
		default:
			say("500 what")
		}
	}
}

// testCert is a certificate for mail.test that is its own root, and a pool
// that trusts it.
func testCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "mail.test"},
		DNSNames: []string{"mail.test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

func trust(t *testing.T, pool *x509.CertPool) {
	old := rootPool
	rootPool = pool
	t.Cleanup(func() { rootPool = old })
}

func opts(addr string) SMTPOptions {
	return SMTPOptions{Host: "mail.test", Addr: addr, HELO: "localhost", Timeout: 2 * time.Second}
}

// The default test reads and asks, and never offers a sender, a recipient
// or data.
func TestSMTPDefaultSendsNothing(t *testing.T) {
	cert, pool := testCert(t)
	trust(t, pool)
	s := &mailServer{starttls: true, cert: cert}
	res, err := TestSMTP(context.Background(), opts(serveMail(t, s)))
	if err != nil {
		t.Fatal(err)
	}
	if res.Banner != "mail.test ESMTP ready" || !res.StartTLS || res.TLS == nil || !res.TLS.Trusted || res.TLS.Subject != "CN=mail.test" {
		t.Errorf("result %+v, TLS %+v", res, res.TLS)
	}
	if !slices.Equal(res.Extensions, []string{"SIZE 10240000", "8BITMIME", "STARTTLS", "PIPELINING"}) {
		t.Errorf("extensions %q", res.Extensions)
	}
	if !slices.Contains(res.ExtensionsAfterTLS, "AUTH PLAIN LOGIN") {
		t.Errorf("extensions after TLS %q", res.ExtensionsAfterTLS)
	}
	if len(res.Problems) != 0 || res.Relay != "" || res.Sent != "" {
		t.Errorf("problems %q, relay %q, sent %q", res.Problems, res.Relay, res.Sent)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.lines {
		if v := strings.Fields(l)[0]; v == "MAIL" || v == "RCPT" || v == "DATA" {
			t.Errorf("the default test sent %q", l)
		}
	}
	if got := s.lines[len(s.lines)-1]; got != "QUIT" {
		t.Errorf("the last command is %q, want QUIT", got)
	}
}

func TestSMTPProblems(t *testing.T) {
	cert, _ := testCert(t)
	for name, c := range map[string]struct {
		s    *mailServer
		o    func(*SMTPOptions)
		want []string
	}{
		"no STARTTLS":           {&mailServer{}, nil, []string{"no STARTTLS"}},
		"untrusted certificate": {&mailServer{starttls: true, cert: cert}, nil, []string{"not trusted"}},
		"greeting refuses":      {&mailServer{greeting: "554 go away"}, nil, []string{"554"}},
		"open relay":            {&mailServer{relay: true}, func(o *SMTPOptions) { o.Relay = true }, []string{"no STARTTLS", "open relay"}},
	} {
		t.Run(name, func(t *testing.T) {
			o := opts(serveMail(t, c.s))
			if c.o != nil {
				c.o(&o)
			}
			res, err := TestSMTP(context.Background(), o)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Problems) != len(c.want) {
				t.Fatalf("problems %q, want %q", res.Problems, c.want)
			}
			for i, w := range c.want {
				if !strings.Contains(res.Problems[i], w) {
					t.Errorf("problem %q does not hold %q", res.Problems[i], w)
				}
			}
		})
	}
}

// --relay on a server that refuses: nothing is accepted, and RSET follows.
func TestSMTPRelayRefused(t *testing.T) {
	s := &mailServer{}
	o := opts(serveMail(t, s))
	o.Relay = true
	res, err := TestSMTP(context.Background(), o)
	if err != nil || res.Relay != "refused" {
		t.Fatalf("relay %q %v, want refused", res.Relay, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Contains(s.lines, "RSET") || slices.Contains(s.lines, "DATA") {
		t.Errorf("commands %q; want RSET and no DATA", s.lines)
	}
}

func TestSMTPSend(t *testing.T) {
	s := &mailServer{}
	o := opts(serveMail(t, s))
	o.Send, o.From, o.To = true, "me@ok.test", "you@mail.test"
	res, err := TestSMTP(context.Background(), o)
	if err != nil || res.Sent != "250 ok queued as ABC123" {
		t.Fatalf("sent %q %v", res.Sent, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, want := range []string{"From: <me@ok.test>", "To: <you@mail.test>", "Subject: toolips test message", "This is a test message"} {
		if !strings.Contains(s.data, want) {
			t.Errorf("the message lacks %q:\n%s", want, s.data)
		}
	}
	if !slices.Contains(s.lines, "MAIL FROM:<me@ok.test>") || !slices.Contains(s.lines, "RCPT TO:<you@mail.test>") {
		t.Errorf("commands %q", s.lines)
	}
}

// A recipient the server refuses: SMTP_FAILED, and no data.
func TestSMTPSendRefused(t *testing.T) {
	s := &mailServer{}
	o := opts(serveMail(t, s))
	o.Send, o.From, o.To = true, "me@ok.test", "you@elsewhere.test"
	if _, err := TestSMTP(context.Background(), o); !errors.Is(err, ErrSMTP) || !strings.Contains(err.Error(), "550") {
		t.Errorf("got %v, want ErrSMTP with the 550", err)
	}
}

// A server that does not speak SMTP is ErrSMTP; a closed port is the dial
// error.
func TestSMTPNotAMailServer(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err == nil {
			_, _ = c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
			c.Close()
		}
	}()
	if _, err := TestSMTP(context.Background(), opts(l.Addr().String())); !errors.Is(err, ErrSMTP) {
		t.Errorf("an HTTP server: %v, want ErrSMTP", err)
	}
	_, closed := listen(t)
	if _, err := TestSMTP(context.Background(), opts(net.JoinHostPort("127.0.0.1", strconv.Itoa(closed)))); err == nil || errors.Is(err, ErrSMTP) {
		t.Errorf("a closed port: %v, want the dial error", err)
	}
}

// A server that sends without end is cut off at maxSMTPRead.
func TestSMTPReadsAtMostTheCap(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Write([]byte("220-"))
		chunk := []byte(strings.Repeat("x", 4096))
		for range (2 * maxSMTPRead) / len(chunk) {
			if _, err := c.Write(chunk); err != nil {
				return
			}
		}
	}()
	if _, err := TestSMTP(context.Background(), opts(l.Addr().String())); !errors.Is(err, ErrSMTP) {
		t.Errorf("an endless greeting: %v, want ErrSMTP", err)
	}
}

// A recipient taken with 251 (the server forwards it) is taken: the
// message is sent.
func TestSMTPSendTakes251(t *testing.T) {
	s := &mailServer{rcpt: "251 user not local; will forward"}
	o := opts(serveMail(t, s))
	o.Send, o.From, o.To = true, "me@ok.test", "you@mail.test"
	if res, err := TestSMTP(context.Background(), o); err != nil || res.Sent != "250 ok queued as ABC123" {
		t.Fatalf("sent %q %v", res.Sent, err)
	}
}

// At most 64 extensions of EHLO are kept.
func TestSMTPKeeps64Extensions(t *testing.T) {
	res, err := TestSMTP(context.Background(), opts(serveMail(t, &mailServer{ext: 70})))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Extensions) != 64 || res.Extensions[63] != "EXT62" {
		t.Errorf("%d extensions, the last %q; want 64, the last EXT62", len(res.Extensions), res.Extensions[len(res.Extensions)-1])
	}
}

// With TLS (a server on port 465) the handshake comes first; the test goes
// on when it works and stops with ErrSMTP when it fails.
func TestSMTPImplicitTLS(t *testing.T) {
	cert, pool := testCert(t)
	trust(t, pool)
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	s := &mailServer{}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			s.session(c)
		}
	}()
	o := opts(l.Addr().String())
	o.TLS = true
	res, err := TestSMTP(context.Background(), o)
	if err != nil || res.Banner != "mail.test ESMTP ready" || res.TLS == nil || !res.TLS.Trusted || len(res.Problems) != 0 {
		t.Fatalf("got %+v %v", res, err)
	}
	o = opts(serveMail(t, &mailServer{}))
	o.TLS = true
	if _, err := TestSMTP(context.Background(), o); !errors.Is(err, ErrSMTP) || !strings.Contains(err.Error(), "TLS handshake failed") {
		t.Errorf("a server without TLS: %v, want ErrSMTP", err)
	}
}

package netx

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"slices"
	"strings"
	"time"
)

// maxSMTPRead is the most bytes an SMTP test reads from the server in all;
// a server that sends more is cut off.
const maxSMTPRead = 1 << 20

// relayProbe is the address the relay check offers as a recipient: a domain
// the server under test does not serve (RFC 2606 keeps it for examples).
// Nothing is sent to it: the check stops before DATA.
const relayProbe = "relay-test@example.com"

// SMTPOptions are the choices of an SMTP test.
type SMTPOptions struct {
	Host     string // the name the certificate must carry
	Addr     string // host:port to connect to
	HELO     string // the name toolips gives in EHLO
	TLS      bool   // TLS from the first byte (port 465), not STARTTLS
	Relay    bool   // check whether the server relays for anyone
	From, To string // with Send: the envelope and header addresses
	Send     bool   // send one short test message
	Timeout  time.Duration
}

// SMTPTest is what an SMTP test finds.
type SMTPTest struct {
	Host       string   `json:"host"`
	Address    string   `json:"address"`
	Banner     string   `json:"banner"`
	Extensions []string `json:"extensions"`
	// StartTLS: the server offered STARTTLS (or the connection was TLS from
	// the start), and TLS then holds what the handshake found.
	StartTLS bool     `json:"starttls"`
	TLS      *TLSInfo `json:"tls,omitempty"`
	// ExtensionsAfterTLS are the extensions the server names after TLS,
	// often AUTH only then.
	ExtensionsAfterTLS []string `json:"extensions_after_tls,omitempty"`
	// Relay is "refused", "accepted" (an open relay) or empty when not
	// checked.
	Relay string `json:"relay,omitempty"`
	// Sent is the server's answer to the message, when one was sent.
	Sent     string   `json:"sent,omitempty"`
	Problems []string `json:"problems"`
}

// TLSInfo is what a TLS handshake with the server found.
type TLSInfo struct {
	Version  string `json:"version"`
	Cipher   string `json:"cipher"`
	Subject  string `json:"subject"`
	Issuer   string `json:"issuer"`
	NotAfter string `json:"not_after"`
	// Trusted: the chain leads to a root this computer trusts and names
	// the host; Error says why not.
	Trusted bool   `json:"trusted"`
	Error   string `json:"error,omitempty"`
}

// ErrSMTP is a server that does not speak SMTP as the test expects.
var ErrSMTP = errors.New("smtp")

type smtpError struct{ msg string }

func (e smtpError) Error() string        { return e.msg }
func (e smtpError) Is(target error) bool { return target == ErrSMTP }

// limitedConn caps what is read from the server in all.
type limitedConn struct {
	net.Conn
	r io.Reader
}

func (c limitedConn) Read(b []byte) (int, error) { return c.r.Read(b) }

// rootPool is the pool the server's chain is checked against; nil is the
// system's. Tests set it.
var rootPool *x509.CertPool

// TestSMTP connects to the server, reads its greeting, asks EHLO, starts
// TLS when it is offered, and asks EHLO again. With Relay it offers a
// recipient of another domain and resets before any data. With Send it
// sends one short message to To. It ends with QUIT. A server that cannot
// be reached is the dial error; one that does not speak SMTP is ErrSMTP.
func TestSMTP(ctx context.Context, o SMTPOptions) (SMTPTest, error) {
	t := SMTPTest{Host: o.Host, Address: o.Addr, Extensions: []string{}, Problems: []string{}}
	d := net.Dialer{Timeout: o.Timeout}
	raw, err := d.DialContext(ctx, "tcp", o.Addr)
	if err != nil {
		return t, err
	}
	defer raw.Close()
	if err := raw.SetDeadline(time.Now().Add(4 * o.Timeout)); err != nil {
		return t, err
	}
	var conn net.Conn = limitedConn{raw, io.LimitReader(raw, maxSMTPRead)}
	if o.TLS {
		tc, info := handshake(conn, o.Host)
		t.StartTLS, t.TLS = true, &info
		if tc == nil {
			return t, smtpError{"the TLS handshake failed: " + info.Error}
		}
		conn = tc
	}
	tp := textproto.NewConn(conn)
	code, msg, err := tp.ReadResponse(0)
	if err != nil {
		return t, smtpError{"the server sent no SMTP greeting: " + err.Error()}
	}
	t.Banner = firstLine(msg)
	if code != 220 {
		t.Problems = append(t.Problems, fmt.Sprintf("the greeting is %d, not 220: the server does not take mail now", code))
		quit(tp)
		return t, nil
	}
	exts, err := ehlo(tp, o.HELO)
	if err != nil {
		return t, err
	}
	t.Extensions = exts
	if !o.TLS && hasExt(exts, "STARTTLS") {
		t.StartTLS = true
		if c, _, err := cmd(tp, 220, "STARTTLS"); err == nil && c == 220 {
			tc, info := handshake(conn, o.Host)
			t.TLS = &info
			if tc == nil {
				t.Problems = append(t.Problems, "STARTTLS is offered, but the TLS handshake failed: "+info.Error)
				return t, nil
			}
			tp = textproto.NewConn(tc)
			if t.ExtensionsAfterTLS, err = ehlo(tp, o.HELO); err != nil {
				return t, err
			}
		} else {
			t.Problems = append(t.Problems, "STARTTLS is offered, but the server refused to start it")
		}
	}
	if !t.StartTLS {
		t.Problems = append(t.Problems, "no STARTTLS: mail to this server travels unencrypted")
	}
	if t.TLS != nil && !t.TLS.Trusted {
		t.Problems = append(t.Problems, "the certificate is not trusted: "+t.TLS.Error)
	}
	if o.Relay {
		t.Relay = relayCheck(tp)
		if t.Relay == "accepted" {
			t.Problems = append(t.Problems, "the server accepts mail for another domain from anyone: an open relay")
		}
	}
	if o.Send {
		sent, err := send(tp, o)
		if err != nil {
			return t, err
		}
		t.Sent = sent
	}
	quit(tp)
	return t, nil
}

// handshake starts TLS on c and checks the chain against the roots this
// computer trusts. The handshake itself does not check, so that a server
// with an untrusted certificate is still described.
func handshake(c net.Conn, host string) (*tls.Conn, TLSInfo) {
	tc := tls.Client(c, &tls.Config{ServerName: host, InsecureSkipVerify: true, MinVersion: tls.VersionTLS10}) // the chain is checked below
	if err := tc.Handshake(); err != nil {
		return nil, TLSInfo{Error: err.Error()}
	}
	st := tc.ConnectionState()
	info := TLSInfo{Version: tls.VersionName(st.Version), Cipher: tls.CipherSuiteName(st.CipherSuite)}
	if len(st.PeerCertificates) == 0 {
		info.Error = "the server sent no certificate"
		return tc, info
	}
	leaf := st.PeerCertificates[0]
	info.Subject, info.Issuer = leaf.Subject.String(), leaf.Issuer.String()
	info.NotAfter = leaf.NotAfter.UTC().Format(time.RFC3339)
	inter := x509.NewCertPool()
	for _, ic := range st.PeerCertificates[1:] {
		inter.AddCert(ic)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Intermediates: inter, Roots: rootPool}); err != nil {
		info.Error = err.Error()
	} else {
		info.Trusted = true
	}
	return tc, info
}

// cmd sends one command and reads the reply; want 0 takes any code.
func cmd(tp *textproto.Conn, want int, format string, args ...any) (int, string, error) {
	id, err := tp.Cmd(format, args...)
	if err != nil {
		return 0, "", err
	}
	tp.StartResponse(id)
	defer tp.EndResponse(id)
	code, msg, err := tp.ReadResponse(want)
	var pe *textproto.Error
	if errors.As(err, &pe) {
		return pe.Code, pe.Msg, nil
	}
	return code, msg, err
}

// ehlo asks EHLO and returns the extensions the server names, upper case
// keywords with their parameters.
func ehlo(tp *textproto.Conn, helo string) ([]string, error) {
	code, msg, err := cmd(tp, 250, "EHLO %s", helo)
	if err != nil {
		return nil, smtpError{"the server did not answer EHLO: " + err.Error()}
	}
	if code != 250 {
		return nil, smtpError{fmt.Sprintf("the server refused EHLO with %d %s", code, firstLine(msg))}
	}
	lines := strings.Split(msg, "\n")
	exts := []string{}
	for _, l := range lines[1:] {
		if l = strings.TrimSpace(l); l != "" && len(exts) < 64 {
			kw, rest, _ := strings.Cut(l, " ")
			exts = append(exts, strings.TrimSpace(strings.ToUpper(kw)+" "+rest))
		}
	}
	return exts, nil
}

func hasExt(exts []string, kw string) bool {
	return slices.ContainsFunc(exts, func(e string) bool {
		k, _, _ := strings.Cut(e, " ")
		return k == kw
	})
}

// relayCheck offers mail from and to addresses of a domain the server does
// not serve, then resets: no data is sent.
func relayCheck(tp *textproto.Conn) string {
	defer cmd(tp, 0, "RSET")
	if c, _, err := cmd(tp, 0, "MAIL FROM:<%s>", relayProbe); err != nil || c/100 != 2 {
		return "refused"
	}
	if c, _, err := cmd(tp, 0, "RCPT TO:<%s>", relayProbe); err != nil || c/100 != 2 {
		return "refused"
	}
	return "accepted"
}

// send sends one short message from o.From to o.To and returns the
// server's answer to it.
func send(tp *textproto.Conn, o SMTPOptions) (string, error) {
	for _, step := range []struct {
		want int
		line string
	}{{250, "MAIL FROM:<" + o.From + ">"}, {250, "RCPT TO:<" + o.To + ">"}, {354, "DATA"}} {
		c, msg, err := cmd(tp, 0, "%s", step.line)
		if err != nil {
			return "", smtpError{"the server stopped answering: " + err.Error()}
		}
		if c != step.want && !(step.want == 250 && c == 251) {
			return "", smtpError{fmt.Sprintf("the server refused %s with %d %s", strings.Fields(step.line)[0], c, firstLine(msg))}
		}
	}
	w := tp.DotWriter()
	if _, err := io.WriteString(w, testMessage(o)); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	c, msg, err := tp.ReadResponse(0)
	var pe *textproto.Error
	if errors.As(err, &pe) {
		c, msg, err = pe.Code, pe.Msg, nil
	}
	if err != nil {
		return "", smtpError{"the server did not answer the message: " + err.Error()}
	}
	if c != 250 {
		return "", smtpError{fmt.Sprintf("the server refused the message with %d %s", c, firstLine(msg))}
	}
	return fmt.Sprintf("%d %s", c, firstLine(msg)), nil
}

// testMessage is the message --send sends: plain text, no link.
func testMessage(o SMTPOptions) string {
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	return "From: <" + o.From + ">\r\n" +
		"To: <" + o.To + ">\r\n" +
		"Subject: toolips test message\r\n" +
		"Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n" +
		"Message-ID: <" + hex.EncodeToString(id) + "@toolips.invalid>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"\r\n" +
		"This is a test message sent by toolips network email test.\r\n"
}

func quit(tp *textproto.Conn) {
	_, _, _ = cmd(tp, 0, "QUIT")
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return strings.TrimSpace(l)
}

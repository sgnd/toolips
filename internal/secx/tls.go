package secx

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"github.com/sgnd/toolips/internal/out"
	"net"
	"time"
)

// TLSResult is the outcome of a TLS check.
type TLSResult struct {
	Host           string   `json:"host"`
	Port           string   `json:"port"`
	OK             bool     `json:"ok"`
	ServerName     string   `json:"server_name,omitempty"`
	Protocol       string   `json:"protocol,omitempty"`
	Cipher         string   `json:"cipher,omitempty"`
	NotBefore      string   `json:"not_before,omitempty"`
	NotAfter       string   `json:"not_after,omitempty"`
	DaysLeft       int      `json:"days_left,omitempty"`
	Issuer         string   `json:"issuer,omitempty"`
	Subject        string   `json:"subject,omitempty"`
	DNSNames       []string `json:"dns_names,omitempty"`
	ChainLen       int      `json:"chain_len,omitempty"`
	VerifiedChains int      `json:"verified_chains,omitempty"`
	Error          string   `json:"error,omitempty"`
	// Err is the error behind Error, for the caller to class it.
	Err error `json:"-"`
	// Dial is true when the connection itself failed, before any TLS talk.
	Dial bool `json:"-"`
	// Untrusted is true when the host sent a certificate that this machine
	// does not trust (self-signed, a private CA, another name, expired):
	// the certificate fields are filled from it all the same.
	Untrusted bool `json:"untrusted,omitempty"`
}

func (r TLSResult) Text() string {
	if r.Untrusted {
		return fmt.Sprintf("%s:%s  NOT TRUSTED  valid %s to %s (%d days left)\n  subject %s\n  issuer  %s\n",
			r.Host, r.Port, r.NotBefore, r.NotAfter, r.DaysLeft, out.SafeText(r.Subject), out.SafeText(r.Issuer))
	}
	if !r.OK {
		return "" // the error is printed once, as the error of the run
	}
	return fmt.Sprintf("%s:%s  OK  %s  expires %s (%d days)  %s\n",
		r.Host, r.Port, r.Protocol, r.NotAfter, r.DaysLeft, out.SafeText(r.Subject))
}

// CheckTLS dials host:port and inspects the certificate.
func CheckTLS(host, port string, timeout time.Duration) TLSResult {
	return CheckTLSWithRoots(host, port, timeout, nil)
}

// CheckTLSWithRoots is like CheckTLS but trusts an optional root pool
// (used by tests with a local CA).
func CheckTLSWithRoots(host, port string, timeout time.Duration, roots *x509.CertPool) TLSResult {
	if port == "" {
		port = "443"
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	res := TLSResult{Host: host, Port: port}
	addr := net.JoinHostPort(host, port)
	dialer := &net.Dialer{Timeout: timeout}
	cfg := &tls.Config{
		ServerName: host,
		MinVersion: tls.VersionTLS12,
		RootCAs:    roots,
	}
	conn, err := tls.DialWithDialer(dialer, "tcp", addr, cfg)
	if err != nil {
		res.Error = err.Error()
		res.Err = err
		var op *net.OpError
		res.Dial = errors.As(err, &op) && op.Op == "dial"
		var cv *tls.CertificateVerificationError
		if errors.As(err, &cv) && len(cv.UnverifiedCertificates) > 0 {
			res.Untrusted = true
			res.ChainLen = len(cv.UnverifiedCertificates)
			res.readCert(cv.UnverifiedCertificates[0])
			res.Error = untrustedReason(cv.Err)
		}
		return res
	}
	defer conn.Close()
	state := conn.ConnectionState()
	res.OK = true
	res.ServerName = state.ServerName
	res.Protocol = tlsVersionName(state.Version)
	res.Cipher = tls.CipherSuiteName(state.CipherSuite)
	res.ChainLen = len(state.PeerCertificates)
	res.VerifiedChains = len(state.VerifiedChains)
	if len(state.PeerCertificates) > 0 {
		res.readCert(state.PeerCertificates[0])
	}
	return res
}

func (r *TLSResult) readCert(cert *x509.Certificate) {
	r.NotBefore = cert.NotBefore.UTC().Format(time.RFC3339)
	r.NotAfter = cert.NotAfter.UTC().Format(time.RFC3339)
	r.DaysLeft = int(time.Until(cert.NotAfter).Hours() / 24)
	r.Issuer = cert.Issuer.String()
	r.Subject = cert.Subject.String()
	r.DNSNames = append([]string{}, cert.DNSNames...)
}

// untrustedReason says in plain words why a certificate is not trusted.
func untrustedReason(err error) string {
	var ua x509.UnknownAuthorityError
	var hn x509.HostnameError
	var ci x509.CertificateInvalidError
	switch {
	case errors.As(err, &ua):
		return "the certificate is not trusted: it is signed by an authority this machine does not know (self-signed, or a private CA)"
	case errors.As(err, &hn):
		return "the certificate is not trusted: it is for another name (" + err.Error() + ")"
	case errors.As(err, &ci) && ci.Reason == x509.Expired:
		return "the certificate is not trusted: it is expired or not valid yet"
	}
	return "the certificate is not trusted: " + err.Error()
}

func tlsVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS1.3"
	case tls.VersionTLS12:
		return "TLS1.2"
	case tls.VersionTLS11:
		return "TLS1.1"
	case tls.VersionTLS10:
		return "TLS1.0"
	default:
		return fmt.Sprintf("0x%04x", v)
	}
}

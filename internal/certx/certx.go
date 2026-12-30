// Package certx reads X.509 certificates and private keys from PEM, DER
// and PKCS#12 (PFX) files, describes them, checks them and writes them in
// another of those formats. It reads local bytes only: nothing is fetched.
package certx

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// Formats are the formats certx reads and writes.
const (
	PEM = "pem"
	DER = "der"
	PFX = "pfx"
)

// MaxCerts is the most certificates one input may hold.
const MaxCerts = 1000

var (
	// ErrInvalid is input that holds no certificate or key certx can read.
	ErrInvalid = errors.New("no certificate or key")
	// ErrPassword is a PFX file whose password is wrong or not given.
	ErrPassword = errors.New("the PFX password is wrong")
	// ErrEncryptedKey is a PEM key locked with a password, which certx does
	// not read.
	ErrEncryptedKey = errors.New("the private key is locked with a password; unlock it first")
)

// Bundle is what one input holds.
type Bundle struct {
	Format string
	Certs  []*x509.Certificate
	// Keys are the private keys of the input, in order; never printed.
	Keys []crypto.PrivateKey
}

// Detect names the format of b: PEM when it holds a PEM header (text
// before it, as openssl x509 -text writes, is skipped), else DER when it
// parses as certificates or a PKCS#8 key, else PFX.
func Detect(b []byte) string {
	if bytes.Contains(b, []byte("-----BEGIN ")) {
		return PEM
	}
	if _, err := x509.ParseCertificates(b); err == nil && len(b) > 0 {
		return DER
	}
	if _, err := parsePKCS8(b); err == nil {
		return DER
	}
	return PFX
}

// Parse reads b. A PFX file is opened with password; an empty password is
// tried when none is given.
func Parse(b []byte, password string) (*Bundle, error) {
	switch Detect(b) {
	case PEM:
		return parsePEM(b)
	case DER:
		bd := &Bundle{Format: DER}
		if certs, err := x509.ParseCertificates(b); err == nil {
			if len(certs) > MaxCerts {
				return nil, fmt.Errorf("over %d certificates", MaxCerts)
			}
			bd.Certs = certs
			return bd, nil
		}
		k, err := parsePKCS8(b)
		if err != nil {
			return nil, ErrInvalid
		}
		bd.Keys = []crypto.PrivateKey{k}
		return bd, nil
	}
	return parsePFX(b, password)
}

func parsePEM(b []byte) (*Bundle, error) {
	bd := &Bundle{Format: PEM}
	rest := b
	for {
		var blk *pem.Block
		blk, rest = pem.Decode(rest)
		if blk == nil {
			break
		}
		switch blk.Type {
		case "CERTIFICATE":
			c, err := x509.ParseCertificate(blk.Bytes)
			if err != nil {
				return nil, fmt.Errorf("certificate %d: %v", len(bd.Certs)+1, err)
			}
			if len(bd.Certs) == MaxCerts {
				return nil, fmt.Errorf("over %d certificates", MaxCerts)
			}
			bd.Certs = append(bd.Certs, c)
		case "PRIVATE KEY", "RSA PRIVATE KEY", "EC PRIVATE KEY":
			if _, locked := blk.Headers["DEK-Info"]; locked {
				return nil, ErrEncryptedKey
			}
			k, err := parseKey(blk)
			if err != nil {
				return nil, fmt.Errorf("private key %d: %v", len(bd.Keys)+1, err)
			}
			bd.Keys = append(bd.Keys, k)
		case "ENCRYPTED PRIVATE KEY":
			return nil, ErrEncryptedKey
		}
	}
	if len(bd.Certs) == 0 && len(bd.Keys) == 0 {
		return nil, ErrInvalid
	}
	return bd, nil
}

func parseKey(blk *pem.Block) (crypto.PrivateKey, error) {
	switch blk.Type {
	case "RSA PRIVATE KEY":
		return x509.ParsePKCS1PrivateKey(blk.Bytes)
	case "EC PRIVATE KEY":
		return x509.ParseECPrivateKey(blk.Bytes)
	}
	return parsePKCS8(blk.Bytes)
}

func parsePKCS8(b []byte) (crypto.PrivateKey, error) {
	k, err := x509.ParsePKCS8PrivateKey(b)
	if err != nil {
		return nil, err
	}
	return k, nil
}

func parsePFX(b []byte, password string) (*Bundle, error) {
	key, leaf, cas, err := pkcs12.DecodeChain(b, password)
	if err != nil {
		if errors.Is(err, pkcs12.ErrIncorrectPassword) || errors.Is(err, pkcs12.ErrDecryption) {
			return nil, ErrPassword
		}
		// A file of trusted certificates has no key; read it as one.
		certs, err2 := pkcs12.DecodeTrustStore(b, password)
		if err2 != nil {
			if errors.Is(err2, pkcs12.ErrIncorrectPassword) || errors.Is(err2, pkcs12.ErrDecryption) {
				return nil, ErrPassword
			}
			return nil, ErrInvalid
		}
		return &Bundle{Format: PFX, Certs: certs}, nil
	}
	if len(cas) >= MaxCerts {
		return nil, fmt.Errorf("over %d certificates", MaxCerts)
	}
	return &Bundle{Format: PFX, Certs: append([]*x509.Certificate{leaf}, cas...), Keys: []crypto.PrivateKey{key}}, nil
}

// Info describes one certificate.
type Info struct {
	Subject            string   `json:"subject"`
	Issuer             string   `json:"issuer"`
	Serial             string   `json:"serial"`
	NotBefore          string   `json:"not_before"`
	NotAfter           string   `json:"not_after"`
	DaysLeft           int      `json:"days_left"`
	Expired            bool     `json:"expired"`
	NotYetValid        bool     `json:"not_yet_valid"`
	DNSNames           []string `json:"dns_names"`
	IPAddresses        []string `json:"ip_addresses"`
	Emails             []string `json:"emails"`
	URIs               []string `json:"uris"`
	KeyAlgorithm       string   `json:"key_algorithm"`
	KeyBits            int      `json:"key_bits,omitempty"`
	SignatureAlgorithm string   `json:"signature_algorithm"`
	CA                 bool     `json:"ca"`
	SelfSigned         bool     `json:"self_signed"`
	SHA256             string   `json:"sha256"`
}

// Describe gives the Info of c at now.
func Describe(c *x509.Certificate, now time.Time) Info {
	in := Info{
		Subject:            c.Subject.String(),
		Issuer:             c.Issuer.String(),
		Serial:             fmt.Sprintf("%x", c.SerialNumber),
		NotBefore:          c.NotBefore.UTC().Format(time.RFC3339),
		NotAfter:           c.NotAfter.UTC().Format(time.RFC3339),
		DaysLeft:           int(c.NotAfter.Sub(now).Hours() / 24),
		Expired:            now.After(c.NotAfter),
		NotYetValid:        now.Before(c.NotBefore),
		DNSNames:           append([]string{}, c.DNSNames...),
		IPAddresses:        []string{},
		Emails:             append([]string{}, c.EmailAddresses...),
		URIs:               []string{},
		SignatureAlgorithm: c.SignatureAlgorithm.String(),
		CA:                 c.IsCA,
		SelfSigned:         bytes.Equal(c.RawIssuer, c.RawSubject) && c.CheckSignatureFrom(c) == nil,
	}
	for _, ip := range c.IPAddresses {
		in.IPAddresses = append(in.IPAddresses, ip.String())
	}
	for _, u := range c.URIs {
		in.URIs = append(in.URIs, u.String())
	}
	in.KeyAlgorithm, in.KeyBits = KeyKind(c.PublicKey)
	sum := sha256.Sum256(c.Raw)
	in.SHA256 = colonHex(sum[:])
	return in
}

// KeyKind names the algorithm and size of a public or private key.
func KeyKind(k any) (string, int) {
	if s, ok := k.(crypto.Signer); ok {
		k = s.Public()
	}
	switch p := k.(type) {
	case *rsa.PublicKey:
		return "RSA", p.N.BitLen()
	case *ecdsa.PublicKey:
		return "ECDSA " + p.Curve.Params().Name, p.Curve.Params().BitSize
	case ed25519.PublicKey:
		return "Ed25519", 256
	case *mldsa.PublicKey:
		return "ML-DSA", 0
	}
	return "unknown", 0
}

func colonHex(b []byte) string {
	h := strings.ToUpper(hex.EncodeToString(b))
	var s strings.Builder
	for i := 0; i < len(h); i += 2 {
		if i > 0 {
			s.WriteByte(':')
		}
		s.WriteString(h[i : i+2])
	}
	return s.String()
}

// KeyMatches says whether key is the private key of c.
func KeyMatches(c *x509.Certificate, key crypto.PrivateKey) bool {
	s, ok := key.(crypto.Signer)
	if !ok {
		return false
	}
	pub, ok := s.Public().(interface{ Equal(crypto.PublicKey) bool })
	return ok && pub.Equal(c.PublicKey)
}

// Check is one check of a certificate file.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// CheckOptions say what Run checks beyond the dates and the chain.
type CheckOptions struct {
	Now  time.Time
	Days int    // a certificate that ends within Days days fails
	Host string // the name or IP address the first certificate must hold
	Key  crypto.PrivateKey
}

// Run checks the certificates of b in order: the dates of each, that each
// is signed by the next (the chain as given), the host name of the first,
// and that Key, or else a key of the input, belongs to the first.
func Run(b *Bundle, o CheckOptions) []Check {
	var out []Check
	for i, c := range b.Certs {
		name := fmt.Sprintf("certificate %d dates", i+1)
		switch {
		case o.Now.Before(c.NotBefore):
			out = append(out, Check{name, false, "not valid before " + c.NotBefore.UTC().Format(time.RFC3339)})
		case o.Now.After(c.NotAfter):
			out = append(out, Check{name, false, "expired on " + c.NotAfter.UTC().Format(time.RFC3339)})
		case o.Days > 0 && c.NotAfter.Before(o.Now.AddDate(0, 0, o.Days)):
			out = append(out, Check{name, false, fmt.Sprintf("ends on %s, within %d days", c.NotAfter.UTC().Format(time.RFC3339), o.Days)})
		default:
			out = append(out, Check{name, true, "valid until " + c.NotAfter.UTC().Format(time.RFC3339)})
		}
	}
	for i := 0; i+1 < len(b.Certs); i++ {
		name := fmt.Sprintf("certificate %d signed by %d", i+1, i+2)
		if err := b.Certs[i].CheckSignatureFrom(b.Certs[i+1]); err != nil {
			out = append(out, Check{name, false, "not signed by the next certificate"})
			continue
		}
		out = append(out, Check{name, true, "signed by the next certificate"})
	}
	if len(b.Certs) == 0 {
		return out
	}
	leaf := b.Certs[0]
	if o.Host != "" {
		if err := leaf.VerifyHostname(o.Host); err != nil {
			detail := "does not name " + o.Host
			if len(leaf.DNSNames) == 0 && len(leaf.IPAddresses) == 0 {
				// RFC 6125: a client reads the subject alternative names
				// only, never the common name.
				detail += ": it has no subject alternative name"
				if leaf.Subject.CommonName != "" {
					detail += ", and the common name (" + leaf.Subject.CommonName + ") does not count"
				}
			}
			out = append(out, Check{"host", false, detail})
		} else {
			out = append(out, Check{"host", true, "names " + o.Host})
		}
	}
	key := o.Key
	if key == nil && len(b.Keys) > 0 {
		key = b.Keys[0]
	}
	if key != nil {
		if KeyMatches(leaf, key) {
			out = append(out, Check{"key", true, "the private key belongs to certificate 1"})
		} else {
			out = append(out, Check{"key", false, "the private key does not belong to certificate 1"})
		}
	}
	return out
}

// Write writes b in format. PEM holds every certificate, and the keys only
// when withKey is set. DER holds one certificate. PFX holds the first
// certificate with its key and the others as the chain, encrypted with
// password (AES-256-CBC with PBKDF2-HMAC-SHA-256).
func Write(b *Bundle, format, password string, withKey bool) ([]byte, error) {
	switch format {
	case PEM:
		var buf bytes.Buffer
		for _, c := range b.Certs {
			if err := pem.Encode(&buf, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}); err != nil {
				return nil, err
			}
		}
		if withKey {
			for _, k := range b.Keys {
				der, err := x509.MarshalPKCS8PrivateKey(k)
				if err != nil {
					return nil, err
				}
				if err := pem.Encode(&buf, &pem.Block{Type: "PRIVATE KEY", Bytes: der}); err != nil {
					return nil, err
				}
			}
		}
		if buf.Len() == 0 {
			return nil, ErrInvalid
		}
		return buf.Bytes(), nil
	case DER:
		if len(b.Certs) != 1 {
			return nil, fmt.Errorf("DER holds one certificate and the input holds %d", len(b.Certs))
		}
		return append([]byte(nil), b.Certs[0].Raw...), nil
	case PFX:
		if len(b.Certs) == 0 {
			return nil, ErrInvalid
		}
		if len(b.Keys) == 0 {
			return pkcs12.Modern2023.WithRand(rand.Reader).EncodeTrustStore(b.Certs, password)
		}
		if !KeyMatches(b.Certs[0], b.Keys[0]) {
			return nil, ErrKeyMismatch
		}
		return pkcs12.Modern2023.WithRand(rand.Reader).Encode(b.Keys[0], b.Certs[0], b.Certs[1:], password)
	}
	return nil, fmt.Errorf("unknown format %q", format)
}

// ErrKeyMismatch is a key that does not belong to the certificate.
var ErrKeyMismatch = errors.New("the private key does not belong to the first certificate")

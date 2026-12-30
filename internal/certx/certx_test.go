package certx

import (
	"bytes"
	"crypto"
	"crypto/x509"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/toolips/internal/certx/certtest"
)

var now = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

// leafSHA256 is the SHA-256 of the fixed leaf, from shasum -a 256 on its DER
// bytes.
const leafSHA256 = "4B:05:14:6F:83:A6:D8:6C:E5:63:04:D8:4B:9B:F7:E4:DE:AF:CB:63:91:03:3F:52:6E:3D:4F:5D:5F:EB:91:0C"

func TestParseFormats(t *testing.T) {
	s := certtest.New()
	chain := append(append(certtest.CertPEM(s.Leaf), certtest.CertPEM(s.CA)...), certtest.KeyPEM(s.LeafKey)...)
	for name, c := range map[string]struct {
		in          []byte
		format      string
		certs, keys int
	}{
		"pem chain and key": {chain, PEM, 2, 1},
		"pem with text":     {append([]byte("subject=www\n"), certtest.CertPEM(s.Leaf)...), PEM, 1, 0},
		"der certificate":   {s.Leaf.Raw, DER, 1, 0},
	} {
		b, err := Parse(c.in, "")
		if err != nil || b.Format != c.format || len(b.Certs) != c.certs || len(b.Keys) != c.keys {
			t.Errorf("%s: %v %+v", name, err, b)
		}
	}
	for name, in := range map[string][]byte{
		"empty":     nil,
		"text":      []byte("hello"),
		"bad pem":   []byte("-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"),
		"no blocks": []byte("-----BEGIN NOTHING"),
		"other pem": []byte("-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----\n"),
	} {
		if _, err := Parse(in, ""); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	locked := []byte("-----BEGIN ENCRYPTED PRIVATE KEY-----\nAAAA\n-----END ENCRYPTED PRIVATE KEY-----\n")
	if _, err := Parse(locked, ""); !errors.Is(err, ErrEncryptedKey) {
		t.Errorf("a locked key: %v", err)
	}
}

// The fixed leaf is described the same way on every run.
func TestDescribeGolden(t *testing.T) {
	s := certtest.New()
	in := Describe(s.Leaf, now)
	got := strings.Join([]string{in.Subject, in.Issuer, in.Serial, in.NotBefore, in.NotAfter,
		strings.Join(in.DNSNames, ","), in.KeyAlgorithm, in.SignatureAlgorithm, in.SHA256}, "\n")
	want := strings.Join([]string{"CN=www.example.test", "CN=Test CA,O=Toolips Test", "1234",
		"2026-01-01T00:00:00Z", "2100-01-01T00:00:00Z", "www.example.test,example.test", "Ed25519", "Ed25519",
		leafSHA256}, "\n")
	if got != want || in.DaysLeft != 26663 || in.Expired || in.NotYetValid || in.CA || in.SelfSigned || in.KeyBits != 256 {
		t.Errorf("got\n%s\n%+v", got, in)
	}
	ca := Describe(s.CA, now)
	if !ca.CA || !ca.SelfSigned {
		t.Errorf("the CA: %+v", ca)
	}
}

func checkNames(cs []Check) string {
	var b []string
	for _, c := range cs {
		mark := "ok"
		if !c.OK {
			mark = "FAIL"
		}
		b = append(b, mark+" "+c.Name)
	}
	return strings.Join(b, "; ")
}

func TestRun(t *testing.T) {
	s := certtest.New()
	good := &Bundle{Certs: []*x509.Certificate{s.Leaf, s.CA}, Keys: []crypto.PrivateKey{s.LeafKey}}
	for name, c := range map[string]struct {
		b    *Bundle
		o    CheckOptions
		want string
	}{
		"all good": {good, CheckOptions{Now: now, Host: "example.test"},
			"ok certificate 1 dates; ok certificate 2 dates; ok certificate 1 signed by 2; ok host; ok key"},
		"expired": {good, CheckOptions{Now: certtest.NotAfter.Add(time.Hour)},
			"FAIL certificate 1 dates; FAIL certificate 2 dates; ok certificate 1 signed by 2; ok key"},
		"not yet": {good, CheckOptions{Now: certtest.NotBefore.Add(-time.Hour)},
			"FAIL certificate 1 dates; FAIL certificate 2 dates; ok certificate 1 signed by 2; ok key"},
		"within days": {good, CheckOptions{Now: now, Days: 30000},
			"FAIL certificate 1 dates; FAIL certificate 2 dates; ok certificate 1 signed by 2; ok key"},
		"wrong host": {good, CheckOptions{Now: now, Host: "other.test"},
			"ok certificate 1 dates; ok certificate 2 dates; ok certificate 1 signed by 2; FAIL host; ok key"},
		"wrong key": {good, CheckOptions{Now: now, Key: certtest.Key(9)},
			"ok certificate 1 dates; ok certificate 2 dates; ok certificate 1 signed by 2; FAIL key"},
		"wrong order": {&Bundle{Certs: []*x509.Certificate{s.CA, s.Leaf}}, CheckOptions{Now: now},
			"ok certificate 1 dates; ok certificate 2 dates; FAIL certificate 1 signed by 2"},
	} {
		if got := checkNames(Run(c.b, c.o)); got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", name, got, c.want)
		}
	}
}

// PEM to DER to PEM, and PEM to PKCS#12 to PEM, give the same bytes back.
func TestWriteRoundTrip(t *testing.T) {
	s := certtest.New()
	pemIn := append(certtest.CertPEM(s.Leaf), certtest.KeyPEM(s.LeafKey)...)
	b, _ := Parse(pemIn, "")
	der, err := Write(b, DER, "", false)
	if err != nil || !bytes.Equal(der, s.Leaf.Raw) {
		t.Fatalf("to DER: %v", err)
	}
	back, _ := Parse(der, "")
	pemOut, err := Write(back, PEM, "", false)
	if err != nil || !bytes.Equal(pemOut, certtest.CertPEM(s.Leaf)) {
		t.Fatalf("to PEM: %v\n%s", err, pemOut)
	}
	chain, _ := Parse(append(pemIn, certtest.CertPEM(s.CA)...), "")
	pfx, err := Write(chain, PFX, "pfx-pass", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(pfx, "wrong"); !errors.Is(err, ErrPassword) {
		t.Errorf("a wrong PFX password: %v", err)
	}
	if _, err := Parse(pfx, ""); !errors.Is(err, ErrPassword) {
		t.Errorf("no PFX password: %v", err)
	}
	opened, err := Parse(pfx, "pfx-pass")
	if err != nil || opened.Format != PFX || len(opened.Certs) != 2 || len(opened.Keys) != 1 || !KeyMatches(opened.Certs[0], opened.Keys[0]) {
		t.Fatalf("PFX back: %v %+v", err, opened)
	}
	withKey, err := Write(opened, PEM, "", true)
	if err != nil || !bytes.Equal(withKey, append(append(certtest.CertPEM(s.Leaf), certtest.CertPEM(s.CA)...), certtest.KeyPEM(s.LeafKey)...)) {
		t.Errorf("PFX to PEM with the key: %v\n%s", err, withKey)
	}
	if _, err := Write(chain, DER, "", false); err == nil {
		t.Error("two certificates to DER: no error")
	}
	mismatch := &Bundle{Certs: chain.Certs, Keys: []crypto.PrivateKey{certtest.Key(9)}}
	if _, err := Write(mismatch, PFX, "p", false); !errors.Is(err, ErrKeyMismatch) {
		t.Errorf("a key of another certificate to PFX: %v", err)
	}
}

// The parser takes any bytes: it never panics, and what it reads it can
// write as PEM again.
func FuzzParse(f *testing.F) {
	s := certtest.New()
	f.Add(certtest.CertPEM(s.Leaf))
	f.Add(s.Leaf.Raw)
	f.Add(append(certtest.CertPEM(s.CA), certtest.KeyPEM(s.CAKey)...))
	f.Add([]byte("-----BEGIN CERTIFICATE-----\n\n-----END CERTIFICATE-----\n"))
	f.Add([]byte{0x30, 0x82, 0x00, 0x00})
	f.Fuzz(func(t *testing.T, in []byte) {
		b, err := Parse(in, "")
		if err != nil {
			return
		}
		if len(b.Certs) == 0 && len(b.Keys) == 0 {
			t.Fatal("no error and nothing read")
		}
		for _, c := range b.Certs {
			_ = Describe(c, now)
		}
		_ = Run(b, CheckOptions{Now: now, Host: "a.test"})
		if len(b.Certs) > 0 {
			if _, err := Write(b, PEM, "", true); err != nil {
				t.Fatalf("read but not written: %v", err)
			}
		}
	})
}

// One input holds at most MaxCerts certificates: as DER, and as PKCS#12
// (the leaf and its chain together).
func TestParseHoldsAtMostMaxCerts(t *testing.T) {
	s := certtest.New()
	der := bytes.Repeat(s.Leaf.Raw, MaxCerts)
	if b, err := Parse(der, ""); err != nil || len(b.Certs) != MaxCerts {
		t.Errorf("DER of %d certificates: %v", MaxCerts, err)
	}
	if _, err := Parse(append(der, s.Leaf.Raw...), ""); err == nil || !strings.Contains(err.Error(), "over 1000") {
		t.Errorf("DER of %d certificates: %v, want over 1000", MaxCerts+1, err)
	}
	pfx := func(n int) []byte {
		certs := []*x509.Certificate{s.Leaf}
		for range n - 1 {
			certs = append(certs, s.CA)
		}
		b, err := Write(&Bundle{Certs: certs, Keys: []crypto.PrivateKey{s.LeafKey}}, PFX, "pw", false)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if b, err := Parse(pfx(MaxCerts), "pw"); err != nil || len(b.Certs) != MaxCerts {
		t.Errorf("PKCS#12 of %d certificates: %v", MaxCerts, err)
	}
	if _, err := Parse(pfx(MaxCerts+1), "pw"); err == nil || !strings.Contains(err.Error(), "over 1000") {
		t.Errorf("PKCS#12 of %d certificates: %v, want over 1000", MaxCerts+1, err)
	}
}

// A DER file that holds a PKCS#8 key is read as that key.
func TestParseDERKey(t *testing.T) {
	der, err := x509.MarshalPKCS8PrivateKey(certtest.Key(3))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Parse(der, "")
	if err != nil || b.Format != DER || len(b.Certs) != 0 || len(b.Keys) != 1 || !certtest.Key(3).Equal(b.Keys[0]) {
		t.Errorf("a DER key: %v %+v", err, b)
	}
}

// A block that cannot be read is named by its place among the blocks of its
// kind, counting from 1.
func TestParseNamesTheBadBlock(t *testing.T) {
	s := certtest.New()
	badCert := []byte("-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n")
	badKey := []byte("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n")
	for in, want := range map[string]string{
		string(badCert): "certificate 1: ",
		string(append(certtest.CertPEM(s.Leaf), badCert...)): "certificate 2: ",
		string(badKey): "private key 1: ",
		string(append(certtest.KeyPEM(s.LeafKey), badKey...)): "private key 2: ",
	} {
		if _, err := Parse([]byte(in), ""); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("got %v, want it to start with %q", err, want)
		}
	}
}

// A certificate that names its host only in the common name fails --host
// (RFC 6125 reads the subject alternative names only); the detail says the
// certificate has none, so the failure is not a puzzle.
func TestRunHostOnlyInTheCommonName(t *testing.T) {
	s := certtest.New()
	leaf := *s.Leaf
	leaf.DNSNames = nil
	leaf.Subject.CommonName = "cn.example.test"
	for _, c := range Run(&Bundle{Certs: []*x509.Certificate{&leaf}}, CheckOptions{Now: now, Host: "cn.example.test"}) {
		if c.Name != "host" {
			continue
		}
		if c.OK || !strings.Contains(c.Detail, "no subject alternative name") || !strings.Contains(c.Detail, "common name") {
			t.Errorf("host check %+v; want a failure that names the missing subject alternative names and the common name", c)
		}
		return
	}
	t.Error("no host check")
}

package cli

import (
	"crypto/mldsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/certx/certtest"
)

// mldsaFile is a PEM file with an ML-DSA-44 certificate and its key, made
// from a fixed seed.
func mldsaFile(t *testing.T, extra []byte) string {
	t.Helper()
	k, err := mldsa.NewPrivateKey(mldsa.MLDSA44(), make([]byte, mldsa.PrivateKeySize))
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "pq.example.test"},
		NotBefore: certtest.NotBefore, NotAfter: certtest.NotAfter}
	der, err := x509.CreateCertificate(nil, tmpl, tmpl, k.Public(), k)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	b := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	b = append(b, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})...)
	return writeNamed(t, "pq.pem", append(b, extra...))
}

// A key whose kind has no size is named without one; the keys follow the
// certificates after one blank line and are counted from 1.
func TestCertificateShowKeysText(t *testing.T) {
	fixClock(t, "2027-01-01T00:00:00Z")
	f := mldsaFile(t, certtest.KeyPEM(certtest.Key(5)))
	code, s := runText(t, []string{"security", "certificate", "show", f})
	if code != 0 || !strings.Contains(s, "  key        ML-DSA\n") {
		t.Errorf("exit %d, want the key named ML-DSA without a size:\n%s", code, s)
	}
	tail := "valid      2026-01-01T00:00:00Z to 2100-01-01T00:00:00Z"
	if !strings.Contains(s, tail) || !strings.HasSuffix(s, "\n\nprivate key 1  ML-DSA\nprivate key 2  Ed25519 256\n") || strings.Contains(s, "\n\n\n") {
		t.Errorf("the keys:\n%q", s)
	}
	keyOnly := writeNamed(t, "only.key", certtest.KeyPEM(certtest.Key(5)))
	if code, s := runText(t, []string{"security", "certificate", "show", keyOnly}); code != 0 || s != "private key 1  Ed25519 256\n" {
		t.Errorf("a file of one key: exit %d, %q", code, s)
	}
}

// The certificate may come from stdin when nothing else does; the password
// or the key may come from stdin when the certificate is a file. Two of
// them from stdin is USAGE.
func TestCertificateOneInputFromStdin(t *testing.T) {
	fixClock(t, "2027-01-01T00:00:00Z")
	s := certtest.New()
	leaf, _, key, _ := certFiles(t)
	if code, env := runIn(t, string(certtest.CertPEM(s.Leaf)), []string{"security", "certificate", "show"}); code != 0 || dataOf(env)["format"] != "pem" {
		t.Errorf("show from stdin: exit %d, %v", code, env)
	}
	if code, env := runIn(t, "unused\n", []string{"security", "certificate", "show", leaf, "--password-file", "-"}); code != 0 {
		t.Errorf("show FILE with the password from stdin: exit %d, %v", code, env)
	}
	if code, env := runIn(t, string(certtest.CertPEM(s.Leaf)), []string{"security", "certificate", "check"}); code != 0 || dataOf(env)["ok"] != true {
		t.Errorf("check from stdin: exit %d, %v", code, env)
	}
	code, env := runIn(t, string(certtest.KeyPEM(s.LeafKey)), []string{"security", "certificate", "check", leaf, "--private-key", "-"})
	if checks, _ := dataOf(env)["checks"].([]any); code != 0 || len(checks) != 2 {
		t.Errorf("check FILE with the key from stdin: exit %d, %v", code, env)
	}
	for _, args := range [][]string{
		{"security", "certificate", "show", "-", "--password-file", "-"},
		{"security", "certificate", "check", "--private-key", "-"},
		{"security", "certificate", "check", "-", "--private-key", "-"},
		{"security", "certificate", "check", leaf, "--private-key", "-", "--password-file", "-"},
		{"security", "certificate", "check", key, "--private-key", "-", "--password-file", "-"},
	} {
		wantCode(t, args, "USAGE")
	}
}

// --days takes 0 to 3650.
func TestCertificateCheckDaysRange(t *testing.T) {
	fixClock(t, "2027-01-01T00:00:00Z")
	leaf, _, _, _ := certFiles(t)
	if code, env := runFailure(t, []string{"security", "certificate", "check", leaf, "--days", "3650", "-o", "json"}); code != 0 {
		t.Errorf("--days 3650: exit %d, %v", code, env)
	}
	wantCode(t, []string{"security", "certificate", "check", leaf, "--days", "3651"}, "USAGE")
}

// An input without a key: no key in the output, no note about one, and the
// file is not given the mode of a key file.
func TestCertificateConvertWithoutKey(t *testing.T) {
	leaf, _, _, _ := certFiles(t)
	pwFile := writeText(t, "pw.txt", "pfx-pass\n")
	pfx := filepath.Join(t.TempDir(), "trust.pfx")
	code, env := runFailure(t, []string{"security", "certificate", "convert", leaf, "--to", pfx, "--password-file", pwFile, "-o", "json"})
	if d := dataOf(env); code != 0 || d["key_included"] != false || d["note"] != nil {
		t.Errorf("to PKCS#12: exit %d, %v", code, env)
	}
	if fi, err := os.Stat(pfx); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() == keyFileMode {
		t.Errorf("a PKCS#12 file without a key: %v, mode %v", err, fi)
	}
	for _, extra := range [][]string{nil, {"--include-key"}} {
		args := append([]string{"security", "certificate", "convert", leaf, "--format", "pem", "-o", "json"}, extra...)
		code, env := runFailure(t, args)
		if d := dataOf(env); code != 0 || d["key_included"] != false || d["note"] != nil {
			t.Errorf("%v: exit %d, %v", extra, code, env)
		}
	}
}

// --format names the format when the --to name has no known extension.
func TestCertificateConvertFormatForAnyName(t *testing.T) {
	leaf, _, _, _ := certFiles(t)
	to := filepath.Join(t.TempDir(), "cert.txt")
	if code, env := runFailure(t, []string{"security", "certificate", "convert", leaf, "--to", to, "--format", "pem", "-o", "json"}); code != 0 {
		t.Fatalf("exit %d, %v", code, env)
	}
	if got, want := must(os.ReadFile(to)), must(os.ReadFile(leaf)); string(got) != string(want) {
		t.Errorf("wrote %q", got)
	}
	wantCode(t, []string{"security", "certificate", "convert", leaf, "--to", filepath.Join(t.TempDir(), "cert.txt")}, "USAGE")
}

// In text, a PEM result is printed as it is, so it can be piped; a written
// file is named.
func TestCertificateConvertText(t *testing.T) {
	leaf, _, _, _ := certFiles(t)
	if code, s := runText(t, []string{"security", "certificate", "convert", leaf, "--format", "pem"}); code != 0 || s != string(must(os.ReadFile(leaf))) {
		t.Errorf("exit %d, %q", code, s)
	}
	to := filepath.Join(t.TempDir(), "a.der")
	if code, s := runText(t, []string{"security", "certificate", "convert", leaf, "--to", to}); code != 0 || !strings.Contains(s, "a.der") || strings.Contains(s, "BEGIN") {
		t.Errorf("to a file: exit %d, %q", code, s)
	}
}

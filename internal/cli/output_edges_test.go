package cli

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/hashx"
	"github.com/sgnd/toolips/internal/out"
)

// Exact numbers and empty cases in the text of command output.

func TestSizesNoteGivesTheExactShare(t *testing.T) {
	dir := t.TempDir()
	in, to := filepath.Join(dir, "in.pdf"), filepath.Join(dir, "out.pdf")
	if err := os.WriteFile(in, make([]byte, 200), 0o600); err != nil {
		t.Fatal(err)
	}
	for size, want := range map[int]string{
		150: "200 bytes to 150 bytes (75%)",
		200: "200 bytes to 200 bytes (100%)",
		201: "200 bytes to 201 bytes (100%), larger than the input",
		270: "200 bytes to 270 bytes (135%), larger than the input",
	} {
		if err := os.WriteFile(to, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := sizesNote(in, to); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestNotOKNamesOnlyTheStatesThatOccur(t *testing.T) {
	got := notOK([]hashx.Result{{File: "a", Status: hashx.StatusMismatch}, {File: "b", Status: "ok"}})
	if got != "1 mismatch" {
		t.Errorf("got %q, want 1 mismatch", got)
	}
}

func TestImageCompareShowsTheShareInFull(t *testing.T) {
	d := imageCompareOut{SameSize: true, SizeA: "10x10", Pixels: 10000, DifferentPixels: 1234, DifferentPercent: 12.34, MaxDifference: 9}
	if text := d.Text(); !strings.Contains(text, "(12.34%)") {
		t.Errorf("the share is not shown in full:\n%s", text)
	}
}

// tlsErr is a certificate error for a certificate that names dns.
func tlsErr(dns ...string) *tls.CertificateVerificationError {
	var certs []*x509.Certificate
	if dns != nil {
		certs = []*x509.Certificate{{DNSNames: dns}}
	}
	return &tls.CertificateVerificationError{UnverifiedCertificates: certs, Err: errors.New("unknown authority")}
}

func TestUntrustedCertificateHintNamesTheHost(t *testing.T) {
	cmd := webPageCheck()
	for _, c := range []struct {
		name string
		err  error
		host string
	}{
		{"no certificate", tlsErr(), "HOST"},
		{"a certificate with no name", tlsErr([]string{}...), "HOST"},
		{"the certificate's first name", tlsErr("a.site.test", "b.site.test"), "a.site.test"},
		{"the host of the URL asked", &url.Error{Op: "Get", URL: "https://site.test:8443/x", Err: tlsErr("other.test")}, "site.test:8443"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := netErr(cmd, c.err, out.CodeHostUnreachable, "hint", "msg")
			if want := "tls check " + c.host + "`"; !strings.Contains(e.Hint, want) {
				t.Errorf("hint %q does not name %s", e.Hint, c.host)
			}
		})
	}
}

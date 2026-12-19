package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pdfx"
)

// lockedPDF is a PDF of five pages that needs a password to open.
func lockedPDF(t *testing.T) string {
	t.Helper()
	locked := filepath.Join(t.TempDir(), "locked.pdf")
	if err := pdfx.Protect(context.Background(), fivePages(t), locked, "s3cret-pass"); err != nil {
		t.Fatal(err)
	}
	return locked
}

// A PDF that needs a password is not an invalid PDF. Every command that reads
// PDFs says so with the password code and says how to unlock it.
func TestLockedPDFIsAPasswordError(t *testing.T) {
	locked := lockedPDF(t)
	o := filepath.Join(t.TempDir(), "o.pdf")
	other := fivePages(t)
	for _, args := range [][]string{
		{"document", "pdf", "page", "list", locked},
		{"document", "pdf", "page", "move", locked, "--pages", "1", "--after", "0", "--to", o},
		{"document", "pdf", "page", "extract", locked, "--pages", "1", "--to", o},
		{"document", "pdf", "page", "delete", locked, "--pages", "1", "--to", o},
		{"document", "pdf", "compress", locked, "--to", o},
		{"document", "pdf", "rotate", locked, "--to", o},
		{"document", "pdf", "merge", locked, other, "--to", o},
		{"document", "pdf", "split", locked, "--to-dir", filepath.Join(t.TempDir(), "s")},
		{"document", "pdf", "edit", locked, "--number", "--to", o},
		{"document", "pdf", "show", locked},
	} {
		code, env := runFailure(t, append(args, "-o", "json"))
		e := errOf(env)
		hint, _ := e["hint"].(string)
		if code != out.ExitUnreachable || e["code"] != "PDF_PASSWORD_WRONG" {
			t.Errorf("%v: exit %d, error %v; want PDF_PASSWORD_WRONG, exit 4", args[:4], code, e)
		}
		if !strings.Contains(hint, "`toolips document pdf decrypt ") {
			t.Errorf("%v: hint %q does not name the command that unlocks it", args[:4], hint)
		}
	}
}

func TestWrongPasswordForDecryptIsAPasswordError(t *testing.T) {
	locked := lockedPDF(t)
	pw := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(pw, []byte("not-the-password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, env := runFailure(t, []string{"document", "pdf", "decrypt", locked, "--password-file", pw, "--to", filepath.Join(t.TempDir(), "o.pdf"), "-o", "json"})
	e := errOf(env)
	if code != out.ExitUnreachable || e["code"] != "PDF_PASSWORD_WRONG" {
		t.Fatalf("exit %d, error %v; want PDF_PASSWORD_WRONG", code, e)
	}
	// The command takes a password, so the message is about the one given
	// and the hint is about the file it came from, not about unlocking.
	msg, _ := e["message"].(string)
	hint, _ := e["hint"].(string)
	if !strings.Contains(msg, "the password does not open the PDF") || !strings.Contains(hint, "check the password in the file") {
		t.Errorf("message %q, hint %q; want them to be about the password that was given", msg, hint)
	}
}

// A word "password" in some other error is not a password error.
func TestOtherErrorsAreNotPasswordErrors(t *testing.T) {
	notPDF := filepath.Join(t.TempDir(), "password.pdf")
	if err := os.WriteFile(notPDF, []byte("this is a password list, not a PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	pw := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(pw, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, env := runFailure(t, []string{"document", "pdf", "decrypt", notPDF, "--password-file", pw, "--to", filepath.Join(t.TempDir(), "o.pdf"), "-o", "json"})
	if e := errOf(env); code != out.ExitInvalid || e["code"] != "PDF_INVALID" {
		t.Errorf("exit %d, error %v; want PDF_INVALID", code, e)
	}
}

// Where the output cannot be written is a failure of this machine, not of
// the PDF: WRITE_FAILED, exit 1, and the message names the place.
func TestWriteFailuresAreWriteFailed(t *testing.T) {
	src := fivePages(t)
	other := fivePages(t)
	folder := t.TempDir() // a folder is where --to cannot write a file, even with --overwrite
	file := filepath.Join(t.TempDir(), "plain-file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	under := filepath.Join(file, "out.pdf") // a folder cannot be made inside a file
	cases := []struct {
		name string
		args []string
	}{
		{"move onto a folder", []string{"page", "move", src, "--pages", "1", "--after", "0", "--to", folder, "--overwrite"}},
		{"move under a file", []string{"page", "move", src, "--pages", "1", "--after", "0", "--to", under}},
		{"extract onto a folder", []string{"page", "extract", src, "--pages", "1", "--to", folder, "--overwrite"}},
		{"compress onto a folder", []string{"compress", src, "--to", folder, "--overwrite"}},
		{"compress under a file", []string{"compress", src, "--to", under}},
		{"rotate onto a folder", []string{"rotate", src, "--to", folder, "--overwrite"}},
		{"merge onto a folder", []string{"merge", src, other, "--to", folder, "--overwrite"}},
		{"merge under a file", []string{"merge", src, other, "--to", under}},
		{"edit onto a folder", []string{"edit", src, "--number", "--to", folder, "--overwrite"}},
	}
	for _, c := range cases {
		code, env := runFailure(t, append(append([]string{"document", "pdf"}, c.args...), "-o", "json"))
		e := errOf(env)
		if code != out.ExitFailed || e["code"] != "WRITE_FAILED" {
			t.Errorf("%s: exit %d, error %v; want WRITE_FAILED, exit 1", c.name, code, e)
		}
	}
}

// An input that exists but cannot be read is READ_FAILED, not an invalid PDF.
func TestUnreadableInputIsReadFailed(t *testing.T) {
	dir := t.TempDir() // a folder where a PDF is expected: it opens, and cannot be read
	code, env := runFailure(t, []string{"document", "pdf", "page", "list", dir, "-o", "json"})
	if e := errOf(env); code != out.ExitFailed || e["code"] != "READ_FAILED" {
		t.Errorf("exit %d, error %v; want READ_FAILED, exit 1", code, e)
	}
}

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/out"
)

// Every command that writes a changed copy of a PDF keeps one rule for a
// signed input, the rule of page move: an agent is stopped with
// CONFIRM_REQUIRED and nothing is written; --yes writes the copy and the
// note says the signatures are no longer valid; a dry run names --yes.

// signedWriters are the commands under that rule, each with the arguments
// that write dst from src (formPages); dir is a folder
// for the files a command reads.
func signedWriters(t *testing.T, dir string) map[string]func(src, dst string) []string {
	t.Helper()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pw := write("pw.txt", "secret-words\n")
	bms := write("bm.json", `{"bookmarks": [{"title": "One", "page": 1}]}`)
	vals := write("values.json", `{"name": "Bea"}`)
	return map[string]func(src, dst string) []string{
		"merge":        func(s, d string) []string { return []string{"merge", s, s, "--to", d} },
		"split":        func(s, d string) []string { return []string{"split", s, "--to-dir", d} },
		"compress":     func(s, d string) []string { return []string{"compress", s, "--to", d} },
		"rotate":       func(s, d string) []string { return []string{"rotate", s, "--to", d} },
		"encrypt":      func(s, d string) []string { return []string{"encrypt", s, "--password-file", pw, "--to", d} },
		"edit":         func(s, d string) []string { return []string{"edit", s, "--watermark", "Copy", "--to", d} },
		"page extract": func(s, d string) []string { return []string{"page", "extract", s, "--pages", "1", "--to", d} },
		"page delete":  func(s, d string) []string { return []string{"page", "delete", s, "--pages", "1", "--to", d} },
		"page move": func(s, d string) []string {
			return []string{"page", "move", s, "--pages", "3", "--after", "0", "--to", d}
		},
		"resize":        func(s, d string) []string { return []string{"resize", s, "--paper", "A4", "--to", d} },
		"crop":          func(s, d string) []string { return []string{"crop", s, "--margin", "1", "--to", d} },
		"strip":         func(s, d string) []string { return []string{"strip", s, "--metadata", "--to", d} },
		"bookmark edit": func(s, d string) []string { return []string{"bookmark", "edit", s, "--from", bms, "--to", d} },
		"form edit":     func(s, d string) []string { return []string{"form", "edit", s, "--from", vals, "--to", d} },
	}
}

// formPages writes a PDF of three pages with a form of a text field
// "name" and a signature field, signed or not.
func formPages(t *testing.T, signed bool) string {
	t.Helper()
	sig := "<< /FT /Sig /T (Signature1) /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /P 3 0 R >>"
	flags := ""
	if signed {
		sig = "<< /FT /Sig /T (Signature1) /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /V 9 0 R /P 3 0 R >>"
		flags = " /SigFlags 3"
	}
	return pagesFromObjects(t, "form.pdf", []string{
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [6 0 R 7 0 R] /DA (/Helv 0 Tf 0 g) /DR << /Font << /Helv 8 0 R >> >>" + flags + " >> >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 10 10] /Annots [6 0 R 7 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 20 20] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 30 30] >>",
		sig,
		"<< /Type /Annot /Subtype /Widget /FT /Tx /T (name) /V (Ann) /Rect [0 0 5 5] /P 3 0 R /DA (/Helv 0 Tf 0 g) >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		"<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /adbe.pkcs7.detached /ByteRange [0 100 200 100] /Contents <00000000> /M (D:20260101000000Z) >>",
	})
}

func pdfArgs(args []string, more ...string) []string {
	return append(append([]string{"document", "pdf"}, args...), more...)
}

func TestSignedPDFWritersStop(t *testing.T) {
	for name, args := range signedWriters(t, t.TempDir()) {
		t.Run(name, func(t *testing.T) {
			src := formPages(t, true)
			dst := filepath.Join(t.TempDir(), "o.pdf")
			code, env := runFailure(t, pdfArgs(args(src, dst), "-o", "json"))
			e := errOf(env)
			if code != out.ExitRequired || e["code"] != "CONFIRM_REQUIRED" {
				t.Fatalf("exit %d, error %v; want CONFIRM_REQUIRED, exit 6", code, e)
			}
			if msg, _ := e["message"].(string); !strings.Contains(msg, "is signed") || !strings.Contains(msg, "invalid") {
				t.Errorf("message %q does not say the PDF is signed and its signatures become invalid", msg)
			}
			if hint, _ := e["hint"].(string); !strings.Contains(hint, "--yes") {
				t.Errorf("hint %q does not name --yes", hint)
			}
			if _, err := os.Stat(dst); err == nil {
				t.Error("wrote a file although the PDF is signed")
			}

			code, env = runFailure(t, pdfArgs(args(src, dst), "--dry-run", "-o", "json"))
			meta, _ := env["meta"].(map[string]any)
			if need, _ := meta["would_need"].([]any); code != 0 || len(need) != 1 || need[0] != "--yes" {
				t.Errorf("dry run: exit %d, meta.would_need %v; want 0 and [--yes]", code, meta["would_need"])
			}
			if note, _ := dataOf(env)["note"].(string); !strings.Contains(note, "would be no longer valid") {
				t.Errorf("dry run note %q, want it to say the signatures would be no longer valid", note)
			}

			code, env = runFailure(t, pdfArgs(args(src, dst), "--yes", "-o", "json"))
			if code != 0 {
				t.Fatalf("--yes: exit %d, envelope %v", code, env)
			}
			if note, _ := dataOf(env)["note"].(string); !strings.Contains(note, "its signatures are no longer valid") {
				t.Errorf("--yes note %q, want it to say the signatures are no longer valid", note)
			}
			if _, err := os.Stat(dst); err != nil {
				t.Errorf("--yes wrote nothing: %v", err)
			}
		})
	}
}

// An unsigned PDF, and a signature field nobody has signed, are not
// stopped, and the result has no note about signatures.
func TestUnsignedPDFWritersDoNotStop(t *testing.T) {
	for name, args := range signedWriters(t, t.TempDir()) {
		t.Run(name, func(t *testing.T) {
			src := formPages(t, false)
			dst := filepath.Join(t.TempDir(), "o.pdf")
			code, env := runFailure(t, pdfArgs(args(src, dst), "-o", "json"))
			if code != 0 {
				t.Fatalf("exit %d, envelope %v", code, env)
			}
			if note, _ := dataOf(env)["note"].(string); strings.Contains(note, "signed") {
				t.Errorf("note %q names signatures of an unsigned PDF", note)
			}
		})
	}
}

// Every command under the rule says it in its help, in the same words.
func TestSignedPDFWritersHelp(t *testing.T) {
	for name, args := range signedWriters(t, t.TempDir()) {
		words := args("F", "D")
		path := []string{"document", "pdf"}
		for _, w := range words {
			if w == "F" {
				break
			}
			path = append(path, w)
		}
		leaf, _, err := newRoot().Find(path)
		if err != nil || !strings.Contains(leaf.Long, signedHelp) {
			t.Errorf("%s: the help does not hold the rule for a signed PDF", name)
		}
	}
}

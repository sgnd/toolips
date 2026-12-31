package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pdfx"
	"github.com/sgnd/toolips/internal/pdfx/pdftest"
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
// PDFs says so with the password code and says how to unlock it; pdf show
// shows what it can without it (TestPDFShowLocked).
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

// A PDF whose page tree root is a /Page with an empty /Kids made pdfcpu panic
// when `show` asked it for the page boxes. No command ends in a panic: each
// answers with its envelope, and `show` says the PDF cannot be read.
func TestAPDFThatPanicsThePDFLibraryIsInvalid(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "root-is-a-page.pdf")
	body := "%PDF-1.7\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n" +
		"2 0 obj\n<< /Type /Page /Kids [] /Count 0 >>\nendobj\n" +
		"trailer\n<< /Size 3 /Root 1 0 R >>\n%%EOF\n"
	if err := os.WriteFile(bad, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	pw := filepath.Join(dir, "pw")
	if err := os.WriteFile(pw, []byte("s3cret-pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	to := func(name string) string { return filepath.Join(dir, name+".pdf") }
	for _, args := range [][]string{
		{"show", bad},
		{"page", "list", bad},
		{"page", "move", bad, "--pages", "1", "--after", "0", "--to", to("move")},
		{"page", "extract", bad, "--pages", "1", "--to", to("extract")},
		{"page", "delete", bad, "--pages", "1", "--to", to("delete")},
		{"image", "extract", bad, "--to-dir", filepath.Join(dir, "images")},
		{"compress", bad, "--to", to("compress")},
		{"rotate", bad, "--to", to("rotate")},
		{"merge", bad, bad, "--to", to("merge")},
		{"split", bad, "--to-dir", filepath.Join(dir, "split")},
		{"edit", bad, "--number", "--to", to("edit")},
		{"encrypt", bad, "--password-file", pw, "--to", to("encrypt")},
		{"decrypt", bad, "--password-file", pw, "--to", to("decrypt")},
	} {
		code, env := runFailure(t, append(append([]string{"document", "pdf"}, args...), "-o", "json"))
		if code != 0 && errOf(env)["code"] == nil {
			t.Errorf("%v: exit %d with no error code: %v", args[:2], code, env)
		}
		if args[0] == "show" {
			e := errOf(env)
			if msg, _ := e["message"].(string); code != out.ExitInvalid || e["code"] != "PDF_INVALID" || !strings.Contains(msg, "cannot read") {
				t.Errorf("show: exit %d, error %v; want PDF_INVALID saying the PDF cannot be read", code, e)
			}
		}
	}
}

// A folder given where a PDF is expected is refused before the command does
// any work, by every command that reads a PDF, with a dry run too: reading
// one fails in a different way on each system (on Linux its size looks
// endless, which would read as a PDF that is too large), and a dry run reads
// nothing. The message names the folder. Where a command takes several PDFs,
// the folder is one failed input: its own result says so, whatever the other
// inputs are.
func TestAFolderAsAPDFIsRefusedBeforeAnyWork(t *testing.T) {
	folder := t.TempDir()
	good := fivePages(t)
	notPDF := filepath.Join(t.TempDir(), "bad.pdf")
	if err := os.WriteFile(notPDF, []byte("this is not a PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	pw := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(pw, []byte("s3cret-pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	o := filepath.Join(t.TempDir(), "o.pdf")
	od := filepath.Join(t.TempDir(), "outdir")
	cases := []struct {
		name string
		args []string
	}{
		{"page list", []string{"page", "list", folder}},
		{"page move", []string{"page", "move", folder, "--pages", "1", "--after", "0", "--to", o}},
		{"page extract", []string{"page", "extract", folder, "--pages", "1", "--to", o}},
		{"page delete", []string{"page", "delete", folder, "--pages", "1", "--to", o}},
		{"image extract", []string{"image", "extract", folder, "--to-dir", od}},
		{"compress", []string{"compress", folder, "--to", o}},
		{"rotate", []string{"rotate", folder, "--to", o}},
		{"merge", []string{"merge", good, folder, "--to", o}},
		{"split", []string{"split", folder, "--to-dir", od}},
		{"edit", []string{"edit", folder, "--number", "--to", o}},
		{"show", []string{"show", folder}},
		{"encrypt", []string{"encrypt", folder, "--password-file", pw, "--to", o}},
		{"decrypt", []string{"decrypt", folder, "--password-file", pw, "--to", o}},
		{"decrypt, the password file is missing", []string{"decrypt", folder, "--password-file", filepath.Join(t.TempDir(), "none"), "--to", o}},
	}
	for _, c := range cases {
		for _, dry := range []bool{false, true} {
			args := append([]string{"document", "pdf"}, c.args...)
			args = append(args, "-o", "json")
			if dry {
				args = append(args, "--dry-run")
			}
			code, env := runFailure(t, args)
			e := errOf(env)
			msg, _ := e["message"].(string)
			if code != out.ExitFailed || e["code"] != "READ_FAILED" || !strings.Contains(msg, folder) || !strings.Contains(msg, "folder") {
				t.Errorf("%s (dry run %t): exit %d, error %v; want READ_FAILED, exit 1, naming the folder", c.name, dry, code, e)
			}
		}
	}
	for _, dry := range []string{"--dry-run=false", "--dry-run"} {
		_, env := runFailure(t, []string{"document", "pdf", "show", notPDF, folder, dry, "-o", "json"})
		rs := resultsOf(t, env)
		e, _ := rs[1]["error"].(map[string]any)
		msg, _ := e["message"].(string)
		if len(rs) != 2 || e["code"] != "READ_FAILED" || !strings.Contains(msg, folder) || !strings.Contains(msg, "folder") {
			t.Errorf("show, another input is no PDF (%s): results %v; want the folder's own result READ_FAILED, naming it", dry, rs)
		}
	}
	for _, p := range []string{o, od} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s was written although an input is a folder", p)
		}
	}
}

// A file that exists and cannot be opened (no permission to read it) is
// READ_FAILED, and the message names the file and the cause.
func TestAnUnopenableInputIsReadFailed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes do not stop a read on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root can read a file whatever its mode")
	}
	good := fivePages(t)
	locked := filepath.Join(t.TempDir(), "no-access.pdf")
	data, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(locked, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o600) })
	if f, err := os.Open(locked); err == nil {
		_ = f.Close()
		t.Skip("this system lets the file be read with mode 000")
	}
	o := filepath.Join(t.TempDir(), "o.pdf")
	od := filepath.Join(t.TempDir(), "outdir")
	cases := []struct {
		name string
		args []string
	}{
		{"page list", []string{"page", "list", locked}},
		{"page move", []string{"page", "move", locked, "--pages", "1", "--after", "0", "--to", o}},
		{"page extract", []string{"page", "extract", locked, "--pages", "1", "--to", o}},
		{"page delete", []string{"page", "delete", locked, "--pages", "1", "--to", o}},
		{"image extract", []string{"image", "extract", locked, "--to-dir", od}},
		{"compress", []string{"compress", locked, "--to", o}},
		{"rotate", []string{"rotate", locked, "--to", o}},
		{"merge", []string{"merge", good, locked, "--to", o}},
		{"split", []string{"split", locked, "--to-dir", od}},
		{"edit", []string{"edit", locked, "--number", "--to", o}},
		{"show", []string{"show", locked}},
	}
	for _, c := range cases {
		code, env := runFailure(t, append(append([]string{"document", "pdf"}, c.args...), "-o", "json"))
		e := errOf(env)
		msg, _ := e["message"].(string)
		if code != out.ExitFailed || e["code"] != "READ_FAILED" || !strings.Contains(msg, locked) || !strings.Contains(msg, "permission denied") {
			t.Errorf("%s: exit %d, error %v; want READ_FAILED, exit 1, naming the file and the cause", c.name, code, e)
		}
	}
}

// A merge input that is not a PDF is named in the error.
func TestMergeNamesTheInputThatIsNotAPDF(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "fake.pdf")
	if err := os.WriteFile(fake, []byte("plain text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, env := runFailure(t, []string{"document", "pdf", "merge", fivePages(t), fake, "--to", filepath.Join(dir, "z.pdf"), "-o", "json"})
	e := errOf(env)
	if msg, _ := e["message"].(string); code != out.ExitInvalid || e["code"] != "PDF_INVALID" || msg != fake+" is not a PDF" {
		t.Errorf("exit %d, error %v", code, e)
	}
}

// Merge reads a quoted glob as its files in name order; an input it finds
// that way is never the output, and one file is too few.
func TestMergeReadsAGlob(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"b.pdf", "a.pdf"} {
		if err := os.WriteFile(filepath.Join(dir, n), pdftest.Plain(1), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	glob := filepath.Join(dir, "*.pdf")
	to := filepath.Join(t.TempDir(), "all.pdf")
	if code, env := runFailure(t, []string{"document", "pdf", "merge", glob, "--to", to, "-o", "json"}); code != 0 {
		t.Fatalf("exit %d, %v", code, env)
	}
	if n := pageCount(t, to); n != 2 {
		t.Errorf("%d pages, want 2", n)
	}
	code, env := runFailure(t, []string{"document", "pdf", "merge", glob, "--to", filepath.Join(dir, "a.pdf"), "--overwrite", "-o", "json"})
	if e := errOf(env); code != out.ExitInvalid || !strings.Contains(e["message"].(string), "is the input and the output") {
		t.Errorf("glob onto an input: exit %d, error %v", code, e)
	}
	code, env = runFailure(t, []string{"document", "pdf", "merge", filepath.Join(dir, "a*.pdf"), "--to", to, "-o", "json"})
	if e := errOf(env); code != out.ExitInvalid || e["message"] != "merge needs at least 2 PDFs, got 1" {
		t.Errorf("one file: exit %d, error %v", code, e)
	}
}

// A dry run onto an output that exists says it stops as the real run would.
func TestDryRunOntoAnOutputThatExists(t *testing.T) {
	to := filepath.Join(t.TempDir(), "out.pdf")
	if err := os.WriteFile(to, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, env := runFailure(t, []string{"document", "pdf", "merge", fivePages(t), fivePages(t), "--to", to, "--dry-run", "-o", "json"})
	if e := errOf(env); code != out.ExitExists || e["message"] != to+" already exists; a dry run stops here as the real run would" {
		t.Errorf("exit %d, error %v", code, e)
	}
}

// damagedPDFs are PDFs that end as a PDF should and cannot be read: one with
// nothing in it, and one whose page content lost its stream, as a file cut
// in the middle and closed again has.
func damagedPDFs(t *testing.T) []string {
	t.Helper()
	return []string{
		writeNamed(t, "empty.pdf", []byte("%PDF-1.7\n%%EOF\n")),
		writeNamed(t, "no-stream.pdf", pdftest.Assemble([]string{
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Contents 4 0 R >>",
			"<< /Length 5 >>",
		}, "")),
	}
}

// Every command says in plain words that a PDF is damaged and which one it
// is, never the words of the PDF library, and names no flag that was not
// given.
func TestADamagedPDFIsSaidToBeDamaged(t *testing.T) {
	good := fivePages(t)
	dir := t.TempDir()
	to := func(name string) string { return filepath.Join(dir, name+".pdf") }
	for _, bad := range damagedPDFs(t) {
		want := bad + " is damaged, or not built as a PDF must be, so Toolips cannot read it"
		for _, args := range [][]string{
			{"check", bad},
			{"show", bad},
			{"merge", good, bad, "--to", to("merge")},
			{"compress", bad, "--to", to("compress")},
			{"rotate", bad, "--to", to("rotate")},
			{"split", bad, "--to-dir", filepath.Join(dir, "split")},
			{"edit", bad, "--number", "--to", to("edit")},
			{"resize", bad, "--paper", "A4", "--to", to("resize")},
			{"strip", bad, "--to", to("strip")},
			{"page", "list", bad},
			{"page", "extract", bad, "--pages", "1", "--to", to("extract")},
			{"image", "list", bad},
			{"bookmark", "list", bad},
			{"attachment", "list", bad},
			{"form", "show", bad},
		} {
			code, env := runFailure(t, append(append([]string{"document", "pdf"}, args...), "-o", "json"))
			e := errOf(env)
			if code != out.ExitInvalid || e["code"] != "PDF_INVALID" || e["message"] != want {
				t.Errorf("%v: exit %d, error %v; want PDF_INVALID, %q", args[:2], code, e, want)
			}
			if hint, _ := e["hint"].(string); strings.Contains(hint, "--strict") {
				t.Errorf("%v: hint %q names --strict, which was not given", args[:2], hint)
			}
		}
	}
}

// With --strict the check keeps the library's words after the plain ones,
// and names --strict only for a file that passes without it.
func TestStrictCheckSaysWhichRuleIsBroken(t *testing.T) {
	unordered := writeNamed(t, "unordered.pdf", []byte(strings.Replace(string(pdftest.Sample()),
		"/Names [(../escape.txt) 15 0 R (note.txt) 13 0 R]", "/Names [(note.txt) 13 0 R (../escape.txt) 15 0 R]", 1)))
	if code, env := runFailure(t, []string{"document", "pdf", "check", unordered, "-o", "json"}); code != 0 {
		t.Fatalf("without --strict: exit %d, %v", code, errOf(env))
	}
	code, env := runFailure(t, []string{"document", "pdf", "check", unordered, "--strict", "-o", "json"})
	e := errOf(env)
	msg, _ := e["message"].(string)
	hint, _ := e["hint"].(string)
	if code != out.ExitInvalid || e["code"] != "PDF_INVALID" || !strings.HasPrefix(msg, unordered+" does not follow the PDF specification: ") ||
		!strings.Contains(msg, "lexical order") || !strings.Contains(hint, "without --strict") {
		t.Errorf("exit %d, error %v", code, e)
	}
	bad := damagedPDFs(t)[1]
	code, env = runFailure(t, []string{"document", "pdf", "check", bad, "--strict", "-o", "json"})
	e = errOf(env)
	msg, _ = e["message"].(string)
	hint, _ = e["hint"].(string)
	if code != out.ExitInvalid || !strings.HasPrefix(msg, bad+" is damaged") || !strings.HasSuffix(msg, ")") || strings.Contains(hint, "--strict") {
		t.Errorf("damaged: exit %d, error %v", code, e)
	}
}

// An empty file, as a failed download leaves, is said to be empty.
func TestAnEmptyFileIsNotAPDF(t *testing.T) {
	empty := writeNamed(t, "empty.pdf", nil)
	code, env := runFailure(t, []string{"document", "pdf", "show", empty, "-o", "json"})
	if e := errOf(env); code != out.ExitInvalid || e["code"] != "PDF_INVALID" || e["message"] != empty+" is empty, not a PDF" {
		t.Errorf("exit %d, error %v", code, e)
	}
}

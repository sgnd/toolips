package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pdfx"
)

// A usage mistake points to the help of the command that was run, not to
// the list of every command.
func TestUsageHintNamesTheCommandsHelp(t *testing.T) {
	dir := t.TempDir()
	png := filepath.Join(dir, "a.png")
	writePNG(t, png, 8, 8)
	cases := []struct {
		args []string
		help string
	}{
		{[]string{"image", "resize", png}, "`toolips image resize --help`"},
		{[]string{"document", "pdf", "page", "move", png, "--after", "0"}, "`toolips document pdf page move --help`"},
		{[]string{"image", "rotate", png, "--bogus"}, "`toolips image rotate --help`"},
	}
	for _, c := range cases {
		code, env := runFailure(t, append(c.args, "-o", "json"))
		e := errOf(env)
		hint, _ := e["hint"].(string)
		if code != out.ExitInvalid || e["code"] != "USAGE" || !strings.Contains(hint, c.help) || strings.Contains(hint, "toolips list") {
			t.Errorf("%v: exit %d, hint %q; want USAGE pointing to %s", c.args, code, hint, c.help)
		}
	}
}

// --to - and --to-dir - would make a file or folder named "-". Standard
// output carries the result, so "-" is refused with USAGE before any work,
// by every command that writes.
func TestDashAsAnOutputIsUsage(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	png := filepath.Join(dir, "a.png")
	writePNG(t, png, 8, 8)
	pdf := filepath.Join(dir, "a.pdf")
	pdfOf(t, pdf, 20, 20)
	cases := [][]string{
		{"image", "resize", png, "--width", "4", "--to", "-"},
		{"image", "resize", png, "--width", "4", "--to-dir", "-"},
		{"image", "merge", png, "--to", "-"},
		{"image", "qr", "create", "hi", "--to", "-"},
		{"document", "pdf", "compress", pdf, "--to", "-"},
		{"document", "pdf", "page", "extract", pdf, "--pages", "1", "--to=-"},
		{"document", "pdf", "split", pdf, "--to-dir", "-"},
	}
	for _, c := range cases {
		code, env := runFailure(t, append(c, "-o", "json"))
		if e := errOf(env); code != out.ExitInvalid || e["code"] != "USAGE" {
			t.Errorf("%v: exit %d, error %v; want USAGE", c, code, e)
		}
		if _, err := os.Stat(filepath.Join(dir, "-")); err == nil {
			t.Fatalf("%v wrote a file named -", c)
		}
	}
}

// A page range has one dash: 2-3-4 is not read as 2-3.
func TestPagesWithTwoDashesAreUsage(t *testing.T) {
	dir := t.TempDir()
	pdf := fivePages(t)
	o := filepath.Join(dir, "o.pdf")
	for _, c := range [][]string{
		{"page", "extract", pdf, "--pages", "2-3-4", "--to", o},
		{"page", "delete", pdf, "--pages", "2-3-4", "--to", o},
		{"page", "list", pdf, "--pages", "2-3-4"},
		{"page", "move", pdf, "--pages", "2-3-4", "--after", "0", "--to", o},
		{"rotate", pdf, "--pages", "2-3-4", "--to", o},
		{"edit", pdf, "--number", "--pages", "2-3-4", "--to", o},
		{"page", "extract", pdf, "--pages", "1,even3", "--to", o},
	} {
		code, env := runFailure(t, append(append([]string{"document", "pdf"}, c...), "-o", "json"))
		if e := errOf(env); code != out.ExitInvalid || e["code"] != "USAGE" {
			t.Errorf("%v: exit %d, error %v; want USAGE", c, code, e)
		}
	}
	if _, err := os.Stat(o); err == nil {
		t.Error("a selection with two dashes wrote a file")
	}
	// The forms the help names still work.
	for _, sel := range []string{"1-3,5", "even", "odd", "l", "2-", "-2", "1-,!2", "l-1"} {
		if code := runCaptured(t, []string{"document", "pdf", "page", "list", pdf, "--pages", sel, "-o", "json"}); code != 0 {
			t.Errorf("--pages %s: exit %d", sel, code)
		}
	}
}

// page extract and page delete read PDFs up to the page limit, as page list
// and page move do.
func TestPDFPageExtractAndDeleteStopAtThePageLimit(t *testing.T) {
	old := pdfx.Limits
	pdfx.Limits.Pages = 4
	defer func() { pdfx.Limits = old }()
	for _, verb := range []string{"extract", "delete"} {
		o := filepath.Join(t.TempDir(), "o.pdf")
		code, env := runFailure(t, []string{"document", "pdf", "page", verb, fivePages(t), "--pages", "1", "--to", o, "-o", "json"})
		if e := errOf(env); code != out.ExitInvalid || e["code"] != "PDF_TOO_LARGE" {
			t.Errorf("%s: exit %d, error %v; want PDF_TOO_LARGE", verb, code, e)
		}
		if _, err := os.Stat(o); err == nil {
			t.Errorf("%s wrote %s above the page limit", verb, o)
		}
	}
}

// toolips reads no environment variable for its output format: -o is the
// one way. A TOOLIPS_OUTPUT left in the environment changes neither a
// failure before the flags are read nor a success.
func TestOutputFormatIgnoresTheEnvironment(t *testing.T) {
	t.Setenv("TOOLIPS_OUTPUT", "text")
	if code, env := runFailure(t, []string{"no-such-command"}); code == 0 || env["ok"] != false {
		t.Errorf("unknown command: exit %d, envelope %v; want a JSON failure", code, env)
	}
	if code, env := runFailure(t, []string{"version"}); code != 0 || env["ok"] != true {
		t.Errorf("version: exit %d, envelope %v; want a JSON success", code, env)
	}
}

// A wrong number of arguments says how many the command takes, and the hint
// shows its usage line.
func TestArgumentCountNamesTheUsage(t *testing.T) {
	code, env := runFailure(t, []string{"document", "pdf", "show", "-o", "json"})
	e := errOf(env)
	if code != out.ExitInvalid || e["message"] != "toolips document pdf show needs at least 1 argument, got 0" ||
		!strings.HasPrefix(e["hint"].(string), "usage: toolips document pdf show FILE [FILE...];") {
		t.Errorf("exit %d, error %v", code, e)
	}
	code, env = runFailure(t, []string{"version", "x", "-o", "json"})
	if e := errOf(env); code != out.ExitInvalid || e["code"] != "USAGE" {
		t.Errorf("version x: exit %d, error %v", code, e)
	}
}

// --version and -v print what `toolips version` prints.
func TestVersionFlag(t *testing.T) {
	for _, flag := range []string{"--version", "-v"} {
		var b strings.Builder
		root := newRoot()
		root.SetOut(&b)
		root.SetArgs([]string{flag})
		if _, err := root.ExecuteC(); err != nil || !strings.HasPrefix(b.String(), "toolips "+Version+" (go") {
			t.Errorf("%s: %q, %v", flag, b.String(), err)
		}
	}
}

// A close spelling of a command is offered in text as it is in JSON
// (error.suggestion).
func TestUnknownCommandSuggestsInText(t *testing.T) {
	code, _, se := runTextErr(t, []string{"document", "pdf", "merg"})
	if code != 2 || !strings.Contains(se, `Did you mean "merge"?`) {
		t.Errorf("exit %d, stderr:\n%s", code, se)
	}
	code, env := runFailure(t, []string{"document", "pdf", "merg", "-o", "json"})
	if code != 2 || errOf(env)["suggestion"] != "merge" {
		t.Errorf("json: exit %d, error %v", code, errOf(env))
	}
}

// A "-" given to a command that does not read standard input is said not to
// be read, with the code and exit of a missing file, and the hint does not
// name the same command line again. A file named "-" is still a file.
func TestDashWhereStandardInputIsNotRead(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"document", "pdf", "show", "-"},
		{"document", "pdf", "compress", "-", "--to", "o.pdf"},
		{"document", "ebook", "read", "-"},
		{"image", "resize", "-", "--width", "4"},
		{"file", "hash", "-"},
		{"file", "show", "-"},
		{"file", "compare", "-", "-"},
		{"file", "move", "-", "b"},
		{"archive", "list", "-"},
	} {
		code, env := runFailure(t, append(args, "-o", "json"))
		e := errOf(env)
		msg, _ := e["message"].(string)
		hint, _ := e["hint"].(string)
		if code != out.ExitNotFound || e["code"] != "INPUT_NOT_FOUND" || !strings.Contains(msg, "- is not read as standard input here") {
			t.Errorf("%v: exit %d, error %v", args, code, e)
		}
		if !strings.Contains(hint, "./-") || !strings.HasSuffix(hint, " --help`") {
			t.Errorf("%v: hint %q; want ./- and the help of the command", args, hint)
		}
	}
	if err := os.WriteFile("-", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, env := runFailure(t, []string{"file", "hash", "./-", "-o", "json"}); code != 0 {
		t.Errorf("./-: exit %d, %v", code, errOf(env))
	}
}

package cli

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/enginex"
)

func TestOfficeCommandsNeedLibreOffice(t *testing.T) {
	noFFmpeg(t)
	dir := t.TempDir()
	for _, c := range [][]string{
		{"word", "a.docx", "a.pdf"}, {"sheet", "a.xlsx", "a.pdf"}, {"slide", "a.pptx", "a.pdf"}, {"pdf", "a.pdf", "a.docx"},
	} {
		in := filepath.Join(dir, c[1])
		if err := os.WriteFile(in, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(dir, "out", c[2])
		code, env := runFailure(t, []string{"document", c[0], "convert", in, "--to", to, "-o", "json"})
		hint, _ := env["error"].(map[string]any)["hint"].(string)
		if code != 3 || errCode(env) != "ENGINE_MISSING" || !strings.Contains(hint, "`toolips engine install libreoffice`") {
			t.Errorf("%s: exit %d, %v", c[0], code, env)
		}
		if _, err := os.Stat(to); err == nil {
			t.Errorf("%s: wrote %s without an engine", c[0], to)
		}
	}
}

func TestOfficeConvertUsageErrors(t *testing.T) {
	noFFmpeg(t)
	dir := t.TempDir()
	for _, args := range [][]string{
		{"word", "a.txt", "a.pdf"},   // not a document the command reads
		{"word", "a.docx", "a.xlsx"}, // a format word does not write
		{"sheet", "a.docx", "a.pdf"},
		{"slide", "a.pptx", "a.docx"},
		{"pdf", "a.pdf", "a.pdf"},
		{"pdf", "a.docx", "a.odt"},
	} {
		code, env := runFailure(t, []string{"document", args[0], "convert", filepath.Join(dir, args[1]), "--to", filepath.Join(dir, args[2]), "-o", "json"})
		if code != 2 || errCode(env) != "USAGE" {
			t.Errorf("%v: exit %d, %v", args, code, env)
		}
	}
}

// fakeSoffice puts on PATH a soffice that writes its arguments to the file
// $SOFFICE_LOG and an output file named like the input (its URL decoded)
// into --outdir. It
// fails when the input name holds "bad", and writes nothing for "empty".
func fakeSoffice(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake soffice is a shell script")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
PATH=/usr/bin:/bin
printf '%s\n' "$@" > "$SOFFICE_LOG"
for a; do case "$prev" in --outdir) out="$a";; --convert-to) ext="${a%%:*}";; esac; prev="$a"; last="$a"; done
case "$last" in *bad*) echo "Error: source file could not be loaded" >&2; exit 1;; *empty*) exit 0;; esac
name="${last##*/}"; name="$(printf '%s' "${name%.*}" | sed 's/%20/ /g; s/%23/#/g')"
echo "converted" > "$out/$name.$ext"
`
	if err := os.WriteFile(filepath.Join(dir, "soffice"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	log := filepath.Join(t.TempDir(), "args")
	t.Setenv("SOFFICE_LOG", log)
	return log
}

func TestOfficeConvertArgumentList(t *testing.T) {
	noFFmpeg(t)
	log := fakeSoffice(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "-r a#1.docx") // a dash, a space and a # stay one file
	if err := os.WriteFile(in, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(dir, "out", "report.pdf")
	t.Chdir(dir)
	code, env := runFailure(t, []string{"document", "word", "convert", "--to", to, "-o", "json", "--", "-r a#1.docx"})
	if code != 0 {
		t.Fatalf("exit %d, %v", code, env)
	}
	if b, _ := os.ReadFile(to); string(b) != "converted\n" {
		t.Fatalf("output holds %q", b)
	}
	if eng, _ := dataOf(env)["engine"].(map[string]any); eng["from"] != "path" || !strings.HasSuffix(eng["path"].(string), "soffice") {
		t.Errorf("engine %v", eng)
	}
	b, _ := os.ReadFile(log)
	got := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(got) != 14 || !strings.HasPrefix(got[0], "-env:UserInstallation=file:///") {
		t.Fatalf("soffice got %q", got)
	}
	want := []string{"--headless", "--invisible", "--norestore", "--nologo", "--nodefault", "--nolockcheck",
		"--nofirststartwizard", "--infilter=MS Word 2007 XML", "--convert-to", "pdf", "--outdir"}
	if strings.Join(got[1:12], "|") != strings.Join(want, "|") {
		t.Errorf("soffice got %q, want %q", got[1:12], want)
	}
	if u := got[13]; u != fileURL(in) || !strings.Contains(u, "%23") || !strings.HasPrefix(u, "file:///") {
		t.Errorf("input %q, want the file URL of %s", u, in)
	}
	// The profile is private to the run and gone afterwards.
	if filepath.Dir(got[12]) != filepath.Join(dir, "out") {
		t.Errorf("--outdir %q is not a private folder beside the output", got[12])
	}
	prof := profilePath(t, got[0])
	if _, err := os.Stat(prof); err == nil {
		t.Errorf("the profile %s is still there", prof)
	}
	// PDF to Word names the Word filter.
	pdf := filepath.Join(dir, "scan.pdf")
	_ = os.WriteFile(pdf, []byte("%PDF"), 0o600)
	if code, env := runFailure(t, []string{"document", "pdf", "convert", pdf, "--to", filepath.Join(dir, "scan.docx"), "-o", "json"}); code != 0 {
		t.Fatalf("pdf convert: exit %d, %v", code, env)
	}
	b, _ = os.ReadFile(log)
	if s := string(b); !strings.Contains(s, "--infilter=writer_pdf_import\n") || !strings.Contains(s, "\ndocx:MS Word 2007 XML\n") {
		t.Errorf("pdf convert got %q", s)
	}
}

func TestOfficeProfileTurnsMacrosAndLinksOff(t *testing.T) {
	arg, drop, err := newOfficeProfile()
	if err != nil {
		t.Fatal(err)
	}
	dir := profilePath(t, arg)
	b, err := os.ReadFile(filepath.Join(dir, "user", "registrymodifications.xcu"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"DisableMacrosExecution" oor:op="fuse"><value>true`, `"MacroSecurityLevel" oor:op="fuse"><value>3`,
		`"BlockUntrustedRefererLinks" oor:op="fuse"><value>true`, `Writer/Content/Update"><prop oor:name="Link" oor:op="fuse"><value>2`,
		`Calc/Content/Update"><prop oor:name="Link" oor:op="fuse"><value>1`} {
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("profile lacks %s", want)
		}
	}
	drop()
	if _, err := os.Stat(dir); err == nil {
		t.Error("drop left the profile")
	}
}

func TestOfficeConvertFailuresWriteNothing(t *testing.T) {
	noFFmpeg(t)
	fakeSoffice(t)
	dir := t.TempDir()
	for _, name := range []string{"bad.docx", "empty.docx"} {
		in := filepath.Join(dir, name)
		_ = os.WriteFile(in, []byte("x"), 0o600)
		to := filepath.Join(dir, name+".pdf")
		code, env := runFailure(t, []string{"document", "word", "convert", in, "--to", to, "-o", "json"})
		if code != 1 || errCode(env) != "COMMAND_FAILED" {
			t.Errorf("%s: exit %d, %v", name, code, env)
		}
		if _, err := os.Stat(to); err == nil {
			t.Errorf("%s: wrote %s", name, to)
		}
	}
}

// realSoffice is a LibreOffice on this machine (installed by Toolips or on
// PATH), or skips the test.
func realSoffice(t *testing.T) {
	t.Helper()
	e, err := enginex.Lookup("libreoffice")
	if err != nil {
		t.Skip(err)
	}
	p, _, err := enginex.Find(e)
	if err != nil || p == "" {
		t.Skip("no LibreOffice on this machine")
	}
	t.Setenv("PATH", filepath.Dir(p)+string(os.PathListSeparator)+os.Getenv("PATH"))
	old := enginex.Root
	t.Cleanup(func() { enginex.Root = old })
	empty := t.TempDir()
	enginex.Root = func() (string, error) { return empty, nil }
	if filepath.Base(p) != "soffice" {
		t.Skip("the LibreOffice found is not named soffice")
	}
}

func TestOfficeConvertWithRealLibreOffice(t *testing.T) {
	if testing.Short() {
		t.Skip("runs LibreOffice")
	}
	realSoffice(t)
	dir := t.TempDir()
	rtf := filepath.Join(dir, "-note.rtf")
	_ = os.WriteFile(rtf, []byte(`{\rtf1\ansi Hello from Toolips\par}`), 0o600)
	steps := [][]string{
		{"word", rtf, filepath.Join(dir, "note.docx")},
		{"word", filepath.Join(dir, "note.docx"), filepath.Join(dir, "note.pdf")},
		{"pdf", filepath.Join(dir, "note.pdf"), filepath.Join(dir, "back.odt")},
	}
	for _, s := range steps {
		if code, env := runFailure(t, []string{"document", s[0], "convert", s[1], "--to", s[2], "-o", "json"}); code != 0 {
			t.Fatalf("%v: exit %d, %v", s, code, env)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "note.pdf")); !bytes.HasPrefix(b, []byte("%PDF-")) {
		t.Errorf("note.pdf is not a PDF")
	}
	for _, f := range []string{"note.docx", "back.odt"} {
		if b, _ := os.ReadFile(filepath.Join(dir, f)); !bytes.HasPrefix(b, []byte("PK")) {
			t.Errorf("%s is not a zip document", f)
		}
	}
	// A text file renamed .docx is read with the Word filter only, and fails.
	fake := filepath.Join(dir, "fake.docx")
	_ = os.WriteFile(fake, []byte("<html><img src=\"http://127.0.0.1:9/x.png\"></html>"), 0o600)
	if code, env := runFailure(t, []string{"document", "word", "convert", fake, "--to", filepath.Join(dir, "fake.pdf"), "-o", "json"}); code != 1 || errCode(env) != "COMMAND_FAILED" {
		t.Errorf("renamed HTML: exit %d, %v", code, env)
	}
}

// profilePath is the folder of soffice's -env:UserInstallation argument;
// on Windows the URL path /C:/x is the folder C:\x.
func profilePath(t *testing.T, arg string) string {
	t.Helper()
	u, err := url.Parse(strings.TrimPrefix(arg, "-env:UserInstallation="))
	if err != nil || u.Scheme != "file" {
		t.Fatalf("profile argument %q: %v", arg, err)
	}
	p := u.Path
	if len(p) > 2 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.FromSlash(p)
}

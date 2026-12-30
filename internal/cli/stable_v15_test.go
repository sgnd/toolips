//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The commands that became stable in v1.5.0 keep the names and JSON types of
// their data fields until v2.0.0 (README, section "Stability"), as
// TestStableDataFieldsV14 pins those of v1.4.0, against
// testdata/stable/data-fields-v1.5.0.txt. The engine commands run fake
// engines (shell scripts in the place of ffmpeg and soffice, an engine
// served by a local HTTPS server), so no real engine is needed: the fields
// are those the command writes from what the engine printed.
func TestStableDataFieldsV15(t *testing.T) {
	asCaller(t, true)
	tempConfig(t)
	noFFmpeg(t)
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	var got []string
	pin := func(args ...string) {
		t.Helper()
		name := commandName(args)
		code, env := runFailure(t, append(args, "-o", "json"))
		data, ok := env["data"].(map[string]any)
		if code != 0 || !ok {
			t.Errorf("%s: exit %d, error %v", name, code, env["error"])
			return
		}
		fields := map[string]string{}
		walkFields("", data, fields)
		var lines []string
		for k, v := range fields {
			lines = append(lines, name+"\t"+k+" "+v)
		}
		sort.Strings(lines)
		got = append(got, lines...)
	}

	// ffmpeg: a script that writes its arguments into the output file.
	mov := writeText(t, "talk.mov", "x")
	fakeFFmpeg(t)
	pin("video", "convert", mov, "--to", at("v.mp4"))
	pin("video", "compress", mov, "--to", at("c.mp4"))
	pin("video", "trim", mov, "--start", "1", "--to", at("t.mp4"))
	pin("video", "extract", mov, "--to", at("e.mp3"))
	pin("audio", "convert", mov, "--to", at("a.mp3"))
	pin("audio", "compress", mov, "--to", at("ac.mp3"))
	pin("audio", "trim", mov, "--start", "1", "--to", at("at.mp3"))
	// video show reads the report ffmpeg prints for its input.
	report := writeText(t, "report", ffmpegReport)
	scriptFFmpeg(t, "/bin/cat '"+report+"' >&2\nexit 1\n")
	pin("video", "show", mov)
	scriptFFmpeg(t, "echo 'ffmpeg version 9.1 Copyright'\n")
	pin("engine", "test", "ffmpeg")

	// LibreOffice: a script that writes the converted file.
	fakeSoffice(t)
	pin("document", "word", "convert", writeText(t, "a.docx", "x"), "--to", at("w.pdf"))
	pin("document", "sheet", "convert", writeText(t, "a.xlsx", "x"), "--to", at("s.pdf"))
	pin("document", "slide", "convert", writeText(t, "a.pptx", "x"), "--to", at("p.pdf"))
	pin("document", "pdf", "convert", writeText(t, "a.pdf", "x"), "--to", at("d.docx"))

	// Archives.
	src := at("docs")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "a.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	zip := at("docs.zip")
	pin("archive", "create", src, "--to", zip)
	pin("archive", "list", zip)
	pin("archive", "check", zip)
	pin("archive", "extract", zip, "--to-dir", at("out"))
	pin("archive", "convert", zip, "--to", at("docs.tar.gz"))

	// status lists a run that is still going.
	longRunSetup(t)
	startTimedOut(t, at("long.mp3"))
	pin("status")

	// An engine served by a local HTTPS server, pinned by size and SHA-256;
	// it replaces the list of engines, so it comes last.
	fakeEngine(t)
	pin("engine", "install", "tool", "--yes")
	pin("engine", "list")
	pin("engine", "uninstall", "tool")

	text := strings.Join(got, "\n") + "\n"
	p := filepath.Join("testdata", "stable", "data-fields-v1.5.0.txt")
	if os.Getenv("TOOLIPS_GOLDEN") == "update" {
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if text != string(want) {
		a, b := lineSet(text), lineSet(string(want))
		for l := range a {
			if !b[l] {
				t.Errorf("new or changed field: %s", l)
			}
		}
		for l := range b {
			if !a[l] {
				t.Errorf("missing field: %s", l)
			}
		}
	}
}

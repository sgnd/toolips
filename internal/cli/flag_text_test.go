package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// flagUsage is the text of --name in the command at path ("document pdf page
// move"), as `toolips schema` shows it.
func flagUsage(t *testing.T, path, name string) string {
	t.Helper()
	cmd, ok := leaves(t)[path]
	if !ok {
		t.Fatalf("no command %q", path)
	}
	f := cmd.Flags().Lookup(name)
	if f == nil {
		t.Fatalf("%s has no --%s", path, name)
	}
	return f.Usage
}

// Every command that takes --pages says what an empty one does: stop with a
// usage error, or take every page. The shared text of the flag does not
// claim either one for all commands.
func TestPagesFlagTextIsTrueForEveryCommand(t *testing.T) {
	required := []string{"document pdf page move", "document pdf page extract", "document pdf page delete"}
	every := []string{"document pdf page list", "document pdf rotate", "document pdf edit"}
	for _, path := range slices.Concat(required, every) {
		usage := flagUsage(t, path, "pages")
		if strings.Contains(usage, "empty means all") {
			t.Errorf("%s: --pages says %q, which is not true for every command", path, usage)
		}
		if slices.Contains(required, path) && !strings.HasSuffix(usage, "; required") {
			t.Errorf("%s: --pages says %q, want it to say it is required", path, usage)
		}
		if slices.Contains(every, path) && !strings.Contains(usage, "; without it every page") {
			t.Errorf("%s: --pages says %q, want it to say what no --pages does", path, usage)
		}
	}
	// The texts are true: the three that say required stop without it.
	src := fivePages(t)
	for _, path := range required {
		args := append(strings.Fields(path), src, "--to", filepath.Join(t.TempDir(), "o.pdf"), "-o", "json")
		if path == "document pdf page move" {
			args = append(args, "--after", "0")
		}
		code, env := runFailure(t, args)
		if e := errOf(env); code != 2 || e["code"] != "USAGE" {
			t.Errorf("%s without --pages: exit %d, error %v; want USAGE", path, code, e)
		}
	}
}

func TestAfterFlagTextSaysItIsRequired(t *testing.T) {
	usage := flagUsage(t, "document pdf page move", "after")
	if !strings.HasSuffix(usage, "; required") {
		t.Errorf("--after says %q, want it to say it is required: its default of 0 in the schema is not a choice", usage)
	}
	// And it is: without it the command stops, though 0 is a place.
	code, env := runFailure(t, []string{"document", "pdf", "page", "move", fivePages(t), "--pages", "1", "--to", filepath.Join(t.TempDir(), "o.pdf"), "-o", "json"})
	if e := errOf(env); code != 2 || e["code"] != "USAGE" {
		t.Errorf("no --after: exit %d, error %v; want USAGE", code, e)
	}
}

// Without --pages, rotate turns every page, as its flag text says.
func TestRotateWithoutPagesTurnsEveryPage(t *testing.T) {
	src := fivePages(t)
	dst := filepath.Join(t.TempDir(), "turned.pdf")
	if code := runCaptured(t, []string{"document", "pdf", "rotate", src, "--degrees", "90", "--to", dst}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	_, env := runFailure(t, []string{"document", "pdf", "page", "list", dst, "-o", "json"})
	pages, _ := dataOf(env)["pages"].([]any)
	if len(pages) != 5 {
		t.Fatalf("%d pages listed", len(pages))
	}
	for i, p := range pages {
		if m, _ := p.(map[string]any); m["rotation_degrees"] != float64(90) {
			t.Errorf("page %d: %v, want rotation 90", i+1, m)
		}
	}
}

// A --pages list with commas reaches pdfcpu item by item: "1-2,l" turns
// pages 1, 2 and the last, not "invalid syntax" from a list it could not read.
func TestPagesListWithCommas(t *testing.T) {
	src := fivePages(t)
	for sel, want := range map[string][]float64{
		"1-2,l": {90, 90, 0, 0, 90},
		"1,3":   {90, 0, 90, 0, 0},
	} {
		dst := filepath.Join(t.TempDir(), "turned.pdf")
		if code, env := runFailure(t, []string{"document", "pdf", "rotate", src, "--degrees", "90", "--pages", sel, "--to", dst, "-o", "json"}); code != 0 {
			t.Errorf("--pages %s: exit %d, error %v", sel, code, errOf(env))
			continue
		}
		_, env := runFailure(t, []string{"document", "pdf", "page", "list", dst, "-o", "json"})
		pages, _ := dataOf(env)["pages"].([]any)
		if len(pages) != len(want) {
			t.Errorf("--pages %s: %d pages listed, want %d", sel, len(pages), len(want))
			continue
		}
		for i, p := range pages {
			if m, _ := p.(map[string]any); m["rotation_degrees"] != want[i] {
				t.Errorf("--pages %s, page %d: %v, want rotation %v", sel, i+1, m["rotation_degrees"], want[i])
			}
		}
	}
}

// A --pages command with no input file is a usage error, in JSON and in
// text. Every --pages command takes exactly one input, and cobra checks the
// count before the shared flag check runs, so the range check never sees
// an empty argument list.
func TestPagesWithoutAnInputIsUsage(t *testing.T) {
	args := []string{"document", "pdf", "rotate", "--pages", "1", "--degrees", "90"}
	code, env := runFailure(t, append(args, "-o", "json"))
	if e := errOf(env); code != 2 || e["code"] != "USAGE" {
		t.Errorf("JSON: exit %d, error %v; want USAGE, exit 2", code, e)
	}
	code, so, se := runAuto(t, true, args)
	if code != 2 || strings.Contains(so+se, `"ok":false`) || !strings.Contains(se, "USAGE") {
		t.Errorf("text: exit %d, stdout %q, stderr %q; want USAGE as text, exit 2", code, so, se)
	}
}

// crop shares the --pages helper with rotate, watermark, number and resize:
// a comma list cuts only the pages it names.
func TestCropPagesListWithCommas(t *testing.T) {
	src := fivePages(t)
	dst := filepath.Join(t.TempDir(), "cut.pdf")
	if code, env := runFailure(t, []string{"document", "pdf", "crop", src, "--margin", "2", "--pages", "2,l", "--to", dst, "-o", "json"}); code != 0 {
		t.Fatalf("exit %d, error %v", code, errOf(env))
	}
	if got, want := pageSizes(t, dst), []int{10, 16, 30, 40, 46}; !slices.Equal(got, want) {
		t.Errorf("widths %v, want %v", got, want)
	}
}

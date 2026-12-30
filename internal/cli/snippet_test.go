package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/toolips/internal/confx"
	"github.com/sgnd/toolips/internal/out"
)

// tempConfig points the user's config folder at a new folder, so a test
// never reads or writes the real one.
func tempConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
	t.Setenv("AppData", filepath.Join(dir, "appdata"))
	got, err := confx.Dir()
	if err != nil || !strings.HasPrefix(got, dir) {
		t.Fatalf("config folder %s (%v) is not inside %s", got, err, dir)
	}
	return got
}

// runJSONRaw runs args and returns the bytes of its JSON answer.
func runJSONRaw(t *testing.T, args []string) string {
	t.Helper()
	var buf bytes.Buffer
	old := out.P
	out.P = &out.Printer{Format: "json", Version: Version, Start: time.Now(), W: &buf}
	defer func() { out.P = old }()
	executeArgs(args)
	return buf.String()
}

func TestStepWords(t *testing.T) {
	for in, want := range map[string][]string{
		"image compress --quality 70":         {"image", "compress", "--quality", "70"},
		`text edit --replace "a b" --with ''`: {"text", "edit", "--replace", "a b", "--with", ""},
		"  file   hash  ":                     {"file", "hash"},
		"text encode $HOME *.txt ~":           {"text", "encode", "$HOME", "*.txt", "~"},
	} {
		got, err := stepWords(in)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("stepWords(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := stepWords(`text encode "open`); err == nil {
		t.Error("an open quote was taken")
	}
}

// The tier of a snippet is the highest of its steps, and at least confirm
// when a step writes or uses the network.
func TestSnippetTier(t *testing.T) {
	for want, steps := range map[tier][][]string{
		tierRead:    {{"file", "hash"}, {"time", "show"}},
		tierConfirm: {{"file", "hash"}, {"image", "compress"}},
	} {
		_, got, err := snippetPlan(&confx.Snippet{Steps: steps})
		if err != nil || got != want {
			t.Errorf("%v: tier %s, %v; want %s", steps, got, err, want)
		}
	}
	for name, steps := range map[string][][]string{
		"network read": {{"network", "dns", "show", "example.com"}},
		"web read":     {{"web", "page", "read", "https://example.com"}},
		"breach":       {{"security", "password", "check", "--breach"}},
		"confirm step": {{"network", "port", "list", "example.com"}},
	} {
		_, got, err := snippetPlan(&confx.Snippet{Steps: steps})
		if err != nil || got != tierConfirm {
			t.Errorf("%s: tier %s, %v; want confirm", name, got, err)
		}
	}
	for name, step := range map[string][]string{
		"no command":    {"rm", "-rf", "/"},
		"snippet":       {"snippet", "exec", "other"},
		"person":        {"agent", "skill", "install"},
		"yes":           {"image", "compress", "--yes"},
		"short yes":     {"image", "compress", "-y"},
		"output":        {"file", "hash", "--output=text"},
		"short output":  {"file", "hash", "-otext"},
		"joined yy":     {"time", "show", "now", "-yy"},
		"joined oy":     {"time", "show", "now", "-oy"},
		"joined yo":     {"time", "show", "now", "-yo"},
		"double dash":   {"file", "hash", "--", "x"},
		"half a path":   {"document", "pdf"},
		"unknown level": {"documentx", "pdf", "merge"},
	} {
		if _, _, err := snippetPlan(&confx.Snippet{Steps: [][]string{step}}); err == nil {
			t.Errorf("%s: step %q was taken", name, step)
		}
	}
}

func TestSnippetCommands(t *testing.T) {
	dir := tempConfig(t)
	if code := runCaptured(t, []string{"snippet", "create", "sums", "--step", "file hash --algo sha512", "--description", "SHA-512 of files", "-o", "json"}); code != 0 {
		t.Fatalf("create exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "snippets", "sums.json")); err != nil {
		t.Fatal(err)
	}
	code, env := runFailure(t, []string{"snippet", "create", "sums", "--step", "file hash", "-o", "json"})
	if e := errOf(env); code != 8 || e["code"] != "OUTPUT_EXISTS" {
		t.Errorf("create twice: exit %d %v", code, e)
	}
	code, env = runFailure(t, []string{"snippet", "show", "sums", "-o", "json"})
	data, _ := env["data"].(map[string]any)
	if code != 0 || data["tier"] != "read" || data["description"] != "SHA-512 of files" {
		t.Errorf("show: exit %d %v", code, env)
	}
	if code := runCaptured(t, []string{"snippet", "edit", "sums", "--step", "image compress", "-o", "json"}); code != 0 {
		t.Fatalf("edit exit %d", code)
	}
	_, env = runFailure(t, []string{"snippet", "show", "sums", "-o", "json"})
	if data, _ := env["data"].(map[string]any); data["tier"] != "confirm" {
		t.Errorf("after edit: %v", data)
	}
	if code := runCaptured(t, []string{"snippet", "rename", "sums", "small", "-o", "json"}); code != 0 {
		t.Fatalf("rename exit %d", code)
	}
	code, env = runFailure(t, []string{"snippet", "list", "-o", "json"})
	data, _ = env["data"].(map[string]any)
	if code != 0 || data["count"] != float64(1) {
		t.Errorf("list: exit %d %v", code, data)
	}
	code, text := runText(t, []string{"snippet", "list"})
	if code != 0 || !strings.HasPrefix(text, "small") || !strings.Contains(text, "1 step, tier confirm: needs a yes") {
		t.Errorf("list text: %q", text)
	}
	if code := runCaptured(t, []string{"snippet", "remove", "small", "--dry-run", "-o", "json"}); code != 0 {
		t.Fatalf("remove --dry-run exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "snippets", "small.json")); err != nil {
		t.Errorf("a dry run removed the snippet: %v", err)
	}
	if code := runCaptured(t, []string{"snippet", "remove", "small", "-o", "json"}); code != 0 {
		t.Fatalf("remove exit %d", code)
	}
	code, env = runFailure(t, []string{"snippet", "show", "small", "-o", "json"})
	if e := errOf(env); code != 3 || e["code"] != "INPUT_NOT_FOUND" {
		t.Errorf("show removed: exit %d %v", code, e)
	}
}

func TestSnippetErrors(t *testing.T) {
	dir := tempConfig(t)
	for name, args := range map[string][]string{
		"path name":    {"snippet", "create", "../evil", "--step", "file hash"},
		"slash name":   {"snippet", "create", "a/b", "--step", "file hash"},
		"no step":      {"snippet", "create", "x"},
		"bad step":     {"snippet", "create", "x", "--step", "sh -c ls"},
		"open quote":   {"snippet", "create", "x", "--step", `text encode "a`},
		"yes in step":  {"snippet", "create", "x", "--step", "image compress --yes"},
		"edit nothing": {"snippet", "edit", "x"},
		"exec both":    {"snippet", "exec", "x", "a.png", "--watch", "."},
		"rename path":  {"snippet", "rename", "x", `..\y`},
	} {
		code, env := runFailure(t, append(args, "-o", "json"))
		if e := errOf(env); code != 2 || e["code"] != "USAGE" {
			t.Errorf("%s: exit %d %v", name, code, e)
		}
	}
	if ents, _ := os.ReadDir(filepath.Join(dir, "snippets")); len(ents) != 0 {
		t.Errorf("a refused create wrote %v", ents)
	}
	// A hand-made file of another version is refused with the file named.
	if err := os.MkdirAll(filepath.Join(dir, "snippets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "snippets", "old.json"), []byte(`{"version":7,"steps":[["list"]]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, env := runFailure(t, []string{"snippet", "exec", "old", "-o", "json"})
	if e := errOf(env); code != 2 || e["code"] != "JSON_INVALID" || !strings.Contains(e["message"].(string), "old.json") {
		t.Errorf("old version: exit %d %v", code, e)
	}
}

// An agent gets CONFIRM_REQUIRED for a snippet that writes, and nothing
// runs; a dry run records that the real run needs --yes.
func TestSnippetExecNeedsYesFromAnAgent(t *testing.T) {
	tempConfig(t)
	work := t.TempDir()
	src := filepath.Join(work, "a.png")
	writePNG(t, src, 8, 8)
	if code := runCaptured(t, []string{"snippet", "create", "gray", "--step", "image edit --grayscale", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	code, env := runFailure(t, []string{"snippet", "exec", "gray", src, "-o", "json"})
	if e := errOf(env); code != 6 || e["code"] != "CONFIRM_REQUIRED" || !strings.Contains(e["hint"].(string), "--yes") {
		t.Errorf("exec without --yes: exit %d %v", code, e)
	}
	if ents, _ := os.ReadDir(work); len(ents) != 1 {
		t.Errorf("a refused run wrote files: %v", ents)
	}
}

func TestConfigCommands(t *testing.T) {
	dir := tempConfig(t)
	code, env := runFailure(t, []string{"config", "get", "pretty", "-o", "json"})
	data, _ := env["data"].(map[string]any)
	if code != 0 || data["value"] != "false" || data["set"] != false {
		t.Errorf("get default: %d %v", code, data)
	}
	if code := runCaptured(t, []string{"config", "set", "pretty", "true", "-o", "json"}); code != 0 {
		t.Fatalf("set exit %d", code)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil || !strings.Contains(string(raw), `"pretty": "true"`) || !strings.Contains(string(raw), `"version": 1`) {
		t.Fatalf("config.json: %s %v", raw, err)
	}
	// Piped output never changes: the JSON stays one line.
	if body := runJSONRaw(t, []string{"version", "-o", "json"}); strings.Contains(body, "\n  \"ok\"") {
		t.Errorf("a setting changed piped output: %q", body)
	}
	// At a terminal the setting applies, and a flag on the line wins.
	old := stdoutIsTerminal
	stdoutIsTerminal = func() bool { return true }
	if body := runJSONRaw(t, []string{"version", "-o", "json"}); !strings.Contains(body, "\n  \"ok\"") {
		t.Errorf("pretty setting not applied at a terminal: %q", body)
	}
	if body := runJSONRaw(t, []string{"version", "-o", "json", "--pretty=false"}); strings.Contains(body, "\n  \"ok\"") {
		t.Errorf("--pretty=false lost to the setting: %q", body)
	}
	stdoutIsTerminal = old
	for name, args := range map[string][]string{
		"unknown key": {"config", "set", "yes", "true"},
		"dry run key": {"config", "set", "dry-run", "true"},
		"bad value":   {"config", "set", "output", "xml"},
		"unknown get": {"config", "get", "colour"},
	} {
		code, env := runFailure(t, append(args, "-o", "json"))
		if e := errOf(env); code != 2 || e["code"] != "USAGE" {
			t.Errorf("%s: exit %d %v", name, code, e)
		}
	}
	code, env = runFailure(t, []string{"config", "show", "-o", "json"})
	data, _ = env["data"].(map[string]any)
	if code != 0 || len(data["settings"].([]any)) != len(confx.Keys) {
		t.Errorf("show: %d %v", code, data)
	}
	// Setting the default removes the key.
	if code := runCaptured(t, []string{"config", "set", "pretty", "false", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "config.json")); strings.Contains(string(raw), "pretty") {
		t.Errorf("the default stayed in the file: %s", raw)
	}
	// A settings file that cannot be read stops only the config commands;
	// every other command runs on its defaults.
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"version":1,"settings":{"yes":"true"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, env := runFailure(t, []string{"version", "-o", "json"}); code != 0 || env["ok"] != true {
		t.Errorf("version with a bad settings file: exit %d %v", code, env)
	}
	for _, args := range [][]string{{"config", "show"}, {"config", "get", "pretty"}, {"config", "set", "pretty", "true"}} {
		code, env := runFailure(t, append(args, "-o", "json"))
		if e := errOf(env); code != 2 || e["code"] != "JSON_INVALID" || !strings.Contains(e["message"].(string), "config.json") {
			t.Errorf("%v with a bad settings file: exit %d %v", args, code, e)
		}
	}
}

// A bad settings file is named once on stderr, and the answer is the
// usual one.
func TestBadSettingsFileIsNamedOnce(t *testing.T) {
	dir := tempConfig(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := newRoot()
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"version", "-o", "json"})
	var buf bytes.Buffer
	old := out.P
	out.P = &out.Printer{Format: "json", Version: Version, Start: time.Now(), W: &buf}
	defer func() { out.P = old }()
	_, _ = cmd.ExecuteC()
	if n := strings.Count(stderr.String(), "settings file was ignored"); n != 1 {
		t.Errorf("stderr names the settings file %d times: %q", n, stderr.String())
	}
	if !strings.Contains(buf.String(), `"ok":true`) {
		t.Errorf("answer: %s", buf.String())
	}
}

// The text of `snippet list` matches testdata/snippet/list.txt;
// TOOLIPS_GOLDEN=update writes it.
func TestSnippetListGolden(t *testing.T) {
	tempConfig(t)
	for _, args := range [][]string{
		{"snippet", "create", "shrink", "--step", "image strip", "--step", "image compress --quality 70", "--description", "Small photos without details"},
		{"snippet", "create", "sums", "--step", "file hash --algo sha512"},
		{"snippet", "create", "zone", "--step", "time show --zone Asia/Jakarta"},
	} {
		if code := runCaptured(t, append(args, "-o", "json")); code != 0 {
			t.Fatalf("%v: exit %d", args, code)
		}
	}
	_, got := runText(t, []string{"snippet", "list"})
	p := filepath.Join("testdata", "snippet", "list.txt")
	if os.Getenv("TOOLIPS_GOLDEN") == "update" {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil || string(want) != got {
		t.Errorf("snippet list text differs from %s (%v):\n%s", p, err, got)
	}
}

// A step that writes keeps the snippet at confirm when a step that only
// looks comes after it, and an error names the number of the step.
func TestSnippetPlanOrderAndStepNumber(t *testing.T) {
	_, got, err := snippetPlan(&confx.Snippet{Steps: [][]string{{"image", "compress"}, {"file", "hash"}}})
	if err != nil || got != tierConfirm {
		t.Errorf("write then look: tier %s, %v; want confirm", got, err)
	}
	_, _, err = snippetPlan(&confx.Snippet{Steps: [][]string{{"file", "hash"}, {"rm", "x"}}})
	if err == nil || !strings.HasPrefix(err.Error(), "step 2 (rm x) names no Toolips command") {
		t.Errorf("second step: %v", err)
	}
}

// A lone dash (standard input) and a value that starts with a dash and a
// digit are values, not flags, also when letters follow the digit.
func TestSnippetStepTakesDashValues(t *testing.T) {
	for _, step := range [][]string{
		{"file", "hash", "-"},
		{"time", "show", "now", "-0o7"},
		{"time", "show", "now", "-9y"},
	} {
		if _, _, err := snippetPlan(&confx.Snippet{Steps: [][]string{step}}); err != nil {
			t.Errorf("%q: %v", step, err)
		}
	}
}

// A --step that cannot be read is named by its number.
func TestSnippetCreateNamesTheBadStep(t *testing.T) {
	tempConfig(t)
	for want, step := range map[string]string{
		"--step 2: a quote": `text encode "a`,
		"--step 2 is empty": "   ",
	} {
		code, env := runFailure(t, []string{"snippet", "create", "x", "--step", "file hash", "--step", step, "-o", "json"})
		e := errOf(env)
		if msg, _ := e["message"].(string); code != 2 || e["code"] != "USAGE" || !strings.HasPrefix(msg, want) {
			t.Errorf("%q: exit %d %v; want a message that starts with %q", step, code, e, want)
		}
	}
}

// The text of a snippet: name and tier, the description when there is
// one, the numbered steps and the file, then the note when there is one.
func TestSnippetShowText(t *testing.T) {
	tempConfig(t)
	if code := runCaptured(t, []string{"snippet", "create", "sums", "--step", "file hash --algo sha512", "--step", "time show", "--description", "SHA-512 of files", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	if code := runCaptured(t, []string{"snippet", "create", "bare", "--step", "time show", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	sums, _ := confx.SnippetPath("sums")
	bare, _ := confx.SnippetPath("bare")
	newFile, _ := confx.SnippetPath("other")
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"snippet", "show", "sums"}, "sums (tier read: only looks)\nSHA-512 of files\n  1. toolips file hash --algo sha512\n  2. toolips time show\nfile: " + sums + "\n"},
		{[]string{"snippet", "show", "bare"}, "bare (tier read: only looks)\n  1. toolips time show\nfile: " + bare + "\n"},
		{[]string{"snippet", "create", "other", "--step", "time show", "--dry-run"}, "other (tier read: only looks)\n  1. toolips time show\nfile: " + newFile + "\nwould save this snippet\n"},
	} {
		if code, got := runText(t, c.args); code != 0 || got != c.want {
			t.Errorf("%v: exit %d\ngot  %q\nwant %q", c.args, code, got, c.want)
		}
	}
}

// Editing only the description keeps the steps.
func TestSnippetEditDescriptionKeepsSteps(t *testing.T) {
	tempConfig(t)
	if code := runCaptured(t, []string{"snippet", "create", "sums", "--step", "file hash", "-o", "json"}); code != 0 {
		t.Fatal(code)
	}
	if code := runCaptured(t, []string{"snippet", "edit", "sums", "--description", "new words", "-o", "json"}); code != 0 {
		t.Fatalf("edit exit %d", code)
	}
	s, err := confx.LoadSnippet("sums")
	if err != nil || s.Description != "new words" || len(s.Steps) != 1 || strings.Join(s.Steps[0], " ") != "file hash" {
		t.Errorf("after edit: %+v, %v", s, err)
	}
}

// With nothing saved the list says so; files that cannot be read are
// listed by name, in order.
func TestSnippetListEmptyAndUnreadable(t *testing.T) {
	dir := tempConfig(t)
	if code, got := runText(t, []string{"snippet", "list"}); code != 0 || got != "no snippets saved\n" {
		t.Errorf("empty list: exit %d %q", code, got)
	}
	if err := os.MkdirAll(filepath.Join(dir, "snippets"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"bb", "aa"} {
		if err := os.WriteFile(filepath.Join(dir, "snippets", n+".json"), []byte(`{`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	code, env := runFailure(t, []string{"snippet", "list", "-o", "json"})
	bad, _ := dataOf(env)["unreadable"].([]any)
	if code != 0 || len(bad) != 2 || bad[0].(map[string]any)["name"] != "aa" || bad[1].(map[string]any)["name"] != "bb" {
		t.Errorf("unreadable: exit %d %v", code, env)
	}
	code, got := runText(t, []string{"snippet", "list"})
	if code != 0 || !strings.HasPrefix(got, "aa ") || !strings.Contains(got, "\nbb ") || strings.Contains(got, "no snippets saved") {
		t.Errorf("unreadable text: exit %d %q", code, got)
	}
}

// A dry run of rename checks both names and moves nothing.
func TestSnippetRenameDryRun(t *testing.T) {
	dir := tempConfig(t)
	for _, n := range []string{"one", "two"} {
		if code := runCaptured(t, []string{"snippet", "create", n, "--step", "file hash", "-o", "json"}); code != 0 {
			t.Fatal(code)
		}
	}
	code, env := runFailure(t, []string{"snippet", "rename", "one", "three", "--dry-run", "-o", "json"})
	if code != 0 || dataOf(env)["note"] != "would rename one to three" {
		t.Errorf("free name: exit %d %v", code, env)
	}
	if _, err := os.Stat(filepath.Join(dir, "snippets", "one.json")); err != nil {
		t.Errorf("a dry run moved the snippet: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "snippets", "three.json")); err == nil {
		t.Error("a dry run wrote the new name")
	}
	code, env = runFailure(t, []string{"snippet", "rename", "none", "three", "--dry-run", "-o", "json"})
	if e := errOf(env); code != 3 || e["code"] != "INPUT_NOT_FOUND" {
		t.Errorf("missing snippet: exit %d %v", code, e)
	}
	code, env = runFailure(t, []string{"snippet", "rename", "one", "two", "--dry-run", "-o", "json"})
	if e := errOf(env); code != 8 || e["code"] != "OUTPUT_EXISTS" {
		t.Errorf("taken name: exit %d %v", code, e)
	}
}

// The text of a run: one line a step, with the error of a failed step,
// then the note when there is one.
func TestSnippetExecText(t *testing.T) {
	steps := []stepRun{
		{Args: []string{"file", "hash", "a"}, OK: true},
		{Args: []string{"file", "hash", "b"}, Error: &out.Error{Message: "b is not there"}},
	}
	if got, want := (execOut{Steps: steps}).Text(), "ok     toolips file hash a\nfailed toolips file hash b: b is not there\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := (execOut{Steps: steps[:1], Note: "watched x"}).Text(), "ok     toolips file hash a\nwatched x\n"; got != want {
		t.Errorf("with a note: got %q, want %q", got, want)
	}
	// Lines already shown on stderr as each step ended are not repeated.
	if got, want := (execOut{Steps: steps, Note: "watched x", shown: true}).Text(), "watched x\n"; got != want {
		t.Errorf("shown: got %q, want %q", got, want)
	}
}

// Each command path in the table is listed once, and none is the start of
// another, so a step matches at most one command.
func TestCommandPathsAreDistinct(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range caps {
		p := c.path()
		if seen[p] {
			t.Errorf("%q is listed twice", p)
		}
		seen[p] = true
	}
	for _, a := range caps {
		for _, b := range caps {
			if a.path() != b.path() && strings.HasPrefix(b.path()+" ", a.path()+" ") {
				t.Errorf("%q starts %q", a.path(), b.path())
			}
		}
	}
}

// config show notes a missing settings file, and only then.
func TestConfigShowNotesAMissingFile(t *testing.T) {
	tempConfig(t)
	note := func() any {
		t.Helper()
		code, env := runFailure(t, []string{"config", "show", "-o", "json"})
		data, _ := env["data"].(map[string]any)
		if code != 0 {
			t.Fatalf("show: exit %d %v", code, env)
		}
		return data["note"]
	}
	if n := note(); n != "no settings file: every setting takes its default" {
		t.Errorf("without a file: note %v", n)
	}
	if code := runCaptured(t, []string{"config", "set", "pretty", "true", "-o", "json"}); code != 0 {
		t.Fatalf("set exit %d", code)
	}
	if n := note(); n != nil {
		t.Errorf("with a file: note %v, want none", n)
	}
	s := settingsOut{File: "f"}
	if got := s.Text(); got != "file: f\n" {
		t.Errorf("text without a note: %q", got)
	}
	s.Note = "n"
	if got := s.Text(); got != "file: f\nn\n" {
		t.Errorf("text with a note: %q", got)
	}
}

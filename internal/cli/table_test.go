package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/sgnd/toolips/internal/out"
)

// leaves returns every command of the built tree that is a row of the
// table, by path.
func leaves(t *testing.T) map[string]*cobra.Command {
	t.Helper()
	root := newRoot()
	m := map[string]*cobra.Command{}
	for _, c := range caps {
		cmd, _, err := root.Find(c.words())
		if err != nil || cmd == nil || cmd == root || cmd.Name() != c.Verb {
			t.Fatalf("the table has %q, but the tree has no such command (%v)", c.path(), err)
		}
		m[c.path()] = cmd
	}
	return m
}

// walkTree calls fn for every command below root except cobra's own.
func walkTree(root *cobra.Command, fn func(*cobra.Command)) {
	for _, c := range root.Commands() {
		if c.Name() == "completion" || c.Name() == "" {
			continue
		}
		fn(c)
		walkTree(c, fn)
	}
}

func TestTableBuildsTheTree(t *testing.T) {
	m := leaves(t)
	// No command in the tree is outside the table: every leaf is a row.
	walkTree(newRoot(), func(c *cobra.Command) {
		if c.HasSubCommands() {
			return
		}
		if c.Annotations["path"] == "" || m[c.Annotations["path"]] == nil {
			t.Errorf("%s is in the tree but not in the table", c.CommandPath())
		}
	})
}

func TestEveryVerbIsInTheVocabulary(t *testing.T) {
	for _, c := range caps {
		if _, ok := verbClass[c.Verb]; !ok {
			t.Errorf("%s: %q is not a verb of the closed vocabulary", c.path(), c.Verb)
		}
	}
	// Words of v0.1.0 and of the first spec that the vocabulary leaves out.
	for _, gone := range []string{"count", "verify", "scan", "make", "sum", "info", "protect", "unlock", "watermark", "grayscale", "pages", "number", "nup", "booklet", "search"} {
		if _, ok := verbClass[gone]; ok {
			t.Errorf("%q must not be a verb", gone)
		}
	}
}

func TestPathsAreNotTooDeep(t *testing.T) {
	for _, c := range caps {
		if n := len(c.words()); n > maxDepth {
			t.Errorf("%s has %d words before INPUT; the limit is %d", c.path(), n, maxDepth)
		}
	}
}

func TestTopLevelNamesAreClosed(t *testing.T) {
	for _, c := range newRoot().Commands() {
		if c.Name() == "" {
			continue // cobra's hidden help slot: it answers nothing
		}
		if !slices.Contains(topNames, c.Name()) {
			t.Errorf("%q is a top-level name outside the closed list", c.Name())
		}
	}
}

func TestEveryCommandHasATier(t *testing.T) {
	used := map[string]bool{}
	for _, c := range caps {
		if _, ok := tierOf(c); !ok {
			t.Errorf("%s has no tier", c.path())
		}
		for _, k := range tierKeys(c) {
			used[k] = true
		}
	}
	for key := range tiers {
		if !used[key] {
			t.Errorf("the tier table has %q, which names no command", key)
		}
	}
}

func TestTiersAreKnown(t *testing.T) {
	known := []tier{tierRead, tierChange, tierConfirm, tierSafety, tierPerson}
	for key, v := range tiers {
		if !slices.Contains(known, v) {
			t.Errorf("tier %q of %q is unknown", v, key)
		}
	}
}

// A level above the verbs has a description and an example, and the table
// has no description for a level that does not exist.
func TestEveryLevelIsDescribed(t *testing.T) {
	seen := map[string]bool{}
	walkTree(newRoot(), func(c *cobra.Command) {
		if !c.HasSubCommands() {
			return
		}
		key := strings.TrimPrefix(c.CommandPath(), "toolips ")
		seen[key] = true
		n, ok := nodes[key]
		if !ok || n.short == "" || n.example == "" {
			t.Errorf("level %q has no description or example", key)
		}
	})
	for key := range nodes {
		if !seen[key] {
			t.Errorf("nodes has %q, which is not a level of the tree", key)
		}
	}
}

func TestShortHelpIsPlain(t *testing.T) {
	for _, c := range caps {
		s := c.Short
		if s == "" || strings.HasSuffix(s, ".") || strings.ToUpper(s[:1]) != s[:1] {
			t.Errorf("%s: short help %q must start with a capital and have no full stop", c.path(), s)
		}
	}
}

func TestInputFieldIsAClosedList(t *testing.T) {
	for _, w := range typeWords {
		if !slices.Contains(topNames, w) {
			t.Errorf("type word %q is not a top-level name", w)
		}
	}
	for path, cmd := range leaves(t) {
		field := cmd.Annotations["field"]
		typ := strings.Fields(path)[0]
		if cmd.Annotations["inputs"] == "text" {
			if field != "" {
				t.Errorf("%s: a text input is never echoed under %q", path, field)
			}
			continue
		}
		if isTypeWord(typ) != (field != "") || (field != "" && field != typ) {
			t.Errorf("%s: field %q, type %q", path, field, typ)
		}
	}
}

func TestResultCarriesTheInputUnderTheTypeWord(t *testing.T) {
	dir := t.TempDir()
	src := dir + "/a.png"
	writePNG(t, src, 4, 4)
	code, env := runFailure(t, []string{"image", "resize", src, "--width", "2", "--dry-run", "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	data, _ := env["data"].(map[string]any)
	got, _ := data["image"].([]any)
	if len(got) != 1 || got[0] != src {
		t.Errorf("data.image = %v, want [%s]; data = %v", data["image"], src, data)
	}
	if _, ok := data["files"]; !ok {
		t.Errorf("the command's own result is missing: %v", data)
	}
	// A built-in has no input and so no field.
	_, env = runFailure(t, []string{"version", "-o", "json"})
	data, _ = env["data"].(map[string]any)
	for _, w := range typeWords {
		if _, ok := data[w]; ok {
			t.Errorf("version has the field %q", w)
		}
	}
}

func TestNoCommandDefinesARemovedFlag(t *testing.T) {
	removed := []string{"json", "quiet", "no-input", "out", "outdir", "force"}
	check := func(where string, fs *pflag.FlagSet) {
		for _, name := range removed {
			if fs.Lookup(name) != nil {
				t.Errorf("%s defines --%s", where, name)
			}
		}
	}
	root := newRoot()
	check("the root", root.PersistentFlags())
	walkTree(root, func(c *cobra.Command) { check(c.CommandPath(), c.Flags()) })
}

// A flag has one type, and where the dictionary has it, one meaning.
func TestFlagsFollowTheDictionary(t *testing.T) {
	types := map[string]string{}
	walkTree(newRoot(), func(c *cobra.Command) {
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Name == "help" {
				return
			}
			if prev, ok := types[f.Name]; ok && prev != f.Value.Type() {
				t.Errorf("--%s is %s in one command and %s in %s", f.Name, prev, f.Value.Type(), c.CommandPath())
			}
			types[f.Name] = f.Value.Type()
			if d, ok := flagDict[f.Name]; ok {
				if d.typ != f.Value.Type() {
					t.Errorf("%s: --%s is %s, the dictionary says %s", c.CommandPath(), f.Name, f.Value.Type(), d.typ)
				}
				if !strings.HasPrefix(f.Usage, d.usage) {
					t.Errorf("%s: --%s says %q, the dictionary says %q", c.CommandPath(), f.Name, f.Usage, d.usage)
				}
			}
		})
	})
}

// Every command that writes files takes --overwrite.
func TestWritingCommandsTakeOverwrite(t *testing.T) {
	for path, cmd := range leaves(t) {
		has := func(n string) bool { return cmd.Flags().Lookup(n) != nil }
		if (has("to") || has("to-dir")) && !has("overwrite") {
			t.Errorf("%s writes files but has no --overwrite", path)
		}
	}
}

// An old name, with no alias and no hint, answers "unknown command".
func TestOldNamesAreUnknown(t *testing.T) {
	old := [][]string{
		{"pdf", "merge"}, {"tls", "check"}, {"headers", "check"},
		{"secret", "scan"}, {"ct", "search"}, {"dns", "check"}, {"hash", "sum"},
		{"hash", "verify"}, {"jwt", "decode"}, {"qr", "make"}, {"guide"}, {"guide", "install"},
		{"document", "pdf", "info"}, {"document", "pdf", "to-image"}, {"document", "pdf", "pages"},
		{"image", "grayscale"}, {"image", "watermark"}, {"image", "qr", "make"},
		{"security", "secret", "check"}, {"network", "http", "check"},
	}
	for _, args := range old {
		code, env := runFailure(t, append(append([]string{}, args...), "-o", "json"))
		e, _ := env["error"].(map[string]any)
		msg, _ := e["message"].(string)
		hint, _ := e["hint"].(string)
		if code != out.ExitInvalid || e["code"] != "USAGE" || !strings.Contains(msg, "unknown command") {
			t.Errorf("%v: exit %d, error %v; want USAGE unknown command", args, code, e)
		}
		for _, newWord := range []string{"document", "network", "security", "agent", "file"} {
			if strings.Contains(hint, newWord) && !slices.Contains(args, newWord) {
				t.Errorf("%v: the hint %q points at a new path", args, hint)
			}
		}
	}
	for _, flag := range []string{"--out", "--outdir", "--force", "--json", "--quiet"} {
		if code, _ := runFailure(t, []string{"document", "pdf", "merge", "a.pdf", "b.pdf", flag, "x", "-o", "json"}); code != out.ExitInvalid {
			t.Errorf("%s: exit %d, want 2", flag, code)
		}
	}
}

func TestTypoGetsASuggestion(t *testing.T) {
	_, env := runFailure(t, []string{"documnet", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if e["suggestion"] != "document" {
		t.Errorf("error = %v, want suggestion document", e)
	}
}

// An everyday synonym gets the command of that group as a suggestion, and
// stays an unknown command; where the group has no such command there is none.
func TestSynonymGetsASuggestion(t *testing.T) {
	for _, c := range []struct {
		args []string
		want any
	}{
		{[]string{"file", "info", "a.txt"}, "show"},
		{[]string{"file", "INFO", "a.txt"}, "show"},
		{[]string{"document", "pdf", "info", "a.pdf"}, "show"},
		{[]string{"document", "pdf", "join", "a.pdf", "b.pdf", "--to", "c.pdf"}, "merge"},
		{[]string{"document", "pdf", "page", "remove", "a.pdf"}, "delete"},
		{[]string{"snippet", "delete", "x"}, "remove"},
		{[]string{"web", "page", "view", "x"}, "read"},
		{[]string{"image", "info", "a.png"}, nil},
	} {
		code, env := runFailure(t, append(c.args, "-o", "json"))
		e := errOf(env)
		if msg, _ := e["message"].(string); code != out.ExitInvalid || e["code"] != "USAGE" || !strings.HasPrefix(msg, "unknown command ") || e["suggestion"] != c.want {
			t.Errorf("%v: exit %d, error %v; want an unknown command, suggestion %v", c.args, code, e, c.want)
		}
	}
}

// Every synonym means verbs of the vocabulary, and no group has a command
// under the synonym and the verb both.
func TestSynonymsMeanRealVerbs(t *testing.T) {
	for word, verbs := range synonyms {
		for _, v := range verbs {
			if verbClass[v] == "" {
				t.Errorf("%s means %s, which is no verb", word, v)
			}
			walkTree(newRoot(), func(c *cobra.Command) {
				if isChild(c, word) && isChild(c, v) {
					t.Errorf("%s has both %s and %s", c.CommandPath(), word, v)
				}
			})
		}
	}
}

// A bare level answers USAGE with the choices when its output is piped.
func TestBareLevelIsUsageWhenPiped(t *testing.T) {
	code, env := runFailure(t, []string{"document", "pdf", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	hint, _ := e["hint"].(string)
	if code != out.ExitInvalid || e["code"] != "USAGE" || !strings.Contains(hint, "merge") {
		t.Errorf("exit %d, error %v", code, e)
	}
}

func TestSchema(t *testing.T) {
	code, env := runFailure(t, []string{"schema", "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var res schemaOut
	b, _ := json.Marshal(env["data"])
	if err := json.Unmarshal(b, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Commands) != len(caps) {
		t.Errorf("schema has %d commands, the table %d", len(res.Commands), len(caps))
	}
	byPath := map[string]schemaCommand{}
	for _, c := range res.Commands {
		byPath[c.Path] = c
		if c.Tier == "" || c.Short == "" || c.Flags == nil {
			t.Errorf("%s: incomplete schema entry %+v", c.Path, c)
		}
	}
	merge := byPath["document pdf merge"]
	if merge.Type != "document" || merge.Kind != "pdf" || merge.Verb != "merge" || merge.Tier != "change" || merge.Field != "document" || !strings.HasPrefix(merge.Use, "toolips document pdf merge FILE") {
		t.Errorf("document pdf merge: %+v", merge)
	}
	if page := byPath["document pdf page delete"]; page.Area != "page" || page.Kind != "pdf" {
		t.Errorf("document pdf page delete: %+v", page)
	}
	if edit := byPath["document pdf edit"]; len(edit.Flags) < 6 || edit.Flags[0].Name != "watermark" {
		t.Errorf("edit flags should keep the order they apply in: %+v", edit.Flags)
	}
	skill := byPath["agent skill install"]
	var lowers bool
	for _, f := range skill.Flags {
		lowers = lowers || (f.Name == "project" && f.TierWhen == "change")
	}
	if skill.Tier != "person" || !lowers {
		t.Errorf("agent skill install: tier %s, --project lowers %v", skill.Tier, lowers)
	}

	// One subtree: exactly the commands whose path starts with the words, and
	// fewer than the whole table.
	code, env = runFailure(t, []string{"schema", "document", "pdf", "page", "-o", "json"})
	data, _ := env["data"].(map[string]any)
	cmds, _ := data["commands"].([]any)
	var got, want []string
	for _, c := range cmds {
		got = append(got, c.(map[string]any)["path"].(string))
	}
	for _, c := range caps {
		if strings.HasPrefix(c.path(), "document pdf page ") {
			want = append(want, c.path())
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if code != 0 || len(want) < 4 || !slices.Equal(got, want) || len(got) >= len(caps) {
		t.Errorf("schema document pdf page: exit %d, commands %v, want %v", code, got, want)
	}
	if code, _ := runFailure(t, []string{"schema", "nothing", "-o", "json"}); code != out.ExitInvalid {
		t.Errorf("schema nothing: exit %d, want 2", code)
	}
}

// The list reads the tree.
func TestListReadsTheTree(t *testing.T) {
	code, env := runFailure(t, []string{"list", "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	data, _ := env["data"].(map[string]any)
	items, _ := data["commands"].([]any)
	got := map[string]bool{}
	for _, it := range items {
		got[it.(map[string]any)["command"].(string)] = true
	}
	for _, name := range []string{"document", "image", "network", "security", "file", "agent", "schema", "version", "list"} {
		if !got[name] {
			t.Errorf("list does not show %q", name)
		}
	}
	if got["help"] || got[""] {
		t.Errorf("list shows a help command: %v", got)
	}
}

// `toolips help [COMMAND]` prints what `toolips [COMMAND] --help` prints.
func TestHelpWordIsTheFlag(t *testing.T) {
	printed := func(args ...string) (int, string) {
		var code int
		text := captureStdout(t, func() { code = executeArgs(args) })
		return code, text
	}
	for _, c := range []struct{ word, flag []string }{
		{[]string{"help"}, []string{"--help"}},
		{[]string{"help", "file"}, []string{"file", "--help"}},
		{[]string{"help", "document", "pdf", "merge"}, []string{"document", "pdf", "merge", "--help"}},
		{[]string{"help", "file", "hash", "a.txt"}, []string{"file", "hash", "--help"}},
		{[]string{"help", "file", "-o", "json"}, []string{"file", "--help"}},
		{[]string{"help", "-o", "json", "file"}, []string{"file", "--help"}},
		{[]string{"help", "--output=json", "file"}, []string{"file", "--help"}},
	} {
		wantCode, want := printed(c.flag...)
		code, got := printed(c.word...)
		if code != 0 || wantCode != 0 || want == "" || got != want {
			t.Errorf("%v: exit %d, not the help of %v:\n%s", c.word, code, c.flag, got)
		}
	}
	for _, c := range []struct {
		args []string
		msg  string
	}{
		{[]string{"help", "nothing"}, `unknown command "nothing" for "toolips"`},
		{[]string{"help", "file", "hahs"}, `unknown command "hahs" for "toolips file"`},
	} {
		code, env := runFailure(t, append(c.args, "-o", "json"))
		if e, _ := env["error"].(map[string]any); code != out.ExitInvalid || e["code"] != "USAGE" || e["message"] != c.msg {
			t.Errorf("%v: exit %d, error %v; want %s", c.args, code, e, c.msg)
		}
	}
}

// --help and -h show the help of the command wherever they stand, also right
// before -o or a command word; so does --version for the version.
func TestHelpFlagInEveryPlace(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string // a line of that help
	}{
		{[]string{"--help", "-o", "text"}, "\n  toolips COMMAND\n"},
		{[]string{"-h", "-o", "text"}, "\n  toolips COMMAND\n"},
		{[]string{"--help", "--output", "text"}, "\n  toolips COMMAND\n"},
		{[]string{"-o", "text", "--help"}, "\n  toolips COMMAND\n"},
		{[]string{"--help", "-o", "json", "file"}, "\n  toolips file COMMAND\n"},
		{[]string{"--help", "file", "hash"}, "\n  toolips file hash FILE"},
		{[]string{"-h", "file"}, "\n  toolips file COMMAND\n"},
		{[]string{"file", "--help", "-o", "text"}, "\n  toolips file COMMAND\n"},
		{[]string{"file", "-h", "-o", "text", "hash"}, "\n  toolips file hash FILE"},
		{[]string{"document", "pdf", "--help", "-o", "text"}, "\n  toolips document pdf COMMAND\n"},
		{[]string{"file", "hash", "--help", "-o", "text"}, "\n  toolips file hash FILE"},
		{[]string{"--version", "-o", "text"}, "toolips " + Version + " (go"},
	} {
		var code int
		got := captureStdout(t, func() { code = executeArgs(c.args) })
		if code != 0 || !strings.Contains(got, c.want) {
			t.Errorf("%v: exit %d, no %q in:\n%s", c.args, code, c.want, got)
		}
	}
}

// Every command has --help, so the schema does not list it.
func TestSchemaLeavesHelpOut(t *testing.T) {
	_, env := runFailure(t, []string{"schema", "-o", "json"})
	list, _ := dataOf(env)["commands"].([]any)
	if len(list) == 0 {
		t.Fatal("no commands")
	}
	for _, c := range list {
		m := c.(map[string]any)
		for _, f := range m["flags"].([]any) {
			if f.(map[string]any)["name"] == "help" {
				t.Errorf("%v lists --help", m["path"])
			}
		}
	}
}

// captureStdout is what f prints to standard output.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = old }()
	f()
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// topNames is the closed list of names at the top level (spec 2.2). A new
// top name is a product decision, made apart from code changes.
var topNames = []string{
	"list", "config", "update", "version", "schema", "completion",
	"document", "image", "video", "audio", "archive", "file", "data", "text",
	"security", "network", "web", "time", "number",
	"snippet", "engine", "model",
	"status",
	"agent", "doctor",
}

// Every experimental command says so in its own help, in the same words;
// a stable one does not.
func TestExperimentalHelp(t *testing.T) {
	root := newRoot()
	n := 0
	for _, c := range caps {
		leaf, _, err := root.Find(c.words())
		if err != nil {
			t.Fatalf("%s: %v", c.path(), err)
		}
		has := strings.Contains(leaf.Long, experimentalHelp)
		if c.Experimental {
			n++
		}
		if c.Experimental != has {
			t.Errorf("%s: experimental %v, but its help has the sentence: %v", c.path(), c.Experimental, has)
		}
	}
	if n == 0 {
		t.Error("no command is experimental; the test walked nothing")
	}
}

// The level under a type is a kind when the row names one (document pdf)
// and a part when it does not (image qr); a level under a kind is a part.
func TestBuildTreeLevels(t *testing.T) {
	root := newRoot()
	for path, want := range map[string]string{
		"document pdf":      "kinds",
		"image qr":          "parts",
		"document pdf page": "parts",
	} {
		c, _, err := root.Find(strings.Fields(path))
		if err != nil || c.CommandPath() != "toolips "+path {
			t.Fatalf("%s: %v %v", path, c, err)
		}
		if got := c.Annotations["level"]; got != want {
			t.Errorf("%s: level %q, want %q", path, got, want)
		}
	}
}

// A top level takes its help group from its row; the rows sort by path.
func TestBuildTreeTopGroupsAndOrder(t *testing.T) {
	root := newRoot()
	c, _, err := root.Find([]string{"document"})
	if err != nil {
		t.Fatal(err)
	}
	if want := nodes["document"].group; want == "" || c.GroupID != want {
		t.Errorf("document: group %q, want %q", c.GroupID, want)
	}
	s := sortedCaps()
	for i := 1; i < len(s); i++ {
		if s[i-1].path() > s[i].path() {
			t.Fatalf("%q before %q", s[i-1].path(), s[i].path())
		}
	}
}

// `network port list` asks only for a host other than this computer, so
// the schema does not give it the static tier confirm; its short help says
// when --yes is needed, as `web site list` says it for its cap.
func TestPortListSchemaSaysConfirmForAnotherHost(t *testing.T) {
	raw := runJSONRaw(t, []string{"schema", "network", "port", "list", "-o", "json"})
	if !strings.Contains(raw, `"tier":"read"`) || !strings.Contains(raw, "another host needs --yes") {
		t.Errorf("schema network port list: %s; want tier read and a short help naming --yes for another host", raw)
	}
}

// --pretty does nothing to text output, and JSON at a terminal is indented
// already: its help says when it matters.
func TestPrettyFlagSaysWhenItMatters(t *testing.T) {
	f := newRoot().PersistentFlags().Lookup("pretty")
	if f == nil || !strings.Contains(f.Usage, "-o json") || !strings.Contains(f.Usage, "text") {
		t.Errorf("--pretty usage %q; want it to name -o json and text output", f.Usage)
	}
}

// --to names the format only where a command writes several: a PDF merge
// writes a PDF whatever the name. The dictionary and the docs say so.
func TestToFlagSaysWhenTheExtensionCounts(t *testing.T) {
	const want = "where the command writes several"
	if !strings.Contains(flagDict["to"].usage, want) {
		t.Errorf("--to usage %q; want %q", flagDict["to"].usage, want)
	}
	for _, f := range []string{"README.md", "skills/toolips/SKILL.md"} {
		if strings.Contains(strings.Join(strings.Fields(repoFile(t, f)), " "), "extension names the format)") {
			t.Errorf("%s says the extension of --to always names the format", f)
		}
	}
}

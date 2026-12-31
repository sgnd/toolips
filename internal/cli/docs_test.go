package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/confx"
	"github.com/sgnd/toolips/internal/enginex"
)

// leafCommands is the path of every tool command the binary has: the table
// without the built-ins, which the docs list apart (`list`, `version`,
// `schema`, `completion`).
func leafCommands() []string {
	var got []string
	for _, c := range caps {
		if c.Type != "" {
			got = append(got, c.path())
		}
	}
	sort.Strings(got)
	return got
}

func repoFile(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"..", ".."}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func sameSet(t *testing.T, where string, got, want []string) {
	t.Helper()
	sort.Strings(got)
	got = slices.Compact(got)
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("%s does not list `toolips %s`, but the binary has it", where, w)
		}
	}
	for _, g := range got {
		if !slices.Contains(want, g) {
			t.Errorf("%s lists `toolips %s`, but the binary has no such command", where, g)
		}
	}
}

// commandsSection returns the lines of the "## Commands" section of a file.
func commandsSection(t *testing.T, body string) string {
	t.Helper()
	i := strings.Index(body, "\n## Commands\n")
	if i < 0 {
		t.Fatal("no \"## Commands\" section")
	}
	rest := body[i+len("\n## Commands\n"):]
	if j := strings.Index(rest, "\n## "); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

var commandLine = regexp.MustCompile("(?m)^- `toolips ([a-z]+(?: [a-z]+){1,3})`")

func listedCommands(t *testing.T, file, body string) []string {
	t.Helper()
	var got []string
	for _, m := range commandLine.FindAllStringSubmatch(commandsSection(t, body), -1) {
		got = append(got, m[1])
	}
	if len(got) == 0 {
		t.Fatalf("%s: no command lines in its Commands section", file)
	}
	return got
}

func TestSkillListsEveryCommand(t *testing.T) {
	sameSet(t, "skills/toolips/SKILL.md", listedCommands(t, "SKILL.md", repoFile(t, "skills", "toolips", "SKILL.md")), leafCommands())
}

func TestAgentsListsEveryCommand(t *testing.T) {
	sameSet(t, "AGENTS.md", listedCommands(t, "AGENTS.md", repoFile(t, "AGENTS.md")), leafCommands())
}

// metaCommands are the built-ins, which the docs list apart from the tools.
var metaCommands = map[string]bool{"version": true, "list": true, "schema": true, "completion": true}

// TestReadmeListsEveryCommand reads the command table. A first cell such as
// `document pdf merge / split` stands for `document pdf merge` and
// `document pdf split`: the words after " / " are verbs of the first path.
func TestReadmeListsEveryCommand(t *testing.T) {
	var got []string
	for _, line := range strings.Split(commandsSection(t, repoFile(t, "README.md")), "\n") {
		cells := strings.Split(line, "|")
		if len(cells) < 3 || !strings.HasPrefix(strings.TrimSpace(cells[1]), "`") {
			continue
		}
		items := strings.Split(strings.ReplaceAll(cells[1], "`", ""), " / ")
		first := strings.Fields(items[0])
		if len(first) < 2 || metaCommands[first[0]] {
			continue
		}
		prefix := first[:len(first)-1]
		got = append(got, strings.Join(first, " "))
		for _, v := range items[1:] {
			got = append(got, strings.Join(append(append([]string{}, prefix...), strings.Fields(v)...), " "))
		}
	}
	sameSet(t, "README.md", got, leafCommands())
}

// bulletWith returns the list item of body that holds needle, joined to one
// line.
func bulletWith(t *testing.T, body, needle string) string {
	t.Helper()
	i := strings.Index(body, needle)
	if i < 0 {
		t.Fatalf("no list item says %q", needle)
	}
	start := strings.LastIndex(body[:i], "\n- ") + 1
	end := len(body)
	for _, stop := range []string{"\n- ", "\n\n"} {
		if j := strings.Index(body[i:], stop); j >= 0 && i+j < end {
			end = i + j
		}
	}
	return strings.Join(strings.Fields(body[start:end]), " ")
}

// The README says where each network command connects, not only "the host
// you name": http show follows redirects to other hosts, the DNS commands ask
// a resolver, domain list asks crt.sh, and every command that speaks HTTP goes
// through the proxy the environment names; the agent skill says that too.
func TestReadmeSaysWhereTheNetworkGoes(t *testing.T) {
	bullet := bulletWith(t, repoFile(t, "README.md"), "the host you name")
	for _, want := range []string{
		"`network http show` follows redirects to other hosts",
		"`network dns show` and `network email check` ask your DNS resolver",
		"`network domain list` asks crt.sh",
		"`network http show`, `network domain list`, the `web` commands and `engine install` use `HTTP_PROXY` or `HTTPS_PROXY` when set",
	} {
		if !strings.Contains(bullet, want) {
			t.Errorf("the README bullet about the network does not say %q: %q", want, bullet)
		}
	}
	skill := strings.Join(strings.Fields(repoFile(t, "skills", "toolips", "SKILL.md")), " ")
	if want := "the `web` commands and `toolips engine install` use `HTTP_PROXY` or `HTTPS_PROXY` when set"; !strings.Contains(skill, want) {
		t.Errorf("the agent skill does not say %q", want)
	}
}

// TestDocsNameRealCommands keeps SKILL.md, AGENTS.md and README.md honest:
// every `toolips ...` in backticks must name a command of the tree, and a
// level (such as `toolips document pdf`) must not be followed by a word that
// is not one of its commands.
func TestDocsNameRealCommands(t *testing.T) {
	re := regexp.MustCompile("`toolips ([^`]+)`")
	word := regexp.MustCompile(`^[a-z][a-z-]*$`)
	root := newRoot()
	found := 0
	for _, file := range [][]string{{"skills", "toolips", "SKILL.md"}, {"AGENTS.md"}, {"README.md"}} {
		for _, m := range re.FindAllStringSubmatch(repoFile(t, file...), -1) {
			cmd := root
			for _, f := range strings.Fields(m[1]) {
				var next *cobra.Command
				for _, ch := range cmd.Commands() {
					if ch.Name() == f {
						next = ch
					}
				}
				if next == nil {
					if word.MatchString(f) && (cmd.HasSubCommands() || cmd == root) {
						t.Errorf("%s names `toolips %s`, but %q has no command %q", filepath.Join(file...), m[1], cmd.CommandPath(), f)
					}
					break
				}
				cmd = next
			}
			found++
		}
	}
	if found < 10 {
		t.Fatalf("only %d commands found in the docs; is the pattern still right?", found)
	}
}

// A command nobody can find from `toolips list` or the help is a drift too.
func TestEveryCommandHasHelp(t *testing.T) {
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, s := range c.Commands() {
			if s.Hidden || s.Name() == "completion" {
				continue
			}
			if s.Short == "" {
				t.Errorf("%s has no short help", s.CommandPath())
			}
			walk(s)
		}
	}
	walk(newRoot())
}

// The help of a type ends with one worked example, and the root ends with a
// "Start:" line.
func TestHelpShape(t *testing.T) {
	root := newRoot()
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.HasSubCommands() && c != root && c.Name() != "completion" && c.Example == "" {
			t.Errorf("%s has no worked example", c.CommandPath())
		}
		for _, s := range c.Commands() {
			walk(s)
		}
	}
	walk(root)
	if !strings.HasPrefix(root.Example, "Start:") {
		t.Errorf("the root help does not end with a Start: line: %q", root.Example)
	}
}

// The README's Uninstall section removes what toolips writes: the binary
// from both folders install.sh picks, every skill folder of
// `agent skill install` (also the copies of --project, with a line of their
// own), the config folder on each system and the staging folders.
func TestReadmeUninstallNamesWhatToolipsWrites(t *testing.T) {
	readme := repoFile(t, "README.md")
	i := strings.Index(readme, "\n## Uninstall\n")
	if i < 0 {
		t.Fatal("no \"## Uninstall\" section in README.md")
	}
	section := readme[i+1:]
	if j := strings.Index(section[1:], "\n## "); j >= 0 {
		section = section[:j+1]
	}
	install := repoFile(t, "install.sh")
	// The folder of settings, snippets, engines and runs on each system,
	// as confx.Dir finds it.
	want := []string{"/usr/local/bin/toolips", "~/.local/bin/toolips", "--project", ".toolips-stage-",
		"~/.config/toolips", `"$HOME/Library/Application Support/toolips"`, "$XDG_CONFIG_HOME/toolips", `%AppData%\toolips`}
	project := "rm -rf"
	for _, d := range skillDirs {
		want = append(want, "~/"+d+"/toolips")
		project += " " + d + "/toolips"
	}
	// A --project install has its own line, run in that project folder.
	want = append(want, project+"\n")
	for _, w := range want {
		if !strings.Contains(section, w) {
			t.Errorf("the Uninstall section does not name %q", w)
		}
	}
	for _, dir := range []string{`dir="/usr/local/bin"`, `dir="$HOME/.local/bin"`} {
		if !strings.Contains(install, dir) {
			t.Errorf("install.sh no longer installs into %s; update the Uninstall section", dir)
		}
	}
}

// The Install section names go install with the package that main.go is and
// the Go version that go.mod asks for, and the plan names it as a way in.
func TestDocsNameGoInstall(t *testing.T) {
	mod := repoFile(t, "go.mod")
	module := regexp.MustCompile(`(?m)^module (\S+)$`).FindStringSubmatch(mod)
	version := regexp.MustCompile(`(?m)^go (\S+)$`).FindStringSubmatch(mod)
	if module == nil || version == nil {
		t.Fatal("go.mod has no module or go line")
	}
	if _, err := os.Stat(filepath.Join("..", "..", "cmd", "toolips", "main.go")); err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(repoFile(t, "README.md"), "\n## Install\n")
	if !found {
		t.Fatal("no \"## Install\" section in README.md")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	for _, want := range []string{
		"\ngo install " + module[1] + "/cmd/toolips@latest\n",
		"[Go](https://go.dev/dl/) " + version[1] + " or newer",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the Install section of README.md does not say %q", want)
		}
	}
	if !strings.Contains(repoFile(t, "docs", "plan.md"), "`go install`") {
		t.Error("docs/plan.md does not name `go install`")
	}
}

// sweptDocs are the files a reader of the repository meets first.
var sweptDocs = [][]string{
	{"README.md"}, {"CONTRIBUTING.md"}, {"SECURITY.md"}, {"AGENTS.md"},
	{"skills", "toolips", "SKILL.md"}, {"docs", "plan.md"},
	{"docs", "design", "principles.md"}, {"docs", "design", "command-standard.md"},
	{"docs", "design", "code-layout.md"},
}

// "Coming soon" is the one word for what is not built yet. These words
// hedge about the state of the product, and a stable release has no use
// for them.
func TestDocsUseNoHedgingWords(t *testing.T) {
	re := regexp.MustCompile(`(?i)\b(planned|in testing|beta|early|preview|not yet|no date|roadmap)\b`)
	for _, file := range sweptDocs {
		for n, line := range strings.Split(repoFile(t, file...), "\n") {
			if m := re.FindString(line); m != "" {
				t.Errorf("%s:%d says %q; write what ships, and \"Coming soon\" for what does not", filepath.Join(file...), n+1, m)
			}
		}
	}
}

// Every link from these files to another file of the repository finds it.
func TestDocsLinksResolve(t *testing.T) {
	re := regexp.MustCompile(`\]\(([^)\s]+)\)`)
	found := 0
	for _, file := range sweptDocs {
		dir := filepath.Join(append([]string{"..", ".."}, file[:len(file)-1]...)...)
		for _, m := range re.FindAllStringSubmatch(repoFile(t, file...), -1) {
			target, _, _ := strings.Cut(m[1], "#")
			if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			found++
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(target))); err != nil {
				t.Errorf("%s links to %s, which is not in the repository", filepath.Join(file...), m[1])
			}
		}
	}
	if found < 10 {
		t.Fatalf("only %d links found; is the pattern still right?", found)
	}
}

// The "Works today" section of docs/plan.md names the newest release, the
// one on the NEWEST line of install.sh, so it does not go stale.
func TestPlanNamesTheNewestRelease(t *testing.T) {
	newest := regexp.MustCompile(`(?m)^NEWEST="(v[0-9.]+)"$`).FindStringSubmatch(repoFile(t, "install.sh"))
	if newest == nil {
		t.Fatal("install.sh has no NEWEST line")
	}
	plan := repoFile(t, "docs", "plan.md")
	i := strings.Index(plan, "\n## Works today\n")
	if i < 0 {
		t.Fatal("docs/plan.md has no \"## Works today\" section")
	}
	if want := "As of " + newest[1] + "."; !strings.HasPrefix(strings.TrimSpace(plan[i+len("\n## Works today\n"):]), want) {
		t.Errorf("the \"Works today\" section of docs/plan.md does not start with %q", want)
	}
}

// keptNames are the names of what Toolips writes in its own folder, taken
// from the code that writes them: the snippets folder, the settings file,
// and the engines and runs folders.
func keptNames(t *testing.T) []string {
	t.Helper()
	dir, err := confx.Dir()
	if err != nil {
		t.Fatal(err)
	}
	snippet, err := confx.SnippetPath("x")
	if err != nil {
		t.Fatal(err)
	}
	settings, err := confx.SettingsPath()
	if err != nil {
		t.Fatal(err)
	}
	engines, err := enginex.Root()
	if err != nil {
		t.Fatal(err)
	}
	runs, err := enginex.RunsRoot()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range []string{filepath.Dir(snippet), settings, engines, runs} {
		rel, err := filepath.Rel(dir, p)
		if err != nil || strings.Contains(rel, string(filepath.Separator)) || rel == ".." {
			t.Fatalf("%s is not directly in %s", p, dir)
		}
		names = append(names, rel)
	}
	return names
}

// noCacheOrLog matches a claim that Toolips keeps no cache or log, in any
// order: "no cache or log", "no log or cache", "no cache, log or secret",
// "keeps no log", "no logs".
var noCacheOrLog = regexp.MustCompile(`\bno (?:[a-z]+(?:,| or| and) )*(?:caches?|logs?)\b`)

// The README's "What Toolips keeps on disk" and its Uninstall steps name
// everything Toolips writes in its folder, and no longer say it keeps no
// cache or log (untrue since v1.4.0, which added the runs folder).
func TestReadmeNamesWhatToolipsKeeps(t *testing.T) {
	readme := repoFile(t, "README.md")
	bullet := bulletWith(t, readme, "What Toolips keeps on disk.")
	i := strings.Index(readme, "\n## Uninstall\n")
	if i < 0 {
		t.Fatal("no \"## Uninstall\" section in README.md")
	}
	uninstall := readme[i+1:]
	if j := strings.Index(uninstall[1:], "\n## "); j >= 0 {
		uninstall = uninstall[:j+1]
	}
	security := bulletWith(t, repoFile(t, "SECURITY.md"), "Toolips stores nothing on disk")
	for _, name := range keptNames(t) {
		for where, text := range map[string]string{"the bullet \"What Toolips keeps on disk\"": bullet, "the Uninstall section": uninstall, "SECURITY.md's storage item": security} {
			if !strings.Contains(text, "`"+name+"`") {
				t.Errorf("%s does not name `%s`, which Toolips writes", where, name)
			}
		}
	}
	for _, f := range sweptDocs {
		body := strings.ToLower(strings.Join(strings.Fields(repoFile(t, f...)), " "))
		if m := noCacheOrLog.FindString(body); m != "" {
			t.Errorf("%s says %q, but Toolips keeps the logs of long runs", filepath.Join(f...), m)
		}
	}
}

// A compare command answers exit 0 when its inputs differ, and both its
// help and the README's exit section say so plainly.
func TestCompareExitCodeIsDocumented(t *testing.T) {
	readme := strings.Join(strings.Fields(repoFile(t, "README.md")), " ")
	if !strings.Contains(readme, "gives exit 0 when its inputs differ") {
		t.Error("the README does not say a compare command gives exit 0 when its inputs differ")
	}
	for _, path := range [][]string{{"image", "compare"}, {"file", "compare"}, {"data", "json", "compare"}, {"data", "yaml", "compare"}, {"data", "csv", "compare"}} {
		cmd, _, err := newRoot().Find(path)
		if err != nil {
			t.Fatal(err)
		}
		if long := strings.Join(strings.Fields(cmd.Long), " "); !strings.Contains(long, "the exit code is 0") {
			t.Errorf("%v: the help does not say the exit code is 0 when the inputs differ", path)
		}
		if !strings.Contains(readme, "`"+strings.Join(path, " ")+"`") {
			t.Errorf("%v: not named in the README", path)
		}
	}
}

// PDF_PASSWORD_WRONG also answers a locked PDF given to a command that takes
// no password; the tables of exit codes say so, so the name does not
// mislead a reader who gave no password.
func TestDocsSayPDFPasswordCodeCoversALockedPDF(t *testing.T) {
	const want = "`PDF_PASSWORD_WRONG` (also a locked PDF given to a command that takes no password)"
	for _, f := range []string{"README.md", "skills/toolips/SKILL.md"} {
		if !strings.Contains(repoFile(t, f), want) {
			t.Errorf("%s does not say %q", f, want)
		}
	}
}

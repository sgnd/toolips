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
// a resolver, domain list asks crt.sh, and the two HTTP commands go through
// the proxy the environment names.
func TestReadmeSaysWhereTheNetworkGoes(t *testing.T) {
	bullet := bulletWith(t, repoFile(t, "README.md"), "the host you name")
	for _, want := range []string{
		"`network http show` follows redirects to other hosts",
		"`network dns show` and `network email check` ask your DNS resolver",
		"`network domain list` asks crt.sh",
		"`network http show` and `network domain list` use `HTTP_PROXY` or `HTTPS_PROXY` when set",
	} {
		if !strings.Contains(bullet, want) {
			t.Errorf("the README bullet about the network does not say %q: %q", want, bullet)
		}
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

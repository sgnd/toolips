package cli

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// shellCommands reads one line of an example as a shell does, as far as the
// examples go: the commands between pipes, each as its words. Single and
// double quotes keep a word together, and a # at the start of a word starts
// a comment. ok is false when a quote is not closed.
func shellCommands(line string) (cmds [][]string, ok bool) {
	var words []string
	var word strings.Builder
	inWord, quote := false, rune(0)
	end := func() {
		if inWord {
			words = append(words, word.String())
			word.Reset()
			inWord = false
		}
	}
read:
	for _, r := range line {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ':
			end()
		case r == '|':
			end()
			cmds, words = append(cmds, words), nil
		case r == '#' && !inWord:
			break read
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	end()
	return append(cmds, words), quote == 0
}

func TestShellCommands(t *testing.T) {
	for line, want := range map[string][][]string{
		`  toolips list`: {{"toolips", "list"}},
		`toolips image color convert "#ff8800"   # a colour`: {{"toolips", "image", "color", "convert", "#ff8800"}},
		`echo 'a | b' | toolips text query 'x|y'`:            {{"echo", "a | b"}, {"toolips", "text", "query", "x|y"}},
		`toolips text encode ""`:                             {{"toolips", "text", "encode", ""}},
	} {
		got, ok := shellCommands(line)
		if !ok || !slices.EqualFunc(got, want, slices.Equal[[]string]) {
			t.Errorf("%s: %q, closed %v; want %q", line, got, ok, want)
		}
	}
	if _, ok := shellCommands(`toolips text encode "a`); ok {
		t.Error("an open quote passed")
	}
}

// exampleCommand finds the command that args (the words after toolips) name
// in a new tree, and says what is wrong with its flags or its arguments. It
// runs nothing.
func exampleCommand(args []string) (*cobra.Command, error) {
	cmd, rest, err := newRoot().Find(args)
	if err != nil {
		return nil, err
	}
	cmd.InitDefaultHelpFlag()
	if err := cmd.ParseFlags(rest); err != nil {
		return cmd, err
	}
	if help, _ := cmd.Flags().GetBool("help"); help {
		return cmd, nil
	}
	if words := cmd.Flags().Args(); cmd.HasSubCommands() && len(words) > 0 {
		return cmd, unknownCommand(cmd, words[0])
	}
	return cmd, cmd.ValidateArgs(cmd.Flags().Args())
}

// Every command and every level has an example, each example names a
// command of the tree, real flags of it and as many arguments as it takes,
// and it stands in the help of that command, or of a level above it.
func TestEveryExampleNamesARealCommand(t *testing.T) {
	check := func(c *cobra.Command, lines []string) {
		own := 0
		for _, line := range lines {
			cmds, ok := shellCommands(line)
			if !ok {
				t.Errorf("%s: a quote is not closed in %q", c.CommandPath(), line)
			}
			for _, words := range cmds {
				if len(words) == 0 || words[0] != "toolips" {
					continue
				}
				got, err := exampleCommand(words[1:])
				if err != nil {
					t.Errorf("%s: the example %q does not run: %v", c.CommandPath(), line, err)
					continue
				}
				if !strings.HasPrefix(got.CommandPath()+" ", c.CommandPath()+" ") {
					t.Errorf("%s: the example %q is of %s", c.CommandPath(), line, got.CommandPath())
				}
				own++
			}
		}
		if own < len(lines) || own == 0 {
			t.Errorf("%s: %d lines of examples, %d toolips commands in them; want at least one, and one on every line", c.CommandPath(), len(lines), own)
		}
	}
	root := newRoot()
	title, start, _ := strings.Cut(root.Example, "\n")
	if title != "Start:" {
		t.Errorf("the root help ends with %q, not with a Start: list", title)
	}
	check(root, strings.Split(start, "\n"))
	walkTree(root, func(c *cobra.Command) { check(c, strings.Split(c.Example, "\n")) })
}

// The check above can fail: a name, a flag or a count that is wrong is found.
func TestExampleCommandFindsMistakes(t *testing.T) {
	for _, args := range [][]string{
		{"documnet", "pdf"},
		{"document", "pdf", "mrege", "a.pdf"},
		{"image", "strip", "a.jpg", "--no-such-flag"},
		{"image", "resize", "a.jpg", "--width", "wide"},
		{"image", "compare", "a.png"},
	} {
		if _, err := exampleCommand(args); err == nil {
			t.Errorf("%v passed", args)
		}
	}
}

// The help as a person sees it: the root ends with the Start list, a command
// with its examples, and -o says what auto is.
func TestHelpShowsStartExamplesAndAuto(t *testing.T) {
	help := func(args ...string) string {
		t.Helper()
		var b bytes.Buffer
		root := newRoot()
		root.SetOut(&b)
		root.SetArgs(append(args, "--help"))
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	const auto = "auto is text at a terminal and JSON when piped"
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "\n\nStart:\n  toolips list "},
		{[]string{"document", "pdf"}, "\n\nExamples:\n  toolips document pdf merge "},
		{[]string{"image", "strip"}, "\n\nExamples:\n  toolips image strip "},
	} {
		got := help(c.args...)
		if !strings.Contains(got, c.want) || !strings.Contains(got, auto) {
			t.Errorf("%v --help: want %q and %q in:\n%s", c.args, c.want, auto, got)
		}
	}
}

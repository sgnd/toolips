package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/sgnd/toolips/internal/out"
)

// schemaFlag is one flag of a command, as `toolips schema` prints it.
type schemaFlag struct {
	Name      string `json:"name"`
	Shorthand string `json:"shorthand,omitempty"`
	Type      string `json:"type"`
	Default   string `json:"default"`
	Usage     string `json:"usage"`
	// TierWhen names the tier a flag lowers the command to.
	TierWhen string `json:"tier_when,omitempty"`
}

// schemaCommand is one command of the capability table.
type schemaCommand struct {
	Path  string `json:"path"`
	ID    string `json:"id"`
	Type  string `json:"type,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Area  string `json:"area,omitempty"`
	Verb  string `json:"verb"`
	Use   string `json:"use"`
	Short string `json:"short"`
	Tier  string `json:"tier"`
	Needs string `json:"needs,omitempty"`
	Batch int    `json:"batch"`
	Field string `json:"field,omitempty"`
	// Results: the command answers one result per input in data.results.
	Results bool         `json:"results,omitempty"`
	Flags   []schemaFlag `json:"flags"`
}

type schemaOut struct {
	GlobalFlags []schemaFlag    `json:"global_flags"`
	Commands    []schemaCommand `json:"commands"`
}

func (s schemaOut) Text() string {
	var b strings.Builder
	for _, c := range s.Commands {
		fmt.Fprintf(&b, "%-34s %-8s %s\n", c.Path, c.Tier, c.Short)
	}
	return b.String()
}

// schemaFlags lists the flags of fs that are not in skip. --help is left
// out: every command has it.
func schemaFlags(fs *pflag.FlagSet, skip *pflag.FlagSet) []schemaFlag {
	flags := []schemaFlag{}
	fs.VisitAll(func(f *pflag.Flag) {
		if f.Name == "help" || (skip != nil && skip.Lookup(f.Name) != nil) {
			return
		}
		flags = append(flags, schemaFlag{
			Name: f.Name, Shorthand: f.Shorthand, Type: f.Value.Type(),
			Default: f.DefValue, Usage: f.Usage, TierWhen: first(f.Annotations["tier"]),
		})
	})
	return flags
}

func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// cmdSchema prints the capability table with the flags of each command.
// `toolips schema document pdf` prints one subtree: the words match the
// path from its start.
func cmdSchema() *cobra.Command {
	return &cobra.Command{
		Long: `Print every command with its flags and tier, as JSON, or only those under
TYPE, KIND and VERB. "completion" is not in it: it prints a shell script
for your shell, not an answer.`,
		Example: `  toolips schema -o json
  toolips schema document pdf -o json`,
		Args: cobra.MaximumNArgs(maxDepth),
		RunE: func(cmd *cobra.Command, prefix []string) error {
			root := cmd.Root()
			res := schemaOut{GlobalFlags: schemaFlags(root.PersistentFlags(), nil), Commands: []schemaCommand{}}
			for _, c := range sortedCaps() {
				words := c.words()
				if !hasPrefix(words, prefix) {
					continue
				}
				leaf, _, err := root.Find(words)
				if err != nil || leaf == nil {
					return out.E(out.CodeCommandFailed, "this is a bug in Toolips; report it", "the table names %q, but the tree has no such command", c.path())
				}
				t, _ := tierOf(c)
				res.Commands = append(res.Commands, schemaCommand{
					Path: c.path(), ID: strings.Join(words, "."), Type: c.Type, Kind: c.Kind, Area: c.Area, Verb: c.Verb,
					Use: strings.TrimSpace("toolips " + c.path() + " " + c.Use), Short: c.Short, Tier: string(t),
					Needs: c.Needs, Batch: c.Batch, Field: leaf.Annotations["field"], Results: c.Results,
					Flags: schemaFlags(leaf.Flags(), root.PersistentFlags()),
				})
			}
			if len(res.Commands) == 0 {
				return out.Usage("no command starts with %q", strings.Join(prefix, " "))
			}
			return done(cmd, res)
		},
	}
}

func hasPrefix(words, prefix []string) bool {
	if len(prefix) > len(words) {
		return false
	}
	for i, p := range prefix {
		if words[i] != p {
			return false
		}
	}
	return true
}

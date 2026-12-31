package cli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

// cmdList lists the top level of the tree with what is under each name. It
// reads the tree, so it cannot drift from the commands.
func cmdList() *cobra.Command {
	return &cobra.Command{
		Example: `  toolips list
  toolips list -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var items []listItem
			for _, c := range cmd.Root().Commands() {
				if !c.IsAvailableCommand() {
					continue
				}
				item := listItem{Command: c.Name(), Description: c.Short}
				for _, ch := range c.Commands() {
					if ch.IsAvailableCommand() {
						item.Contains = append(item.Contains, ch.Name())
					}
				}
				sort.Strings(item.Contains)
				items = append(items, item)
			}
			sort.Slice(items, func(i, j int) bool { return items[i].Command < items[j].Command })
			return done(cmd, listOut{Commands: items})
		},
	}
}

type listItem struct {
	Command     string   `json:"command"`
	Contains    []string `json:"contains,omitempty"`
	Description string   `json:"description"`
}

type listOut struct {
	Commands []listItem `json:"commands"`
}

func (l listOut) Text() string {
	var b strings.Builder
	for _, c := range l.Commands {
		if len(c.Contains) == 0 {
			fmt.Fprintf(&b, "%-10s  %s\n", c.Command, c.Description)
			continue
		}
		fmt.Fprintf(&b, "%-10s  %s (%s)\n", c.Command, c.Description, strings.Join(c.Contains, ", "))
	}
	return b.String()
}

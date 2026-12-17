package cli

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/sgnd/toolips/internal/out"
)

// agentEnv are variables that the hosts of AI agents set in the programs
// they start. One of them set means an agent called toolips.
var agentEnv = []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "CODEX_SANDBOX", "GEMINI_CLI", "CURSOR_AGENT", "CI"}

// callerIsAgent says whether an AI agent, or a run with nobody at a
// terminal, called toolips. Tests replace it. A caller that is not a person
// at a terminal gets the stops that need a person.
var callerIsAgent = func() bool {
	for _, k := range agentEnv {
		if os.Getenv(k) != "" {
			return true
		}
	}
	return !term.IsTerminal(int(os.Stdin.Fd()))
}

// requirePerson stops an agent at a command only a person may run.
// runInstead names what the person runs.
func requirePerson(cmd *cobra.Command, runInstead string) error {
	if !callerIsAgent() {
		return nil
	}
	if out.P.DryRun {
		out.P.Need("a person")
		return nil
	}
	return out.E(out.CodeNeedsPerson, "ask the user to run "+runInstead+" themselves", "this needs a person: an agent may not run it")
}

// confirmReplace is the stop for a write that replaces more than three
// files. A person at a terminal is asked; an agent needs --yes, which it
// may use only after the user agreed.
func confirmReplace(cmd *cobra.Command, n int, where string) error {
	if n <= 3 {
		return nil
	}
	if yes, _ := cmd.Flags().GetBool("yes"); yes {
		return nil
	}
	if out.P.DryRun {
		out.P.Need("--yes")
		return nil
	}
	if callerIsAgent() {
		return out.E(out.CodeConfirmRequired, "check with --dry-run, ask the user; once they agree, run it again with "+rerun("--yes"), "this replaces %d files in %s", n, where)
	}
	fmt.Fprintf(os.Stderr, "This replaces %d files in %s. Continue? [y/N] ", n, where)
	line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a == "y" || a == "yes" {
		return nil
	}
	return out.E(out.CodeConfirmRequired, "run it again and answer y, or choose another --to-dir", "nothing was replaced: you answered no")
}

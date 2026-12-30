package cli

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/procx"
)

// stdinIsTerminal says whether standard input is a terminal. Tests replace it.
var stdinIsTerminal = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

// parentAgent names the AI agent among the processes above toolips, or is
// "". Tests replace it.
var parentAgent = procx.ParentAgent

// callerIsAgent says whether an AI agent, or a run with nobody at a
// terminal, called toolips: an agent variable is set, standard input is no
// terminal, or a process above toolips is an agent's. Tests replace it. A
// caller that is not a person at a terminal gets the stops that need a
// person.
var callerIsAgent = func() bool { return notPersonBecause() != "" }

// notPersonBecause names the test of the person check that the caller
// failed, or is "" for a person at a terminal.
func notPersonBecause() string {
	if v := procx.EnvAgent(os.Getenv); v != "" {
		return "the variable " + v + " is set"
	}
	if !stdinIsTerminal() {
		return "standard input is not a terminal"
	}
	if p := parentAgent(); p != "" {
		return p + " runs above Toolips"
	}
	return ""
}

// guardTier is the stop that the tier table gives a command, run before the
// command. A person-tier command is for a person unless a flag lowers its
// tier to change, and only while its value is true: --project=false does not
// lower it. It runs in the root PersistentPreRunE; a subcommand that defines
// its own PersistentPreRun would drop it, and a test forbids that.
// A command without a tier never runs.
func guardTier(cmd *cobra.Command) error {
	path := cmd.Annotations["path"]
	if path == "" {
		return nil
	}
	for _, c := range caps {
		if c.path() != path {
			continue
		}
		t, ok := tierOf(c)
		if !ok {
			return out.E(out.CodeCommandFailed, "report it as a bug in Toolips", "the table has no tier for %q", path)
		}
		if t != tierPerson {
			return nil
		}
		lowered, lowering := false, ""
		cmd.Flags().VisitAll(func(f *pflag.Flag) {
			if len(f.Annotations["lowers"]) > 0 && f.Annotations["lowers"][0] == string(tierPerson) {
				lowering = "--" + f.Name
				lowered = lowered || (f.Changed && f.Value.String() == "true")
			}
		})
		if lowered {
			return nil
		}
		return requirePerson(cmd, lowering)
	}
	return nil
}

// personCheck says what the person tier checks, in the words of the help,
// the README, AGENTS.md and the skill. A test holds them to it.
const personCheck = `Toolips counts its caller as a person only when standard input is a
terminal, no agent variable it knows is set, and no agent program it knows
runs above it. Any other caller gets NEEDS_PERSON. A program that gives
itself a terminal and controls its own environment is not told apart from a
person: Toolips asks for no password or fingerprint.`

// requirePerson stops an agent at a command only a person may run. The
// person runs the same command; lowering, when set, is the flag with which
// an agent may run it itself.
func requirePerson(cmd *cobra.Command, lowering string) error {
	if !callerIsAgent() {
		return nil
	}
	if out.P.DryRun {
		out.P.Need("a person")
		return nil
	}
	why := notPersonBecause()
	hint := "ask the user to run " + rerun() + " themselves"
	switch {
	case strings.HasPrefix(why, "the variable "):
		v := strings.TrimSuffix(strings.TrimPrefix(why, "the variable "), " is set")
		hint = "a person runs " + rerun() + " in a terminal where " + v + " is not set; or " + hint
	case why == "standard input is not a terminal":
		hint = "run " + rerun() + " in a terminal with nothing piped in; or " + hint
	}
	if lowering != "" {
		hint += "; an agent may run " + rerun(lowering) + " instead"
	}
	if why == "" {
		return out.E(out.CodeNeedsPerson, hint, "this needs a person: an agent may not run it")
	}
	return out.E(out.CodeNeedsPerson, hint, "this needs a person at a terminal: %s", why)
}

// confirmReplace is the stop for a write that replaces more than three
// files (see confirm).
func confirmReplace(cmd *cobra.Command, n int, where string) error {
	if n <= 3 {
		return nil
	}
	return confirm(cmd,
		fmt.Sprintf("This replaces %d files in %s.", n, where),
		out.E(out.CodeConfirmRequired, "check with --dry-run, ask the user; once they agree, run it again with "+rerun("--yes"), "this replaces %d files in %s", n, where),
		out.E(out.CodeConfirmRequired, "run it again and answer y, or choose another --to-dir", "nothing was replaced: you answered no"))
}

// confirm is the stop before a change that a person has to agree to. With
// --yes it passes. A dry run passes too, and records that the real run needs
// --yes. A person at a terminal is asked the question and passes on y. An
// agent gets stop: it may add --yes only after the user agreed. A person who
// answers no gets declined.
func confirm(cmd *cobra.Command, question string, stop, declined *out.Error) error {
	if yes, _ := cmd.Flags().GetBool("yes"); yes {
		return nil
	}
	if out.P.DryRun {
		out.P.Need("--yes")
		return nil
	}
	if callerIsAgent() {
		return stop
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "%s Continue? [y/N] ", out.SafeText(question))
	line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a == "y" || a == "yes" {
		return nil
	}
	return declined
}

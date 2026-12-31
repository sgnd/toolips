package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/enginex"
	"github.com/sgnd/toolips/internal/out"
)

// The long-run session: a command that runs an engine checks its input
// here, then the engine runs in a child process (enginex.Start). The
// command waits up to --wait for the child's answer and prints it; after
// that it answers RUN_WAIT_TIMEOUT with the run's ID, and `--attach ID`
// comes back to it. `toolips status` lists the runs.

// errDetached says the engine goes on in a long run; the session waits.
var errDetached = errors.New("the engine runs in a long run")

// longRuns says the engine runs in a child process. Tests of one command
// turn it off; Windows has no long runs.
var longRuns = enginex.RunsSupported

// runChild is the run this process is the child of, or nil.
var runChild *enginex.Child

// started is the run this process started last.
var started enginex.Run

// pollEvery is how often a wait looks at the run again.
const pollEvery = 50 * time.Millisecond

const sessionHelp = `The engine runs in a process of its own. The command waits up to --wait
(90s by default) and prints the run's answer. A run that takes longer
goes on: the command answers RUN_WAIT_TIMEOUT (exit 7) with the run's ID,
its state and its log, and --attach ID waits again (--offset N reads the
log from byte N), prints the run's answer when it ends and removes the
run. --attach ID --stop stops the run; --attach ID --remove removes an
ended one. One engine runs at a time; a second run waits and says it is
queued. Runs live in "runs" in the folder of Toolips' own files; an ended
run nobody comes back to is removed after 7 days. On Windows the command
runs in the foreground and --attach is refused.`

type session struct {
	wait         time.Duration
	attach       string
	offset       int
	stop, remove bool
}

// addSession gives an engine command the session flags and help.
func addSession(leaf *cobra.Command) {
	s := &session{}
	f := leaf.Flags()
	f.DurationVar(&s.wait, "wait", 90*time.Second, flagDict["wait"].usage)
	f.StringVar(&s.attach, "attach", "", flagDict["attach"].usage)
	f.IntVar(&s.offset, "offset", 0, flagDict["offset"].usage)
	f.BoolVar(&s.stop, "stop", false, flagDict["stop"].usage)
	f.BoolVar(&s.remove, "remove", false, flagDict["remove"].usage)
	leaf.Long += "\n\n" + sessionHelp
	args, run := leaf.Args, leaf.RunE
	leaf.Args = func(cmd *cobra.Command, a []string) error {
		if s.attach != "" || args == nil {
			return nil
		}
		return args(cmd, a)
	}
	leaf.RunE = func(cmd *cobra.Command, a []string) error { return s.run(cmd, a, run) }
}

func (s *session) run(cmd *cobra.Command, args []string, run func(*cobra.Command, []string) error) error {
	switch {
	case s.wait < 0:
		return out.Usage("--wait is %s; give 0 or more, such as 90s or 10m", s.wait)
	case s.offset < 0:
		return out.Usage("--offset is %d; give 0 or more", s.offset)
	case s.attach == "" && (s.stop || s.remove || cmd.Flags().Changed("offset")):
		return out.Usage("--stop, --remove and --offset go with --attach ID")
	case s.stop && s.remove:
		return out.Usage("give --stop or --remove, not both")
	case s.attach != "" && !enginex.RunsSupported:
		return out.Usage("this system has no long runs: the command runs in the foreground")
	case s.attach != "" && len(args) > 0:
		return out.Usage("--attach takes no input; give only the ID")
	case s.stop:
		return s.stopRun(cmd)
	case s.remove:
		if err := enginex.RemoveRun(s.attach); err != nil {
			return runError(cmd, s.attach, err)
		}
		return done(cmd, runOut{ID: s.attach, State: "removed"})
	case s.attach != "":
		return s.follow(cmd, s.attach, int64(s.offset))
	}
	err := run(cmd, args)
	if !errors.Is(err, errDetached) {
		return err
	}
	defer child.Store(nil)
	return s.follow(cmd, started.ID, 0)
}

// startRun starts the long run of the command that runs now: this same
// binary with the same arguments and output format.
func startRun() error {
	self, err := selfPath()
	if err == nil {
		args := append(slices.Clone(invoked), "-o", out.P.Format)
		if out.P.Pretty {
			args = append(args, "--pretty")
		}
		name, _ := running.Load().(string)
		name = strings.ReplaceAll(name, ".", " ")
		var c *exec.Cmd
		if started, c, err = enginex.Start(name, self, args); err == nil {
			child.Store(c) // a signal while it waits stops the run too
			go func() { _ = c.Wait() }()
			return errDetached
		}
	}
	if errors.Is(err, enginex.ErrUnsafeDir) {
		return engineDirError(err)
	}
	return out.E(out.CodeWriteFailed, "check that the folder of Toolips' own files can be written", "cannot start the run: %v", err)
}

// handedOff says err ends the command's own work: the run went on in a
// long run, or could not start.
func handedOff(err error) bool {
	var oe *out.Error
	return errors.Is(err, errDetached) || errors.As(err, &oe)
}

type runOut struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Offset int64  `json:"offset"` // where the next --offset reads the log
	Log    string `json:"log"`
}

func (r runOut) Text() string {
	return "run " + r.ID + ": " + r.State + "\n" + r.Log
}

// follow waits up to --wait for run id to end, then prints its answer and
// removes it; a run still going answers RUN_WAIT_TIMEOUT with its log.
func (s *session) follow(cmd *cobra.Command, id string, offset int64) error {
	deadline := time.Now().Add(s.wait)
	for {
		r, err := enginex.Look(id)
		if err != nil {
			return runError(cmd, id, err)
		}
		if !r.Alive() {
			return replay(cmd, r)
		}
		if !time.Now().Before(deadline) {
			res := runOut{ID: id, State: r.State}
			if res.Log, res.Offset, err = enginex.ReadLog(id, offset); err != nil {
				return runError(cmd, id, err)
			}
			return softFail(cmd, res, out.E(out.CodeRunWaitTimeout,
				fmt.Sprintf("run `toolips %s --attach %s --offset %d` to wait again", cmd.Annotations["path"], id, res.Offset),
				"run %s is %s after %s", id, r.State, s.wait))
		}
		time.Sleep(pollEvery)
	}
}

// replay prints the answer of an ended run as its own, with its exit
// code, and removes the run.
func replay(cmd *cobra.Command, r enginex.Run) error {
	if r.State == enginex.StateLost {
		return out.E(out.CodeCommandFailed, fmt.Sprintf("run `toolips %s --attach %s --remove`, then run the command again", cmd.Annotations["path"], r.ID),
			"run %s ended without an answer: it was killed or crashed", r.ID)
	}
	stdout, stderr, err := enginex.Answer(r.ID)
	if err != nil {
		return runError(cmd, r.ID, err)
	}
	if !out.P.TextToo {
		// The run was started by a step of snippet exec, but this caller is
		// none: the text form of the answer is not for it.
		stderr, _, _ = bytes.Cut(stderr, []byte(out.TextMark))
	}
	errW := out.P.Err
	if errW == nil {
		errW = os.Stderr
	}
	_, _ = out.P.W.Write(stdout)
	_, _ = errW.Write(stderr)
	_ = enginex.RemoveRun(r.ID)
	return exitCode(r.Exit)
}

func (s *session) stopRun(cmd *cobra.Command) error {
	r, err := enginex.Stop(s.attach)
	if err != nil {
		return runError(cmd, s.attach, err)
	}
	for deadline := time.Now().Add(s.wait); r.Alive() && time.Now().Before(deadline); time.Sleep(pollEvery) {
		if r, err = enginex.Look(s.attach); err != nil {
			return runError(cmd, s.attach, err)
		}
	}
	return done(cmd, runOut{ID: r.ID, State: r.State})
}

func runError(cmd *cobra.Command, id string, err error) error {
	switch {
	case errors.Is(err, enginex.ErrNoRun):
		return out.E(out.CodeInputNotFound, "run `toolips status` to list the runs", "%v", err)
	case errors.Is(err, enginex.ErrRunning):
		return out.Usage("run %s is still going; stop it first with `toolips %s --attach %s --stop`", id, cmd.Annotations["path"], id)
	case errors.Is(err, enginex.ErrUnsafeDir):
		return engineDirError(err)
	}
	return out.E(out.CodeReadFailed, "check the folder of Toolips' own files", "run %s: %v", id, err)
}

type statusOut struct {
	Runs []enginex.Run `json:"runs"`
}

func (s statusOut) Text() string {
	if len(s.Runs) == 0 {
		return "no runs\n"
	}
	var b strings.Builder
	for _, r := range s.Runs {
		state := r.State
		if !r.Alive() && r.State != enginex.StateLost {
			state += fmt.Sprintf(" (exit %d)", r.Exit)
		}
		fmt.Fprintf(&b, "%s  %s  %s  started %s\n", r.ID, r.Command, state, r.Started.Local().Format(time.DateTime))
	}
	return b.String()
}

func cmdStatus() *cobra.Command {
	return &cobra.Command{
		Long: `List the long runs of the commands that run an engine, newest first:
the queued and running ones, and the ended ones nobody has come back to
with --attach. It only shows; it stops and removes nothing. On Windows,
where commands run in the foreground, it is refused.`,
		Example: `  toolips status
  toolips status -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !enginex.RunsSupported {
				return out.Usage("this system has no long runs: commands run in the foreground")
			}
			runs, err := enginex.List()
			if err != nil {
				return runError(cmd, "", err)
			}
			return done(cmd, statusOut{Runs: runs})
		},
	}
}

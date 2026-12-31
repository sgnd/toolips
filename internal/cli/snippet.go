package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/confx"
	"github.com/sgnd/toolips/internal/out"
)

const snippetHelp = `A snippet is a saved list of Toolips commands. Each step is one command as
you type it after "toolips", such as "image compress --quality 70". No shell
reads a step: there is no expansion of *, ~ or $VARS, no pipes, and no other
program runs. A step may not be a snippet command, or a command only a
person may run.

Snippets are files in the folder "toolips/snippets" inside your config folder
(~/.config on Linux, ~/Library/Application Support on macOS, %AppData% on
Windows), one JSON file each, mode 0600 in a folder of mode 0700. On Windows
the file takes the access rules of its folder, which is in your profile.

The tier of a snippet says what it may do: "read" steps only look and run
at once; "confirm" steps write files or use the network, and the snippet
needs a yes; "safety" steps change a safety setting, and need a yes too.`

// tierWords explains a snippet's tier in the text answers. A snippet is
// read, confirm or safety (snippetPlan).
var tierWords = map[string]string{
	string(tierRead):    "only looks",
	string(tierConfirm): "needs a yes",
	string(tierSafety):  "needs a yes",
}

// tierText is "tier NAME: what it means".
func tierText(t string) string {
	if w := tierWords[t]; w != "" {
		return "tier " + t + ": " + w
	}
	return "tier " + t
}

// stepWords splits the text of --step into arguments: on spaces, with text
// in single or double quotes kept as one argument. Nothing is expanded.
func stepWords(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	in, quote := false, rune(0)
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ' || r == '\t':
			if in {
				args = append(args, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("a quote in %q is not closed", s)
	}
	if in {
		args = append(args, cur.String())
	}
	return args, nil
}

// stepInfo is what a step runs: its command, tier and whether it uses the
// network.
type stepInfo struct {
	Args    []string `json:"args"`
	Command string   `json:"command"`
	Tier    string   `json:"tier"`
	Network bool     `json:"network,omitempty"`
}

var tierRank = map[tier]int{tierRead: 0, tierChange: 1, tierConfirm: 2, tierSafety: 3, tierPerson: 4}

// checkStep finds the command of a step in the table, and refuses a step
// that names none, a snippet command, a command only a person may run, or
// a flag the snippet gives itself (--yes, -o).
func checkStep(n int, args []string) (stepInfo, error) {
	var best *capability
	for i := range caps {
		w := caps[i].words()
		if len(w) <= len(args) && strings.Join(args[:len(w)], " ") == strings.Join(w, " ") {
			if best == nil || len(w) > len(best.words()) {
				best = &caps[i]
			}
		}
	}
	if best == nil {
		return stepInfo{}, fmt.Errorf("step %d (%s) names no Toolips command", n, strings.Join(args, " "))
	}
	if best.Type == "snippet" {
		return stepInfo{}, fmt.Errorf("step %d runs a snippet command; a snippet does not run snippets", n)
	}
	t, _ := tierOf(*best)
	if t == tierPerson {
		return stepInfo{}, fmt.Errorf("step %d (%s) is for a person only and cannot be saved in a snippet", n, best.path())
	}
	for _, a := range args[len(best.words()):] {
		name, _, _ := strings.Cut(a, "=")
		switch name {
		case "--yes", "-y", "--output", "-o", "--":
			return stepInfo{}, fmt.Errorf("step %d gives %s; the snippet sets it itself (--yes when you approve the run, -o json to read each result)", n, name)
		}
		// Short flags can be joined (-yo); any group that holds y or o sets
		// what the snippet sets itself. A negative number is a value.
		if len(a) > 1 && a[0] == '-' && a[1] != '-' && (a[1] < '0' || a[1] > '9') && strings.ContainsAny(strings.SplitN(a[1:], "=", 2)[0], "yo") {
			return stepInfo{}, fmt.Errorf("step %d gives %s, which holds -y or -o; the snippet sets them itself", n, a)
		}
	}
	net := best.Type == "network" || best.Type == "web"
	for _, a := range args {
		if a == "--breach" || strings.HasPrefix(a, "--breach=") {
			net = true
		}
	}
	return stepInfo{Args: args, Command: best.path(), Tier: string(t), Network: net}, nil
}

// snippetPlan checks every step and returns them with the tier of the
// snippet: the highest tier of its steps, and at least confirm when a
// step writes or uses the network.
func snippetPlan(s *confx.Snippet) ([]stepInfo, tier, error) {
	top := tierRead
	var steps []stepInfo
	for i, a := range s.Steps {
		st, err := checkStep(i+1, a)
		if err != nil {
			return nil, "", err
		}
		t := tier(st.Tier)
		if tierRank[t] > tierRank[top] {
			top = t
		}
		if (t == tierChange || st.Network) && tierRank[top] < tierRank[tierConfirm] {
			top = tierConfirm
		}
		steps = append(steps, st)
	}
	return steps, top, nil
}

func stepsFromFlags(texts []string) ([][]string, error) {
	var steps [][]string
	for i, s := range texts {
		args, err := stepWords(s)
		if err != nil {
			return nil, out.Usage("--step %d: %v", i+1, err)
		}
		if len(args) == 0 {
			return nil, out.Usage("--step %d is empty", i+1)
		}
		steps = append(steps, args)
	}
	return steps, nil
}

// storeError is the answer for an error of the snippet or settings files.
func storeError(err error, name string) error {
	var oe *out.Error
	switch {
	case errors.As(err, &oe):
		return oe
	case errors.Is(err, confx.ErrNotFound):
		return out.E(out.CodeInputNotFound, "run `toolips snippet list` to see the saved snippets", "no snippet is called %q", name)
	case errors.Is(err, fs.ErrExist):
		return out.E(out.CodeOutputExists, "choose another name, or remove that snippet first with `toolips snippet remove`", "a snippet is already called %q", name)
	case errors.Is(err, confx.ErrInvalid):
		return out.E(out.CodeJSONInvalid, "fix or remove that file; `toolips snippet show` names it", "%v", err)
	}
	return out.E(out.CodeWriteFailed, "check that your config folder can be written", "%v", err)
}

func checkName(name string) error {
	if err := confx.CheckName(name); err != nil {
		return out.Usage("%v", err)
	}
	return nil
}

type snippetOut struct {
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Tier        string     `json:"tier"`
	Steps       []stepInfo `json:"steps"`
	File        string     `json:"file"`
	Note        string     `json:"note,omitempty"`
}

func (s snippetOut) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s)\n", s.Name, tierText(s.Tier))
	if s.Description != "" {
		b.WriteString(s.Description + "\n")
	}
	for i, st := range s.Steps {
		fmt.Fprintf(&b, "  %d. toolips %s\n", i+1, strings.Join(st.Args, " "))
	}
	b.WriteString("file: " + s.File + "\n")
	if s.Note != "" {
		b.WriteString(s.Note + "\n")
	}
	return b.String()
}

func snippetResult(s *confx.Snippet, note string) (snippetOut, error) {
	steps, t, err := snippetPlan(s)
	if err != nil {
		return snippetOut{}, err
	}
	p, err := confx.SnippetPath(s.Name)
	if err != nil {
		return snippetOut{}, err
	}
	return snippetOut{Name: s.Name, Description: s.Description, Tier: string(t), Steps: steps, File: p, Note: note}, nil
}

func snippetCreate() *cobra.Command {
	var steps []string
	var desc string
	cmd := &cobra.Command{
		Long: `Save a snippet: a name and one --step for each command, in order.

` + snippetHelp,
		Example: `  toolips snippet create shrink --step "image strip" --step "image compress --quality 70"
  toolips snippet create sums --step "file hash --algo sha512" --description "SHA-512 of files"`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if err := checkName(name); err != nil {
				return err
			}
			if len(steps) == 0 {
				return out.Usage("give at least one --step")
			}
			list, err := stepsFromFlags(steps)
			if err != nil {
				return err
			}
			s := &confx.Snippet{Version: confx.Version, Name: name, Description: desc, Steps: list}
			if err := s.Check(); err != nil {
				return out.Usage("%v", err)
			}
			res, err := snippetResult(s, "")
			if err != nil {
				return out.Usage("%v", err)
			}
			if ok, err := confx.SnippetExists(name); err != nil || ok {
				if err == nil {
					err = fs.ErrExist
				}
				return storeError(err, name)
			}
			if g.dryRun {
				res.Note = "would save this snippet"
				return done(cmd, res)
			}
			if err := confx.SaveSnippet(s); err != nil {
				return storeError(err, name)
			}
			return done(cmd, res)
		},
	}
	addStepFlags(cmd, &steps, &desc)
	return cmd
}

func addStepFlags(cmd *cobra.Command, steps *[]string, desc *string) {
	cmd.Flags().StringArrayVar(steps, "step", nil, flagDict["step"].usage)
	cmd.Flags().StringVar(desc, "description", "", flagDict["description"].usage)
}

func snippetEdit() *cobra.Command {
	var steps []string
	var desc string
	cmd := &cobra.Command{
		Long: `Change a saved snippet: --step given once or more replaces all its steps,
and --description replaces its description.

` + snippetHelp,
		Example: `  toolips snippet edit shrink --step "image compress --quality 60"`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if err := checkName(name); err != nil {
				return err
			}
			if len(steps) == 0 && !cmd.Flags().Changed("description") {
				return out.Usage("give --step or --description: the change to make")
			}
			s, err := confx.LoadSnippet(name)
			if err != nil {
				return storeError(err, name)
			}
			if len(steps) > 0 {
				if s.Steps, err = stepsFromFlags(steps); err != nil {
					return err
				}
			}
			if cmd.Flags().Changed("description") {
				s.Description = desc
			}
			if err := s.Check(); err != nil {
				return out.Usage("%v", err)
			}
			res, err := snippetResult(s, "")
			if err != nil {
				return out.Usage("%v", err)
			}
			if g.dryRun {
				res.Note = "would save this snippet"
				return done(cmd, res)
			}
			if err := confx.SaveSnippet(s); err != nil {
				return storeError(err, name)
			}
			return done(cmd, res)
		},
	}
	addStepFlags(cmd, &steps, &desc)
	return cmd
}

func snippetShow() *cobra.Command {
	return &cobra.Command{
		Long: `Show a saved snippet: its steps, its tier and its file.

` + snippetHelp,
		Example: `  toolips snippet show shrink`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkName(args[0]); err != nil {
				return err
			}
			s, err := confx.LoadSnippet(args[0])
			if err != nil {
				return storeError(err, args[0])
			}
			res, err := snippetResult(s, "")
			if err != nil {
				return out.E(out.CodeJSONInvalid, "change it with `toolips snippet edit`", "snippet %q: %v", s.Name, err)
			}
			return done(cmd, res)
		},
	}
}

type snippetListOut struct {
	Snippets []snippetOut     `json:"snippets"`
	Bad      []snippetBadFile `json:"unreadable,omitempty"`
	Count    int              `json:"count"`
}

type snippetBadFile struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

func (l snippetListOut) Text() string {
	if l.Count == 0 && len(l.Bad) == 0 {
		return "no snippets saved\n"
	}
	var b strings.Builder
	for _, s := range l.Snippets {
		unit := "steps"
		if len(s.Steps) == 1 {
			unit = "step"
		}
		fmt.Fprintf(&b, "%-20s %d %s, %s", s.Name, len(s.Steps), unit, tierText(s.Tier))
		if s.Description != "" {
			b.WriteString("  " + s.Description)
		}
		b.WriteString("\n")
	}
	for _, x := range l.Bad {
		fmt.Fprintf(&b, "%-20s cannot be read: %s\n", x.Name, x.Error)
	}
	return b.String()
}

func snippetList() *cobra.Command {
	return &cobra.Command{
		Long: `List the saved snippets with their steps and tier. A file that cannot be
read is listed with the reason, and the others are still listed.

` + snippetHelp,
		Example: `  toolips snippet list`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			list, bad, err := confx.ListSnippets()
			if err != nil {
				return out.E(out.CodeReadFailed, "check that your config folder can be read", "%v", err)
			}
			res := snippetListOut{Snippets: []snippetOut{}}
			for _, s := range list {
				o, err := snippetResult(s, "")
				if err != nil {
					bad[s.Name] = err
					continue
				}
				res.Snippets = append(res.Snippets, o)
			}
			for name, e := range bad {
				res.Bad = append(res.Bad, snippetBadFile{Name: name, Error: e.Error()})
			}
			sort.Slice(res.Bad, func(i, j int) bool { return res.Bad[i].Name < res.Bad[j].Name })
			res.Count = len(res.Snippets)
			return done(cmd, res)
		},
	}
}

type snippetNameOut struct {
	Name string `json:"name"`
	From string `json:"from,omitempty"`
	Note string `json:"note"`
}

func (s snippetNameOut) Text() string { return s.Note + "\n" }

func snippetRename() *cobra.Command {
	return &cobra.Command{
		Long: `Give a saved snippet a new name. A name that another snippet has is
refused: OUTPUT_EXISTS (exit 8).

` + snippetHelp,
		Example: `  toolips snippet rename shrink small-photos`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, n := range args {
				if err := checkName(n); err != nil {
					return err
				}
			}
			from, to := args[0], args[1]
			if g.dryRun {
				if _, err := confx.LoadSnippet(from); err != nil {
					return storeError(err, from)
				}
				if ok, err := confx.SnippetExists(to); err != nil || ok {
					return storeError(fs.ErrExist, to)
				}
				return done(cmd, snippetNameOut{Name: to, From: from, Note: "would rename " + from + " to " + to})
			}
			if err := confx.RenameSnippet(from, to); err != nil {
				name := from
				if errors.Is(err, fs.ErrExist) {
					name = to
				}
				return storeError(err, name)
			}
			return done(cmd, snippetNameOut{Name: to, From: from, Note: "renamed " + from + " to " + to})
		},
	}
}

func snippetRemove() *cobra.Command {
	return &cobra.Command{
		Long: `Remove a saved snippet: its file is deleted. The files its steps wrote stay.

` + snippetHelp,
		Example: `  toolips snippet remove shrink`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if err := checkName(name); err != nil {
				return err
			}
			if g.dryRun {
				if ok, err := confx.SnippetExists(name); err != nil || !ok {
					return storeError(confx.ErrNotFound, name)
				}
				return done(cmd, snippetNameOut{Name: name, Note: "would remove " + name})
			}
			if err := confx.RemoveSnippet(name); err != nil {
				return storeError(err, name)
			}
			return done(cmd, snippetNameOut{Name: name, Note: "removed " + name})
		},
	}
}

// --- exec ---

// stepRun is the result of one step: its arguments, exit code and the
// answer of the command.
type stepRun struct {
	Input   string          `json:"input,omitempty"`
	Args    []string        `json:"args"`
	Command string          `json:"command"`
	OK      bool            `json:"ok"`
	Exit    int             `json:"exit"`
	Data    json.RawMessage `json:"data,omitempty"`
	Error   *out.Error      `json:"error,omitempty"`
	// text is the answer as the step shows it when it runs alone; only a
	// run with text output asks for it, and drops it once it is shown.
	text string
}

type execOut struct {
	Snippet string    `json:"snippet"`
	Tier    string    `json:"tier"`
	Steps   []stepRun `json:"steps"`
	Watch   string    `json:"watch,omitempty"`
	Files   int       `json:"files,omitempty"`
	Failed  int       `json:"failed,omitempty"`  // watched files a step failed on
	Stopped int       `json:"stopped,omitempty"` // watched files --timeout cut off
	Note    string    `json:"note,omitempty"`
	// shown says the step lines were printed on stderr as each step
	// ended; the answer then does not print them again.
	shown bool
}

func (e execOut) Text() string {
	var b strings.Builder
	if !e.shown {
		for _, r := range e.Steps {
			b.WriteString(stepLine(r))
		}
	}
	if e.Note != "" {
		b.WriteString(e.Note + "\n")
	}
	return b.String()
}

func stepLine(r stepRun) string {
	state := "ok    "
	if !r.OK {
		state = "failed"
	}
	line := state + " toolips " + strings.Join(r.Args, " ")
	if r.Error != nil {
		line += ": " + r.Error.Message
	}
	return line + "\n"
}

// maxStepOutput is the most bytes of one step's answer that are read.
const maxStepOutput = 16 << 20

// maxStepText is the most bytes of one step's text that are shown, as much as
// a long run shows of its log at a time.
const maxStepText = 64 << 10

// stepTextEnv, set to 1 by a run with text output, makes a step write its
// answer as text too (out.Printer.TextToo). A long run that the step starts
// has it as well, and its answer passes through the step.
const stepTextEnv = "TOOLIPS_STEP_TEXT"

// stepText is what a step's answer shows on the terminal: up to maxStepText
// bytes, cut at the end of a line where it can be, with a word on the cut.
func stepText(s string) string {
	if len(s) <= maxStepText {
		return s
	}
	n := strings.LastIndexByte(s[:maxStepText], '\n') + 1
	end := ""
	if n == 0 {
		for n = maxStepText; n > 0 && !utf8.RuneStart(s[n]); n-- {
		}
		end = "\n"
	}
	return s[:n] + end + "(cut at 64 KiB; the answer in -o json holds more)\n"
}

// maxWatchResults is the most step results a watch keeps; older ones are
// dropped first.
const maxWatchResults = 1000

// child is the step that runs, so a signal to Toolips reaches it too.
var child atomic.Pointer[exec.Cmd]

// stopChild passes signal s to the step that runs, if one does, so it
// removes its own unfinished files.
func stopChild(s os.Signal) {
	if c := child.Load(); c != nil && c.Process != nil {
		if c.Process.Signal(s) != nil {
			_ = c.Process.Kill()
		}
	}
}

// selfPath is this binary: a step runs as the same program, never another.
var selfPath = os.Executable

// runStep runs one step as this same binary, with no shell and no
// terminal input, and reads its JSON answer.
func runStep(ctx context.Context, args []string, input string, approved bool) stepRun {
	shown := append([]string{}, args...)
	// An input is always read as a file, never as a flag.
	if strings.HasPrefix(input, "-") && input != "-" {
		input = "." + string(filepath.Separator) + input
	}
	if input != "" {
		shown = append(shown, input)
	}
	full := append(append([]string{}, shown...), "-o", "json")
	if approved {
		full = append(full, "--yes")
	}
	if g.dryRun {
		full = append(full, "--dry-run")
	}
	r := stepRun{Input: input, Args: shown}
	self, err := selfPath()
	if err != nil {
		r.Exit, r.Error = out.ExitFailed, out.E(out.CodeCommandFailed, "run the step yourself", "cannot find the toolips binary: %v", err)
		return r
	}
	c := exec.CommandContext(ctx, self, full...)
	var stdout bytes.Buffer
	c.Stdout = &limitWriter{w: &stdout, n: maxStepOutput}
	var stderr bytes.Buffer
	c.Stderr = io.Discard
	if out.P.Format == "text" {
		c.Env = append(os.Environ(), stepTextEnv+"=1")
		// Room for a message before the mark, and to see that the text is longer.
		c.Stderr = &limitWriter{w: &stderr, n: 2 * maxStepText}
	}
	c.Stdin = nil
	if err := c.Start(); err != nil {
		if ctx.Err() != nil {
			// The time ended between two steps: this one never ran.
			r.Exit, r.Error = out.ExitFailed, out.E(out.CodeCancelled, "run it again", "the step was stopped")
			return r
		}
		r.Exit, r.Error = out.ExitFailed, out.E(out.CodeCommandFailed, "run the step yourself", "cannot start the step: %v", err)
		return r
	}
	child.Store(c)
	err = c.Wait()
	child.Store(nil)
	r.Exit = c.ProcessState.ExitCode()
	_, r.text, _ = strings.Cut(stderr.String(), out.TextMark)
	var env struct {
		OK      bool            `json:"ok"`
		Command string          `json:"command"`
		Data    json.RawMessage `json:"data"`
		Error   *out.Error      `json:"error"`
	}
	if jerr := json.Unmarshal(stdout.Bytes(), &env); jerr != nil {
		if ctx.Err() != nil {
			r.Error = out.E(out.CodeCancelled, "run it again", "the step was stopped")
		} else {
			r.Error = out.E(out.CodeCommandFailed, "run the step yourself to see why", "the step gave no answer (%v)", err)
		}
		if r.Exit <= 0 {
			r.Exit = out.ExitFailed
		}
		return r
	}
	r.Command, r.Data, r.Error, r.OK = env.Command, env.Data, env.Error, env.OK && r.Exit == 0
	if !r.OK && r.Error == nil && ctx.Err() != nil {
		// Stopped after it printed its answer and before it ended.
		r.Error = out.E(out.CodeCancelled, "run it again", "the step was stopped")
		if r.Exit <= 0 {
			r.Exit = out.ExitFailed
		}
	}
	if r.Error != nil {
		r.Error.Exit = r.Exit
	}
	return r
}

type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n <= 0 {
		return len(p), nil
	}
	k := min(len(p), l.n)
	l.n -= k
	_, err := l.w.Write(p[:k])
	return len(p), err
}

// runSteps runs each step in order with input, and stops at the first
// that fails. With text output each step is shown as it ends: its line on
// stderr, then its answer on stdout, as the step gives it when run alone.
func runSteps(ctx context.Context, cmd *cobra.Command, steps []stepInfo, input string, approved bool) ([]stepRun, *out.Error) {
	var runs []stepRun
	for i, st := range steps {
		r := runStep(ctx, st.Args, input, approved)
		if out.P.Format == "text" {
			fmt.Fprint(cmd.ErrOrStderr(), out.SafeText(stepLine(r)))
			fmt.Fprint(out.P.W, out.SafeText(stepText(r.text)))
			r.text = ""
		}
		runs = append(runs, r)
		if !r.OK {
			e := &out.Error{Code: out.CodeCommandFailed.Name, Exit: out.ExitFailed, Message: fmt.Sprintf("step %d failed", i+1)}
			if r.Error != nil {
				// The step ran with -o json; the person did not type it.
				hint := strings.ReplaceAll(r.Error.Hint, " -o json", "")
				e = &out.Error{Code: r.Error.Code, Exit: r.Exit, Hint: hint,
					Message: fmt.Sprintf("step %d (%s) failed: %s", i+1, st.Command, r.Error.Message)}
			}
			if e.Exit <= 0 {
				e.Exit = out.ExitFailed
			}
			return runs, e
		}
	}
	return runs, nil
}

// watchInterval is how often --watch looks at its folder.
var watchInterval = time.Second

func snippetExec() *cobra.Command {
	var watch string
	var timeout time.Duration
	cmd := &cobra.Command{
		Long: `Run a saved snippet: its steps in order, each with the INPUT files added at
the end of its arguments. The run stops at the first step that fails, and
answers with that step's error code and exit code. Each step runs as this
same toolips binary; no shell and no other program runs.

Text output shows each step as it ends, with its answer as the step prints
it when run alone, up to 64 KiB of it; -o json has the answers in
data.steps.

The tier of a snippet is the highest tier of its steps. A snippet with a
step that writes files or uses the network needs a yes: a person at a
terminal sees the steps and answers y; an agent gets CONFIRM_REQUIRED (exit
6) and adds --yes only after the user agreed. That one yes covers every step.
A snippet of steps that only look runs without one. --dry-run runs each step
with --dry-run, and nothing is written.

With --watch DIR the snippet runs on each new file in DIR, once the file has
stopped growing, until Ctrl-C (CANCELLED, exit 1) or --timeout. Files that
were there at the start, hidden files, and files that appear while the steps
run (taken as their results) are not run on. Write the results to another
folder (--to-dir) to keep DIR for new inputs. A step that fails stops that
file only and the watch goes on; at --timeout the run ends with the error
of the first file that failed (data.failed counts them), not as ok. A step
that --timeout cuts off is no failure: data.stopped counts it.

` + snippetHelp,
		Example: `  toolips snippet exec shrink photo.jpg
  toolips snippet exec shrink --watch inbox --yes`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, inputs := args[0], args[1:]
			if err := checkName(name); err != nil {
				return err
			}
			if watch != "" && len(inputs) > 0 {
				return out.Usage("give INPUT files or --watch DIR, not both")
			}
			s, err := confx.LoadSnippet(name)
			if err != nil {
				return storeError(err, name)
			}
			steps, t, err := snippetPlan(s)
			if err != nil {
				return out.E(out.CodeJSONInvalid, "change it with `toolips snippet edit`", "snippet %q: %v", name, err)
			}
			if watch != "" {
				st, err := os.Stat(watch)
				if err != nil || !st.IsDir() {
					return out.E(out.CodeInputNotFound, "name a folder that exists", "%s is not a folder", watch)
				}
			}
			if out.P.Format == "text" {
				var b strings.Builder
				fmt.Fprintf(&b, "Snippet %s (%s) runs:\n", name, tierText(string(t)))
				for _, st := range steps {
					fmt.Fprintf(&b, "  toolips %s\n", strings.Join(st.Args, " "))
				}
				fmt.Fprint(cmd.ErrOrStderr(), out.SafeText(b.String()))
			}
			approved := false
			if tierRank[t] >= tierRank[tierConfirm] {
				q := fmt.Sprintf("Snippet %s runs %d steps that write files or use the network.", name, len(steps))
				if err := confirm(cmd, q,
					out.E(out.CodeConfirmRequired, "show the user the steps (`toolips snippet show "+name+"`); once they agree, run it again with "+rerun("--yes"), "snippet %s writes files or uses the network and needs a yes", name),
					out.E(out.CodeConfirmRequired, "run it again and answer y", "nothing was run: you answered no")); err != nil {
					return err
				}
				approved = !g.dryRun
			}
			ctx := context.Background()
			if timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, timeout)
				defer cancel()
			}
			res := execOut{Snippet: name, Tier: string(t), Steps: []stepRun{}, shown: out.P.Format == "text"}
			if watch == "" {
				if len(inputs) == 0 {
					runs, e := runSteps(ctx, cmd, steps, "", approved)
					res.Steps = runs
					if e != nil {
						return softFail(cmd, res, e)
					}
					return done(cmd, res)
				}
				for _, in := range inputs {
					runs, e := runSteps(ctx, cmd, steps, in, approved)
					res.Steps = append(res.Steps, runs...)
					if e != nil {
						return softFail(cmd, res, e)
					}
				}
				return done(cmd, res)
			}
			res.Watch = watch
			e := watchFolder(ctx, cmd, watch, steps, approved, &res)
			res.Note = fmt.Sprintf("watched %s until --timeout; ran on %d files", watch, res.Files)
			if res.Stopped > 0 {
				res.Note += fmt.Sprintf(", %d stopped by --timeout", res.Stopped)
			}
			if e != nil {
				res.Note += fmt.Sprintf(", %d failed", res.Failed)
				return softFail(cmd, res, e)
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().StringVar(&watch, "watch", "", flagDict["watch"].usage)
	cmd.Flags().DurationVar(&timeout, "timeout", 0, flagDict["timeout"].usage+"; 0 is no limit")
	return cmd
}

// folderFiles lists the regular, not hidden files of dir with their size
// and time.
func folderFiles(dir string) map[string]string {
	files := map[string]string{}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return files
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") || !e.Type().IsRegular() {
			continue
		}
		if info, err := e.Info(); err == nil {
			files[e.Name()] = fmt.Sprintf("%d %d", info.Size(), info.ModTime().UnixNano())
		}
	}
	return files
}

// watchFolder runs the steps on each new file of dir until ctx ends. A
// failing step stops that file only; the watch goes on, and when it ends it
// returns the error of the first file that failed, so the run is not ok.
func watchFolder(ctx context.Context, cmd *cobra.Command, dir string, steps []stepInfo, approved bool, res *execOut) *out.Error {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	seen := map[string]bool{}
	for name := range folderFiles(dir) {
		seen[name] = true
	}
	last := map[string]string{}
	var first *out.Error
	tick := time.NewTicker(watchInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return first
		case <-tick.C:
		}
		now := folderFiles(dir)
		var ready []string
		for name, state := range now {
			if seen[name] {
				continue
			}
			if last[name] == state {
				ready = append(ready, name)
			}
			last[name] = state
		}
		sort.Strings(ready)
		for _, name := range ready {
			seen[name] = true
			delete(last, name)
			runs, e := runSteps(ctx, cmd, steps, filepath.Join(dir, name), approved)
			res.Files++
			switch {
			case e != nil && ctx.Err() != nil && e.Code == out.CodeCancelled.Name:
				// Cut off by --timeout while it ran: no result, no failure.
				res.Stopped++
			case e != nil:
				res.Failed++
				if first == nil {
					first = e
				}
			}
			res.Steps = append(res.Steps, runs...)
			if len(res.Steps) > maxWatchResults {
				res.Steps = res.Steps[len(res.Steps)-maxWatchResults:]
			}
			for n := range folderFiles(dir) {
				seen[n] = true
			}
			if ctx.Err() != nil {
				return first
			}
		}
	}
}

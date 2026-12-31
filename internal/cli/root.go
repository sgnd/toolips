// Package cli wires every toolips command.
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"

	"github.com/sgnd/toolips/internal/enginex"
	"github.com/sgnd/toolips/internal/filex"
	"github.com/sgnd/toolips/internal/out"
)

// Version is set at link time (-X) or from build info.
var Version = "dev"

type globalFlags struct {
	output string
	pretty bool
	dryRun bool
	yes    bool
}

var g globalFlags

type exitCode int

func (e exitCode) Error() string { return "exit " + strconv.Itoa(int(e)) }

// Execute runs the CLI and returns a process exit code. A run stopped by
// Ctrl-C (SIGINT), SIGTERM or SIGHUP removes its unfinished output (see
// stopOnSignal).
func Execute() int {
	stop := stopOnSignal()
	defer stop()
	var err error
	if runChild, err = enginex.OpenChild(); err != nil {
		fmt.Fprintf(os.Stderr, "toolips: cannot open the run: %v\n", err)
		return out.ExitFailed
	}
	out.P.TextToo = os.Getenv(stepTextEnv) == "1"
	code := executeArgs(os.Args[1:])
	finishRun(code)
	return code
}

// finishRun records the exit code of the long run this process is, if any.
func finishRun(code int) {
	if runChild != nil {
		runChild.Finish(code)
	}
}

// running is the id of the command that runs, for the answer to a signal.
var running atomic.Value

// stopOnSignal ends the process on the first SIGINT, SIGTERM or SIGHUP:
// it removes the staging folders of the run (filex.Cancel waits for a move
// that has begun), prints CANCELLED and exits with its code. A signal that
// comes when the run has answered already changes nothing. A further
// signal while it does so is ignored. A signal that was ignored when
// toolips started (nohup, a background job of a script) stays ignored. The
// returned function stops the catching.
func stopOnSignal() func() {
	var catch []os.Signal
	for _, s := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(s) {
			catch = append(catch, s)
		}
	}
	if len(catch) == 0 {
		return func() {}
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, catch...)
	go func() {
		s := <-sig
		stopChild(s)
		name, _ := running.Load().(string)
		if name == "" {
			name = "toolips"
		}
		// One answer only: a run that has answered already ends with its
		// own answer and exit code, and its writes are done.
		code, stopped := out.P.Interrupt(name, func() *out.Error {
			enginex.Unmount() // a disk image mounted by an install
			return cancelledError(s, filex.Cancel())
		})
		if stopped {
			finishRun(code)
			os.Exit(code)
		}
	}()
	return func() { signal.Stop(sig) }
}

// cancelledError is the answer of a run stopped by signal s. It says the
// unfinished files were removed only when they were; otherwise it names the
// staging folders that are left (left), which the next write into their
// folder removes once they are an hour old.
func cancelledError(s os.Signal, left []string) *out.Error {
	if len(left) == 0 {
		return out.E(out.CodeCancelled, "wait until you want the result",
			"stopped by %s before the end; the files that were not finished were removed", signalName(s))
	}
	return out.E(out.CodeCancelled, "remove that folder, or let the next write into its folder remove it once it is an hour old",
		"stopped by %s before the end; the files that were not finished could not be removed and are left in %s", signalName(s), strings.Join(left, ", "))
}

// signalName is the usual short name of a signal: SIGINT, SIGTERM, SIGHUP.
func signalName(s os.Signal) string {
	switch s {
	case os.Interrupt:
		return "SIGINT (Ctrl-C)"
	case syscall.SIGTERM:
		return "SIGTERM"
	case syscall.SIGHUP:
		return "SIGHUP"
	}
	return s.String()
}

func executeArgs(args []string) int {
	if Version == "dev" {
		if bi, ok := debug.ReadBuildInfo(); ok && isRelease(bi.Main.Version) {
			Version = bi.Main.Version
		}
	}
	invoked = args
	shownArgs = nil
	invokedFlags = nil
	out.P.Version = Version
	out.P.Start = time.Now()
	root := newRoot()
	args, cmd, err := helpWords(root, args)
	if err == nil {
		root.SetArgs(args)
		cmd, err = root.ExecuteC()
	}
	if err == nil {
		return 0
	}
	var ec exitCode
	if errors.As(err, &ec) {
		return int(ec)
	}
	name := "toolips"
	if cmd != nil {
		name = commandID(cmd)
	}
	// A flag or argument error comes before PersistentPreRunE, which reads
	// -o: the answer follows -o, and the auto rule (text at a terminal,
	// JSON when piped) when -o is not given, is auto, or is a value that
	// cannot be used, as every other answer does.
	if f, ok := outputFormat(outputFlag(args)); ok {
		out.P.Format = f
	} else {
		out.P.Format = autoFormat()
	}
	if msg := err.Error(); cmd != nil && (strings.Contains(msg, "unknown flag") || strings.Contains(msg, "unknown shorthand flag")) {
		// cobra parses the flags of a group before it looks for the
		// command under it, so a misspelt command name with a flag after it
		// reads as an unknown flag. Name the misspelt word instead.
		if name := wordAfter(cmd, args); name != "" && cmd.HasSubCommands() && !isChild(cmd, name) {
			err = unknownCommand(cmd, name)
		}
	}
	var oe *out.Error
	if !errors.As(err, &oe) && isUsageErr(err) {
		err = out.Usage("%s", err.Error())
	}
	setHintCommands(cmd)
	return out.P.Fail(name, err)
}

// helpWords reads `toolips help [COMMAND]`, which people type out of habit, as
// `toolips [COMMAND] --help`. It is a spelling of the flag, not a command: the
// tree, `schema` and `list` do not hold it. Flags and the words after a
// command are dropped; a word that names no command is the usual unknown
// command, with that group.
func helpWords(root *cobra.Command, args []string) ([]string, *cobra.Command, error) {
	if len(args) == 0 || args[0] != "help" {
		return args, nil, nil
	}
	at, takes := root, valueFlags(root)
	for k := 1; k < len(args) && at.HasSubCommands(); k++ {
		a := args[k]
		if strings.HasPrefix(a, "-") {
			if takes[strings.TrimLeft(a, "-")] {
				k++ // the value of the flag
			}
			continue
		}
		i := slices.IndexFunc(at.Commands(), func(c *cobra.Command) bool { return c.Name() == a })
		if i < 0 {
			return args, at, unknownCommand(at, a)
		}
		at = at.Commands()[i]
	}
	return append(strings.Fields(at.CommandPath())[1:], "--help"), at, nil
}

func isRelease(v string) bool {
	return strings.HasPrefix(v, "v") && !strings.Contains(v, "-")
}

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "toolips",
		Short: "One local command line for PDFs, images, QR codes and TLS checks",
		Long: `One local command line for your PDFs, images, QR codes and TLS checks.
For you and your AI agent.

Private: document, image, file, data, security and text commands work on
local files only and never use the network. Network commands connect to the
host you name; "network http show" follows redirects to other hosts, the DNS
commands ask your DNS resolver, and "network domain list" asks crt.sh.`,
		Example: `Start:
  toolips list                                   # what Toolips can do
  toolips document pdf --help                    # the commands under one name
  toolips document pdf merge --help              # the flags of one command
  toolips image strip photo.jpg --dry-run        # say what would be written, write nothing
  toolips schema -o json                         # every command and flag, for a program`,
		SilenceErrors: true,
		SilenceUsage:  true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			running.Store(commandID(cmd))
			out.P.Reset()
			out.P.Version = Version
			out.P.DryRun = g.dryRun
			applySettings(cmd)
			f, ok := outputFormat(g.output)
			if !ok {
				if g.output == "" || g.output == "auto" {
					f = autoFormat()
				} else {
					return out.Usage("-o must be text, json or auto (got %q)", g.output)
				}
			}
			out.P.Format = f
			out.P.Pretty = g.pretty || (f == "json" && term.IsTerminal(int(os.Stdout.Fd())))
			setHintCommands(cmd)
			if err := checkSharedFlags(cmd, args); err != nil {
				return err
			}
			return guardTier(cmd)
		},
	}
	root.PersistentFlags().StringVarP(&g.output, "output", "o", "auto", "output format: text, json or auto; auto is text at a terminal and JSON when piped or saved to a file")
	root.PersistentFlags().BoolVar(&g.pretty, "pretty", false, "indent JSON when piped (-o json); JSON at a terminal is indented already, and text output has no JSON")
	root.PersistentFlags().BoolVar(&g.dryRun, "dry-run", false, "show what would change without writing")
	root.PersistentFlags().BoolVarP(&g.yes, "yes", "y", false, flagDict["yes"].usage)

	// --version and -v print what `toolips version` prints, as text.
	root.Version = Version
	root.SetVersionTemplate(versionOut{Version: Version, Go: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH}.Text())
	buildTree(root)
	// Help is `--help` at each level. There is no `help` command: helpWords
	// reads the word as the flag.
	root.SetHelpCommand(&cobra.Command{Hidden: true})
	root.SetHelpCommandGroupID("builtins")
	root.SetUsageTemplate(usageTemplate)
	root.InitDefaultCompletionCmd()
	root.InitDefaultVersionFlag()
	addHelpFlags(root)
	markUsageErrors(root)
	return root
}

// addHelpFlags gives every command its --help now. cobra adds the flag only
// to the command it runs, after it looked for that command: until then it
// takes --help for a flag with a value, so the -o of "--help -o text" was
// lost and "text" was read as a command.
func addHelpFlags(cmd *cobra.Command) {
	cmd.InitDefaultHelpFlag()
	for _, sub := range cmd.Commands() {
		addHelpFlags(sub)
	}
}

// usageTemplate is cobra's, with the examples last: the root ends with its Start
// list, a level with one example, a command with its own.
const usageTemplate = `Usage:{{if .Runnable}}
  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} COMMAND{{end}}
{{if .HasAvailableSubCommands}}{{range $group := .Groups}}
{{.Title}}{{range $.Commands}}{{if (and (eq .GroupID $group.ID) .IsAvailableCommand)}}
  {{rpad .Name .NamePadding}} {{.Short}}{{end}}{{end}}
{{end}}{{if not .AllChildCommandsHaveGroup}}
Other commands:{{range .Commands}}{{if (and (eq .GroupID "") .IsAvailableCommand)}}
  {{rpad .Name .NamePadding}} {{.Short}}{{end}}{{end}}
{{end}}{{end}}{{if .HasAvailableLocalFlags}}
Flags:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}
{{end}}{{if .HasAvailableInheritedFlags}}
Global flags:
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}
{{end}}{{if .HasExample}}
{{if .HasParent}}Examples:
{{end}}{{.Example}}
{{end}}`

// markUsageErrors makes every argument and flag mistake a USAGE error (exit 2)
// by type, so it does not depend on cobra's message text. A level above the
// verbs (the root, a type, a kind) shows its help at a terminal and answers
// USAGE with the choices when its output is piped.
func markUsageErrors(cmd *cobra.Command) {
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return out.Usage("%s", err.Error())
	})
	if args := cmd.Args; args != nil {
		cmd.Args = func(c *cobra.Command, a []string) error {
			if err := args(c, a); err != nil {
				return argCountErr(c, err)
			}
			return nil
		}
	}
	if cmd.HasSubCommands() && cmd.Run == nil && cmd.RunE == nil {
		cmd.Args = cobra.ArbitraryArgs
		cmd.RunE = func(c *cobra.Command, a []string) error {
			if len(a) > 0 {
				return unknownCommand(c, a[0])
			}
			if term.IsTerminal(int(os.Stdout.Fd())) {
				return c.Help()
			}
			return out.Usage("%s needs a command", c.CommandPath()).
				WithHint("choose one of: " + strings.Join(childNames(c), ", ") + "; `" + c.CommandPath() + " --help` shows them with an example")
		}
	}
	for _, sub := range cmd.Commands() {
		markUsageErrors(sub)
	}
}

// argCountErr is the USAGE error for a wrong number of arguments: cobra's
// count in plain words, and the usage line, which names the arguments.
// Any other error of an argument check keeps its text.
func argCountErr(c *cobra.Command, err error) *out.Error {
	msg := err.Error()
	var want, most, got int
	switch {
	case scan(msg, "requires at least %d arg(s), only received %d", &want, &got):
		msg = fmt.Sprintf("needs at least %d %s, got %d", want, plural(want, "argument"), got)
	case scan(msg, "accepts at most %d arg(s), received %d", &want, &got):
		msg = fmt.Sprintf("takes at most %d %s, got %d", want, plural(want, "argument"), got)
	case scan(msg, "accepts between %d and %d arg(s), received %d", &want, &most, &got):
		msg = fmt.Sprintf("takes %d to %d arguments, got %d", want, most, got)
	case scan(msg, "accepts %d arg(s), received %d", &want, &got):
		msg = fmt.Sprintf("takes %d %s, got %d", want, plural(want, "argument"), got)
	default:
		return out.Usage("%s", msg)
	}
	use := strings.TrimSuffix(c.UseLine(), " [flags]")
	return out.Usage("%s %s", c.CommandPath(), msg).
		WithHint("usage: " + use + "; run `" + c.CommandPath() + " --help` for the arguments and flags")
}

// scan says whether s is exactly format with its numbers filled in.
func scan(s, format string, n ...*int) bool {
	a := make([]any, len(n))
	for i := range n {
		a[i] = n[i]
	}
	k, err := fmt.Sscanf(s, format, a...)
	return err == nil && k == len(n) && fmt.Sprintf(format, deref(n)...) == s
}

func deref(n []*int) []any {
	a := make([]any, len(n))
	for i := range n {
		a[i] = *n[i]
	}
	return a
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// synonyms are everyday words for a verb, with the verbs they may mean, best
// first. A word is only ever a suggestion, never a second name.
var synonyms = map[string][]string{
	"info":     {"show"},
	"view":     {"show", "read"},
	"ls":       {"list"},
	"remove":   {"delete"},
	"delete":   {"remove"},
	"rm":       {"remove", "delete"},
	"join":     {"merge"},
	"combine":  {"merge"},
	"make":     {"create"},
	"new":      {"create"},
	"shrink":   {"compress"},
	"diff":     {"compare"},
	"verify":   {"check"},
	"validate": {"check"},
	"run":      {"exec"},
	"unpack":   {"extract"},
	"lock":     {"encrypt"},
	"unlock":   {"decrypt"},
}

// unknownCommand is the plain "unknown command" answer. Its suggestion is a
// command under the same group: the one a synonym means, else a close
// spelling. It never names another path.
func unknownCommand(c *cobra.Command, name string) error {
	e := out.Usage("unknown command %q for %q", name, c.CommandPath())
	e.Hint = "run `" + c.CommandPath() + " --help` to see the commands"
	for _, verb := range synonyms[strings.ToLower(name)] {
		if isChild(c, verb) {
			e.Suggestion = verb
			return e
		}
	}
	c.SuggestionsMinimumDistance = 2
	if s := c.SuggestionsFor(name); len(s) > 0 {
		e.Suggestion = s[0]
	}
	return e
}

// wordAfter is the first argument that is not a flag or the value of one
// after the words that named the group c, or "" when there is none.
func wordAfter(c *cobra.Command, args []string) string {
	skip := len(strings.Fields(c.CommandPath())) - 1
	takes := valueFlags(c.Root())
	for i := 0; i < len(args) && args[i] != "--"; i++ {
		a := args[i]
		switch {
		case strings.HasPrefix(a, "-") && !strings.Contains(a, "=") && takes[strings.TrimLeft(a, "-")]:
			i++
		case strings.HasPrefix(a, "-"):
		case skip > 0:
			skip--
		default:
			return a
		}
	}
	return ""
}

// valueFlags is the set of flag names and shorthands, anywhere under root,
// that take a value: the word after such a flag is its value.
func valueFlags(root *cobra.Command) map[string]bool {
	takes := map[string]bool{}
	add := func(f *pflag.Flag) {
		if f.NoOptDefVal == "" {
			takes[f.Name] = true
			if f.Shorthand != "" {
				takes[f.Shorthand] = true
			}
		}
	}
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		c.LocalFlags().VisitAll(add)
		c.PersistentFlags().VisitAll(add)
		for _, ch := range c.Commands() {
			walk(ch)
		}
	}
	walk(root)
	return takes
}

func childNames(c *cobra.Command) []string {
	var names []string
	for _, ch := range c.Commands() {
		if ch.IsAvailableCommand() {
			names = append(names, ch.Name())
		}
	}
	return names
}

func autoFormat() string {
	if stdoutIsTerminal() {
		return "text"
	}
	return "json"
}

func outputFormat(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "json":
		return "json", true
	case "text":
		return "text", true
	default:
		return "", false
	}
}

func outputFlag(args []string) string {
	for i := 0; i < len(args) && args[i] != "--"; i++ {
		a := args[i]
		switch {
		case (a == "-o" || a == "--output") && i+1 < len(args):
			return args[i+1]
		case strings.HasPrefix(a, "--output="):
			return strings.TrimPrefix(a, "--output=")
		case strings.HasPrefix(a, "-o") && len(a) > 2:
			return strings.TrimPrefix(a[2:], "=")
		}
	}
	return "auto"
}

func isUsageErr(err error) bool {
	s := err.Error()
	return strings.Contains(s, "unknown command") ||
		strings.Contains(s, "unknown flag") ||
		strings.Contains(s, "accepts") ||
		strings.Contains(s, "required flag") ||
		strings.Contains(s, "invalid argument")
}

func commandID(cmd *cobra.Command) string {
	parts := strings.Split(cmd.CommandPath(), " ")
	if len(parts) <= 1 {
		return "toolips"
	}
	return strings.Join(parts[1:], ".")
}

// inputOut puts the input of a command in its result, under the word of the
// command's type: {"document": ["a.pdf"], ...}. The field holds a list, but
// for a result that has a field of that name itself.
type inputOut struct {
	field  string
	inputs []string
	data   any
}

func (r inputOut) MarshalJSON() ([]byte, error) {
	body, err := marshalNoEscape(r.data)
	if err != nil {
		return nil, err
	}
	if len(body) < 2 || body[0] != '{' {
		return body, nil
	}
	name, _ := marshalNoEscape(r.field)
	// A result with a field of that name keeps its own (snippet exec has the
	// name of the snippet): a key stands once in an object.
	if bytes.Contains(body, append(slices.Clone(name), ':')) {
		var own map[string]json.RawMessage
		if json.Unmarshal(body, &own) == nil && own[r.field] != nil {
			return body, nil
		}
	}
	list, _ := marshalNoEscape(r.inputs)
	head := append(append(append([]byte("{"), name...), ':'), list...)
	if string(body) != "{}" {
		head = append(head, ',')
	}
	return append(head, body[1:]...), nil
}

func marshalNoEscape(v any) ([]byte, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return []byte(strings.TrimSuffix(b.String(), "\n")), nil
}

// Text shows what the command's own result shows.
func (r inputOut) Text() string {
	if t, ok := r.data.(out.Texter); ok {
		return t.Text()
	}
	return ""
}

func withInput(cmd *cobra.Command, data any) any {
	field := cmd.Annotations["field"]
	args := cmd.Flags().Args()
	if field == "" || len(args) == 0 || data == nil {
		return data
	}
	if _, ok := data.(out.Texter); !ok {
		return data
	}
	return inputOut{field: field, inputs: shownInputs(args), data: data}
}

func emit(cmd *cobra.Command, data any, soft *out.Error) {
	out.P.Print(commandID(cmd), withInput(cmd, data), soft)
}

func done(cmd *cobra.Command, data any) error {
	emit(cmd, data, nil)
	return exitCode(0)
}

// softFail prints a result that carries data and an error, and exits with
// the error's code.
func softFail(cmd *cobra.Command, data any, e *out.Error) error {
	emit(cmd, data, e)
	return exitCode(e.Exit)
}

func fileResultText(paths []string) string {
	if len(paths) == 0 {
		return "no files written\n"
	}
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(out.SafeText(p) + "\n")
	}
	return b.String()
}

type filesOut struct {
	Files []string `json:"files"`
	Count int      `json:"count"`
	Note  string   `json:"note,omitempty"`
}

func (f filesOut) Text() string {
	s := fileResultText(f.Files)
	if f.Note != "" {
		return s + f.Note + "\n"
	}
	return s
}

func newFilesOut(paths []string, note string) filesOut {
	return filesOut{Files: paths, Count: len(paths), Note: note}
}

// isChild says whether name is a command under c.
func isChild(c *cobra.Command, name string) bool {
	for _, ch := range c.Commands() {
		if ch.Name() == name || ch.HasAlias(name) {
			return true
		}
	}
	return false
}

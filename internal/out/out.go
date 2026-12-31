// Package out renders every command result as a stable, machine-readable
// envelope. AI agents parse stdout; humans can ask for -o text.
package out

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// Contract is the version of toolips's output contract.
const Contract = 2

// UsageHint is the default hint for usage errors.
const UsageHint = "run with --help or `toolips list` for available commands"

// Error is a typed error carrying a stable code, an exit code and a hint.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	// Suggestion is a command of the same group for a word that names none: a
	// close spelling, or the command an everyday synonym means. It is never a
	// pointer to another path.
	Suggestion string `json:"suggestion,omitempty"`
	Exit       int    `json:"-"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func (e *Error) WithHint(h string) *Error { e.Hint = h; return e }

func (e Error) MarshalJSON() ([]byte, error) {
	type plain Error
	p := plain(e)
	if p.Hint == "" {
		p.Hint = defaultHint(e.Exit)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func defaultHint(exit int) string {
	switch exit {
	case ExitInvalid:
		return UsageHint
	case ExitNotFound:
		return "check the path; `toolips list` shows the commands"
	case ExitUnreachable:
		return "check the host, port and network connection"
	case ExitRequired:
		return "ask the user, then run it again with `--yes`"
	case ExitExists:
		return "choose another output, or run it again with `--overwrite`"
	}
	return "read the message; run with --help for usage"
}

// Usage is a usage/argument error (exit 2).
func Usage(format string, a ...any) *Error {
	return E(CodeUsage, UsageHint, format, a...)
}

// Envelope is the single JSON object printed on stdout for every command.
type Envelope struct {
	OK      bool   `json:"ok"`
	Command string `json:"command"`
	Data    any    `json:"data,omitempty"`
	Error   *Error `json:"error,omitempty"`
	Meta    Meta   `json:"meta"`
}

// Meta holds contract metadata for every envelope.
type Meta struct {
	Contract   int    `json:"contract"`
	Version    string `json:"version"`
	DurationMS int64  `json:"duration_ms"`
	DryRun     bool   `json:"dry_run,omitempty"`
	// WouldNeed lists the approvals the real run needs: what a dry run
	// found, so a caller can ask for them before it runs.
	WouldNeed []string `json:"would_need,omitempty"`
}

// Printer is configured once by the root command.
type Printer struct {
	Format  string // json | text
	Pretty  bool
	Version string
	Start   time.Time
	DryRun  bool
	// Help and Retry are the commands a hint names: the help of the running
	// command, and the same run again. The root command sets them.
	Help, Retry string
	// WouldNeed collects approvals a dry run found (see Meta.WouldNeed).
	WouldNeed []string
	W         io.Writer
	// Err is where text mode writes messages and errors; os.Stderr when nil.
	Err io.Writer
	// TextToo makes a JSON answer write its text form too, on Err after
	// TextMark: snippet exec shows it for each step.
	TextToo bool

	// answer is held while an answer is written; answered says that one
	// was. Interrupt keeps answer, so a run gives one answer only.
	answer   sync.Mutex
	answered bool
}

// TextMark stands before the text form of an answer on standard error (see
// Printer.TextToo). SafeText lets no NUL through, so the text holds none.
const TextMark = "\x00"

// P is the process-wide printer.
var P = &Printer{Format: "json", W: os.Stdout, Start: time.Now()}

// Texter lets a result type provide a human rendering for -o text.
type Texter interface{ Text() string }

func (p *Printer) meta() Meta {
	return Meta{
		Contract:   Contract,
		Version:    p.Version,
		DurationMS: time.Since(p.Start).Milliseconds(),
		DryRun:     p.DryRun,
		WouldNeed:  p.WouldNeed,
	}
}

// Need records an approval the real run would need, once.
func (p *Printer) Need(what string) {
	for _, w := range p.WouldNeed {
		if w == what {
			return
		}
	}
	p.WouldNeed = append(p.WouldNeed, what)
}

// FinishHint makes a hint end in an exact command: one that already names a
// `toolips` command stays; a usage error points to the command's help; any
// other error says to run the same command again once the cause is fixed.
func (p *Printer) FinishHint(e *Error) {
	if e == nil {
		return
	}
	if e.Hint == "" {
		e.Hint = defaultHint(e.Exit)
	}
	if p.Help == "" {
		return
	}
	// The plain usage hint names `toolips list`; inside a command its own
	// help is the next step.
	if e.Exit == ExitInvalid && e.Hint == UsageHint {
		e.Hint = "run " + p.Help + " for the arguments and flags"
		return
	}
	if strings.Contains(e.Hint, "`toolips ") {
		return
	}
	switch {
	case e.Exit == ExitInvalid:
		e.Hint = e.Hint + "; run " + p.Help + " for the flags"
	default:
		e.Hint = strings.TrimRight(e.Hint, ". ") + ", then run " + p.Retry
	}
}

// Reset forgets the state of the last command: dry run, approvals, clock
// and its answer.
func (p *Printer) Reset() {
	p.answer.Lock()
	p.answered = false
	p.answer.Unlock()
	p.DryRun = false
	p.WouldNeed = nil
	p.Start = time.Now()
}

// Print prints data. A non-nil softErr marks the envelope not-ok but still
// carries data. It waits for an answer that is being written; after
// Interrupt it waits until the process ends.
func (p *Printer) Print(command string, data any, softErr *Error) {
	p.answer.Lock()
	defer p.answer.Unlock()
	p.answered = true
	p.print(command, data, softErr)
}

func (p *Printer) print(command string, data any, softErr *Error) {
	p.FinishHint(softErr)
	env := Envelope{OK: softErr == nil, Command: command, Data: data, Error: softErr, Meta: p.meta()}
	if p.Format == "text" {
		if p.DryRun {
			fmt.Fprintln(p.stderr(), "Dry run: nothing was changed")
			if len(p.WouldNeed) > 0 {
				fmt.Fprintf(p.stderr(), "The real run needs: %s\n", strings.Join(p.WouldNeed, ", "))
			}
		}
		fmt.Fprint(p.W, resultText(data))
		if softErr != nil {
			p.printErr(softErr)
		}
		return
	}
	p.writeJSON(env)
	if p.TextToo {
		fmt.Fprint(p.stderr(), TextMark+resultText(data))
	}
}

// resultText is the text form of a result, ending in a line break unless it
// is empty. Whatever a result holds may come from a file or the network, so
// the whole text is cleaned here, once, for every command.
func resultText(data any) string {
	if data == nil {
		return ""
	}
	t, ok := data.(Texter)
	if !ok {
		return SafeText(renderText(data))
	}
	s := SafeText(t.Text())
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return s
}

// Fail prints an error envelope (or text) and returns the exit code. It
// waits as Print does.
func (p *Printer) Fail(command string, err error) int {
	p.answer.Lock()
	defer p.answer.Unlock()
	p.answered = true
	return p.fail(command, err)
}

// Interrupt gives the answer of a run that a signal stops, unless the run
// has already answered: then it returns false and does nothing. Otherwise
// it calls stop (which ends the work and returns the error to show),
// prints that error and returns its exit code and true. It keeps the
// answer lock, so no other answer follows; the caller ends the process.
func (p *Printer) Interrupt(command string, stop func() *Error) (int, bool) {
	p.answer.Lock()
	if p.answered {
		p.answer.Unlock()
		return 0, false
	}
	p.answered = true
	return p.fail(command, stop()), true
}

func (p *Printer) fail(command string, err error) int {
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Code: CodeCommandFailed.Name, Message: err.Error(), Exit: ExitFailed}
	}
	p.FinishHint(e)
	if p.Format == "text" {
		p.printErr(e)
		return e.Exit
	}
	p.writeJSON(Envelope{OK: false, Command: command, Error: e, Meta: p.meta()})
	return e.Exit
}

// stderr is where text mode writes messages and errors.
func (p *Printer) stderr() io.Writer {
	if p.Err != nil {
		return p.Err
	}
	return os.Stderr
}

// printErr writes an error for a person. A message can hold text from a file
// or the network, so none of it reaches a terminal as a control sequence.
func (p *Printer) printErr(e *Error) {
	w := p.stderr()
	fmt.Fprintf(w, "Error: %s\n", SafeText(e.Message))
	if e.Suggestion != "" {
		fmt.Fprintf(w, "Did you mean %q?\n", SafeText(e.Suggestion))
	}
	if e.Hint != "" {
		fmt.Fprintf(w, "Hint: %s\n", SafeText(e.Hint))
	}
	fmt.Fprintf(w, "(code %s, exit %d)\n", SafeText(e.Code), e.Exit)
}

func (p *Printer) writeJSON(v any) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if p.Pretty {
		enc.SetIndent("", "  ")
	}
	_ = enc.Encode(v)
	_, _ = p.W.Write(escapeControls(b.Bytes()))
}

// escapeControls writes DEL and the C1 controls (U+0080 to U+009F, two bytes
// in UTF-8) as \u escapes in encoded JSON. encoding/json escapes the controls
// below U+0020 but leaves these, and a terminal can act on them. They can
// only be inside a string, so the JSON means the same.
func escapeControls(b []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(b))
	for i := 0; i < len(b); i++ {
		switch {
		case b[i] == 0x7f:
			out.WriteString(`\u007f`)
		case b[i] == 0xc2 && i+1 < len(b) && b[i+1] >= 0x80 && b[i+1] <= 0x9f:
			fmt.Fprintf(&out, `\u%04x`, int(b[i+1]))
			i++
		default:
			out.WriteByte(b[i])
		}
	}
	return out.Bytes()
}

func renderText(data any) string {
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Sprint(data)
	}
	return string(b) + "\n"
}

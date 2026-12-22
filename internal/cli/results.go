package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
)

// inputResult is what happened to one input of a command that takes several:
// the input under the word of the command's type ({"image": "a.png"}),
// whether it went well, the file written for it, a note on how it was
// written, and its error.
type inputResult struct {
	field  string
	Input  string
	OK     bool
	Output string
	Note   string
	Error  *out.Error
}

func (r inputResult) MarshalJSON() ([]byte, error) {
	var b strings.Builder
	name, err := marshalNoEscape(r.field)
	if err != nil {
		return nil, err
	}
	in, err := marshalNoEscape(r.Input)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(&b, `{%s:%s,"ok":%t`, name, in, r.OK)
	if r.Output != "" {
		o, err := marshalNoEscape(r.Output)
		if err != nil {
			return nil, err
		}
		b.WriteString(`,"output":` + string(o))
	}
	if r.Note != "" {
		n, err := marshalNoEscape(r.Note)
		if err != nil {
			return nil, err
		}
		b.WriteString(`,"note":` + string(n))
	}
	if r.Error != nil {
		e, err := marshalNoEscape(r.Error)
		if err != nil {
			return nil, err
		}
		b.WriteString(`,"error":` + string(e))
	}
	b.WriteString("}")
	return []byte(b.String()), nil
}

// newResults starts one result per input, under the word of the command's
// type.
func newResults(cmd *cobra.Command, inputs []string) []inputResult {
	rs := make([]inputResult, len(inputs))
	for i, in := range inputs {
		rs[i] = inputResult{field: cmd.Annotations["field"], Input: in}
	}
	return rs
}

// firstFailure is the error of the first input that failed, in input order,
// or nil when every input went well. Each error gets a hint that ends in a
// command, as the error of the envelope does.
func firstFailure(rs []inputResult) *out.Error {
	var first *out.Error
	for _, r := range rs {
		if r.Error == nil {
			continue
		}
		out.P.FinishHint(r.Error)
		if first == nil {
			first = r.Error
		}
	}
	return first
}

// finish prints the result of a command that takes several inputs: ok when
// every input went well, else not ok with the error and the exit code of the
// first input that failed.
func finish(cmd *cobra.Command, data any, rs []inputResult) error {
	if e := firstFailure(rs); e != nil {
		return softFail(cmd, data, e)
	}
	return done(cmd, data)
}

// resultsText is one line per input: ok or failed, the input, and the file
// written or what went wrong.
func resultsText(rs []inputResult) string {
	var b strings.Builder
	for _, r := range rs {
		switch {
		case r.Error != nil:
			fmt.Fprintf(&b, "failed  %s  %s: %s\n", out.SafeText(r.Input), r.Error.Code, out.SafeText(r.Error.Message))
		case r.Output != "" && r.Note != "":
			fmt.Fprintf(&b, "ok      %s  %s  (%s)\n", out.SafeText(r.Input), out.SafeText(r.Output), r.Note)
		case r.Output != "":
			fmt.Fprintf(&b, "ok      %s  %s\n", out.SafeText(r.Input), out.SafeText(r.Output))
		case r.Note != "":
			fmt.Fprintf(&b, "ok      %s  (%s)\n", out.SafeText(r.Input), r.Note)
		default:
			fmt.Fprintf(&b, "ok      %s\n", out.SafeText(r.Input))
		}
	}
	return b.String()
}

// batchOut is the result of a command that writes one file per input: the
// files written (or, in a dry run, to be written) and one result per input.
type batchOut struct {
	filesOut
	Results []inputResult `json:"results"`
}

func (r batchOut) Text() string {
	s := resultsText(r.Results)
	if r.Note != "" {
		s += r.Note + "\n"
	}
	return s
}

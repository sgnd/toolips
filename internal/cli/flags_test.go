package cli

import (
	"reflect"
	"testing"

	"github.com/spf13/pflag"
)

// endOfFlags marks the word after a flag that takes a value, for a long
// flag and a short one alone or at the end of a group, and marks nothing
// when that flag is the last word.
func TestEndOfFlagsMarksValues(t *testing.T) {
	fs := pflag.NewFlagSet("t", pflag.ContinueOnError)
	fs.StringP("to", "o", "", "")
	fs.BoolP("verbose", "v", false, "")
	for _, tc := range []struct {
		args []string
		end  int
		want map[int]bool
	}{
		{[]string{"--to", "a"}, 2, map[int]bool{1: true}},
		{[]string{"--to"}, 1, map[int]bool{}},
		{[]string{"-o", "a", "b"}, 3, map[int]bool{1: true}},
		{[]string{"-o"}, 1, map[int]bool{}},
		{[]string{"-vo", "a"}, 2, map[int]bool{1: true}},
		{[]string{"-ov", "a"}, 2, map[int]bool{}},
		{[]string{"-v", "a"}, 2, map[int]bool{}},
		{[]string{"-o", "--", "x"}, 3, map[int]bool{1: true}},
		{[]string{"a", "--", "-o"}, 1, map[int]bool{}},
	} {
		end, values := endOfFlags(fs, tc.args)
		if end != tc.end || !reflect.DeepEqual(values, tc.want) {
			t.Errorf("endOfFlags(%q) = %d %v, want %d %v", tc.args, end, values, tc.end, tc.want)
		}
	}
}

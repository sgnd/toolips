package cli

import (
	"os"
	"strings"
	"testing"
)

// The answer to a stop says the unfinished files were removed only when
// they were; a folder that could not be removed is named.
func TestCancelledAnswerSaysWhatHappened(t *testing.T) {
	e := cancelledError(os.Interrupt, nil)
	if e.Code != "CANCELLED" || e.Exit != 1 || !strings.Contains(e.Message, "were removed") {
		t.Errorf("all removed: %+v", e)
	}
	left := []string{"/a/.toolips-stage-0123456789abcdef", "/b/.toolips-stage-fedcba9876543210"}
	e = cancelledError(os.Interrupt, left)
	if e.Code != "CANCELLED" || e.Exit != 1 || strings.Contains(e.Message, "were removed") {
		t.Errorf("folders left: %+v", e)
	}
	for _, dir := range left {
		if !strings.Contains(e.Message, dir) {
			t.Errorf("message %q does not name %s", e.Message, dir)
		}
	}
}

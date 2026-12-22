package out

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
)

// countJSON is the number of JSON values in b.
func countJSON(t *testing.T, b []byte) int {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(b))
	n := 0
	for {
		var v any
		err := dec.Decode(&v)
		if err == io.EOF {
			return n
		}
		if err != nil {
			t.Fatalf("not JSON: %v in %q", err, b)
		}
		n++
	}
}

// A signal after the run has answered changes nothing: one answer.
func TestInterruptAfterTheAnswerAddsNothing(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{Format: "json", W: &buf}
	p.Print("image.rotate", map[string]any{"files": []string{"a.png"}}, nil)
	stopped := false
	if _, ok := p.Interrupt("image.rotate", func() *Error { stopped = true; return E(CodeCancelled, "", "stopped") }); ok || stopped {
		t.Errorf("Interrupt answered (%v) or stopped the work (%v) after the answer", ok, stopped)
	}
	if n := countJSON(t, buf.Bytes()); n != 1 {
		t.Errorf("%d answers, want 1: %s", n, buf.String())
	}
	if !p.answer.TryLock() {
		t.Fatal("Interrupt kept the lock after the run had answered")
	}
	p.answer.Unlock()
}

// A signal before the answer gives the one answer, CANCELLED, and keeps the
// lock, so the answer of the run that was stopped cannot follow it.
func TestInterruptGivesTheOnlyAnswer(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{Format: "json", W: &buf}
	code, ok := p.Interrupt("image.rotate", func() *Error { return E(CodeCancelled, "", "stopped") })
	if !ok || code != ExitFailed {
		t.Fatalf("Interrupt gave %d, %v; want 1, true", code, ok)
	}
	if p.answer.TryLock() {
		t.Fatal("the lock is free: another answer could follow")
	}
	var env Envelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil || env.OK || env.Error.Code != "CANCELLED" {
		t.Errorf("answer %s (%v), want one CANCELLED envelope", buf.String(), err)
	}
}

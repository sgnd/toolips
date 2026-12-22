package out

import (
	"regexp"
	"testing"
)

// A code is SUBJECT_OUTCOME. USAGE and CANCELLED are the single words.
var singleWord = map[string]bool{"USAGE": true, "CANCELLED": true}

var codeName = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z][A-Z0-9]*)+$`)

func TestCatalogueShape(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Catalogue() {
		if !singleWord[c.Name] && !codeName.MatchString(c.Name) {
			t.Errorf("code %q is not SUBJECT_OUTCOME", c.Name)
		}
		if seen[c.Name] {
			t.Errorf("code %q is defined twice", c.Name)
		}
		seen[c.Name] = true
		if c.Exit < ExitFailed || c.Exit > ExitExists {
			t.Errorf("code %s has exit %d, want 1 to 8", c.Name, c.Exit)
		}
	}
}

// The exit codes of spec 6.3: each example code sits in its row.
func TestCatalogueExitCodes(t *testing.T) {
	want := map[string]int{
		"USAGE": 2, "PDF_INVALID": 2, "FORMAT_UNSUPPORTED": 2,
		"INPUT_NOT_FOUND": 3, "ENGINE_MISSING": 3, "MODEL_MISSING": 3,
		"HOST_UNREACHABLE": 4, "TLS_FAILED": 4, "HTTP_DENIED": 5,
		"NEEDS_PERSON": 6, "CONFIRM_REQUIRED": 6, "SAFETY_SETTING": 6,
		"RUN_WAIT_TIMEOUT": 7, "HOST_TIMEOUT": 7, "OUTPUT_EXISTS": 8,
		"WRITE_FAILED": 1, "CANCELLED": 1,
	}
	got := map[string]int{}
	for _, c := range Catalogue() {
		got[c.Name] = c.Exit
	}
	for name, exit := range want {
		if got[name] != exit {
			t.Errorf("%s: exit %d, want %d", name, got[name], exit)
		}
	}
}

func TestEUsesTheCatalogueExit(t *testing.T) {
	e := E(CodeOutputExists, "h", "%s exists", "a.pdf")
	if e.Exit != 8 || e.Code != "OUTPUT_EXISTS" || e.Message != "a.pdf exists" {
		t.Errorf("got %+v", e)
	}
}

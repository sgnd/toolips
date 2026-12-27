package cli

import (
	"regexp"
	"runtime/debug"
	"strings"
	"testing"
)

// noticeRows is the module and version of each row of the table in
// THIRD_PARTY_NOTICES.md.
func noticeRows(t *testing.T) map[string]string {
	t.Helper()
	rows := map[string]string{}
	row := regexp.MustCompile(`(?m)^\| (\S+) \| (v\S+) \| [^|]+ \|$`)
	for _, m := range row.FindAllStringSubmatch(repoFile(t, "THIRD_PARTY_NOTICES.md"), -1) {
		rows[m[1]] = m[2]
	}
	return rows
}

// Every module go.mod requires is built into the binary (the notices
// script lists them with go list -deps), so each must have its row and its
// licence text in THIRD_PARTY_NOTICES.md, at the version go.mod pins.
func TestNoticesNameEveryModule(t *testing.T) {
	rows := noticeRows(t)
	notices := repoFile(t, "THIRD_PARTY_NOTICES.md")
	req := regexp.MustCompile(`(?m)^\s*(?:require\s+)?([a-z0-9.\-]+\.[a-z]+/\S+) (v\S+)`)
	found := 0
	for _, m := range req.FindAllStringSubmatch(repoFile(t, "go.mod"), -1) {
		found++
		path, version := m[1], m[2]
		if rows[path] != version {
			t.Errorf("THIRD_PARTY_NOTICES.md has %s at %q, go.mod requires %s; run sh scripts/third-party-notices.sh", path, rows[path], version)
		}
		if !strings.Contains(notices, "\n## "+path+" "+version+"\n") {
			t.Errorf("THIRD_PARTY_NOTICES.md has no licence text for %s %s", path, version)
		}
	}
	if found < 10 {
		t.Fatalf("read only %d modules from go.mod; the pattern no longer fits it", found)
	}
}

// The modules linked into this test binary are those of the command plus
// test-only ones; each that the command uses has a row. A module in a row
// that nothing builds any more is an old row.
func TestNoticesHaveNoOldRows(t *testing.T) {
	info, ok := debug.ReadBuildInfo()
	if !ok || len(info.Deps) == 0 {
		t.Skip("no build information in this test binary")
	}
	linked := map[string]bool{}
	for _, d := range info.Deps {
		linked[d.Path] = true
	}
	for path := range noticeRows(t) {
		if !linked[path] && !strings.Contains(repoFile(t, "go.mod"), path+" ") {
			t.Errorf("THIRD_PARTY_NOTICES.md names %s, which neither go.mod nor the binary has", path)
		}
	}
}

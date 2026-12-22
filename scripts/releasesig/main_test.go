package main

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// installScript is the install.sh of this repository.
const installScript = "../../install.sh"

// installWith writes an install.sh into dir whose KEYS line is keys and
// whose NEWEST line is v0.5.0.
func installWith(t *testing.T, dir, keys string) string {
	t.Helper()
	return installNewest(t, dir, keys, `NEWEST="v0.5.0"`)
}

// installNewest writes an install.sh into dir whose KEYS line is keys, with
// newest as its NEWEST line ("" = none).
func installNewest(t *testing.T, dir, keys, newest string) string {
	t.Helper()
	p := filepath.Join(dir, "install.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nKEYS=\""+keys+"\"\n"+newest+"\necho hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNewSignAndCheck(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "release.key")
	if err := run([]string{"new", keyFile}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("key file mode %v, want 0600", fi.Mode().Perm())
	}
	if err := run([]string{"new", keyFile}); err == nil {
		t.Error("new wrote over an existing key")
	}
	priv, _ := os.ReadFile(keyFile)
	pub, err := publicOf(string(priv))
	if err != nil {
		t.Fatal(err)
	}

	sums := filepath.Join(dir, "checksums.txt")
	if err := os.WriteFile(sums, []byte(versionLine("v0.5.0", "2026-12-21")+"abc  toolips_linux_amd64.tar.gz\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("RELEASE_SIGNING_KEY", "")
	if err := run([]string{"sign", sums, "v0.5.0", installWith(t, dir, pub)}); err == nil || !strings.Contains(err.Error(), "secret RELEASE_SIGNING_KEY of the environment release") {
		t.Errorf("no key: %v", err)
	}
	t.Setenv("RELEASE_SIGNING_KEY", string(priv))
	for name, c := range map[string]struct{ keys, say string }{
		"the placeholder": {placeholderKey, "the release key is not set yet"},
		"no key":          {"", "the release key is not set yet"},
		"another key":     {otherKey(t), "install.sh would refuse this release"},
	} {
		if err := run([]string{"sign", sums, "v0.5.0", installWith(t, dir, c.keys)}); err == nil || !strings.Contains(err.Error(), c.say) {
			t.Errorf("install.sh with %s: %v, want %q", name, err, c.say)
		}
		if _, err := os.Stat(sums + ".sig"); err == nil {
			t.Fatalf("install.sh with %s: wrote a signature install.sh refuses", name)
		}
	}
	install := installWith(t, dir, pub)
	if err := run([]string{"sign", sums, "v0.5.0", install}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(sums)
	sig, _ := os.ReadFile(sums + ".sig")
	if err := verify(b, sig, []string{pub}); err != nil {
		t.Errorf("the written signature: %v", err)
	}
	if err := run([]string{"sign", sums, "v0.6.0", install}); err == nil || !strings.Contains(err.Error(), "must name v0.6.0") {
		t.Errorf("signed under another tag: %v", err)
	}
	if err := run([]string{"sign", sums}); err == nil {
		t.Error("sign without a tag worked")
	}
	if err := run([]string{"public", keyFile}); err != nil {
		t.Error(err)
	}
	if err := run([]string{"what", keyFile}); err == nil {
		t.Error("an unknown command worked")
	}
}

func otherKey(t *testing.T) string {
	t.Helper()
	pub, _, err := newKey()
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

// Two keys while the key is changed: both sign, and install.sh needs one.
func TestSignWithTwoKeys(t *testing.T) {
	dir := t.TempDir()
	pub1, priv1, _ := newKey()
	_, priv2, _ := newKey()
	sums := filepath.Join(dir, "checksums.txt")
	body := versionLine("v0.5.0", "2026-12-21")
	if err := os.WriteFile(sums, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RELEASE_SIGNING_KEY", priv2+"\n"+priv1+"\n")
	if err := run([]string{"sign", sums, "v0.5.0", installWith(t, dir, pub1)}); err != nil {
		t.Fatal(err)
	}
	sig, _ := os.ReadFile(sums + ".sig")
	if n := strings.Count(string(sig), "\n"); n != 2 {
		t.Errorf("%d signature lines, want 2", n)
	}
}

func TestVerifyRefuses(t *testing.T) {
	pub, priv, _ := newKey()
	sums := []byte(versionLine("v0.5.0", "2026-12-21"))
	line, err := signLine(priv, sums)
	if err != nil {
		t.Fatal(err)
	}
	if err := verify(sums, []byte(line), []string{pub}); err != nil {
		t.Errorf("a good signature: %v", err)
	}
	if err := verify(append(sums, 'x'), []byte(line), []string{pub}); err == nil {
		t.Error("a changed checksums.txt passed")
	}
	if err := verify(sums, []byte("hello\n"), []string{pub}); err == nil {
		t.Error("a file without a signature passed")
	}
	if err := verify(sums, []byte(line), nil); err == nil {
		t.Error("no key passed")
	}
}

// A key or a signature that decodes as base64 but has the wrong length is
// not one: verify and the signing refuse it with an error, and a checksums
// file whose first line is not "toolips-release TAG DAY" names no tag.
func TestWrongLengthsAndFirstLines(t *testing.T) {
	pub, priv, _ := newKey()
	sums := []byte(versionLine("v0.5.0", "2026-12-21"))
	if got := publicKeys([]string{"AAAA", pub}); len(got) != 1 {
		t.Errorf("publicKeys kept %d keys, want only the one Ed25519 key", len(got))
	}
	if err := verify(sums, []byte("AAAA\n"), []string{pub}); err != errNotSigned {
		t.Errorf("a short signature line: %v, want errNotSigned", err)
	}
	if _, err := signLine("AAAA", sums); err == nil {
		t.Error("a private key of three bytes signed")
	}
	if _, err := signLine(priv, sums); err != nil {
		t.Errorf("a good private key: %v", err)
	}
	for _, first := range []string{"other v0.5.0 2026-12-21", "toolips-release v0.5.0", "toolips-release"} {
		if tag, ok := version([]byte(first + "\n")); ok {
			t.Errorf("version(%q) = %q; want no tag", first, tag)
		}
	}
	if tag, ok := version(sums); !ok || tag != "v0.5.0" {
		t.Errorf("version of a good first line: %q, %v", tag, ok)
	}
}

// sign refuses a tag that is not the NEWEST line of install.sh: a newer tag
// would be refused by no install.sh yet and a release step was forgotten; an
// older tag, published as the latest release, would be refused by every
// install without TOOLIPS_VERSION. Nothing is written then.
func TestSignRefusesATagThatIsNotNewest(t *testing.T) {
	dir := t.TempDir()
	pub, priv, _ := newKey()
	t.Setenv("RELEASE_SIGNING_KEY", priv)
	for _, c := range []struct {
		tag, newest, say string
	}{
		{"v0.5.1", `NEWEST="v0.5.0"`, "NEWEST line of"},
		{"v0.6.0", `NEWEST="v0.5.0"`, "NEWEST line of"},
		{"v0.4.9", `NEWEST="v0.5.0"`, "NEWEST line of"},
		{"v0.5.0", "", `has no NEWEST="..." line`},
	} {
		sums := filepath.Join(dir, "checksums.txt")
		if err := os.WriteFile(sums, []byte(versionLine(c.tag, "2026-12-22")), 0o644); err != nil {
			t.Fatal(err)
		}
		err := run([]string{"sign", sums, c.tag, installNewest(t, dir, pub, c.newest)})
		if err == nil || !strings.Contains(err.Error(), c.say) {
			t.Errorf("tag %s, install.sh with %q: %v, want %q", c.tag, c.newest, err, c.say)
		}
		if _, err := os.Stat(sums + ".sig"); err == nil {
			t.Fatalf("tag %s, install.sh with %q: wrote a signature", c.tag, c.newest)
		}
	}
	sums := filepath.Join(dir, "checksums.txt")
	if err := os.WriteFile(sums, []byte(versionLine("v0.5.1", "2026-12-22")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"sign", sums, "v0.5.1", installNewest(t, dir, pub, `NEWEST="v0.5.1"`)}); err != nil {
		t.Errorf("tag v0.5.1, install.sh with NEWEST v0.5.1: %v", err)
	}
}

// The install.sh of this repository holds a KEYS line and a NEWEST line that
// the script reads, and the version line has the form the installer reads.
func TestInstallScriptKeysLine(t *testing.T) {
	b, err := os.ReadFile(installScript)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := keysOf(string(b)); !ok {
		t.Fatal(`install.sh has no KEYS="..." line`)
	}
	if v, ok := newestOf(string(b)); !ok || !regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(v) {
		t.Fatalf(`install.sh has no NEWEST="vX.Y.Z" line (%q)`, v)
	}
	if got := versionLine("v0.5.0", "2026-12-21"); got != "toolips-release v0.5.0 2026-12-21\n" {
		t.Errorf("version line %q", got)
	}
}

// releaseJob is the lines of the job release of the release workflow.
func releaseJob(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	var job []string
	in := false
	for _, line := range strings.Split(string(b), "\n") {
		if len(line) > 2 && line[:2] == "  " && line[2] != ' ' {
			in = line == "  release:"
		}
		if in {
			job = append(job, line)
		}
	}
	if len(job) == 0 {
		t.Fatal("release.yml has no job release")
	}
	return job
}

// lineOf is the index of the first line of job that holds s, or -1.
func lineOf(job []string, s string) int {
	for i, line := range job {
		if strings.Contains(line, s) {
			return i
		}
	}
	return -1
}

// The release workflow cannot run on a branch here, so its shape is held
// by a test: the signing key is a secret of the environment release (which
// only v* tags may use), and the job signs before it attests or publishes,
// so a signing step that stops publishes nothing.
func TestReleaseWorkflowSignsBeforePublishing(t *testing.T) {
	job := releaseJob(t)
	if lineOf(job, "    environment: release") < 0 {
		t.Error("the job release does not run in the environment release")
	}
	sign := lineOf(job, "go run ./scripts/releasesig sign")
	attest := lineOf(job, "actions/attest-build-provenance@")
	publish := lineOf(job, "gh release create")
	if sign < 0 || attest < 0 || publish < 0 {
		t.Fatalf("a step is missing: sign %d, attest %d, publish %d", sign, attest, publish)
	}
	if sign > attest || sign > publish {
		t.Errorf("the job attests (line %d) or publishes (line %d) before it signs (line %d)", attest, publish, sign)
	}
	if key := lineOf(job, "secrets.RELEASE_SIGNING_KEY"); key < 0 || key > sign {
		t.Errorf("the key is read at line %d, not in the signing step (line %d)", key, sign)
	}
}

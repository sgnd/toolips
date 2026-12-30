//go:build !windows

package main

// These tests run install.sh itself, with a stand-in curl that serves a
// release from a folder, and with only the checking program under test on
// PATH. Nothing reaches the network.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func readScript(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(installScript)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// withKey is install.sh trusting pub.
func withKey(t *testing.T, pub string) string {
	t.Helper()
	s := readScript(t)
	if !keysLine.MatchString(s) {
		t.Fatal(`install.sh has no KEYS="..." line`)
	}
	return keysLine.ReplaceAllLiteralString(s, `KEYS="`+pub+`"`)
}

// withNewest is script with v as the newest release it knows, so that a test
// does not change when the release steps raise that line.
func withNewest(t *testing.T, script, v string) string {
	t.Helper()
	if !newestLine.MatchString(script) {
		t.Fatal(`install.sh has no NEWEST="..." line`)
	}
	return newestLine.ReplaceAllLiteralString(script, `NEWEST="`+v+`"`)
}

// the programs install.sh may use, besides the one that checks a signature
var installTools = []string{"sh", "tar", "gzip", "uname", "tr", "grep", "cut", "awk", "sed", "head", "wc", "cat",
	"mktemp", "rm", "cp", "mv", "chmod", "mkdir", "sha256sum", "shasum", "env", "basename", "dirname"}

// checkers are the programs install.sh can check a signature with.
var checkers = []string{"openssl", "perl"}

// canCheck: this computer's copy of the program can check an Ed25519
// signature (macOS's own openssl, LibreSSL, cannot).
func canCheck(checker string) bool {
	p, err := exec.LookPath(checker)
	if err != nil {
		return false
	}
	if checker == "openssl" {
		out, _ := exec.Command(p, "pkeyutl", "-help").CombinedOutput()
		return bytes.Contains(out, []byte("-rawin"))
	}
	return exec.Command(p, "-MMath::BigInt", "-MDigest::SHA", "-MMIME::Base64", "-e", "1").Run() == nil
}

// noChecker skips a test on a computer that cannot check a signature; in
// CI, where one always can, a green run must mean the check ran.
func noChecker(t *testing.T) {
	t.Helper()
	if os.Getenv("CI") != "" {
		t.Fatal("neither OpenSSL 3 nor perl with Math::BigInt is here: the signature check was not tested")
	}
	t.Skip("neither OpenSSL 3 nor perl with Math::BigInt is on this computer")
}

type release struct {
	archive []byte
	sums    string
	sig     string // "" = the release has no checksums.txt.sig
}

func archiveFile() string { return "toolips_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz" }

// newRelease is release tag for this computer whose toolips is a script
// that prints mark.
func newRelease(t *testing.T, tag, mark string) release {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("#!/bin/sh\necho " + mark + "\n")
	if err := tw.WriteHeader(&tar.Header{Name: "toolips", Mode: 0o755, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return release{archive: buf.Bytes(), sums: versionLine(tag, "2026-12-21") + hex.EncodeToString(sum[:]) + "  " + archiveFile() + "\n"}
}

func signed(t *testing.T, priv string, rel release) release {
	t.Helper()
	line, err := signLine(priv, []byte(rel.sums))
	if err != nil {
		t.Fatal(err)
	}
	rel.sig = line
	return rel
}

// runInstall runs script against rel with only checker (and the plain
// tools) on PATH. It returns what the script printed, whether it ended
// well, and what it installed ("" = nothing).
func runInstall(t *testing.T, script string, rel release, checker string, env ...string) (output string, ok bool, installed string) {
	t.Helper()
	return runInstallIn(t, t.TempDir(), script, rel, checker, env...)
}

// runInstallIn is runInstall in dir, which is also HOME; the install goes
// to dir/dest, which is not on PATH.
func runInstallIn(t *testing.T, dir, script string, rel release, checker string, env ...string) (output string, ok bool, installed string) {
	t.Helper()
	served, bin, dest := filepath.Join(dir, "release"), filepath.Join(dir, "bin"), filepath.Join(dir, "dest")
	for _, d := range []string{served, bin, dest} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, body string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(served, archiveFile()), string(rel.archive), 0o644)
	write(filepath.Join(served, "checksums.txt"), rel.sums, 0o644)
	if rel.sig != "" {
		write(filepath.Join(served, "checksums.txt.sig"), rel.sig, 0o644)
	}
	// curl: the last word is the URL, -o names the file; a file the
	// release does not have fails as curl -f does on a 404. Each call
	// adds its words to the file curl-args, one line a call.
	write(filepath.Join(bin, "curl"), `#!/bin/sh
echo "$*" >> "$SERVED/../curl-args"
out=
while [ $# -gt 1 ]; do
  [ "$1" = -o ] && out=$2
  shift
done
[ -n "$out" ] && [ -f "$SERVED/${1##*/}" ] || exit 22
cp "$SERVED/${1##*/}" "$out"
`, 0o755)
	for _, tool := range append(append([]string{}, installTools...), checker) {
		if p, err := exec.LookPath(tool); err == nil {
			if err := os.Symlink(p, filepath.Join(bin, tool)); err != nil && !os.IsExist(err) {
				t.Fatal(err)
			}
		}
	}
	path := filepath.Join(dir, "install.sh")
	write(path, script, 0o644)
	cmd := installCommand(path)
	cmd.Env = append([]string{"PATH=" + bin, "HOME=" + dir, "SHELL=/bin/sh", "TOOLIPS_INSTALL_DIR=" + dest,
		"SERVED=" + served, "TMPDIR=" + dir}, env...)
	b, err := cmd.CombinedOutput()
	got, _ := os.ReadFile(filepath.Join(dest, "toolips"))
	return string(b), err == nil, string(got)
}

// installCommand is the command that runs the install script at path.
var installCommand = func(path string) *exec.Cmd { return exec.Command("/bin/sh", path) }

// The archive download shows curl's progress bar when the error output is
// a terminal, and only then; the small files stay silent.
func TestInstallScriptShowsTheDownload(t *testing.T) {
	pub, priv, err := newKey()
	if err != nil {
		t.Fatal(err)
	}
	script := withNewest(t, withKey(t, pub), "v0.5.0")
	for _, checker := range checkers {
		if !canCheck(checker) {
			continue
		}
		rel := signed(t, priv, newRelease(t, "v0.5.0", "new"))
		piped := t.TempDir()
		if _, ok, _ := runInstallIn(t, piped, script, rel, checker); !ok || strings.Contains(curlArgs(t, piped), "--progress-bar") {
			t.Errorf("piped (ok=%v): curl ran with %q", ok, curlArgs(t, piped))
		}
		// script(1) gives the install a terminal.
		wrap, err := exec.LookPath("script")
		if err != nil {
			t.Skip("no script(1) to give the install a terminal")
		}
		old := installCommand
		installCommand = func(path string) *exec.Cmd {
			if runtime.GOOS == "darwin" {
				return exec.Command(wrap, "-q", "/dev/null", "/bin/sh", path)
			}
			return exec.Command(wrap, "-qec", "/bin/sh "+path, "/dev/null")
		}
		defer func() { installCommand = old }()
		term := t.TempDir()
		_, ok, _ := runInstallIn(t, term, script, rel, checker)
		var shown []string
		for _, line := range strings.Split(strings.TrimSpace(curlArgs(t, term)), "\n") {
			if strings.Contains(line, "--progress-bar") {
				shown = append(shown, line[strings.LastIndex(line, "/")+1:])
			}
		}
		if !ok || len(shown) != 1 || shown[0] != archiveFile() {
			t.Errorf("at a terminal (ok=%v): progress bar for %v, want only %s", ok, shown, archiveFile())
		}
		return
	}
	noChecker(t)
}

// curlArgs is what the stand-in curl was called with in dir.
func curlArgs(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "curl-args"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstallScriptChecksTheSignature(t *testing.T) {
	pub, priv, err := newKey()
	if err != nil {
		t.Fatal(err)
	}
	_, other, _ := newKey()
	script := withNewest(t, withKey(t, pub), "v0.5.0")
	ran := 0
	for _, checker := range checkers {
		if !canCheck(checker) {
			continue
		}
		ran++
		good := signed(t, priv, newRelease(t, "v0.5.0", "good"))

		// someone who can write the release's files replaces the archive
		// and checksums.txt together; they cannot sign the new one
		replaced := newRelease(t, "v0.5.0", "replaced")
		replaced.sig = good.sig

		foreign := signed(t, other, newRelease(t, "v0.5.0", "foreign"))
		unsigned := newRelease(t, "v0.5.0", "unsigned")
		junk := newRelease(t, "v0.5.0", "junk")
		junk.sig = "hello\n"

		two := newRelease(t, "v0.5.0", "two")
		two.sig = signed(t, other, two).sig + signed(t, priv, two).sig

		crlf := signed(t, priv, newRelease(t, "v0.5.0", "crlf"))
		crlf.sig = strings.TrimSuffix(crlf.sig, "\n") + "\r\n"

		older := signed(t, priv, newRelease(t, "v0.5.0", "older"))
		noVersion := newRelease(t, "v0.5.0", "no version")
		noVersion.sums = noVersion.sums[strings.IndexByte(noVersion.sums, '\n')+1:]
		noVersion = signed(t, priv, noVersion)

		for _, c := range []struct {
			name    string
			rel     release
			env     []string
			install bool
			say     string // what a refusal must say
		}{
			{"a signed release installs", good, nil, true, ""},
			{"a signed release asked for by version", good, []string{"TOOLIPS_VERSION=v0.5.0"}, true, ""},
			{"one signature of two is ours", two, nil, true, ""},
			{"Windows line ends", crlf, nil, true, ""},
			{"archive and checksums.txt replaced together", replaced, nil, false, "not signed with the Toolips project's key"},
			{"signed by another key", foreign, nil, false, "not signed with the Toolips project's key"},
			{"no signature file", unsigned, nil, false, "has no signature"},
			{"an unsigned release asked for by version", unsigned, []string{"TOOLIPS_VERSION=v0.5.0"}, false, "has no signature"},
			{"a signature file without a signature", junk, nil, false, "has no signature"},
			{"a signed release under another version", older, []string{"TOOLIPS_VERSION=v0.6.0"}, false, "holds Toolips v0.5.0"},
			{"a signed release that names no version", noVersion, nil, false, "does not name its version"},
		} {
			t.Run(checker+"/"+c.name, func(t *testing.T) {
				out, ok, installed := runInstall(t, script, c.rel, checker, c.env...)
				if c.install {
					if !ok || !strings.Contains(installed, "echo") {
						t.Fatalf("not installed (ok=%v):\n%s", ok, out)
					}
					return
				}
				if ok || installed != "" {
					t.Fatalf("installed %q (ok=%v), want a refusal:\n%s", installed, ok, out)
				}
				if !strings.Contains(out, c.say) || !strings.Contains(out, "nothing was installed") {
					t.Errorf("the refusal does not say %q and \"nothing was installed\":\n%s", c.say, out)
				}
			})
		}
	}
	if ran == 0 {
		noChecker(t)
	}
}

// The install.sh of the repository, before the maintainer puts the release
// key in, refuses every release that needs a signature, and says why.
func TestInstallScriptWithoutAReleaseKey(t *testing.T) {
	_, priv, _ := newKey()
	rel := signed(t, priv, newRelease(t, "v0.5.0", "good"))
	for _, script := range []string{withKey(t, placeholderKey), withKey(t, "")} {
		out, ok, installed := runInstall(t, script, rel, "perl")
		if ok || installed != "" {
			t.Fatalf("installed without a release key:\n%s", out)
		}
		if !strings.Contains(out, "release key is not set yet") || !strings.Contains(out, "nothing was installed") {
			t.Errorf("the refusal does not say that the release key is not set yet:\n%s", out)
		}
	}
}

// A computer with no program to check a signature installs nothing.
func TestInstallScriptWithoutAChecker(t *testing.T) {
	pub, priv, _ := newKey()
	rel := signed(t, priv, newRelease(t, "v0.5.0", "good"))
	out, ok, installed := runInstall(t, withKey(t, pub), rel, "no-such-program")
	if ok || installed != "" {
		t.Fatalf("installed without checking the signature:\n%s", out)
	}
	if !strings.Contains(out, "OpenSSL") || !strings.Contains(out, "perl") || !strings.Contains(out, "nothing was installed") {
		t.Errorf("the refusal does not name OpenSSL and perl:\n%s", out)
	}
}

// Releases up to v0.4.0 were never signed. install.sh knows the
// checksums.txt each of them was released with, and installs one, asked
// for by version, only with exactly that file.
func TestInstallScriptOldReleases(t *testing.T) {
	pub, _, _ := newKey()
	script := withKey(t, pub)
	for _, v := range []string{"v0.0.1", "v0.1.0", "v0.2.0", "v0.3.0", "v0.4.0"} {
		sums, err := os.ReadFile(filepath.Join("testdata", v, "checksums.txt"))
		if err != nil {
			t.Fatal(err)
		}
		rel := newRelease(t, v, "stand-in")
		// the published checksums.txt: the pin holds, and the stand-in
		// archive then fails the checksum, one step later
		rel.sums = string(sums)
		out, ok, installed := runInstall(t, script, rel, "no-such-program", "TOOLIPS_VERSION="+v)
		if ok || installed != "" || !strings.Contains(out, "does not match checksums.txt") {
			t.Errorf("%s with its own checksums.txt: want the pin accepted and the archive refused (ok=%v):\n%s", v, ok, out)
		}
		// the same files served as the newest release: refused as older
		// than the newest release install.sh knows, before the archive is
		// read
		out, ok, installed = runInstall(t, script, rel, "no-such-program")
		if want := "TOOLIPS_VERSION=" + v; ok || installed != "" || !strings.Contains(out, want) {
			t.Errorf("%s as the newest release: want a refusal that says %q (ok=%v):\n%s", v, want, ok, out)
		}
		// the release's files replaced together: the pin refuses them
		own := newRelease(t, v, "replaced")
		out, ok, installed = runInstall(t, script, own, "no-such-program", "TOOLIPS_VERSION="+v)
		if ok || installed != "" || !strings.Contains(out, "is not the checksums.txt Toolips "+v) {
			t.Errorf("%s with another checksums.txt: want a refusal (ok=%v):\n%s", v, ok, out)
		}
	}
}

// A version that is not a version word stops before any download.
func TestInstallScriptRefusesAStrangeVersion(t *testing.T) {
	pub, priv, _ := newKey()
	rel := signed(t, priv, newRelease(t, "v0.5.0", "good"))
	for _, v := range []string{"../v0.5.0", "v0.5.0/x", "-v1", "v1 2"} {
		out, ok, installed := runInstall(t, withKey(t, pub), rel, "perl", "TOOLIPS_VERSION="+v)
		if ok || installed != "" || !strings.Contains(out, "is not a Toolips version") {
			t.Errorf("TOOLIPS_VERSION=%q: want a refusal (ok=%v):\n%s", v, ok, out)
		}
	}
}

// withPin is script with the pinned checksums.txt of the unsigned release
// version replaced by the sha256 of sums, so that a stand-in release made in
// the test installs through the pin.
func withPin(t *testing.T, script, version, sums string) string {
	t.Helper()
	pin := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(version) + ` [0-9a-f]{64}$`)
	if !pin.MatchString(script) {
		t.Fatalf("install.sh pins no checksums.txt for %s", version)
	}
	sum := sha256.Sum256([]byte(sums))
	return pin.ReplaceAllLiteralString(script, version+" "+hex.EncodeToString(sum[:]))
}

// v0.4.0, which has no signature, asked for by version installs through its
// pinned checksums.txt, with the release key on the KEYS line or without it.
func TestInstallScriptInstallsTheNewestUnsignedReleaseAskedFor(t *testing.T) {
	pub, _, _ := newKey()
	rel := newRelease(t, "v0.4.0", "v0.4.0")
	for name, keys := range map[string]string{"with a release key": pub, "without a release key": placeholderKey} {
		script := withPin(t, withKey(t, keys), "v0.4.0", rel.sums)
		out, ok, installed := runInstall(t, script, rel, "no-such-program", "TOOLIPS_VERSION=v0.4.0")
		if !ok || !strings.Contains(installed, "echo v0.4.0") {
			t.Errorf("%s: not installed (ok=%v):\n%s", name, ok, out)
		}
		if !strings.Contains(out, "has no signature") {
			t.Errorf("%s: the install does not say the release has no signature:\n%s", name, out)
		}
	}
}

// notNewest is the line an install of an older release asked for by version
// prints.
const notNewest = "is not the newest release"

// Asked for by version, a release older than the newest release install.sh
// knows installs: a signed one by its signature, v0.4.0 by its pinned
// checksums.txt. Each says in one line that it is not the newest; the newest
// asked for by version does not.
func TestInstallScriptInstallsAnOlderReleaseAskedFor(t *testing.T) {
	if !canCheck("perl") {
		noChecker(t)
	}
	pub, priv, _ := newKey()
	script := withNewest(t, withKey(t, pub), "v0.6.0")
	for _, c := range []struct {
		tag   string
		older bool
	}{{"v0.5.0", true}, {"v0.6.0", false}} {
		out, ok, installed := runInstall(t, script, signed(t, priv, newRelease(t, c.tag, c.tag)), "perl", "TOOLIPS_VERSION="+c.tag)
		if !ok || !strings.Contains(installed, "echo "+c.tag) {
			t.Errorf("a signed %s asked for by version: not installed (ok=%v):\n%s", c.tag, ok, out)
		}
		if got := strings.Count(out, notNewest); c.older && got != 1 || !c.older && got != 0 {
			t.Errorf("a signed %s asked for by version: %d lines say %q:\n%s", c.tag, got, notNewest, out)
		}
	}
	rel := newRelease(t, "v0.4.0", "v0.4.0")
	out, ok, installed := runInstall(t, withPin(t, withNewest(t, withKey(t, pub), "v0.5.0"), "v0.4.0", rel.sums), rel, "no-such-program", "TOOLIPS_VERSION=v0.4.0")
	if !ok || !strings.Contains(installed, "echo v0.4.0") {
		t.Errorf("v0.4.0 asked for by version: not installed (ok=%v):\n%s", ok, out)
	}
	if strings.Count(out, notNewest) != 1 || !strings.Contains(out, "v0.4.0 "+notNewest+" (v0.5.0)") {
		t.Errorf("v0.4.0 asked for by version: want one line that it is not the newest (v0.5.0):\n%s", out)
	}
}

// refusedAsOlder: the install refused rel served as the newest release, and
// said how to ask for version on purpose.
func refusedAsOlder(t *testing.T, what, version, out string, ok bool, installed string) {
	t.Helper()
	if ok || installed != "" {
		t.Errorf("%s served as the newest release: installed %q (ok=%v), want a refusal:\n%s", what, installed, ok, out)
		return
	}
	for _, say := range []string{"older than", "nothing was installed", "TOOLIPS_VERSION=" + version + " sh"} {
		if !strings.Contains(out, say) {
			t.Errorf("%s served as the newest release: the refusal does not say %q:\n%s", what, say, out)
		}
	}
}

// With no version asked for, a release up to v0.4.0 (no signature) served as
// the newest release is refused: each is older than the newest release
// install.sh knows. The refusal names the line that installs it on purpose.
func TestInstallScriptRefusesAnUnsignedNewestRelease(t *testing.T) {
	pub, _, _ := newKey()
	for _, v := range []string{"v0.0.1", "v0.4.0"} {
		rel := newRelease(t, v, v)
		for name, keys := range map[string]string{"with a release key": pub, "without a release key": placeholderKey} {
			script := withPin(t, withKey(t, keys), v, rel.sums)
			out, ok, installed := runInstall(t, script, rel, "no-such-program")
			refusedAsOlder(t, v+", "+name, v, out, ok, installed)
		}
	}
}

// With no version asked for, a signed release older than the newest release
// install.sh knows (the NEWEST line) is refused; one as new or newer installs.
func TestInstallScriptRefusesAnOlderSignedNewestRelease(t *testing.T) {
	if !canCheck("perl") {
		noChecker(t)
	}
	pub, priv, _ := newKey()
	// the install.sh of the repository: v0.4.1 comes before every signed
	// release
	out, ok, installed := runInstall(t, withKey(t, pub), signed(t, priv, newRelease(t, "v0.4.1", "v0.4.1")), "perl")
	refusedAsOlder(t, "a signed v0.4.1", "v0.4.1", out, ok, installed)

	script := withNewest(t, withKey(t, pub), "v0.6.0")
	for _, tag := range []string{"v0.5.0", "v0.5.9", "v0.0.1"} {
		out, ok, installed := runInstall(t, script, signed(t, priv, newRelease(t, tag, tag)), "perl")
		refusedAsOlder(t, "a signed "+tag, tag, out, ok, installed)
		if !strings.Contains(out, "older than v0.6.0") {
			t.Errorf("a signed %s: the refusal does not name v0.6.0:\n%s", tag, out)
		}
	}
	for _, tag := range []string{"v0.6.0", "v0.6.1", "v0.10.0", "v1.0.0"} {
		out, ok, installed := runInstall(t, script, signed(t, priv, newRelease(t, tag, tag)), "perl")
		if !ok || !strings.Contains(installed, "echo "+tag) {
			t.Errorf("a signed %s served as the newest release: not installed (ok=%v):\n%s", tag, ok, out)
		}
	}
}

// An update into a folder that is not on PATH says "Updated", and with a
// skill installed it reminds to install the skill again.
func TestInstallScriptSaysUpdated(t *testing.T) {
	pub, priv, err := newKey()
	if err != nil {
		t.Fatal(err)
	}
	script := withNewest(t, withKey(t, pub), "v0.5.0")
	for _, checker := range checkers {
		if !canCheck(checker) {
			continue
		}
		rel := signed(t, priv, newRelease(t, "v0.5.0", "new"))
		dir := t.TempDir()
		out, ok, _ := runInstallIn(t, dir, script, rel, checker)
		if !ok || !strings.Contains(out, "Next:") || strings.Contains(out, "skill install") {
			t.Fatalf("first install (ok=%v) should say Next and no skill reminder:\n%s", ok, out)
		}
		out, ok, _ = runInstallIn(t, dir, script, rel, checker)
		if !ok || !strings.Contains(out, "Updated") || strings.Contains(out, "skill install") {
			t.Errorf("update (ok=%v) should say Updated and no skill reminder:\n%s", ok, out)
		}
		skill := filepath.Join(dir, ".claude", "skills", "toolips")
		if err := os.MkdirAll(skill, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, ok, _ = runInstallIn(t, dir, script, rel, checker)
		if !ok || !strings.Contains(out, "toolips agent skill install") {
			t.Errorf("update with a skill (ok=%v) should remind to install the skill again:\n%s", ok, out)
		}
		return
	}
	noChecker(t)
}

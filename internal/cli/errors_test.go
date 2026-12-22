package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
)

// wantCode runs args and checks the error code and the exit code.
func wantCode(t *testing.T, args []string, code string) {
	t.Helper()
	exit, env := runFailure(t, append(args, "-o", "json"))
	e, _ := env["error"].(map[string]any)
	if e["code"] != code || exit != exitOf(code) {
		t.Errorf("%v: exit %d, error %v; want %s, exit %d", args, exit, e, code, exitOf(code))
	}
}

func exitOf(code string) int {
	for _, c := range out.Catalogue() {
		if c.Name == code {
			return c.Exit
		}
	}
	return -1
}

func skipFileModes(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("file modes do not stop a read or a write on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads and writes whatever the mode")
	}
}

// An image command that cannot write its output answers WRITE_FAILED
// (exit 1), as the PDF commands do; one that cannot read its input answers
// READ_FAILED (exit 1). Neither is a damaged picture.
func TestImageFileErrorsAreReadOrWriteFailed(t *testing.T) {
	skipFileModes(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "photo.png")
	writeNoisePNG(t, in, 32, 32) // compress makes it smaller, so it writes
	ro := filepath.Join(dir, "ro")
	if err := os.Mkdir(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(ro, 0o755)
	for _, verb := range [][]string{{"resize", "--width", "4"}, {"rotate"}, {"strip"}, {"compress"}, {"convert"}} {
		wantCode(t, append([]string{"image", verb[0], in, "--to-dir", ro}, verb[1:]...), "WRITE_FAILED")
	}
	wantCode(t, []string{"image", "merge", in, "--to", filepath.Join(ro, "x.pdf")}, "WRITE_FAILED")

	locked := filepath.Join(dir, "locked.png")
	writePNG(t, locked, 8, 8)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o644)
	for _, verb := range [][]string{{"resize", "--width", "4"}, {"strip"}, {"compress"}} {
		wantCode(t, append([]string{"image", verb[0], locked, "--to-dir", filepath.Join(dir, "out")}, verb[1:]...), "READ_FAILED")
	}
}

// An empty file named .png is a damaged picture, not a format toolips
// does not read.
func TestAnEmptyImageIsImageInvalid(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.png")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, verb := range [][]string{{"resize", "--width", "4"}, {"strip"}, {"compress"}, {"convert"}} {
		wantCode(t, append([]string{"image", verb[0], empty, "--to-dir", filepath.Join(dir, "out")}, verb[1:]...), "IMAGE_INVALID")
	}
}

// A --degrees that is not a turn is USAGE before any work: the input here
// is not even a picture or a PDF.
func TestDegreesThatAreNotATurnAreUsage(t *testing.T) {
	dir := t.TempDir()
	junk := filepath.Join(dir, "junk.png")
	_ = os.WriteFile(junk, []byte("not a picture"), 0o644)
	junkPDF := filepath.Join(dir, "junk.pdf")
	_ = os.WriteFile(junkPDF, []byte("not a pdf"), 0o644)
	wantCode(t, []string{"image", "rotate", junk, "--degrees", "45", "--to", filepath.Join(dir, "r.png")}, "USAGE")
	wantCode(t, []string{"document", "pdf", "rotate", junkPDF, "--degrees", "45", "--to", filepath.Join(dir, "r.pdf")}, "USAGE")
	_, env := runFailure(t, []string{"image", "rotate", junk, "--degrees", "45", "-o", "json"})
	if e, _ := env["error"].(map[string]any); !strings.Contains(fmt.Sprint(e["message"]), "a multiple of 90") {
		t.Errorf("message %q does not say what is taken: a multiple of 90", e["message"])
	}
	if !strings.Contains(flagDict["degrees"].usage, "a multiple of 90") {
		t.Errorf("--degrees help %q does not say a multiple of 90", flagDict["degrees"].usage)
	}
	// Any multiple of 90 turns the picture, as it did before.
	png := filepath.Join(dir, "p.png")
	writePNG(t, png, 4, 2)
	for i, d := range []string{"-90", "0", "360", "270"} {
		if code := runCaptured(t, []string{"image", "rotate", png, "--degrees", d, "--to", filepath.Join(dir, fmt.Sprintf("t%d.png", i)), "-o", "json"}); code != 0 {
			t.Errorf("--degrees %s: exit %d, want 0", d, code)
		}
	}
}

// A page selection that the PDF cannot meet is a mistake in the arguments
// for page extract and page delete, as it is for page list and page move.
func TestPageSelectionMistakesAreUsage(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "four.pdf")
	pdfOf(t, pdf, 20, 20, 20, 20)
	to := func(n string) string { return filepath.Join(dir, n+".pdf") }
	wantCode(t, []string{"document", "pdf", "page", "extract", pdf, "--pages", "99999999999999999999", "--to", to("a")}, "USAGE")
	wantCode(t, []string{"document", "pdf", "page", "extract", pdf, "--pages", "9", "--to", to("b")}, "USAGE")
	wantCode(t, []string{"document", "pdf", "page", "delete", pdf, "--pages", "1-4", "--to", to("c")}, "USAGE")
	wantCode(t, []string{"document", "pdf", "page", "delete", pdf, "--pages", "99999999999999999999", "--to", to("d")}, "USAGE")
}

// An empty host or domain is USAGE, and nothing is asked of the network.
func TestAnEmptyHostIsUsage(t *testing.T) {
	for _, args := range [][]string{
		{"network", "tls", "check", ""},
		{"network", "tls", "check", "  "},
		{"network", "dns", "show", ""},
		{"network", "email", "check", " "},
		{"network", "domain", "list", "", "--api", "http://127.0.0.1:1/"},
	} {
		wantCode(t, args, "USAGE")
	}
}

// A password or token file that exists and cannot be read is READ_FAILED;
// one that is not there is INPUT_NOT_FOUND.
func TestSecretFilesThatCannotBeRead(t *testing.T) {
	skipFileModes(t)
	dir := t.TempDir()
	pdf := filepath.Join(dir, "a.pdf")
	pdfOf(t, pdf, 20)
	locked := filepath.Join(dir, "secret.txt")
	_ = os.WriteFile(locked, []byte("pw\n"), 0o600)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o600)
	wantCode(t, []string{"document", "pdf", "encrypt", pdf, "--password-file", locked, "--to", filepath.Join(dir, "l.pdf")}, "READ_FAILED")
	wantCode(t, []string{"security", "jwt", "show", locked}, "READ_FAILED")
	wantCode(t, []string{"document", "pdf", "encrypt", pdf, "--password-file", filepath.Join(dir, "none"), "--to", filepath.Join(dir, "m.pdf")}, "INPUT_NOT_FOUND")
	wantCode(t, []string{"file", "check", "--sum-file", locked}, "READ_FAILED")
}

// silentTCP is an address that accepts connections and never answers.
func silentTCP(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			c.Close()
		}
	})
	return ln.Addr().String()
}

// silentUDP is an address that takes DNS questions and never answers.
func silentUDP(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	return pc.LocalAddr().String()
}

// A host that does not answer in time is HOST_TIMEOUT, exit 7, in every
// network command: the documented "7 timeout".
func TestANetworkTimeoutIsHostTimeout(t *testing.T) {
	host, port, _ := net.SplitHostPort(silentTCP(t))
	wantCode(t, []string{"network", "tls", "check", host, "--port", port, "--timeout", "1s"}, "HOST_TIMEOUT")
	dns := silentUDP(t)
	wantCode(t, []string{"network", "dns", "show", "example.test", "--server", dns, "--timeout", "1s"}, "HOST_TIMEOUT")
	wantCode(t, []string{"network", "email", "check", "example.test", "--server", dns, "--timeout", "1s"}, "HOST_TIMEOUT")
}

// The timeouts of http show and domain list (15 and 30 seconds, no flag)
// are too long for a unit test; the walk runs them. Here: their errors.
func TestClassifyTimeouts(t *testing.T) {
	ctxErr := &url.Error{Op: "Get", URL: "http://x/", Err: context.DeadlineExceeded}
	netErr := &url.Error{Op: "Get", URL: "http://x/", Err: &net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}}
	dnsErr := &net.DNSError{Err: "i/o timeout", IsTimeout: true}
	for _, err := range []error{ctxErr, netErr, dnsErr} {
		e, ok := classify(err)
		if !ok || e.Code != "HOST_TIMEOUT" || e.Exit != 7 {
			t.Errorf("%v: %v, %v; want HOST_TIMEOUT, exit 7", err, e, ok)
		}
	}
	if e, ok := classify(errors.New("connection refused")); ok {
		t.Errorf("a plain error is classed as %v", e)
	}
}

// exitTable reads the exit code table of a file: each row is an exit code,
// its meaning and the codes it answers with.
func exitTable(t *testing.T, file ...string) map[int][]string {
	t.Helper()
	body := repoFile(t, file...)
	i := strings.Index(body, "\n| Exit | Meaning | Codes |\n")
	if i < 0 {
		t.Fatalf("%s has no table \"| Exit | Meaning | Codes |\"", filepath.Join(file...))
	}
	rows := map[int][]string{}
	code := regexp.MustCompile("`([A-Z_]+)`")
	for _, line := range strings.Split(body[i+1:], "\n")[2:] {
		cells := strings.Split(line, "|")
		if len(cells) < 4 {
			break
		}
		n, err := strconv.Atoi(strings.TrimSpace(cells[1]))
		if err != nil {
			t.Fatalf("%s exit table: row %q has no exit code", filepath.Join(file...), line)
		}
		rows[n] = []string{}
		for _, m := range code.FindAllStringSubmatch(cells[3], -1) {
			rows[n] = append(rows[n], m[1])
		}
	}
	return rows
}

// The tables of exit codes in the README and the skill name every code a
// command can answer with, each at its exit code, and no other: the
// catalogue is the source. Reserved codes (no command answers them yet)
// are left out. Exit 0 has no code.
func TestExitCodeTablesAreTheCatalogue(t *testing.T) {
	want := map[int][]string{0: {}}
	for _, c := range out.Catalogue() {
		if !c.Reserved {
			want[c.Exit] = append(want[c.Exit], c.Name)
		}
	}
	for _, file := range [][]string{{"README.md"}, {"skills", "toolips", "SKILL.md"}} {
		name := filepath.Join(file...)
		got := exitTable(t, file...)
		for exit := 0; exit <= 8; exit++ {
			g, w := slices.Clone(got[exit]), slices.Clone(want[exit])
			sort.Strings(g)
			sort.Strings(w)
			if _, ok := got[exit]; !ok {
				t.Errorf("%s: no row for exit %d", name, exit)
			} else if !slices.Equal(g, w) {
				t.Errorf("%s exit %d lists %v; the catalogue has %v", name, exit, g, w)
			}
		}
		for exit := range got {
			if exit < 0 || exit > 8 {
				t.Errorf("%s lists exit %d, which no code has", name, exit)
			}
		}
	}
}

// The skill and AGENTS.md give each exit code the meaning the README
// gives it.
func TestExitCodeListsAgree(t *testing.T) {
	readme := repoFile(t, "README.md")
	i := strings.Index(readme, "\n| Exit | Meaning | Codes |\n")
	meaning := map[int]string{}
	for _, line := range strings.Split(readme[i+1:], "\n")[2:] {
		cells := strings.Split(line, "|")
		if len(cells) < 4 {
			break
		}
		n, _ := strconv.Atoi(strings.TrimSpace(cells[1]))
		meaning[n] = strings.TrimSpace(cells[2])
	}
	for _, file := range [][]string{{"skills", "toolips", "SKILL.md"}, {"AGENTS.md"}} {
		body := repoFile(t, file...)
		for n, m := range meaning {
			if !strings.Contains(body, strconv.Itoa(n)+" "+m) && !strings.Contains(body, "| "+strconv.Itoa(n)+" | "+m) {
				t.Errorf("%s does not say exit %d is %q", filepath.Join(file...), n, m)
			}
		}
	}
}

// failingReader fails every read as standard input does when it breaks:
// a path error on /dev/stdin.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: "/dev/stdin", Err: errors.New("input/output error")}
}

// A secret read from standard input that fails is READ_FAILED: the run
// reads it, whatever name the error gives the input.
func TestSecretFromStdinThatFailsIsReadFailed(t *testing.T) {
	cmd := &cobra.Command{}
	cmd.SetIn(failingReader{})
	_, err := readSecretLine(cmd, "-", "password", "check --password-file", 4096)
	var e *out.Error
	if !errors.As(err, &e) || e.Code != "READ_FAILED" || e.Exit != 1 {
		t.Errorf("got %v; want READ_FAILED, exit 1", err)
	}
}

package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/imgx"
	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pdfx"
	"github.com/sgnd/toolips/internal/procx"
	"github.com/sgnd/toolips/internal/secx"
)

// pdfOf writes a PDF of n pages, each an image of the given size.
func pdfOf(t *testing.T, path string, sizes ...int) {
	t.Helper()
	var imgs []string
	for _, n := range sizes {
		p := filepath.Join(filepath.Dir(path), strings.TrimSuffix(filepath.Base(path), ".pdf")+"-"+string(rune('a'+len(imgs)))+".png")
		writePNG(t, p, n, n)
		imgs = append(imgs, p)
	}
	if code := runCaptured(t, append([]string{"image", "merge", "--to", path}, imgs...)); code != 0 {
		t.Fatalf("image merge exit %d", code)
	}
}

func pageCount(t *testing.T, path string) int {
	t.Helper()
	i, err := pdfx.ReadInfo(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return i.Pages
}

// Several changes in one run apply in the order of the flags: here a
// watermark, then numbers, then two pages on a sheet.
func TestPDFEditAppliesSeveralChanges(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.pdf")
	pdfOf(t, src, 100, 100, 100, 100)
	dst := filepath.Join(dir, "all.pdf")
	args := []string{"document", "pdf", "edit", src, "--watermark", "DRAFT", "--number", "--nup", "2", "--to", dst, "-o", "json"}
	if code := runCaptured(t, args); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if n := pageCount(t, dst); n != 2 {
		t.Errorf("four pages at two a sheet gave %d sheets, want 2", n)
	}
	// The staging folder between steps is gone.
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".toolips-") {
			t.Errorf("left %s behind", e.Name())
		}
	}
}

func TestPDFEditFlagMistakesAreUsage(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.pdf")
	pdfOf(t, src, 50)
	for _, flags := range [][]string{
		nil,
		{"--watermark-style", "x"},
		{"--number-text", "%p"},
		{"--pages", "1"},
		{"--number", "--pages", "1", "--paper", "A4"},
	} {
		args := append([]string{"document", "pdf", "edit", src}, flags...)
		if code, env := runFailure(t, append(args, "-o", "json")); code != out.ExitInvalid {
			t.Errorf("%v: exit %d (%v), want 2", flags, code, env["error"])
		}
	}
}

func TestImageEditNeedsAChange(t *testing.T) {
	src := filepath.Join(t.TempDir(), "a.png")
	writePNG(t, src, 8, 8)
	if code, _ := runFailure(t, []string{"image", "edit", src, "-o", "json"}); code != out.ExitInvalid {
		t.Errorf("exit %d, want 2", code)
	}
	both := filepath.Join(filepath.Dir(src), "b.png")
	if code := runCaptured(t, []string{"image", "edit", src, "--watermark", "x", "--grayscale", "--to", both, "-o", "json"}); code != 0 {
		t.Errorf("both changes: exit %d", code)
	}
}

// --to names the format; --format fills in where no file name does; a
// conflict names both.
func TestImageConvertFormat(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.png")
	writePNG(t, src, 8, 8)
	check := func(to string, want imgx.Format) {
		t.Helper()
		got, err := imgx.ExtFormat(to)
		if err != nil || got != want {
			t.Errorf("%s: %v %v", to, got, err)
		}
	}
	if code := runCaptured(t, []string{"image", "convert", src, "--to", filepath.Join(dir, "x.jpg"), "-o", "json"}); code != 0 {
		t.Fatalf("--to x.jpg: exit %d", code)
	}
	check(filepath.Join(dir, "x.jpg"), imgx.FormatJPEG)
	if code := runCaptured(t, []string{"image", "convert", src, "--format", "gif", "--to-dir", filepath.Join(dir, "g"), "-o", "json"}); code != 0 {
		t.Fatalf("--format gif: exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "g", "a.converted.gif")); err != nil {
		t.Error(err)
	}
	code, env := runFailure(t, []string{"image", "convert", src, "--to", filepath.Join(dir, "y.jpg"), "--format", "png", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	msg, _ := e["message"].(string)
	if code != out.ExitInvalid || !strings.Contains(msg, "--to") || !strings.Contains(msg, "--format") {
		t.Errorf("conflict: exit %d, %v", code, e)
	}
	if code, _ := runFailure(t, []string{"image", "convert", src, "--to", filepath.Join(dir, "noext"), "-o", "json"}); code != out.ExitInvalid {
		t.Errorf("--to without an extension: exit %d, want 2", code)
	}
}

// A --to that names a format toolips does not write is refused with the
// reason, by every image command that takes its format from that name, and
// nothing is written.
func TestImageFormatNotWritten(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.png")
	writePNG(t, src, 8, 8)
	refused := func(name, why string, args ...string) {
		t.Helper()
		to := filepath.Join(dir, name)
		code, env := runFailure(t, append(append([]string{"image"}, args...), src, "--to", to, "-o", "json"))
		if e := errOf(env); code != out.ExitInvalid || e["code"] != "USAGE" || e["message"] != to+": "+why {
			t.Errorf("%v --to %s: exit %d, error %v; want %q", args, name, code, e, why)
		}
		if _, err := os.Stat(to); err == nil {
			t.Errorf("%v wrote %s", args, name)
		}
	}
	for name, why := range map[string]string{
		"x.webp": "WebP is read but not written",
		"x.WEBP": "WebP is read but not written",
		"x.bmp":  "BMP is read but not written",
		"x.tif":  "TIFF is read but not written",
		"x.tiff": "TIFF is read but not written",
		"x.heic": "HEIC is neither read nor written",
		"x.avif": "AVIF is neither read nor written",
	} {
		refused(name, why, "convert")
	}
	for _, args := range [][]string{
		{"compress"}, {"resize", "--width", "4"}, {"crop", "--width", "2", "--height", "2"},
		{"rotate"}, {"edit", "--grayscale"}, {"strip"},
	} {
		refused("y.webp", "WebP is read but not written", args...)
	}
	// --format webp says the same.
	code, env := runFailure(t, []string{"image", "convert", src, "--format", "webp", "-o", "json"})
	if e := errOf(env); code != out.ExitInvalid || e["message"] != "WebP is read but not written; use jpg, png or gif" {
		t.Errorf("--format webp: exit %d, error %v", code, e)
	}
	// A --format that is written still goes to the name given.
	if code := runCaptured(t, []string{"image", "convert", src, "--format", "png", "--to", filepath.Join(dir, "z.webp"), "-o", "json"}); code != 0 {
		t.Errorf("--format png --to z.webp: exit %d", code)
	}
}

// The refusal names the exact command to run next, with --overwrite, quoted
// for a shell: the expected text is written out here, not built.
func TestOutputExistsHintNamesTheCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	src, dst := "Ann's photo.png", "o.png"
	writePNG(t, src, 8, 8)
	writePNG(t, dst, 2, 2)
	code, env := runFailure(t, []string{"image", "resize", src, "--width", "4", "--to", dst, "--dry-run", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	hint, _ := e["hint"].(string)
	want := `toolips image resize 'Ann'\''s photo.png' --width 4 --to o.png -o json --overwrite`
	if code != out.ExitExists || !strings.Contains(hint, want) || strings.Contains(hint, "--dry-run") {
		t.Errorf("exit %d, hint %q, want it to hold %s", code, hint, want)
	}
}

// After "--" every word is an input, so the hint puts --overwrite before it,
// and a file named "--dry-run" after it stays. Run as the hint says, the
// command replaces the file.
func TestOutputExistsHintAfterDoubleDash(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writePNG(t, "-a.png", 8, 8)
	writePNG(t, "--dry-run", 8, 8)
	if err := os.Mkdir("out", 0o755); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join("out", "-a.resized.png"), 2, 2)
	code, env := runFailure(t, []string{"image", "resize", "--width", "4", "--to-dir", "out", "-o", "json", "--", "-a.png", "--dry-run"})
	e, _ := env["error"].(map[string]any)
	hint, _ := e["hint"].(string)
	want := "`toolips image resize --width 4 --to-dir out -o json --overwrite -- -a.png --dry-run`"
	if code != out.ExitExists || !strings.Contains(hint, want) {
		t.Fatalf("exit %d, hint %q, want it to hold %s", code, hint, want)
	}
	args := strings.Fields(strings.Trim(want, "`"))[1:]
	if code, env := runFailure(t, args); code != 0 {
		t.Errorf("the run the hint names: exit %d, %v", code, env["error"])
	}
}

// A "--" or "--dry-run" that is the value of a flag is not the end of the
// flags nor the dry-run flag: the hint keeps it as the value, and adds
// --overwrite at the end. Run as the hint says, the command replaces the file.
func TestOutputExistsHintKeepsAFlagValueOfDoubleDash(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writePNG(t, "a.png", 8, 8)
	writePNG(t, "a.edited.png", 2, 2)
	for _, mark := range []string{"--", "--dry-run"} {
		code, env := runFailure(t, []string{"image", "edit", "--watermark", mark, "a.png", "-o", "json"})
		e, _ := env["error"].(map[string]any)
		hint, _ := e["hint"].(string)
		want := "`toolips image edit --watermark " + mark + " a.png -o json --overwrite`"
		if code != out.ExitExists || !strings.Contains(hint, want) {
			t.Fatalf("watermark %q: exit %d, hint %q, want it to hold %s", mark, code, hint, want)
		}
		args := strings.Fields(strings.Trim(want, "`"))[1:]
		if code, env := runFailure(t, args); code != 0 {
			t.Errorf("watermark %q, the run the hint names: exit %d, %v", mark, code, env["error"])
		}
	}
}

// Replacing more than three files stops an agent: CONFIRM_REQUIRED, exit 6,
// until the user agreed and --yes is added. A dry run says what is needed.
func TestOverwriteOfManyFilesNeedsYes(t *testing.T) {
	dir := t.TempDir()
	var srcs []string
	for _, n := range []string{"a", "b", "c", "d"} {
		p := filepath.Join(dir, n+".png")
		writePNG(t, p, 8, 8)
		srcs = append(srcs, p)
	}
	outDir := filepath.Join(dir, "out")
	base := append([]string{"image", "edit", "--grayscale", "--to-dir", outDir, "-o", "json"}, srcs...)
	if code := runCaptured(t, base); code != 0 {
		t.Fatalf("first run exit %d", code)
	}
	asCaller(t, true)
	again := append(append([]string{}, base...), "--overwrite")

	code, env := runFailure(t, again)
	e, _ := env["error"].(map[string]any)
	hint, _ := e["hint"].(string)
	if code != 6 || e["code"] != "CONFIRM_REQUIRED" || !strings.Contains(hint, "--dry-run") || !strings.Contains(hint, "--yes") {
		t.Fatalf("agent without --yes: exit %d, error %v", code, e)
	}
	code, env = runFailure(t, append(append([]string{}, again...), "--dry-run"))
	meta, _ := env["meta"].(map[string]any)
	if need, _ := meta["would_need"].([]any); code != 0 || len(need) != 1 || need[0] != "--yes" {
		t.Errorf("dry run: exit %d, meta %v", code, meta)
	}
	if code := runCaptured(t, append(append([]string{}, again...), "--yes")); code != 0 {
		t.Errorf("--yes: exit %d", code)
	}
	// Up to three files need nothing.
	if code := runCaptured(t, []string{"image", "edit", "--grayscale", "--to-dir", outDir, "--overwrite", srcs[0], srcs[1], srcs[2], "-o", "json"}); code != 0 {
		t.Errorf("three files: exit %d", code)
	}
}

// A folder that exists and is empty is no folder to stop at: the split
// writes into it without --overwrite.
func TestSplitWritesIntoAnEmptyFolder(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.pdf")
	pdfOf(t, src, 30, 30)
	to := filepath.Join(dir, "pages")
	if err := os.Mkdir(to, 0o755); err != nil {
		t.Fatal(err)
	}
	if code := runCaptured(t, []string{"document", "pdf", "split", src, "--to-dir", to, "-o", "json"}); code != 0 {
		t.Errorf("split into an empty folder: exit %d, want 0", code)
	}
}

func TestSplitAndExtractStopOnAFilledFolder(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.pdf")
	pdfOf(t, src, 30, 30)
	to := filepath.Join(dir, "pages")
	if code := runCaptured(t, []string{"document", "pdf", "split", src, "--to-dir", to, "-o", "json"}); code != 0 {
		t.Fatalf("first split exit %d", code)
	}
	if code, _ := runFailure(t, []string{"document", "pdf", "split", src, "--to-dir", to, "-o", "json"}); code != out.ExitExists {
		t.Errorf("second split: exit %d, want 8", code)
	}
	if code := runCaptured(t, []string{"document", "pdf", "split", src, "--to-dir", to, "--overwrite", "-o", "json"}); code != 0 {
		t.Errorf("--overwrite: exit %d", code)
	}
}

// noMarkers clears the agent variables and sets what the terminal check
// and the process walk answer, for the length of a test.
func noMarkers(t *testing.T, terminal bool, parent string) {
	t.Helper()
	for _, k := range procx.AgentEnv {
		t.Setenv(k, "")
	}
	oldTerm, oldParent := stdinIsTerminal, parentAgent
	stdinIsTerminal = func() bool { return terminal }
	parentAgent = func() string { return parent }
	t.Cleanup(func() { stdinIsTerminal, parentAgent = oldTerm, oldParent })
}

// An agent that clears its variables and runs toolips with a terminal is
// still found by the process above it; a person at a terminal is not.
func TestAgentDetectionByParent(t *testing.T) {
	noMarkers(t, true, "")
	if callerIsAgent() {
		t.Error("a person at a terminal with no agent above counts as an agent")
	}
	noMarkers(t, true, "Claude Code")
	if !callerIsAgent() {
		t.Error("an agent above, no variables, a terminal: not seen as an agent")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	code, env := runFailure(t, []string{"agent", "skill", "install", "-o", "json"})
	if e, _ := env["error"].(map[string]any); code != out.ExitRequired || e["code"] != "NEEDS_PERSON" {
		t.Errorf("skill install under an agent above: exit %d, error %v", code, e)
	}
}

func TestAgentDetection(t *testing.T) {
	for _, k := range procx.AgentEnv {
		t.Setenv(k, "")
	}
	t.Setenv("CLAUDECODE", "1")
	if !callerIsAgent() {
		t.Error("CLAUDECODE=1 is an agent")
	}
	// The variable alone decides, also with a terminal and no agent above.
	noMarkers(t, true, "")
	t.Setenv("CLAUDECODE", "1")
	if !callerIsAgent() {
		t.Error("CLAUDECODE=1 at a terminal is an agent")
	}
	t.Setenv("CLAUDECODE", "")
	// Each recognised variable alone, at a terminal with no agent above.
	for _, k := range []string{"AI_AGENT", "CLAUDE_CODE", "CODEX_CI", "CODEX_THREAD_ID", "OPENCODE_CLIENT", "AUGMENT_AGENT", "ANTIGRAVITY_AGENT", "COPILOT_CLI", "COPILOT_AGENT_SESSION_ID"} {
		noMarkers(t, true, "")
		t.Setenv(k, "x")
		if !callerIsAgent() {
			t.Errorf("%s set at a terminal is an agent", k)
		}
	}
	// Variables people keep in their own shell do not stop a person.
	for _, k := range []string{"CURSOR_TRACE_ID", "REPL_ID", "COPILOT_MODEL", "COPILOT_GITHUB_TOKEN"} {
		noMarkers(t, true, "")
		t.Setenv(k, "x")
		if callerIsAgent() {
			t.Errorf("%s alone at a terminal counts as an agent", k)
		}
	}
	noMarkers(t, false, "")
	// With no marker, a caller with no terminal on standard input is
	// treated as an agent too (a CI run). This test has none.
	if !callerIsAgent() {
		t.Error("no terminal on standard input should count as an agent")
	}
}

// A TLS server the system does not trust gives TLS_FAILED and still shows
// its certificate; one nobody listens on gives HOST_UNREACHABLE.
func TestTLSFailureCodes(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	host, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	code, env := runFailure(t, []string{"network", "tls", "check", host, "--port", port, "--timeout", "5s", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if code != out.ExitUnreachable || e["code"] != "TLS_FAILED" {
		t.Errorf("untrusted certificate: exit %d, error %v", code, e)
	}
	// The certificate it sent is shown, and the message says why it is not
	// trusted, in plain words.
	d := dataOf(env)
	if d["untrusted"] != true || d["not_after"] == nil || d["issuer"] == nil || !strings.Contains(e["message"].(string), "self-signed, or a private CA") {
		t.Errorf("untrusted certificate: data %v, error %v", d, e)
	}
	code, so, se := runTextErr(t, []string{"network", "tls", "check", host, "--port", port, "--timeout", "5s"})
	if code != out.ExitUnreachable || !strings.Contains(so, "NOT TRUSTED  valid ") || !strings.Contains(so, "issuer  ") ||
		strings.Contains(se, "check the host, the port and the network") || !strings.Contains(se, "own CA") {
		t.Errorf("untrusted certificate text: exit %d, stdout:\n%s\nstderr:\n%s", code, so, se)
	}
	code, env = runFailure(t, []string{"network", "tls", "check", "127.0.0.1", "--port", closedPort(t), "--timeout", "2s", "-o", "json"})
	if e, _ := env["error"].(map[string]any); code != out.ExitUnreachable || e["code"] != "HOST_UNREACHABLE" {
		t.Errorf("closed port: exit %d, error %v", code, e)
	}
}

// A server without TLS, asked with no scheme or with https://, is named as
// such, and the hint gives the address to type; that address works.
func TestPlainHTTPServerNamesTheAddress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	host := srv.Listener.Addr().String()
	for _, c := range []struct{ command, arg, path string }{
		{"network http show", host, ""},
		{"network http show", "https://" + host + "/a?b=c", ""},
		{"web page read", "https://" + host, ""},
		{"web page read", "https://" + host + "/a/b", "/a/b"},
		{"web page read", "https://ann:pw@" + host + "/a/b", "/a/b"},
		// It asks for /robots.txt first; the hint names the address given.
		{"web site list", "https://" + host + "/", ""},
		{"web site list", "https://" + host + "/docs", "/docs"},
	} {
		code, env := runFailure(t, append(strings.Fields(c.command), c.arg, "-o", "json"))
		e, _ := env["error"].(map[string]any)
		if code != out.ExitUnreachable || e["code"] != "HOST_UNREACHABLE" ||
			e["message"] != host+" answers in plain HTTP, not HTTPS" || e["hint"] != "give the address with http://: run `toolips "+c.command+" http://"+host+c.path+"`" {
			t.Errorf("%s %s: exit %d, error %v", c.command, c.arg, code, e)
		}
	}
	if code, env := runFailure(t, []string{"network", "http", "show", "http://" + host, "-o", "json"}); code != 0 {
		t.Errorf("the address of the hint: exit %d, %v", code, env)
	}
	// With no port in the address the server that answered is on 443.
	for u, want := range map[string]string{
		"https://site.test/a":           "http://site.test:443/a",
		"https://[::1]/":                "'http://[::1]:443'",
		"https://site.test:8443/a%20b":  "http://site.test:8443/a%20b",
		"https://site.test/a;b'c":       `'http://site.test:443/a;b'\''c'`,
		"https://ann:pw@site.test/a":    "http://site.test:443/a",
		"https://site.test/a?token=abc": "http://site.test:443",
		"https://site.test/a?":          "http://site.test:443",
		"https://site.test/a#part":      "http://site.test:443/a",
	} {
		e := urlErr(httpShow(), u, &url.Error{Op: "Get", URL: u, Err: http.ErrSchemeMismatch})
		if !strings.Contains(e.Hint, " "+want+"`") {
			t.Errorf("%s: hint %q does not name %s", u, e.Hint, want)
		}
	}
	// A redirect to another server: the path given is not one of that server.
	e := urlErr(httpShow(), "http://site.test/a", &url.Error{Op: "Get", URL: "https://site.test/b", Err: http.ErrSchemeMismatch})
	if !strings.Contains(e.Hint, " http://site.test:443`") {
		t.Errorf("after a redirect: hint %q", e.Hint)
	}
}

// `network http show` prints the redirects, the status and the headers, and
// no grade, score or list of missing headers.
func TestHTTPShowCLI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusMovedPermanently)
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
	}))
	defer srv.Close()
	code, env := runFailure(t, []string{"network", "http", "show", srv.URL + "/old", "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	data, _ := env["data"].(map[string]any)
	var keys []string
	for k := range data {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if want := []string{"headers", "network", "redirects", "status", "url"}; !slices.Equal(keys, want) {
		t.Errorf("data has %v, want %v", keys, want)
	}
	hops, _ := data["redirects"].([]any)
	var hop map[string]any
	if len(hops) == 1 {
		hop, _ = hops[0].(map[string]any)
	}
	if hop["status"] != float64(301) || hop["location"] != srv.URL+"/new" || data["status"] != float64(200) {
		t.Errorf("redirects %v, status %v; want one 301 to /new and 200", data["redirects"], data["status"])
	}
	if !strings.Contains(fmt.Sprint(data["headers"]), "X-Frame-Options") {
		t.Errorf("headers %v lack the header the server sent", data["headers"])
	}

	var buf bytes.Buffer
	old := out.P
	out.P = &out.Printer{Format: "text", Version: Version, Start: time.Now(), W: &buf}
	defer func() { out.P = old }()
	if code := executeArgs([]string{"network", "http", "show", srv.URL + "/old", "-o", "text"}); code != 0 {
		t.Fatalf("text: exit %d", code)
	}
	txt := strings.ToLower(buf.String())
	if !strings.Contains(txt, "x-frame-options: deny") || strings.Contains(txt, "grade") || strings.Contains(txt, "missing") {
		t.Errorf("text = %q, want the header and no grade", buf.String())
	}
}

// A user name and password in the URL reach neither stdout nor stderr: not
// in the data, the input echoed in it, the error or the hint.
func TestHTTPShowHidesTheUserinfo(t *testing.T) {
	const pw = "pw-7Hq2xZ"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	for _, c := range []struct {
		url  string
		exit int
	}{
		{"http://alice:" + pw + "@" + host + "/", 0},
		{"http://alice:" + pw + "@127.0.0.1:" + closedPort(t) + "/", out.ExitUnreachable},
		{"alice:" + pw + "@127.0.0.1:" + closedPort(t), out.ExitUnreachable},
		{"ftp://alice:" + pw + "@" + host + "/", out.ExitInvalid},
		{"http://alice:" + pw + "@exa mple.com/", out.ExitInvalid},
		// A password with an unescaped /, ? or # makes a URL that cannot be
		// read; no part of it is shown.
		{"https://alice:" + pw + "/kV2m@" + host + "/", out.ExitInvalid},
		{"https://alice:" + pw + "?kV2m@" + host + "/", out.ExitInvalid},
		{"https://alice:" + pw + "#kV2m@" + host + "/", out.ExitInvalid},
		{"alice:" + pw + "/kV2m@" + host, out.ExitInvalid},
	} {
		for _, format := range []string{"json", "text"} {
			var stdout, stderr bytes.Buffer
			old := out.P
			out.P = &out.Printer{Format: format, Version: Version, Start: time.Now(), W: &stdout, Err: &stderr}
			code := executeArgs([]string{"network", "http", "show", c.url, "-o", format})
			out.P = old
			if code != c.exit {
				t.Errorf("%s, %s: exit %d, want %d", c.url, format, code, c.exit)
			}
			all := stdout.String() + stderr.String()
			if strings.Contains(all, pw) || strings.Contains(all, "alice") || strings.Contains(all, "kV2m") {
				t.Errorf("%s: the user or the password is shown: %s", format, all)
			}
			if format == "json" && c.exit != out.ExitInvalid && !strings.Contains(all, `"network":[`) {
				t.Errorf("json: no input echoed: %s", all)
			}
		}
	}
}

// The CT API refusing the request (a 4xx status) is HTTP_DENIED.
func TestDomainListHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(429) }))
	defer srv.Close()
	code, env := runFailure(t, []string{"network", "domain", "list", "example.com", "--api", srv.URL + "/", "-o", "json"})
	if e, _ := env["error"].(map[string]any); code != out.ExitDenied || e["code"] != "HTTP_DENIED" {
		t.Errorf("exit %d, error %v", code, e)
	}
}

// `dns show` gives records and no findings; `email check` gives the mail
// records and the findings.
func TestDNSShowAndEmailCheckShapes(t *testing.T) {
	res := secx.DNSCheck{
		Domain: "example.com", A: []string{"192.0.2.1"}, AAAA: []string{}, MX: []secx.MXHost{{Host: "mx.example.com", Pref: 10}},
		SPF: []string{"v=spf1 -all"}, Problems: []string{"no DMARC record at _dmarc.example.com"},
	}
	show, _ := marshalNoEscape(dnsShowOut{res})
	mail, _ := marshalNoEscape(emailCheckOut{res})
	if strings.Contains(string(show), "problems") || !strings.Contains(string(show), `"a":["192.0.2.1"]`) {
		t.Errorf("dns show: %s", show)
	}
	if !strings.Contains(string(mail), `"problems":["no DMARC`) || strings.Contains(string(mail), `"a":`) {
		t.Errorf("email check: %s", mail)
	}
	if txt := (emailCheckOut{res}).Text(); !strings.Contains(txt, "\n  fact   no DMARC record at _dmarc.example.com\n") || strings.Contains(txt, "!") || strings.Contains(txt, "192.0.2.1") {
		t.Errorf("email check text: %q", txt)
	}
	if txt := (dnsShowOut{res}).Text(); strings.Contains(txt, "no DMARC record") || !strings.Contains(txt, "192.0.2.1") {
		t.Errorf("dns show text: %q", txt)
	}
}

func TestEmailCheckCLIFailsLikeDNSShow(t *testing.T) {
	code, env := runFailure(t, []string{"network", "email", "check", "example.test", "--server", failingDNS(t), "--timeout", "1m", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if code != out.ExitUnreachable || e["code"] != "HOST_UNREACHABLE" {
		t.Errorf("exit %d error %v, want exit 4 HOST_UNREACHABLE", code, e)
	}
}

func TestFileCheckNeedsASumFile(t *testing.T) {
	if code, _ := runFailure(t, []string{"file", "check", "-o", "json"}); code != out.ExitInvalid {
		t.Errorf("no --sum-file: exit %d, want 2", code)
	}
	if code, _ := runFailure(t, []string{"file", "check", "--sum-file", filepath.Join(t.TempDir(), "none"), "-o", "json"}); code != out.ExitNotFound {
		t.Errorf("missing list: exit %d, want 3", code)
	}
	bad := filepath.Join(t.TempDir(), "list.txt")
	_ = os.WriteFile(bad, []byte("nonsense\n"), 0o644)
	if code, env := runFailure(t, []string{"file", "check", "--sum-file", bad, "-o", "json"}); code != out.ExitInvalid {
		t.Errorf("bad list: exit %d (%v), want 2", code, env["error"])
	}
}

// An empty list, or one of blank lines, is SUM_FILE_INVALID (exit 2): a
// check of no file is not a pass.
func TestFileCheckRefusesAnEmptyList(t *testing.T) {
	for name, body := range map[string]string{"empty": "", "blank lines": "\n \n\t\n"} {
		list := filepath.Join(t.TempDir(), "list.txt")
		_ = os.WriteFile(list, []byte(body), 0o644)
		code, env := runFailure(t, []string{"file", "check", "--sum-file", list, "-o", "json"})
		e, _ := env["error"].(map[string]any)
		if code != out.ExitInvalid || e["code"] != "SUM_FILE_INVALID" || env["ok"] != false {
			t.Errorf("%s list: exit %d, ok %v, error %v; want SUM_FILE_INVALID, exit 2", name, code, env["ok"], e)
		}
	}
}

// The checksums.txt of a toolips release checks the one archive a person
// downloaded: naming it checks it alone. With no file named, the files of
// the list that are not there fail the check.
func TestFileCheckTheReleaseList(t *testing.T) {
	list := filepath.Join("..", "hashx", "testdata", "v0.5.1", "checksums.txt")
	inst := filepath.Join("..", "hashx", "testdata", "v0.5.1", "install.sh")
	if code := runCaptured(t, []string{"file", "check", inst, "--sum-file", list, "-o", "json"}); code != 0 {
		t.Errorf("named file: exit %d, want 0", code)
	}
	code, env := runFailure(t, []string{"file", "check", "--sum-file", list, "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if code != out.ExitFailed || e["code"] != "HASH_MISMATCH" {
		t.Errorf("whole list, one file present: exit %d, error %v; want HASH_MISMATCH, exit 1", code, e)
	}
	other := filepath.Join(t.TempDir(), "other.tar.gz")
	_ = os.WriteFile(other, []byte("x"), 0o644)
	code, env = runFailure(t, []string{"file", "check", other, "--sum-file", list, "-o", "json"})
	e, _ = env["error"].(map[string]any)
	if code != out.ExitFailed || e["code"] != "HASH_MISMATCH" {
		t.Errorf("a file the list does not hold: exit %d, error %v; want HASH_MISMATCH, exit 1", code, e)
	}
}

// A size over the limit of 100 megapixels is USAGE (exit 2) with one JSON
// answer, before any picture is made: from the flags alone, or from one
// flag and the shape of the input. Nothing is written.
func TestResizeRefusesASizeOverTheLimit(t *testing.T) {
	dir := t.TempDir()
	one := filepath.Join(dir, "one.png")
	writePNG(t, one, 1, 1)
	for i, size := range [][]string{
		{"--width", "4000000000", "--height", "4000000000"},
		{"--height", "9000000000000000000"},
		{"--width", "60000"},
		{"--width", "10001", "--height", "10000"},
		{"--width", "-5"},
		{"--width", "-5", "--height", "10"},
	} {
		to := filepath.Join(dir, fmt.Sprintf("out%d.png", i))
		args := append(append([]string{"image", "resize", one, "--to", to}, size...), "-o", "json")
		code, env := runFailure(t, args)
		e, _ := env["error"].(map[string]any)
		if code != out.ExitInvalid || e["code"] != "USAGE" {
			t.Errorf("%v: exit %d, error %v; want USAGE, exit 2", size, code, e)
		}
		if _, err := os.Stat(to); err == nil {
			t.Errorf("%v: wrote %s", size, to)
		}
	}
}

// One side at the limit and a shape that makes the other side huge: the
// product of the two would overflow, so each side is refused on its own.
func TestResizeRefusesASideOverTheLimit(t *testing.T) {
	dir := t.TempDir()
	wide := filepath.Join(dir, "wide.png")
	writePNG(t, wide, 1000, 1)
	to := filepath.Join(dir, "out.png")
	code, env := runFailure(t, []string{"image", "resize", wide, "--height", "100000000", "--to", to, "-o", "json"})
	if e, _ := env["error"].(map[string]any); code != out.ExitInvalid || e["code"] != "USAGE" {
		t.Errorf("exit %d, error %v; want USAGE, exit 2", code, e)
	}
	if _, err := os.Stat(to); err == nil {
		t.Errorf("wrote %s", to)
	}
}

// A side that the shape makes smaller than one pixel is one pixel.
func TestResizeKeepsAtLeastOnePixel(t *testing.T) {
	dir := t.TempDir()
	wide := filepath.Join(dir, "wide.png")
	writePNG(t, wide, 1000, 1)
	to := filepath.Join(dir, "out.png")
	if code := runCaptured(t, []string{"image", "resize", wide, "--width", "1", "--to", to, "-o", "json"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	f, err := os.Open(to)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil || cfg.Width != 1 || cfg.Height != 1 {
		t.Errorf("got %dx%d (%v), want 1x1", cfg.Width, cfg.Height, err)
	}
}

func TestInputIsNeverTheOutput(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.png")
	writePNG(t, p, 8, 8)
	code, env := runFailure(t, []string{"image", "strip", p, "--to", p, "--overwrite", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if code != 2 || e["code"] != "USAGE" {
		t.Fatalf("exit %d, error %v", code, e)
	}
}

func TestOverwriteOfFilledFolderNeedsYes(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a", "b", "c", "d"} {
		if err := os.WriteFile(filepath.Join(out, n+".png"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	asCaller(t, true)
	pdfOf(t, filepath.Join(dir, "x.pdf"), 100)
	code, env := runFailure(t, []string{"document", "pdf", "image", "extract", filepath.Join(dir, "x.pdf"), "--to-dir", out, "--overwrite", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if code == 6 && e["code"] == "CONFIRM_REQUIRED" {
		return
	}
	t.Fatalf("exit %d, error %v", code, e)
}

// Every error hint ends in an exact command.
func TestEveryHintNamesACommand(t *testing.T) {
	dir := t.TempDir()
	png := filepath.Join(dir, "a.png")
	writePNG(t, png, 8, 8)
	cases := [][]string{
		{"image", "resize", filepath.Join(dir, "none.png"), "--width", "2"},
		{"image", "resize", png},
		{"image", "bogus"},
		{"document", "pdf", "show", filepath.Join(dir, "none.pdf")},
		{"security", "jwt", "show", "not-a-jwt"},
		{"file", "check", filepath.Join(dir, "none.txt")},
		{"image", "strip", png, "--to", png, "--overwrite"},
	}
	for _, c := range cases {
		_, env := runFailure(t, append(c, "-o", "json"))
		e, _ := env["error"].(map[string]any)
		hint, _ := e["hint"].(string)
		if !strings.Contains(hint, "`toolips ") {
			t.Errorf("%v: hint %q names no command", c, hint)
		}
	}
}

// A person-tier command stops an agent, from the table alone.
func TestPersonTierStopsAnAgentForEveryPersonCommand(t *testing.T) {
	asCaller(t, true)
	n := 0
	for _, c := range caps {
		tr, _ := tierOf(c)
		if tr != tierPerson {
			continue
		}
		n++
		args := append(strings.Fields(c.path()), "-o", "json")
		code, env := runFailure(t, args)
		e, _ := env["error"].(map[string]any)
		if code != 6 || e["code"] != "NEEDS_PERSON" {
			t.Errorf("%s: exit %d, error %v", c.path(), code, e)
		}
	}
	if n == 0 {
		t.Fatal("no person-tier command in the table")
	}
}

// Every command that writes a folder of results has its replace stop.
func TestFolderWritersHaveTheReplaceStop(t *testing.T) {
	var got []string
	for path, cmd := range leaves(t) {
		if cmd.Flags().Lookup("to-dir") != nil {
			got = append(got, path)
		}
	}
	slices.Sort(got)
	want := []string{"archive extract", "data csv split", "document mail extract", "document pdf attachment extract", "document pdf image extract", "document pdf split", "image compress", "image convert", "image crop", "image edit", "image resize", "image rotate", "image strip", "text split"} // archive extract: TestArchiveExtractReplaceStop; text split: TestBatch2ToolsWrite; data csv split: TestCSVSplit; attachment extract: TestPDFAttachmentExtractReplaceStop; mail extract: TestMailExtractStaysInFolder
	if !slices.Equal(got, want) {
		t.Fatalf("folder writers changed: got %v, want %v; add a case here for the new one", got, want)
	}
	if f := leaves(t)["image strip"].Flags().Lookup("overwrite"); f == nil || f.Annotations["tier"][0] != "confirm" {
		t.Errorf("--overwrite must be marked tier_when confirm")
	}
}

func TestLoweringFlagMustBeTrue(t *testing.T) {
	asCaller(t, true)
	code, env := runFailure(t, []string{"agent", "skill", "install", "--project=false", "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if code != 6 || e["code"] != "NEEDS_PERSON" {
		t.Errorf("--project=false: exit %d, error %v", code, e)
	}
	if code, _ := runFailure(t, []string{"agent", "skill", "install", "--project", "--dry-run", "-o", "json"}); code != 0 {
		t.Errorf("--project: exit %d", code)
	}
}

// guardTier runs in the root PersistentPreRunE only; a command with its own
// persistent hook would silently drop the stop.
func TestNoCommandHasItsOwnPersistentHook(t *testing.T) {
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Parent() != nil && (c.PersistentPreRun != nil || c.PersistentPreRunE != nil) {
			t.Errorf("%s has its own PersistentPreRun, which replaces the root's tier stop", c.CommandPath())
		}
		for _, ch := range c.Commands() {
			walk(ch)
		}
	}
	walk(newRoot())
}

// A panic in the PDF library while image merge builds the PDF is a failure
// of toolips, not of the images: COMMAND_FAILED (exit 1), as every other
// internal failure, and nothing is written.
func TestImageMergeNamesARecoveredPanicAnInternalFailure(t *testing.T) {
	old := fromImage
	defer func() { fromImage = old }()
	fromImage = func(context.Context, []string, string) error { return pdfx.ErrStructure }
	dir := t.TempDir()
	png := filepath.Join(dir, "a.png")
	writePNG(t, png, 8, 8)
	code, env := runFailure(t, []string{"image", "merge", png, "--to", filepath.Join(dir, "o.pdf"), "-o", "json"})
	if e := errOf(env); code != out.ExitFailed || e["code"] != "COMMAND_FAILED" {
		t.Errorf("exit %d, error %v; want COMMAND_FAILED, exit 1", code, e)
	}
	fromImage = func(context.Context, []string, string) error { return errors.New("image: unknown format") }
	code, env = runFailure(t, []string{"image", "merge", png, "--to", filepath.Join(dir, "p.pdf"), "-o", "json"})
	if e := errOf(env); code != out.ExitInvalid || e["code"] != "IMAGE_INVALID" {
		t.Errorf("an image that cannot be read: exit %d, error %v; want IMAGE_INVALID", code, e)
	}
}

// The command line refuses an owner-locked PDF in page extract and page
// delete as locked, and names the command that unlocks it.
func TestPageExtractRefusesAnOwnerLockedPDF(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.pdf")
	pdfOf(t, src, 20, 20)
	locked := filepath.Join(dir, "locked.pdf")
	c := model.NewDefaultConfiguration()
	c.UserPW, c.OwnerPW = "", "owner"
	c.EncryptUsingAES, c.EncryptKeyLength = true, 256
	c.Permissions = model.PermissionsNone
	if err := api.EncryptFile(context.Background(), src, locked, c); err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"extract", "delete"} {
		code, env := runFailure(t, []string{"document", "pdf", "page", verb, locked, "--pages", "1", "--to", filepath.Join(dir, verb+".pdf"), "-o", "json"})
		e := errOf(env)
		hint, _ := e["hint"].(string)
		if code != out.ExitUnreachable || e["code"] != "PDF_PASSWORD_WRONG" || !strings.Contains(hint, "document pdf decrypt") {
			t.Errorf("%s: exit %d, error %v; want PDF_PASSWORD_WRONG naming decrypt", verb, code, e)
		}
	}
}

// `network domain list` answers an empty list as [], a server error of the
// log as HOST_UNREACHABLE (the far side is down, nothing was denied), takes
// --timeout like the other network commands, and prints a failure once.
func TestDomainListEmptyServerErrorTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") == "empty.example" {
			_, _ = w.Write([]byte("[]"))
			return
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	code, env := runFailure(t, []string{"network", "domain", "list", "empty.example", "--api", srv.URL + "/", "--timeout", "5s", "-o", "json"})
	data, _ := env["data"].(map[string]any)
	if entries, ok := data["entries"].([]any); code != 0 || !ok || len(entries) != 0 {
		t.Errorf("empty: exit %d, entries %#v, want []", code, data["entries"])
	}
	code, env = runFailure(t, []string{"network", "domain", "list", "down.example", "--api", srv.URL + "/", "-o", "json"})
	if e, _ := env["error"].(map[string]any); code != out.ExitUnreachable || e["code"] != "HOST_UNREACHABLE" {
		t.Errorf("502: exit %d, error %v", code, e)
	}
	if s := (secx.CTResult{Domain: "d", Error: "HTTP 502"}).Text(); s != "" {
		t.Errorf("failed text %q, want none: the error is printed once, as the error", s)
	}
}

// `network tls check` takes a host, host:port or a URL; a port in the host
// that disagrees with --port is a usage error.
func TestTLSCheckHostForms(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	for _, arg := range []string{addr, "https://" + addr, "https://" + addr + "/path?q=1"} {
		code, env := runFailure(t, []string{"network", "tls", "check", arg, "--timeout", "5s", "-o", "json"})
		e, _ := env["error"].(map[string]any)
		data, _ := env["data"].(map[string]any)
		// The test server's certificate is not trusted: reaching it gives
		// TLS_FAILED, so the host and port were read right.
		if code != out.ExitUnreachable || e["code"] != "TLS_FAILED" || data["host"] != "127.0.0.1" {
			t.Errorf("%s: exit %d, error %v, data %v", arg, code, e, data)
		}
	}
	for _, args := range [][]string{
		{"network", "tls", "check", addr, "--port", "1"},
		{"network", "tls", "check", "ftp://example.com"},
	} {
		if code, env := runFailure(t, append(args, "-o", "json")); code != out.ExitInvalid {
			t.Errorf("%v: exit %d, %v", args, code, env)
		}
	}
}

// A flag value out of its range is a usage error, not silently corrected,
// and --to with --to-dir does not drop one of them.
func TestFlagValuesOutOfRange(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "p.png")
	writePNG(t, img, 8, 8)
	pdf := filepath.Join(dir, "a.pdf")
	if code := runCaptured(t, []string{"image", "merge", img, img, "--to", pdf}); code != 0 {
		t.Fatalf("merge exit %d", code)
	}
	for _, args := range [][]string{
		{"document", "pdf", "split", pdf, "--span", "0", "--to-dir", filepath.Join(dir, "s0")},
		{"document", "pdf", "split", pdf, "--span", "-2", "--to-dir", filepath.Join(dir, "s1")},
		{"image", "compress", img, "--quality", "0", "--to", filepath.Join(dir, "q0.jpg")},
		{"image", "compress", img, "--quality", "101", "--to", filepath.Join(dir, "q1.jpg")},
		{"image", "resize", img, "--width", "4", "--to", filepath.Join(dir, "r.png"), "--to-dir", filepath.Join(dir, "rd")},
	} {
		code, env := runFailure(t, append(args, "-o", "json"))
		if e, _ := env["error"].(map[string]any); code != out.ExitInvalid || e["code"] != "USAGE" {
			t.Errorf("%v: exit %d, error %v, want USAGE", args[1:4], code, e)
		}
	}
}

// `image merge` takes a folder and a quoted glob like the other image
// commands, in name order, and keeps a file named twice twice.
func TestImageMergeFolderAndGlob(t *testing.T) {
	dir := t.TempDir()
	imgs := filepath.Join(dir, "imgs")
	if err := os.Mkdir(imgs, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"b.png", "a.png"} {
		writePNG(t, filepath.Join(imgs, n), 8, 8)
	}
	_ = os.WriteFile(filepath.Join(imgs, "notes.txt"), []byte("x"), 0o644)
	a := filepath.Join(imgs, "a.png")
	for name, c := range map[string]struct {
		args  []string
		pages float64
	}{
		"folder": {[]string{imgs}, 2},
		"glob":   {[]string{filepath.Join(imgs, "*.png")}, 2},
		"twice":  {[]string{a, a, imgs}, 4},
	} {
		pdf := filepath.Join(dir, name+".pdf")
		if code, env := runFailure(t, append([]string{"image", "merge", "--to", pdf, "-o", "json"}, c.args...)); code != 0 {
			t.Fatalf("%s: exit %d, %v", name, code, env)
		}
		_, env := runFailure(t, []string{"document", "pdf", "show", pdf, "-o", "json"})
		data, _ := env["data"].(map[string]any)
		files, _ := data["files"].([]any)
		var pages any
		if len(files) == 1 {
			pages = files[0].(map[string]any)["pages"]
		}
		if pages != c.pages {
			t.Errorf("%s: %v pages, want %v", name, pages, c.pages)
		}
	}
	code, env := runFailure(t, []string{"image", "merge", filepath.Join(dir, "*.jpg"), "--to", filepath.Join(dir, "none.pdf"), "-o", "json"})
	if e, _ := env["error"].(map[string]any); code != out.ExitNotFound || e["code"] != "INPUT_NOT_FOUND" {
		t.Errorf("glob with no match: exit %d, error %v", code, e)
	}
}

// Text nits: one page is "1 page", and a failed write names its file once.
func TestTextNits(t *testing.T) {
	txt := infoOut{Files: []pdfx.Info{{File: "a.pdf", Version: "1.7", Pages: 1}}, Results: []inputResult{{Input: "a.pdf", OK: true}}}.Text()
	if !strings.Contains(txt, ", 1 page,") {
		t.Errorf("pdf show text %q, want \"1 page\"", txt)
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a read-only folder needs a Unix user that is not root")
	}
	ro := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(ro, "q.png")
	_, env := runFailure(t, []string{"image", "qr", "create", "hi", "--to", dest, "-o", "json"})
	e, _ := env["error"].(map[string]any)
	if msg, _ := e["message"].(string); e["code"] != "WRITE_FAILED" || strings.Count(msg, dest) != 1 {
		t.Errorf("qr create: error %v, want WRITE_FAILED naming %s once", e, dest)
	}
}

// `file hash` escapes a control character in a name, so its text line does
// not match that file in `file check`; its help says so and names the way
// out.
func TestFileHashHelpNamesEscapedNames(t *testing.T) {
	leaf, _, err := newRoot().Find([]string{"file", "hash"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`a\x01b`, "-o json"} {
		if !strings.Contains(leaf.Long, want) {
			t.Errorf("file hash help lacks %q:\n%s", want, leaf.Long)
		}
	}
}

// The help and the docs say exactly what the person tier checks, and that a
// program with its own terminal and environment is not told apart.
func TestPersonTierWording(t *testing.T) {
	if !strings.Contains(skillInstall().Long, personCheck) {
		t.Error("agent skill install --help does not hold personCheck")
	}
	flat := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	check := "counts its caller as a person only when standard input is a terminal, no agent variable it knows is set, and no agent program it knows runs above it"
	if !strings.Contains(flat(personCheck), check) {
		t.Fatal("personCheck lost the three checks")
	}
	for _, f := range []string{"../../README.md", "../../AGENTS.md", "../../skills/toolips/SKILL.md"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(flat(string(b)), check) {
			t.Errorf("%s does not say what the person tier checks", f)
		}
	}
	for _, f := range []string{"../../README.md", "../../SECURITY.md"} {
		b, _ := os.ReadFile(f)
		if !strings.Contains(flat(string(b)), "controls its own environment is not told apart from a person") {
			t.Errorf("%s does not name what the person tier cannot tell apart", f)
		}
	}
}

// A list saved from `file hash --key-file` holds HMACs, not checksums: the
// check refuses it as SUM_FILE_INVALID with a hint about the key, not as a
// mismatch that asks for the files to be downloaded again.
func TestFileCheckRefusesAKeyedList(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("abc"), 0o644)
	key := filepath.Join(dir, "key")
	_ = os.WriteFile(key, []byte("secret"), 0o600)
	raw := runJSONRaw(t, []string{"file", "hash", filepath.Join(dir, "a.txt"), "--key-file", key, "-o", "json"})
	list := filepath.Join(dir, "sums.json")
	_ = os.WriteFile(list, []byte(raw), 0o644)
	code, env := runFailure(t, []string{"file", "check", "--sum-file", list, "-o", "json"})
	e := errOf(env)
	hint, _ := e["hint"].(string)
	if code != out.ExitInvalid || e["code"] != "SUM_FILE_INVALID" || !strings.Contains(hint, "--key-file") {
		t.Errorf("keyed list: exit %d, error %v; want SUM_FILE_INVALID with a hint about the key", code, e)
	}
}

// The summary names what was wrong: a file the list does not hold, or one
// that is missing, did not "not match".
func TestFileCheckSummaryNamesTheStates(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("abc"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b"), 0o644)
	sums := filepath.Join(dir, "sums.txt")
	_ = os.WriteFile(sums, []byte("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  a.txt\n"+
		"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  gone.txt\n"), 0o644)
	code, env := runFailure(t, []string{"file", "check", filepath.Join(dir, "b.txt"), "--sum-file", sums, "-o", "json"})
	msg, _ := errOf(env)["message"].(string)
	if code != out.ExitFailed || strings.Contains(msg, "did not match") || !strings.Contains(msg, "1 unlisted") {
		t.Errorf("unlisted: exit %d, message %q; want HASH_MISMATCH naming 1 unlisted", code, msg)
	}
	code, env = runFailure(t, []string{"file", "check", "--sum-file", sums, "-o", "json"})
	msg, _ = errOf(env)["message"].(string)
	if code != out.ExitFailed || strings.Contains(msg, "did not match") || !strings.Contains(msg, "1 missing") {
		t.Errorf("missing: exit %d, message %q; want HASH_MISMATCH naming 1 missing", code, msg)
	}
}

// `file hash FOLDER` takes dot files and follows symlinks, where `file list`
// leaves dot names out and shows links as links: its help says so, and the
// behaviour is pinned.
func TestFileHashFolderTakesDotFilesAndLinks(t *testing.T) {
	leaf, _, err := newRoot().Find([]string{"file", "hash"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"dot", "symlink", "file list"} {
		if !strings.Contains(leaf.Long, want) {
			t.Errorf("file hash help lacks %q:\n%s", want, leaf.Long)
		}
	}
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a"), []byte("a"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".hid"), []byte("b"), 0o644)
	if err := os.Symlink("a", filepath.Join(dir, "link")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	// Compare base names from the parsed answer: in raw JSON a Windows
	// path has its backslashes escaped.
	_, env := runFailure(t, []string{"file", "hash", dir, "-o", "json"})
	files, _ := dataOf(env)["files"].([]any)
	got := map[string]bool{}
	for _, f := range files {
		if m, ok := f.(map[string]any); ok {
			name, _ := m["file"].(string)
			got[filepath.Base(name)] = true
		}
	}
	for _, name := range []string{".hid", "link"} {
		if !got[name] {
			t.Errorf("file hash %s left out %s: %v", dir, name, files)
		}
	}
}

// NEEDS_PERSON names the test that failed: a person with a pipe on standard
// input is not "an agent", and the hint says what to change.
func TestNeedsPersonNamesTheFailedTest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cases := []struct {
		name          string
		terminal      bool
		parent, env   string
		inMsg, inHint string
	}{
		{"pipe", false, "", "", "standard input is not a terminal", "nothing piped in"},
		{"variable", true, "", "CLAUDECODE", "CLAUDECODE is set", "CLAUDECODE"},
		{"parent", true, "Claude Code", "", "Claude Code runs above", "ask the user"},
	}
	for _, c := range cases {
		noMarkers(t, c.terminal, c.parent)
		if c.env != "" {
			t.Setenv(c.env, "1")
		}
		code, env := runFailure(t, []string{"agent", "skill", "install", "-o", "json"})
		e := errOf(env)
		msg, _ := e["message"].(string)
		hint, _ := e["hint"].(string)
		if code != out.ExitRequired || e["code"] != "NEEDS_PERSON" || !strings.Contains(msg, c.inMsg) || !strings.Contains(hint, c.inHint) {
			t.Errorf("%s: exit %d, error %v; want NEEDS_PERSON with %q in the message and %q in the hint", c.name, code, e, c.inMsg, c.inHint)
		}
	}
}

// A host whose certificate this machine does not trust is TLS_FAILED with a
// hint to look at the certificate, not HOST_UNREACHABLE with Go's text. A
// name without a scheme is asked over https, and the answer says so.
func TestHTTPShowUntrustedCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	for _, u := range []string{srv.URL, strings.TrimPrefix(srv.URL, "https://")} {
		code, env := runFailure(t, []string{"network", "http", "show", u, "-o", "json"})
		e := errOf(env)
		msg, _ := e["message"].(string)
		hint, _ := e["hint"].(string)
		if code != out.ExitUnreachable || e["code"] != "TLS_FAILED" || strings.Contains(msg, `Get "`) || !strings.Contains(hint, "tls check") {
			t.Errorf("%s: exit %d, error %v; want TLS_FAILED with a hint to run tls check", u, code, e)
		}
		if !strings.HasPrefix(u, "https://") && !strings.Contains(hint, "https://") {
			t.Errorf("%s: hint %q does not say https:// was used", u, hint)
		}
	}
}

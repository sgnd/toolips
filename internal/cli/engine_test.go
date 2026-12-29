package cli

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sgnd/toolips/internal/enginex"
)

// fakeEngine points the catalogue at one engine "tool" served by a local
// TLS server, and Root at a new folder. It returns the folder and the
// number of downloads the server answered.
func fakeEngine(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	f, _ := z.Create("tool")
	_, _ = f.Write([]byte("#!/bin/sh\n"))
	_ = z.Close()
	body := buf.Bytes()
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(body)
	root := t.TempDir()
	oldC, oldT, oldR := enginex.Catalogue, enginex.Transport, enginex.Root
	t.Cleanup(func() { enginex.Catalogue, enginex.Transport, enginex.Root = oldC, oldT, oldR })
	enginex.Transport = srv.Client().Transport
	enginex.Root = func() (string, error) { return root, nil }
	enginex.Catalogue = []enginex.Engine{{Name: "tool", Version: "1.0", Licence: "MIT", Source: "test", Program: "tool",
		Builds: []enginex.Build{{OS: runtime.GOOS, Arch: runtime.GOARCH, URL: srv.URL + "/tool.zip", Size: int64(len(body)),
			SHA256: hex.EncodeToString(sum[:]), Member: "tool"}}}}
	return root, &hits
}

func errCode(env map[string]any) string {
	e, _ := env["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func TestEngineInstallAsksFirst(t *testing.T) {
	root, hits := fakeEngine(t)
	// An agent without --yes is stopped, and the hint names the size.
	asCaller(t, true)
	code, env := runFailure(t, []string{"engine", "install", "tool", "-o", "json"})
	if code != 6 || errCode(env) != "CONFIRM_REQUIRED" || !strings.Contains(env["error"].(map[string]any)["hint"].(string), "MiB") {
		t.Fatalf("agent without --yes: exit %d, %v", code, env)
	}
	// A dry run downloads nothing and records that --yes is needed.
	code, env = runFailure(t, []string{"engine", "install", "tool", "--dry-run", "-o", "json"})
	if code != 0 || !strings.Contains(env["meta"].(map[string]any)["would_need"].([]any)[0].(string), "--yes") {
		t.Fatalf("dry run: exit %d, %v", code, env)
	}
	// A person who answers no gets nothing.
	asCaller(t, false)
	if code, env = runWithStdin(t, "n\n", []string{"engine", "install", "tool", "-o", "json"}); code != 6 || errCode(env) != "CONFIRM_REQUIRED" {
		t.Fatalf("person answered no: exit %d, %v", code, env)
	}
	if hits.Load() != 0 {
		t.Fatalf("%d downloads before a yes", hits.Load())
	}
	if ents, _ := os.ReadDir(root); len(ents) != 0 {
		t.Fatalf("root holds %d entries before a yes", len(ents))
	}
	// A person who answers y gets the checked program.
	code, env = runWithStdin(t, "y\n", []string{"engine", "install", "tool", "-o", "json"})
	data, _ := env["data"].(map[string]any)
	if code != 0 || data["verified"] != true || hits.Load() != 1 {
		t.Fatalf("person answered y: exit %d, %v", code, env)
	}
	if _, err := os.Stat(filepath.Join(root, "tool", "tool")); err != nil && runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	// An agent with --yes may install.
	asCaller(t, true)
	if code, env = runFailure(t, []string{"engine", "install", "tool", "--yes", "-o", "json"}); code != 0 {
		t.Fatalf("agent with --yes: exit %d, %v", code, env)
	}
}

func TestEngineInstallRefusesAChangedDownload(t *testing.T) {
	root, _ := fakeEngine(t)
	enginex.Catalogue[0].Builds[0].SHA256 = strings.Repeat("0", 64)
	code, env := runFailure(t, []string{"engine", "install", "tool", "--yes", "-o", "json"})
	if code != 1 || errCode(env) != "HASH_MISMATCH" {
		t.Fatalf("exit %d, %v", code, env)
	}
	if ents, _ := os.ReadDir(root); len(ents) != 0 {
		t.Fatalf("a failed install left %d entries", len(ents))
	}
}

func TestEngineUnknownAndNoBuild(t *testing.T) {
	fakeEngine(t)
	if code, env := runFailure(t, []string{"engine", "install", "nope", "--yes", "-o", "json"}); code != 2 || errCode(env) != "USAGE" {
		t.Errorf("unknown engine: exit %d, %v", code, env)
	}
	enginex.Catalogue[0].Builds[0].OS = "plan9"
	if code, env := runFailure(t, []string{"engine", "install", "tool", "--yes", "-o", "json"}); code != 1 || errCode(env) != "COMMAND_FAILED" {
		t.Errorf("no build: exit %d, %v", code, env)
	}
}

func TestEngineListAndUninstall(t *testing.T) {
	fakeEngine(t)
	t.Setenv("PATH", t.TempDir())
	code, env := runFailure(t, []string{"engine", "list", "-o", "json"})
	list, _ := env["data"].(map[string]any)["engines"].([]any)
	if code != 0 || len(list) != 1 || list[0].(map[string]any)["installed"] != "" {
		t.Fatalf("list: exit %d, %v", code, env)
	}
	if code, env = runFailure(t, []string{"engine", "uninstall", "tool", "-o", "json"}); code != 0 || env["data"].(map[string]any)["removed"] != false {
		t.Fatalf("uninstall of nothing: exit %d, %v", code, env)
	}
	if code, _ = runFailure(t, []string{"engine", "install", "tool", "--yes", "-o", "json"}); code != 0 {
		t.Fatal("install failed")
	}
	if code, env = runFailure(t, []string{"engine", "uninstall", "tool", "-o", "json"}); code != 0 || env["data"].(map[string]any)["removed"] != true {
		t.Fatalf("uninstall: exit %d, %v", code, env)
	}
	if p, _ := enginex.Installed(enginex.Catalogue[0]); p != "" {
		t.Fatal("the engine is still there")
	}
}

// noFFmpeg makes a machine without ffmpeg.
func noFFmpeg(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	old := enginex.Root
	t.Cleanup(func() { enginex.Root = old })
	dir := t.TempDir()
	enginex.Root = func() (string, error) { return dir, nil }
}

func TestMediaCommandsNeedFFmpeg(t *testing.T) {
	noFFmpeg(t)
	in := writeText(t, "a.wav", "RIFF")
	for _, args := range [][]string{
		{"video", "convert", in, "--to", filepath.Join(t.TempDir(), "a.mp4")},
		{"audio", "convert", in, "--to", filepath.Join(t.TempDir(), "a.mp3")},
	} {
		code, env := runFailure(t, append(args, "-o", "json"))
		hint, _ := env["error"].(map[string]any)["hint"].(string)
		if code != 3 || errCode(env) != "ENGINE_MISSING" || !strings.Contains(hint, "`toolips engine install ffmpeg`") {
			t.Errorf("%v: exit %d, %v", args[:2], code, env)
		}
	}
	if code, env := runFailure(t, []string{"audio", "convert", in, "--to", "a.txt", "-o", "json"}); code != 2 || errCode(env) != "USAGE" {
		t.Errorf("bad --to: exit %d, %v", code, env)
	}
}

// fakeFFmpeg puts on PATH an ffmpeg that writes its arguments to the output
// file, or fails with a message when the input is bad.mov. The match is
// on the whole name: the hex name of a staging folder in the output path
// may hold "bad".
func fakeFFmpeg(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake ffmpeg is a shell script")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
for a; do last="$a"; done
case "$*" in *bad.mov*) echo "first line" >&2; echo "Invalid data found when processing input" >&2; exit 1;; esac
echo "$@" > "${last#file:}"
`
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestMediaConvertRunsFFmpegOnLocalFiles(t *testing.T) {
	noFFmpeg(t)
	fakeFFmpeg(t)
	in := writeText(t, "talk.mov", "x")
	to := filepath.Join(t.TempDir(), "talk.mp3")
	code, env := runFailure(t, []string{"audio", "convert", in, "--to", to, "-o", "json"})
	if code != 0 {
		t.Fatalf("exit %d, %v", code, env)
	}
	b, _ := os.ReadFile(to)
	args := string(b)
	data, _ := env["data"].(map[string]any)
	if eng, _ := data["engine"].(map[string]any); eng["from"] != "path" || !strings.HasSuffix(eng["path"].(string), "ffmpeg") {
		t.Errorf("the answer does not name the ffmpeg that ran: %v", data)
	}
	for _, want := range []string{"-protocol_whitelist file", "-format_whitelist " + mediaFormats, "-i file:", "-vn", "-nostdin"} {
		if !strings.Contains(args, want) {
			t.Errorf("ffmpeg got %q, want %q in it", args, want)
		}
	}
	// The output is never replaced without --overwrite.
	if code, env = runFailure(t, []string{"audio", "convert", in, "--to", to, "-o", "json"}); errCode(env) != "OUTPUT_EXISTS" {
		t.Errorf("second run: exit %d, %v", code, env)
	}
	// A failure of ffmpeg leaves no output and carries its last line.
	bad := writeText(t, "bad.mov", "x")
	out := filepath.Join(t.TempDir(), "bad.mp4")
	code, env = runFailure(t, []string{"video", "convert", bad, "--to", out, "-o", "json"})
	msg, _ := env["error"].(map[string]any)["message"].(string)
	if code != 1 || errCode(env) != "COMMAND_FAILED" || !strings.Contains(msg, "Invalid data") {
		t.Errorf("ffmpeg failure: exit %d, %v", code, env)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a failed run left its output")
	}
}

// A file that is a playlist under a video name is read by a real ffmpeg
// only as itself, so the file it lists never reaches the output.
func TestMediaConvertReadsOnlySingleMediaFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the check uses a unix path in the list")
	}
	path := os.Getenv("PATH")
	noFFmpeg(t)
	t.Setenv("PATH", path)
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg on this machine")
	}
	dir := t.TempDir()
	private := filepath.Join(dir, "notes.txt")
	_ = os.WriteFile(private, []byte("private words"), 0o600)
	lists := map[string]string{
		"playlist.mp4": "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\nfile:" + private + "\n#EXT-X-ENDLIST\n",
		"list.mkv":     "ffconcat version 1.0\nfile '" + private + "'\n",
	}
	for name, body := range lists {
		in := filepath.Join(dir, name)
		_ = os.WriteFile(in, []byte(body), 0o600)
		to := filepath.Join(dir, name+".wav")
		code, env := runFailure(t, []string{"audio", "convert", in, "--to", to, "-o", "json"})
		if code != 1 || errCode(env) != "COMMAND_FAILED" {
			t.Errorf("%s: exit %d, %v", name, code, env)
		}
		if _, err := os.Stat(to); err == nil {
			t.Errorf("%s: an output was written", name)
		}
	}
}

func TestEngineCommandsRefuseAnOpenEnginesFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes are checked on unix")
	}
	root, _ := fakeEngine(t)
	if code, _ := runFailure(t, []string{"engine", "install", "tool", "--yes", "-o", "json"}); code != 0 {
		t.Fatal("install failed")
	}
	_ = os.Chmod(root, 0o777)
	t.Cleanup(func() { _ = os.Chmod(root, 0o700) })
	for _, args := range [][]string{{"engine", "list"}, {"engine", "install", "tool", "--yes"}, {"engine", "uninstall", "tool"}} {
		if code, env := runFailure(t, append(args, "-o", "json")); code != 1 || errCode(env) != "WRITE_FAILED" {
			t.Errorf("%v: exit %d, %v", args, code, env)
		}
	}
}

// The ffmpeg argument list is pinned: both whitelists come before -i, and
// the input is a file: path, so a name that starts with "-" is a file.
func TestMediaConvertArgumentList(t *testing.T) {
	noFFmpeg(t)
	fakeFFmpeg(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "-y.mov")
	if err := os.WriteFile(in, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		kind, ext string
		extra     []string
	}{{"video", ".mp4", nil}, {"audio", ".mp3", []string{"-vn"}}} {
		to := filepath.Join(dir, "out"+c.ext)
		// The input is given as a relative name that starts with "-", after --.
		t.Chdir(dir)
		code, env := runFailure(t, []string{c.kind, "convert", "--to", to, "-o", "json", "--", "-y.mov"})
		if code != 0 {
			t.Fatalf("%s: exit %d, %v", c.kind, code, env)
		}
		b, _ := os.ReadFile(to)
		got := strings.Fields(string(b))
		want := append([]string{"-hide_banner", "-nostdin", "-loglevel", "error",
			"-protocol_whitelist", "file", "-format_whitelist", mediaFormats, "-i", "file:" + in}, c.extra...)
		want = append(want, "-y")
		if len(got) != len(want)+1 || strings.Join(got[:len(want)], " ") != strings.Join(want, " ") || !strings.HasPrefix(got[len(want)], "file:") {
			t.Errorf("%s: ffmpeg got\n%q\nwant\n%q then file:<staged output>", c.kind, got, want)
		}
	}
}

// A connection that keeps breaking is a network error with a hint about
// the connection, not about the folder.
func TestEngineInstallBrokenConnectionIsANetworkError(t *testing.T) {
	root, _ := fakeEngine(t)
	old := enginex.RetryDelay
	enginex.RetryDelay = 0
	t.Cleanup(func() { enginex.RetryDelay = old })
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 1000))
		w.(http.Flusher).Flush()
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(srv.Close)
	enginex.Transport = srv.Client().Transport
	enginex.Catalogue[0].Builds[0].URL = srv.URL + "/tool.zip"
	enginex.Catalogue[0].Builds[0].Size = 100000
	code, env := runFailure(t, []string{"engine", "install", "tool", "--yes", "-o", "json"})
	hint, _ := env["error"].(map[string]any)["hint"].(string)
	if code != 4 || errCode(env) != "HOST_UNREACHABLE" || !strings.Contains(hint, "network connection") || strings.Contains(hint, "folder") {
		t.Fatalf("exit %d, %v", code, env)
	}
	if ents, _ := os.ReadDir(root); len(ents) != 0 {
		t.Fatalf("a failed install left %d entries", len(ents))
	}
}

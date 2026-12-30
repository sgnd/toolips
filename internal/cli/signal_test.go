//go:build unix

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// runAsToolips makes the test binary run toolips when the test starts it
// again with this variable set, so a test can send a signal to a real run.
const runAsToolips = "TOOLIPS_TEST_RUN_AS_TOOLIPS"

func TestMain(m *testing.M) {
	if os.Getenv(runAsToolips) == "1" {
		os.Exit(Execute())
	}
	// One command's test runs its engine in the test; the session tests
	// turn long runs on.
	longRuns = false
	os.Exit(m.Run())
}

// noisePNG writes a w by h picture of random pixels, which takes a while to
// encode again.
func noisePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(r.Uint32())
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// staging lists the staging folders toolips made in dir.
func staging(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".toolips-") {
			names = append(names, e.Name())
		}
	}
	return names
}

// A run stopped by SIGINT or SIGTERM while it writes removes its staging
// folder, writes no output, and answers CANCELLED with its exit code.
func TestASignalRemovesTheStagingFolder(t *testing.T) {
	if testing.Short() {
		t.Skip("encodes a large picture")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "noise.png")
	noisePNG(t, in, 3000, 3000)
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			outDir := t.TempDir()
			to := filepath.Join(outDir, "turned.png")
			cmd := exec.Command(os.Args[0], "image", "rotate", in, "--degrees", "90", "--to", to, "-o", "json")
			cmd.Env = append(os.Environ(), runAsToolips+"=1")
			var stdout bytes.Buffer
			cmd.Stdout = &stdout
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			// Wait until the write has begun: the staging folder holds the
			// file being written.
			deadline := time.Now().Add(30 * time.Second)
			for {
				if names := staging(t, outDir); len(names) > 0 {
					if ents, _ := os.ReadDir(filepath.Join(outDir, names[0])); len(ents) > 0 {
						break
					}
				}
				if time.Now().After(deadline) {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
					t.Fatal("the write did not begin within 30 s")
				}
				time.Sleep(2 * time.Millisecond)
			}
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			err := cmd.Wait()
			var exit *exec.ExitError
			if errors.As(err, &exit) && !exit.Exited() {
				t.Errorf("the run was ended by the signal (%v), without its own answer", exit)
			}
			if code := cmd.ProcessState.ExitCode(); code != 1 {
				t.Errorf("exit %d, want 1", code)
			}
			var env struct {
				OK      bool   `json:"ok"`
				Command string `json:"command"`
				Error   struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(stdout.Bytes(), &env); err != nil || env.OK || env.Error.Code != "CANCELLED" || env.Command != "image.rotate" {
				t.Errorf("answer %q (%v), want one JSON object from image.rotate with error CANCELLED", stdout.String(), err)
			}
			if names := staging(t, outDir); len(names) > 0 {
				t.Errorf("left %v behind", names)
			}
			if _, err := os.Stat(to); err == nil {
				t.Errorf("%s was written although the run was stopped", to)
			}
		})
	}
}

// A signal that was ignored when toolips started (nohup, or a background
// job of a script) stays ignored: the run goes on and writes its output.
func TestASignalIgnoredAtStartStaysIgnored(t *testing.T) {
	if testing.Short() {
		t.Skip("encodes a large picture")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "noise.png")
	noisePNG(t, in, 3000, 3000)
	for _, c := range []struct {
		name string
		sig  syscall.Signal
	}{{"HUP", syscall.SIGHUP}, {"INT", syscall.SIGINT}} {
		t.Run(c.name, func(t *testing.T) {
			outDir := t.TempDir()
			to := filepath.Join(outDir, "turned.png")
			// The shell ignores the signal, and exec keeps it ignored.
			cmd := exec.Command("/bin/sh", "-c", `trap "" `+c.name+`; exec "$0" "$@"`,
				os.Args[0], "image", "rotate", in, "--degrees", "90", "--to", to, "-o", "json")
			cmd.Env = append(os.Environ(), runAsToolips+"=1")
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(30 * time.Second)
			for {
				if names := staging(t, outDir); len(names) > 0 {
					if ents, _ := os.ReadDir(filepath.Join(outDir, names[0])); len(ents) > 0 {
						break
					}
				}
				if time.Now().After(deadline) {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
					t.Fatal("the write did not begin within 30 s")
				}
				time.Sleep(2 * time.Millisecond)
			}
			if err := cmd.Process.Signal(c.sig); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err != nil {
				t.Errorf("the run ended with %v, want it to go on to its end", err)
			}
			if _, err := os.Stat(to); err != nil {
				t.Errorf("no output: %v", err)
			}
		})
	}
}

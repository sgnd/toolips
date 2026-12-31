package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// openTerminal returns the two ends of a new pseudo-terminal: what a
// program writes to the terminal is read from the first.
func openTerminal(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("open /dev/ptmx: %v", err)
	}
	screen := os.NewFile(uintptr(fd), "/dev/ptmx")
	t.Cleanup(func() { _ = screen.Close() })
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatalf("unlock the terminal: %v", err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatalf("number of the terminal: %v", err)
	}
	terminal, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = terminal.Close() })
	return screen, terminal
}

// The built binary indents JSON at a terminal and writes it on one line in
// a pipe; without -o it writes text at a terminal. Tests inside the process
// replace the terminal check, so only a real terminal shows that it works.
func TestOutputAtATerminalAndInAPipe(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "toolips")
	if b, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v: %s", err, b)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	command := func(args ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, bin, args...)
		c.Env = append(os.Environ(), "XDG_CONFIG_HOME="+t.TempDir()) // no settings
		return c
	}
	atTerminal := func(args ...string) string {
		t.Helper()
		screen, terminal := openTerminal(t)
		c := command(args...)
		c.Stdout = terminal
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		_ = terminal.Close()
		// Once the program has ended, a read answers EIO after the last byte.
		b, err := io.ReadAll(screen)
		if err != nil && !errors.Is(err, syscall.EIO) {
			t.Fatal(err)
		}
		if err := c.Wait(); err != nil {
			t.Fatalf("toolips %v: %v: %s", args, err, b)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}

	const indented = "{\n  \"ok\": true,\n"
	if got := atTerminal("version", "-o", "json"); !strings.HasPrefix(got, indented) {
		t.Errorf("JSON at a terminal is not indented: %q", got)
	}
	if got := atTerminal("version"); !strings.HasPrefix(got, "toolips ") {
		t.Errorf("no text at a terminal: %q", got)
	}
	b, err := command("version", "-o", "json").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); !strings.HasPrefix(got, `{"ok":true,`) || strings.Count(got, "\n") != 1 {
		t.Errorf("JSON in a pipe is not one line: %q", got)
	}
}

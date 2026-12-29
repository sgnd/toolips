//go:build !windows

package enginex

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// RunsSupported says this system runs long runs in a child process.
const RunsSupported = true

// lock takes the exclusive flock of f. Without wait a lock held elsewhere
// is an error at once.
func lock(f *os.File, wait bool) error {
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	for {
		err := syscall.Flock(int(f.Fd()), how)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// held says some process holds the lock of the file at path.
func held(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	return errors.Is(err, syscall.EWOULDBLOCK)
}

// detach starts c in a session of its own, away from the terminal, so a
// hang-up or Ctrl-C there does not reach it after the starter answered.
func detach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// terminate sends SIGTERM to the process group that pid leads.
func terminate(pid int) error { return syscall.Kill(-pid, syscall.SIGTERM) }

// keepLockFromEngine closes the run's lock (fd 3) in any program the child
// starts, so only the child holds it.
func keepLockFromEngine() { syscall.CloseOnExec(3) }

package enginex

import (
	"errors"
	"os"
	"os/exec"
)

// RunsSupported is false: on Windows a command runs in the foreground.
const RunsSupported = false

func lock(*os.File, bool) error     { return errors.ErrUnsupported }
func held(string) bool              { return false }
func detach(*exec.Cmd)              {}
func terminate(p *os.Process) error { return p.Kill() }
func keepLockFromEngine()           {}

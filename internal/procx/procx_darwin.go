//go:build darwin

package procx

import (
	"os"

	"golang.org/x/sys/unix"
)

func parentPID() int { return os.Getppid() }

type sysctlTable struct{}

func systemTable() Table { return sysctlTable{} }

func (sysctlTable) Proc(pid int) (Proc, bool) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || int(k.Proc.P_pid) != pid {
		return Proc{}, false
	}
	comm := make([]byte, 0, len(k.Proc.P_comm))
	for _, c := range k.Proc.P_comm {
		if c == 0 {
			break
		}
		comm = append(comm, byte(c))
	}
	p := Proc{PPID: int(k.Eproc.Ppid), Name: string(comm)}
	if raw, err := unix.SysctlRaw("kern.procargs2", pid); err == nil {
		args, env := procArgs(raw)
		p.Args = args
		// macOS leaves the environment of its own programs (/bin/sh, zsh)
		// out, so a missing one is no proof that nothing was set
		if len(env) > 0 {
			p.Env = envLookup(env)
		}
	}
	return p, true
}

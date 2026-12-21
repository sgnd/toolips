//go:build windows

package procx

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func parentPID() int { return os.Getppid() }

// snapshotTable is the process list of one Toolhelp snapshot: the parent
// and the program name of each process. The command line is read when a
// process is asked for; the environment of another process is not read.
type snapshotTable map[int]Proc

func systemTable() Table {
	t := snapshotTable{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return t
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		t[int(e.ProcessID)] = Proc{PPID: int(e.ParentProcessID), Name: windows.UTF16ToString(e.ExeFile[:])}
	}
	return t
}

func (t snapshotTable) Proc(pid int) (Proc, bool) {
	p, ok := t[pid]
	if !ok {
		return Proc{}, false
	}
	p.Args = commandLine(pid)
	return p, true
}

// commandLine is the command line of a process, or nil when this user may
// not read it.
func commandLine(pid int) []string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(h)
	// a command line holds at most 32767 UTF-16 units, after the header
	buf := make([]byte, 1<<16+64)
	var n uint32
	if err := windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), uint32(len(buf)), &n); err != nil {
		return nil
	}
	s := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0])).String()
	args, err := windows.DecomposeCommandLine(s)
	if err != nil {
		return nil
	}
	return args
}

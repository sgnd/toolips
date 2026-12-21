//go:build !linux && !darwin && !windows

package procx

// Other systems have no process lookup here: the environment and the
// terminal alone say who the caller is.
func parentPID() int { return 0 }

type noTable struct{}

func systemTable() Table { return noTable{} }

func (noTable) Proc(int) (Proc, bool) { return Proc{}, false }

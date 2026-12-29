package fsx

import "errors"

// ErrNoExclusiveRename is a system with no rename that refuses to replace
// the target, where Move is refused rather than racing a check.
var ErrNoExclusiveRename = errors.New("this system has no rename that keeps an existing file")

// Move renames from to to, and fails with an error that errors.Is
// fs.ErrExist when to exists: the system call itself refuses, so nothing
// can appear at to between a check and the rename.
func Move(from, to string) error { return move(from, to) }

// CrossDevice says whether err is a rename across disks or volumes.
func CrossDevice(err error) bool { return crossDevice(err) }

//go:build !linux && !darwin && !windows

package fsx

func move(from, to string) error { return wrap(from, to, ErrNoExclusiveRename) }

func crossDevice(error) bool { return false }

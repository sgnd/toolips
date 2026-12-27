package cli

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"slices"

	"github.com/sgnd/toolips/internal/out"
)

// classify is the one place that turns the kinds of error every command
// can meet into the code it answers with. In this order:
//
//   - an *out.Error is already an answer, and stays as it is;
//   - a host or DNS server that did not answer in time is HOST_TIMEOUT
//     (exit 7);
//   - a failure of the file system on a file the run reads (reads) is
//     INPUT_NOT_FOUND (exit 3) when the file is not there, else
//     READ_FAILED (exit 1); on any other file it is WRITE_FAILED (exit 1).
//
// Any other error is not classed (false): the command's own mapping gives
// the code of its domain (PDF_INVALID, IMAGE_INVALID, HOST_UNREACHABLE and
// the others), so that each error has exactly one code.
func classify(err error, reads ...string) (*out.Error, bool) {
	var oe *out.Error
	if errors.As(err, &oe) {
		return oe, true
	}
	if isTimeout(err) {
		return out.E(out.CodeHostTimeout, "the host did not answer in time: check the host and the network", "%v", err), true
	}
	path, cause, ok := fileError(err)
	if !ok {
		return nil, false
	}
	if slices.Contains(reads, path) {
		if errors.Is(err, fs.ErrNotExist) {
			return out.E(out.CodeInputNotFound, "check the file path", "%s: no such file", path), true
		}
		return out.E(out.CodeReadFailed, "check that the file can be read", "cannot read %s: %s", path, cause), true
	}
	return out.E(out.CodeWriteFailed, "check that the folder exists, can be written and has room", "cannot write %s: %s", path, cause), true
}

// isTimeout says whether err is a deadline that passed: of a context, of a
// connection (os.ErrDeadlineExceeded), or a network error that says it is
// a timeout (a DNS lookup, an HTTP client's own limit).
func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// fileError finds the file and the cause in an error of the file system: a
// path error, or a failed rename (its target is the file that was meant).
func fileError(err error) (path, cause string, ok bool) {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Path, pe.Err.Error(), true
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.New, le.Err.Error(), true
	}
	return "", "", false
}

// writeFailed is WRITE_FAILED for a file that could not be written. An
// error that already names the file (a path error on it) is not prefixed
// again.
func writeFailed(path string, err error) *out.Error {
	const hint = "check that you may write to this folder"
	var pe *fs.PathError
	if errors.As(err, &pe) && pe.Path == path {
		return out.E(out.CodeWriteFailed, hint, "%v", err)
	}
	return out.E(out.CodeWriteFailed, hint, "write %s: %v", path, err)
}

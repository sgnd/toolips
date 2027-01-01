package pdfx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

// ErrCut is a PDF that ends before its end-of-file marker. pdfcpu rebuilds a
// missing cross-reference table and says nothing, so a file cut after its
// objects would read as whole.
var ErrCut = errors.New("the PDF is cut short (no %%EOF marker in its last 1024 bytes)")

// Whole says whether the PDF inFile ends as the PDF specification says a
// file ends: with %%EOF in its last 1024 bytes, where readers look for it.
// A file that does not start with %PDF- is not judged here: the command
// that reads it says what it is. Every command that reads a PDF runs it
// first (the CLI's requirePDFFiles).
func Whole(inFile string) error {
	f, err := os.Open(inFile)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	return wholeAt(f, st.Size())
}

// wholeAt is Whole on the size bytes r holds.
func wholeAt(r io.ReaderAt, size int64) error {
	head := make([]byte, min(size, 1024))
	if _, err := r.ReadAt(head, 0); err != nil && err != io.EOF {
		return err
	}
	if !bytes.Contains(head, []byte("%PDF-")) {
		return nil
	}
	tail := make([]byte, min(size, 1024))
	if _, err := r.ReadAt(tail, size-int64(len(tail))); err != nil && err != io.EOF {
		return err
	}
	if !bytes.Contains(tail, []byte("%%EOF")) {
		return ErrCut
	}
	return nil
}

// Readable reads and validates inFile as a command that reads it whole
// would, and changes nothing: a dry run runs it so that it fails where the
// real run would (a locked or broken input), naming that input.
func Readable(ctx context.Context, inFile string) (err error) {
	defer recoverPDF(&err)
	f, err := os.Open(inFile)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = api.ReadAndValidate(ctx, f, conf())
	return err
}

// Damaged says whether inFile fails Readable by what it holds: not because
// it is locked, over the limits, or a file that cannot be opened or read.
func Damaged(ctx context.Context, inFile string) bool {
	err := Readable(ctx, inFile)
	var pe *fs.PathError
	return err != nil && !IsLocked(err) && !IsTooLarge(err) && !errors.As(err, &pe)
}

// Package pdfx wraps pdfcpu for merge, split, compress, rotate, watermark
// and image import/extract. Pure Go (CGO_ENABLED=0).
package pdfx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/filter"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"github.com/sgnd/toolips/internal/filex"
)

// conf is the pdfcpu configuration for every command. Offline stops pdfcpu
// from fetching links, images or revocation lists, so files stay local.
func conf() *model.Configuration {
	c, err := api.LoadConfiguration(api.ConfigurationOptions{Mode: api.ConfigurationModeStateless})
	if err != nil {
		// Stateless mode should not fail; fall back to a built-in config.
		c = model.NewDefaultConfiguration()
	}
	c.Offline = true
	c.Limits.MaxInputBytes = Limits.InputBytes
	c.Limits.MaxDecodeBytes = Limits.DecodeBytes
	return c
}

// Limits guards against PDF bombs: small files whose streams inflate to
// gigabytes. pdfcpu refuses inputs larger than InputBytes and any stream
// that decodes to more than DecodeBytes. Pages is the most pages that
// ListPages and MovePages read: a small file can hold far more pages than
// that, and every page costs time and memory (10,000 pages take about 0.3 s to
// move, measured). Tests lower them.
var Limits = struct {
	InputBytes  int64
	DecodeBytes int64
	Pages       int
}{
	InputBytes:  512 << 20,
	DecodeBytes: 256 << 20,
	Pages:       10_000,
}

// writeContextFile writes a PDF document to a file; tests replace it.
var writeContextFile = api.WriteContextFile

// fillForm fills the form of a PDF from JSON; tests replace it.
var fillForm = api.FillForm

// splitFile and extractImagesFile write files into a folder; tests replace
// them.
var (
	splitFile         = api.SplitFile
	extractImagesFile = api.ExtractImagesFile
)

// ErrStructure is what a function answers when pdfcpu panics on a file.
var ErrStructure = errors.New("the PDF has a structure that Toolips cannot read")

// recoverPDF turns a panic inside the PDF library into an error. A damaged or
// hostile PDF can make pdfcpu fail with a panic (an index out of range in the
// code that reads page boxes, found by fuzzing), and no file may end the
// process. Every function of this package that reaches pdfcpu begins with
// `defer recoverPDF(&err)`, with err as its named result. What the panic
// said is dropped: it describes the library, not the file.
func recoverPDF(err *error) {
	if recover() != nil {
		*err = ErrStructure
	}
}

// Merge concatenates inFiles into outFile. A PDF locked with a password is
// refused, in any place of the list (pdfcpu reads no encrypted input to a
// merge; a test holds it to that).
func Merge(ctx context.Context, inFiles []string, outFile string) (err error) {
	defer recoverPDF(&err)
	if len(inFiles) < 2 {
		return fmt.Errorf("need at least two PDF files to merge")
	}
	return filex.Stage(outFile, func(tmp string) error {
		return api.MergeCreateFile(ctx, inFiles, tmp, false, conf())
	})
}

// Split writes one PDF per span pages into outDir. span 1 means one page
// per file. A PDF locked with a password is refused: the pages would be
// written without the lock. The files reach outDir only when every one is
// written (filex.StageDir).
func Split(ctx context.Context, inFile, outDir string, span int) (err error) {
	defer recoverPDF(&err)
	if span < 1 {
		span = 1
	}
	if err := refuseLocked(ctx, inFile); err != nil {
		return err
	}
	return filex.StageDir(outDir, func(dir string) error {
		return splitFile(ctx, inFile, dir, span, conf())
	})
}

// Compress optimizes inFile into outFile (pdfcpu Optimize).
func Compress(ctx context.Context, inFile, outFile string) (err error) {
	defer recoverPDF(&err)
	return filex.Stage(outFile, func(tmp string) error {
		return api.OptimizeFile(ctx, inFile, tmp, conf(), nil)
	})
}

// Rotate rotates selected pages clockwise by degrees (90/180/270).
func Rotate(ctx context.Context, inFile, outFile string, degrees int, pages []string) (err error) {
	defer recoverPDF(&err)
	if degrees%90 != 0 {
		return fmt.Errorf("rotation must be a multiple of 90 (got %d)", degrees)
	}
	if err := fitFile(ctx, inFile, pages); err != nil {
		return err
	}
	return filex.Stage(outFile, func(tmp string) error {
		return api.RotateFile(ctx, inFile, tmp, degrees, pages, conf())
	})
}

// Watermark adds a text watermark to inFile, writing outFile.
func Watermark(ctx context.Context, inFile, outFile, text, desc string, pages []string) (err error) {
	defer recoverPDF(&err)
	if text == "" {
		return fmt.Errorf("watermark text is required")
	}
	if desc == "" {
		desc = "font:Helvetica, points:48, scale:0.5, op:0.3, rot:45"
	}
	if err := fitFile(ctx, inFile, pages); err != nil {
		return err
	}
	c := conf()
	wm, err := api.TextWatermark(ctx, text, desc, true, false, types.POINTS, c)
	if err != nil {
		return err
	}
	return filex.Stage(outFile, func(tmp string) error {
		return api.AddWatermarksFile(ctx, inFile, tmp, pages, wm, c)
	})
}

// ToImage extracts embedded images from inFile into outDir. The files reach
// outDir only when every one is written (filex.StageDir).
// This is not page rasterization (that would need CGO); it only pulls
// images already embedded in the PDF.
func ToImage(ctx context.Context, inFile, outDir string) (err error) {
	defer recoverPDF(&err)
	return filex.StageDir(outDir, func(dir string) error {
		return extractImagesFile(ctx, inFile, dir, nil, conf())
	})
}

// FromImage builds a PDF from image files (pdfcpu ImportImages).
func FromImage(ctx context.Context, imgFiles []string, outFile string) (err error) {
	defer recoverPDF(&err)
	if len(imgFiles) == 0 {
		return fmt.Errorf("need at least one image")
	}
	return filex.Stage(outFile, func(tmp string) error {
		return api.ImportImagesFile(ctx, imgFiles, tmp, nil, conf())
	})
}

// ListDirFiles returns non-directory files under dir (non-recursive).
func ListDirFiles(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
	}
	return out, nil
}

// DefaultOut beside inPath with suffix before the extension.
func DefaultOut(inPath, suffix, ext string) string {
	dir := filepath.Dir(inPath)
	base := strings.TrimSuffix(filepath.Base(inPath), filepath.Ext(inPath))
	if ext == "" {
		ext = filepath.Ext(inPath)
	}
	if !strings.HasPrefix(ext, ".") && ext != "" {
		ext = "." + ext
	}
	return filepath.Join(dir, base+suffix+ext)
}

// KeepPages writes the selected pages of inFile, in the order given, to
// outFile ("3,1-2" puts page 3 first). It reads PDFs up to Limits.Pages.
func KeepPages(ctx context.Context, inFile, outFile, sel string) (err error) {
	defer recoverPDF(&err)
	pages, err := pageList(sel)
	if err != nil {
		return err
	}
	c, err := readForPages(ctx, inFile, model.COLLECT)
	if err != nil {
		return err
	}
	if err := fitPages(c.PageCount, sel); err != nil {
		return err
	}
	nrs, err := api.PagesForPageCollection(c.PageCount, pages)
	if err != nil {
		return argError(fmt.Sprintf("page selection %q does not fit a PDF of %d pages: %v", sel, c.PageCount, err))
	}
	return writePages(ctx, c, nrs, outFile)
}

// RemovePages writes inFile without the selected pages to outFile. It reads
// PDFs up to Limits.Pages.
func RemovePages(ctx context.Context, inFile, outFile, sel string) (err error) {
	defer recoverPDF(&err)
	pages, err := pageList(sel)
	if err != nil {
		return err
	}
	c, err := readForPages(ctx, inFile, model.REMOVEPAGES)
	if err != nil {
		return err
	}
	if err := fitPages(c.PageCount, sel); err != nil {
		return err
	}
	set, err := api.RemainingPagesForRemoval(c.PageCount, pages)
	if err != nil {
		return argError(fmt.Sprintf("page selection %q does not fit a PDF of %d pages: %v", sel, c.PageCount, err))
	}
	var nrs []int
	for n, keep := range set {
		if keep {
			nrs = append(nrs, n)
		}
	}
	if len(nrs) == 0 {
		return argError(fmt.Sprintf("page selection %q chooses every page, and a PDF keeps at least one", sel))
	}
	slices.Sort(nrs)
	return writePages(ctx, c, nrs, outFile)
}

// readForPages reads, validates and optimizes inFile for the page command
// cmd, as pdfcpu does for it, and holds it to Limits.Pages.
func readForPages(ctx context.Context, inFile string, cmd model.CommandMode) (*model.Context, error) {
	f, err := os.Open(inFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cf := conf()
	cf.Cmd = cmd
	c, err := api.ReadValidateAndOptimize(ctx, f, cf, nil)
	if err != nil {
		return nil, err
	}
	if c.PageCount > Limits.Pages {
		return nil, &PageLimitError{Pages: c.PageCount, Limit: Limits.Pages}
	}
	if c.Encrypt != nil {
		return nil, errOwnerLocked
	}
	return c, nil
}

// errOwnerLocked refuses a PDF that opens without a password but is locked
// with one (an owner password that limits what may be done with it), in the
// commands that would write its pages without that lock. IsLocked is true
// for it.
var errOwnerLocked = fmt.Errorf("the PDF is locked with a password that limits what may be done with it: %w", pdfcpu.ErrEncrypted)

// refuseLocked is errOwnerLocked for inFile when it is locked with a
// password, read without validating the whole file.
func refuseLocked(ctx context.Context, inFile string) error {
	f, err := os.Open(inFile)
	if err != nil {
		return err
	}
	defer f.Close()
	c, err := api.ReadContext(ctx, f, conf())
	if err != nil {
		return err
	}
	if c.Encrypt != nil {
		return errOwnerLocked
	}
	return nil
}

// writePages writes the pages nrs of c, in that order, to outFile.
func writePages(ctx context.Context, c *model.Context, nrs []int, outFile string) error {
	dest, err := pdfcpu.ExtractPages(ctx, c, nrs, false)
	if err != nil {
		return err
	}
	return filex.Stage(outFile, func(tmp string) error { return writeContextFile(ctx, dest, tmp) })
}

// pageList checks and parses a page selection; every mistake in it is
// ErrPageArg.
func pageList(sel string) ([]string, error) {
	if strings.TrimSpace(sel) == "" {
		return nil, argError("page selection is empty")
	}
	pages, err := parsePages(sel)
	if err != nil && !errors.Is(err, ErrPageArg) {
		return nil, argError(fmt.Sprintf("page selection %q is not valid: %v", sel, err))
	}
	return pages, err
}

// NumberPositions are the places a page number can go: bottom or top, then
// left, center or right.
var NumberPositions = []string{"bl", "bc", "br", "tl", "tc", "tr"}

// NumberPages stamps a page number on the selected pages. In text, %p is
// the page number and %P the page count ("%p of %P").
func NumberPages(ctx context.Context, inFile, outFile, text, pos string, pages []string) (err error) {
	defer recoverPDF(&err)
	if text == "" {
		text = "%p"
	}
	ok := false
	for _, p := range NumberPositions {
		ok = ok || p == pos
	}
	if !ok {
		return fmt.Errorf("position must be one of %s (got %q)", strings.Join(NumberPositions, ", "), pos)
	}
	offY := 20
	if pos[0] == 't' {
		offY = -20
	}
	if err := fitFile(ctx, inFile, pages); err != nil {
		return err
	}
	desc := fmt.Sprintf("font:Helvetica, points:10, scale:1 abs, pos:%s, off:0 %d, rot:0, op:1", pos, offY)
	c := conf()
	wm, err := api.TextWatermark(ctx, text, desc, true, false, types.POINTS, c)
	if err != nil {
		return err
	}
	return filex.Stage(outFile, func(tmp string) error {
		return api.AddWatermarksFile(ctx, inFile, tmp, pages, wm, c)
	})
}

// IsTooLarge reports whether err comes from Limits: a file or a stream
// bigger than toolips allows.
func IsTooLarge(err error) bool {
	var pl *PageLimitError
	return errors.Is(err, filter.ErrDecodeLimitExceeded) || errors.Is(err, model.ErrInputSizeLimit) || errors.Is(err, ErrAttachmentsTooLarge) || errors.As(err, &pl)
}

// IsWrongPassword reports whether err says that the password given, or none,
// does not open the PDF.
func IsWrongPassword(err error) bool {
	return errors.Is(err, pdfcpu.ErrWrongPassword)
}

// IsLocked reports whether err comes from a PDF that is locked with a
// password: one that does not open (IsWrongPassword), or one that the command
// cannot read while it is locked.
func IsLocked(err error) bool {
	return IsWrongPassword(err) || errors.Is(err, pdfcpu.ErrEncrypted)
}

// NUpValues and BookletValues are the pages-per-sheet counts pdfcpu supports.
var (
	NUpValues     = pdfcpu.NUpValues
	BookletValues = pdfcpu.NUpValuesForBooklets()
)

// NUp puts perSheet pages of inFile on each sheet of the given paper size
// ("A4", "Letter") and writes outFile.
func NUp(ctx context.Context, inFile, outFile string, perSheet int, paper string) (err error) {
	defer recoverPDF(&err)
	c := conf()
	n, err := api.PDFNUpConfig(perSheet, "formsize:"+paper, c)
	if err != nil {
		return err
	}
	return filex.Stage(outFile, func(tmp string) error {
		return api.NUpFile(ctx, []string{inFile}, tmp, nil, n, c)
	})
}

// Booklet arranges inFile for printing and folding into a booklet, with
// perSheet pages on each sheet, and writes outFile.
func Booklet(ctx context.Context, inFile, outFile string, perSheet int, paper string) (err error) {
	defer recoverPDF(&err)
	c := conf()
	n, err := api.PDFBookletConfig(perSheet, "formsize:"+paper, c)
	if err != nil {
		return err
	}
	return filex.Stage(outFile, func(tmp string) error {
		return api.BookletFile(ctx, []string{inFile}, tmp, nil, n, c)
	})
}

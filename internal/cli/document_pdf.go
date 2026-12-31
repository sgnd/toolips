package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/filex"
	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pdfx"
)

// Each function below builds the body of one `document pdf` command: its
// arguments, flags and run. The table in table.go gives it its name, its
// usage line and its short help.

func pdfMerge() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Write one PDF with the pages of every input, in the order given. A quoted
glob ("*.pdf") is read as its files, in name order. Each input becomes a
bookmark named by its file name. Without --to it writes merged.pdf in the
current folder.

` + signedHelp,
		Example: `  toolips document pdf merge a.pdf b.pdf --to all.pdf
  toolips document pdf merge "scans/*.pdf" --to scans.pdf`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			args = expandGlobs(args)
			if len(args) < 2 {
				return out.Usage("merge needs at least 2 PDFs, got %d", len(args)).
					WithHint("name two or more PDFs, or a quoted glob such as \"*.pdf\" that matches two or more")
			}
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			outPath, _ := outTarget(cmd)
			if outPath == "" {
				outPath = "merged.pdf"
			}
			if err := refuseOverwrite(cmd, outPath); err != nil {
				return err
			}
			if err := refuseInputsAsOutput(outPath, args); err != nil {
				return err
			}
			signed, err := stopIfSigned(cmd, "merging it", args...)
			if err != nil {
				return err
			}
			// Each input is read first, the dry run too, so a locked or
			// broken input fails as the real run would, and the error and
			// its hint name that input, not the first.
			for _, in := range args {
				if err := pdfx.Readable(context.Background(), in); err != nil {
					return pdfErr("check the input PDFs", err, in)
				}
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, joinNotes("would merge "+strconv.Itoa(len(args))+" files", signedNote(signed))))
			}
			if err := pdfx.Merge(context.Background(), args, outPath); err != nil {
				return pdfErr("check the input PDFs", err, args...)
			}
			return done(cmd, newFilesOut([]string{outPath}, signedNote(signed)))
		},
	}
	addWriteFlags(cmd)
	return cmd
}

func pdfSplit() *cobra.Command {
	var span int
	cmd := &cobra.Command{
		Long: "Write a PDF of every --span pages of the input into a folder.\n\n" + signedHelp,
		Example: `  toolips document pdf split book.pdf --to-dir pages
  toolips document pdf split book.pdf --span 10 --to-dir parts`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if span < 1 {
				return out.Usage("--span is %d; it is the number of pages per file, 1 or more", span)
			}
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			_, outDir := outTarget(cmd)
			if outDir == "" {
				outDir = strings.TrimSuffix(args[0], filepath.Ext(args[0])) + "_pages"
			}
			if err := refuseFilledDir(cmd, outDir); err != nil {
				return err
			}
			signed, err := stopIfSigned(cmd, "splitting it", args[0])
			if err != nil {
				return err
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outDir}, joinNotes("would split into "+outDir, signedNote(signed))))
			}
			if err := pdfx.Split(context.Background(), args[0], outDir, span); err != nil {
				return pdfErr("check the input PDF", err, args...)
			}
			files, _ := pdfx.ListDirFiles(outDir)
			return done(cmd, newFilesOut(files, signedNote(signed)))
		},
	}
	cmd.Flags().IntVar(&span, "span", 1, "pages per output file")
	addDirFlags(cmd)
	return cmd
}

func pdfCompress() *cobra.Command {
	cmd := &cobra.Command{
		Long:    "Write a smaller copy of a PDF, and say its size before and after. A copy of\na PDF that is small already can be larger: it is written all the same, and\nthe result says that it is larger.\n\n" + signedHelp,
		Example: `  toolips document pdf compress scan.pdf --to small.pdf`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			outPath, _ := outTarget(cmd)
			if outPath == "" {
				outPath = pdfx.DefaultOut(args[0], ".compressed", ".pdf")
			}
			if err := refuseOverwrite(cmd, outPath); err != nil {
				return err
			}
			signed, err := stopIfSigned(cmd, "compressing it", args[0])
			if err != nil {
				return err
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, signedNote(signed)))
			}
			if err := pdfx.Compress(context.Background(), args[0], outPath); err != nil {
				return pdfErr("check the input PDF", err, args...)
			}
			return done(cmd, newFilesOut([]string{outPath}, joinNotes(sizesNote(args[0], outPath), signedNote(signed))))
		},
	}
	addWriteFlags(cmd)
	return cmd
}

// sizesNote is "9198 bytes to 8040 bytes (87%)": the size of in, then of
// out, and that out is larger when it is; "" when either cannot be read.
func sizesNote(in, outPath string) string {
	a, err1 := os.Stat(in)
	b, err2 := os.Stat(outPath)
	if err1 != nil || err2 != nil || a.Size() == 0 {
		return ""
	}
	note := fmt.Sprintf("%d bytes to %d bytes (%d%%)", a.Size(), b.Size(), b.Size()*100/a.Size())
	if b.Size() > a.Size() {
		note += ", larger than the input"
	}
	return note
}

func pdfRotate() *cobra.Command {
	var degrees int
	var pages string
	cmd := &cobra.Command{
		Long: "Write a copy of a PDF with its pages turned by --degrees.\n\n" + signedHelp,
		Example: `  toolips document pdf rotate scan.pdf --degrees 90 --to upright.pdf
  toolips document pdf rotate scan.pdf --degrees 180 --pages 2,4 --to upright.pdf`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			outPath, _ := outTarget(cmd)
			if outPath == "" {
				outPath = pdfx.DefaultOut(args[0], ".rotated", ".pdf")
			}
			if err := refuseOverwrite(cmd, outPath); err != nil {
				return err
			}
			signed, err := stopIfSigned(cmd, "rotating its pages", args[0])
			if err != nil {
				return err
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, signedNote(signed)))
			}
			if err := pdfx.Rotate(context.Background(), args[0], outPath, degrees, pageSel(pages)); err != nil {
				return pdfErr("check the input PDF", err, args...)
			}
			return done(cmd, newFilesOut([]string{outPath}, signedNote(signed)))
		},
	}
	addDegrees(cmd, &degrees)
	addPages(cmd, &pages, "without it every page is turned")
	addWriteFlags(cmd)
	return cmd
}

// pageSel is the --pages list as pdfcpu reads it: one item per comma.
// Given whole, "1-2,l" reads as one range and fails as "invalid syntax".
func pageSel(pages string) []string {
	if pages == "" {
		return nil
	}
	return strings.Split(pages, ",")
}

func pdfImageExtract() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Save the pictures inside a PDF into a folder.

This saves the pictures the PDF holds. It does not draw the pages as pictures:
that needs CGO, and Toolips stays CGO_ENABLED=0.`,
		Example: `  toolips document pdf image extract a.pdf --to-dir pictures`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			_, outDir := outTarget(cmd)
			if outDir == "" {
				outDir = strings.TrimSuffix(args[0], filepath.Ext(args[0])) + "_images"
			}
			if err := refuseFilledDir(cmd, outDir); err != nil {
				return err
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outDir}, "would save the pictures of the PDF"))
			}
			if err := pdfx.ToImage(context.Background(), args[0], outDir); err != nil {
				return pdfErr("check the input PDF", err, args...)
			}
			files, _ := pdfx.ListDirFiles(outDir)
			note := "saved the pictures inside the PDF; pages are not drawn as pictures"
			if len(files) == 0 {
				note = "the PDF holds no pictures; pages are not drawn as pictures"
			}
			return done(cmd, newFilesOut(files, note))
		},
	}
	addDirFlags(cmd)
	return cmd
}

// refuseFilledDir stops a command that writes many files into a folder that
// already holds files, unless --overwrite is set.
func refuseFilledDir(cmd *cobra.Command, dir string) error {
	ents, err := os.ReadDir(dir)
	if ow, _ := cmd.Flags().GetBool("overwrite"); ow {
		if err == nil {
			return confirmReplace(cmd, len(ents), dir)
		}
		return nil
	}
	if err == nil && len(ents) > 0 {
		return out.E(out.CodeOutputExists, "to replace the files, run "+rerun("--overwrite"), "%s already holds files", dir)
	}
	return nil
}

// pdfErr turns an error of a PDF command into the error it answers with, by
// what went wrong: a PDF that is too large, one that needs a password, what
// classify knows (a file that cannot be read or written: inputs are the
// files the command reads), or else a PDF that is not valid. An input that
// cannot be read as a PDF is said to be damaged, in place of what pdfcpu
// stopped at ("EOF"). When every input reads well, the message is the root
// cause of the error chain ("add watermarks: parse: X" becomes "X"). A folder
// given as an input never gets here: requirePDFFiles has refused it.
func pdfErr(hint string, err error, inputs ...string) *out.Error {
	if errors.Is(err, pdfx.ErrPageArg) {
		return out.Usage("%s", err.Error())
	}
	var pl *pdfx.PageLimitError
	if errors.As(err, &pl) {
		return out.E(out.CodePDFTooLarge, fmt.Sprintf("page list, move, extract and delete read PDFs of up to %d pages", pl.Limit), "%s", pl.Error())
	}
	if pdfx.IsTooLarge(err) {
		return out.E(out.CodePDFTooLarge,
			fmt.Sprintf("Toolips reads PDFs up to %d MiB with streams up to %d MiB each", pdfx.Limits.InputBytes>>20, pdfx.Limits.DecodeBytes>>20),
			"the PDF or one of its streams is too large; it may be a PDF bomb")
	}
	if pdfx.IsLocked(err) {
		in := "FILE"
		if len(inputs) > 0 {
			in = shellQuote(inputs[0])
		}
		return out.E(out.CodePDFPassword, "unlock it first: run `toolips document pdf decrypt "+in+" --password-file PASSWORD_FILE`",
			"the PDF is locked with a password, and this command does not take one")
	}
	if e, ok := classify(err, inputs...); ok {
		return e
	}
	// pdfcpu's message does not say which input it read.
	for _, in := range inputs {
		if !looksLikePDF(in) {
			if st, err := os.Stat(in); err == nil && st.Size() == 0 {
				return out.E(out.CodePDFInvalid, hint, "%s is empty, not a PDF", in)
			}
			return out.E(out.CodePDFInvalid, hint, "%s is not a PDF", in)
		}
	}
	for _, in := range inputs {
		if pdfx.Damaged(context.Background(), in) {
			return pdfDamaged(in)
		}
	}
	// An input that reads well, yet ends early in a part only this command
	// reads.
	if len(inputs) == 1 && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
		return pdfDamaged(inputs[0])
	}
	return out.E(out.CodePDFInvalid, hint, "%s", rootCause(err))
}

// pdfDamaged is the answer for a PDF whose content cannot be read.
func pdfDamaged(in string) *out.Error {
	return out.E(out.CodePDFInvalid, "get the whole file again, or save it again from the program that made it",
		"%s is damaged, or not built as a PDF must be, so Toolips cannot read it", in)
}

// rootCause is the last part of an error chain of pdfcpu.
func rootCause(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		msg = msg[i+2:]
	}
	return msg
}

// looksLikePDF says whether the first KiB of path holds the %PDF- header,
// where readers look for it. A file that cannot be read is not judged.
func looksLikePDF(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	head := make([]byte, 1024)
	n, _ := io.ReadFull(f, head)
	return bytes.Contains(head[:n], []byte("%PDF-"))
}

func pdfShow() *cobra.Command {
	return &cobra.Command{
		Long: `Show each PDF's version, size, pages, first page size, metadata, and
whether it is encrypted, has a form or holds a signature.

A PDF that needs a password to open (as document pdf encrypt makes it) is
shown without one: its version, size and "encrypted true", with locked true
in JSON. Its pages and metadata need the password: unlock a copy with
document pdf decrypt --password-file first.
In JSON, when data.files[].locked is true, pages, form and signatures were
not read and hold their zero values (0, false): read locked first.`,
		Example: `  toolips document pdf show a.pdf
  toolips document pdf show a.pdf b.pdf -o json`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rs := newResults(cmd, args)
			res := infoOut{Files: []pdfx.Info{}}
			for i, f := range args {
				if err := requirePDFFiles([]string{f}); err != nil {
					rs[i].Error = err
					continue
				}
				info, err := pdfx.ReadInfo(context.Background(), f)
				if err != nil {
					rs[i].Error = pdfErr("check the input PDF", err, f)
					continue
				}
				rs[i].OK = true
				res.Files = append(res.Files, info)
			}
			res.Results = rs
			return finish(cmd, res, rs)
		},
	}
}

type infoOut struct {
	Files   []pdfx.Info   `json:"files"`
	Results []inputResult `json:"results"`
}

// Text has the PDFs and the failures in input order. Files holds the PDFs
// that were read, in the order of the results that are ok.
func (r infoOut) Text() string {
	var b strings.Builder
	next := 0
	for _, res := range r.Results {
		if res.Error != nil {
			fmt.Fprintf(&b, "%s  failed: %s: %s\n", out.SafeText(res.Input), res.Error.Code, out.SafeText(res.Error.Message))
			continue
		}
		if next >= len(r.Files) {
			continue
		}
		i := r.Files[next]
		next++
		pages := "pages"
		if i.Pages == 1 {
			pages = "page"
		}
		if i.Locked {
			fmt.Fprintf(&b, "%s  PDF %s, %d bytes\n  encrypted true, locked with a password: its pages and metadata need it\n", out.SafeText(i.File), out.SafeText(i.Version), i.SizeBytes)
			// pages, form and signatures are 0 and false in -o json only
			// because their types are stable; data.files[].locked says
			// they were not read.
			b.WriteString("  pages unknown (locked), form unknown (locked), signatures unknown (locked)\n")
			fmt.Fprintf(&b, "  to read them, unlock a copy: toolips document pdf decrypt %s --password-file PASSWORD_FILE\n", shellQuote(i.File))
			continue
		}
		fmt.Fprintf(&b, "%s  PDF %s, %d %s, %s, %d bytes\n", out.SafeText(i.File), i.Version, i.Pages, pages, i.PageSize, i.SizeBytes)
		for _, kv := range [][2]string{{"title", i.Title}, {"author", i.Author}, {"creator", i.Creator}, {"producer", i.Producer}, {"created", i.Created}, {"modified", i.Modified}} {
			if kv[1] != "" {
				fmt.Fprintf(&b, "  %-9s %s\n", kv[0], out.SafeText(kv[1]))
			}
		}
		fmt.Fprintf(&b, "  encrypted %t, form %t, signatures %t\n", i.Encrypted, i.Form, i.Signatures)
	}
	return b.String()
}

func pdfEncrypt() *cobra.Command {
	return pdfPasswordCmd(".protected", "locking it", `  toolips document pdf encrypt a.pdf --password-file pw.txt --to locked.pdf`, pdfx.Protect)
}

func pdfDecrypt() *cobra.Command {
	return pdfPasswordCmd(".unlocked", "", `  toolips document pdf decrypt locked.pdf --password-file pw.txt --to open.pdf`, pdfx.Unlock)
}

// pdfPasswordCmd builds encrypt and decrypt. The password comes from a file
// or stdin, never a flag value, so it does not show in the process list or
// shell history. doing names the change for the rule of a signed input;
// decrypt has none, as it cannot see the signatures of a PDF whose password
// hides them before it opens it.
func pdfPasswordCmd(suffix, doing, example string, fn func(context.Context, string, string, string) error) *cobra.Command {
	var pwFile string
	long := `The password is read from --password-file (the first line), or from stdin
with --password-file -. It is never taken as a flag value, so it does not
appear in the process list or shell history.`
	if doing != "" {
		long += "\n\n" + signedHelp
	}
	cmd := &cobra.Command{
		Long:    long,
		Example: example,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			if pwFile == "" {
				return out.Usage("--password-file is required (a file, or - for stdin)")
			}
			outPath, _ := outTarget(cmd)
			if outPath == "" {
				outPath = pdfx.DefaultOut(args[0], suffix, ".pdf")
			}
			if err := refuseOverwrite(cmd, outPath); err != nil {
				return err
			}
			signed := false
			if doing != "" {
				var err error
				if signed, err = stopIfSigned(cmd, doing, args[0]); err != nil {
					return err
				}
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, joinNotes("would write "+outPath, signedNote(signed))))
			}
			pw, err := readSecretLine(cmd, pwFile, "password", "check --password-file", 4096)
			if err != nil {
				return err
			}
			if err := fn(context.Background(), args[0], outPath, pw); err != nil {
				if pdfx.IsWrongPassword(err) {
					return out.E(out.CodePDFPassword, "check the password in the file", "the password does not open the PDF")
				}
				return pdfErr("check the input PDF", err, args...)
			}
			return done(cmd, newFilesOut([]string{outPath}, signedNote(signed)))
		},
	}
	cmd.Flags().StringVar(&pwFile, "password-file", "", flagDict["password-file"].usage)
	addWriteFlags(cmd)
	return cmd
}

func pdfPageExtract() *cobra.Command {
	return pdfPageCmd(".extracted", "taking pages out of it", fmt.Sprintf(`Write a new PDF with only the pages in --pages, in the order given: "3,1-2"
puts page 3 first. Pages use the pdfcpu syntax: "1-3,5", "even", "odd",
"l" for the last page. Reads PDFs of up to %d pages.`, pdfx.Limits.Pages), `  toolips document pdf page extract a.pdf --pages 1-3 --to b.pdf
  toolips document pdf page extract a.pdf --pages 3,1-2 --to b.pdf      # page 3 first`, pdfx.KeepPages)
}

func pdfPageDelete() *cobra.Command {
	return pdfPageCmd(".deleted", "deleting its pages", fmt.Sprintf(`Write a new PDF with every page except the ones in --pages. Pages use the
pdfcpu syntax: "1-3,5", "even", "odd", "l" for the last page. Reads PDFs of up
to %d pages.`, pdfx.Limits.Pages), `  toolips document pdf page delete a.pdf --pages 2-3 --to b.pdf
  toolips document pdf page delete a.pdf --pages l --to b.pdf      # without the last page`, pdfx.RemovePages)
}

func pdfPageCmd(suffix, doing, long, example string, fn func(context.Context, string, string, string) error) *cobra.Command {
	var pages string
	cmd := &cobra.Command{
		Long:    long + "\n\n" + signedHelp,
		Example: example,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			if pages == "" {
				return out.Usage("--pages is required")
			}
			outPath, _ := outTarget(cmd)
			if outPath == "" {
				outPath = pdfx.DefaultOut(args[0], suffix, ".pdf")
			}
			if err := refuseOverwrite(cmd, outPath); err != nil {
				return err
			}
			signed, err := stopIfSigned(cmd, doing, args[0])
			if err != nil {
				return err
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, joinNotes("would write "+outPath, signedNote(signed))))
			}
			if err := fn(context.Background(), args[0], outPath, pages); err != nil {
				return pageErr(err, args...)
			}
			return done(cmd, newFilesOut([]string{outPath}, signedNote(signed)))
		},
	}
	addPages(cmd, &pages, "required")
	addWriteFlags(cmd)
	return cmd
}

// editFlags are the flags of `document pdf edit`, in the order they apply:
// watermark, then page numbers, then pages on sheets. Several in one run
// apply in this order; --nup and --booklet cannot be combined.
type editFlags struct {
	watermark, watermarkStyle  string
	number                     bool
	numberText, numberPosition string
	nup, booklet               int
	paper, pages               string
}

func pdfEdit() *cobra.Command {
	var f editFlags
	cmd := &cobra.Command{
		Long: `Make one or more changes in one run. The changes apply in the order of the
flags below: --watermark, --number, then --nup or --booklet. --nup and
--booklet cannot be used together.

In --number-text, %p is the page number and %P the page count: "%p of %P"
prints "3 of 10". --number-position is bl, bc, br (bottom) or tl, tc, tr (top).
--nup N puts N pages on each sheet; --booklet N arranges pages for folding.

` + signedHelp,
		Example: `  toolips document pdf edit report.pdf --watermark DRAFT --to draft.pdf
  toolips document pdf edit report.pdf --number --number-text "%p of %P" --to numbered.pdf
  toolips document pdf edit slides.pdf --nup 4 --paper A4 --to handout.pdf`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			steps, err := f.steps(cmd)
			if err != nil {
				return err
			}
			outPath, _ := outTarget(cmd)
			if outPath == "" {
				outPath = pdfx.DefaultOut(args[0], ".edited", ".pdf")
			}
			if err := refuseOverwrite(cmd, outPath); err != nil {
				return err
			}
			signed, err := stopIfSigned(cmd, "changing its pages", args[0])
			if err != nil {
				return err
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, joinNotes("would write "+outPath, signedNote(signed))))
			}
			if err := runPDFSteps(args[0], outPath, steps); err != nil {
				return pdfErr("check the flags and the input PDF", err, args...)
			}
			return done(cmd, newFilesOut([]string{outPath}, signedNote(signed)))
		},
	}
	cmd.Flags().SortFlags = false
	fl := cmd.Flags()
	fl.StringVar(&f.watermark, "watermark", "", "add this text as a watermark")
	fl.StringVar(&f.watermarkStyle, "watermark-style", "", "pdfcpu watermark description for --watermark")
	fl.BoolVar(&f.number, "number", false, "add page numbers")
	fl.StringVar(&f.numberText, "number-text", "%p", "number text; %p page, %P page count")
	fl.StringVar(&f.numberPosition, "number-position", "bc", "bl, bc, br, tl, tc or tr")
	fl.IntVar(&f.nup, "nup", 0, "put N pages on each sheet: "+joinInts(pdfx.NUpValues))
	fl.IntVar(&f.booklet, "booklet", 0, "arrange pages for a booklet, N pages on each sheet: "+joinInts(pdfx.BookletValues))
	fl.StringVar(&f.paper, "paper", "A4", "sheet size for --nup and --booklet: A4 or Letter")
	addPages(cmd, &f.pages, "without it every page gets the change")
	addWriteFlags(cmd)
	return cmd
}

func joinInts(v []int) string {
	s := make([]string, len(v))
	for i, n := range v {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ", ")
}

type pdfStep func(ctx context.Context, in, out string) error

// steps checks the flags and returns the changes to apply, in order.
func (f editFlags) steps(cmd *cobra.Command) ([]pdfStep, error) {
	changed := cmd.Flags().Changed
	if f.watermark == "" && !f.number && f.nup == 0 && f.booklet == 0 {
		return nil, out.Usage("give at least one change: --watermark, --number, --nup or --booklet")
	}
	if f.nup != 0 && f.booklet != 0 {
		return nil, out.Usage("--nup and --booklet cannot be used together")
	}
	if f.watermark == "" && changed("watermark-style") {
		return nil, out.Usage("--watermark-style needs --watermark")
	}
	if !f.number && (changed("number-text") || changed("number-position")) {
		return nil, out.Usage("--number-text and --number-position need --number")
	}
	if f.nup == 0 && f.booklet == 0 && changed("paper") {
		return nil, out.Usage("--paper needs --nup or --booklet")
	}
	if f.pages != "" && f.watermark == "" && !f.number {
		return nil, out.Usage("--pages needs --watermark or --number")
	}
	var steps []pdfStep
	if f.watermark != "" {
		steps = append(steps, func(ctx context.Context, in, o string) error {
			return pdfx.Watermark(ctx, in, o, f.watermark, f.watermarkStyle, pageSel(f.pages))
		})
	}
	if f.number {
		if !slices.Contains(pdfx.NumberPositions, f.numberPosition) {
			return nil, out.Usage("--number-position must be one of %s", strings.Join(pdfx.NumberPositions, ", "))
		}
		steps = append(steps, func(ctx context.Context, in, o string) error {
			return pdfx.NumberPages(ctx, in, o, f.numberText, f.numberPosition, pageSel(f.pages))
		})
	}
	if f.nup != 0 || f.booklet != 0 {
		if f.paper != "A4" && f.paper != "Letter" {
			return nil, out.Usage("--paper must be A4 or Letter")
		}
		name, n, allowed, fn := "--nup", f.nup, pdfx.NUpValues, pdfx.NUp
		if f.booklet != 0 {
			name, n, allowed, fn = "--booklet", f.booklet, pdfx.BookletValues, pdfx.Booklet
		}
		if !slices.Contains(allowed, n) {
			return nil, out.Usage("%s must be one of %s", name, joinInts(allowed))
		}
		steps = append(steps, func(ctx context.Context, in, o string) error {
			return fn(ctx, in, o, n, f.paper)
		})
	}
	return steps, nil
}

// runPDFSteps applies the steps one after the other. Between two steps the
// result lives in a private staging folder beside the output, removed at
// the end, so a failed or stopped run leaves nothing but the input.
func runPDFSteps(in, dest string, steps []pdfStep) error {
	ctx := context.Background()
	if len(steps) == 1 {
		return steps[0](ctx, in, dest)
	}
	tmp, remove, err := filex.Scratch(dest)
	if err != nil {
		return err
	}
	defer remove()
	cur := in
	for i, step := range steps {
		next := dest
		if i < len(steps)-1 {
			next = filepath.Join(tmp, strconv.Itoa(i)+".pdf")
		}
		if err := step(ctx, cur, next); err != nil {
			return err
		}
		cur = next
	}
	return nil
}

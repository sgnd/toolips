package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pdfx"
)

// Each function below builds the body of one `document pdf` command: its
// arguments, flags and run. The table in table.go gives it its name, its
// usage line and its short help.

func pdfMerge() *cobra.Command {
	cmd := &cobra.Command{
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, "would merge "+strconv.Itoa(len(args))+" files"))
			}
			if err := pdfx.Merge(context.Background(), args, outPath); err != nil {
				return pdfErr("check the input PDFs", err, args...)
			}
			return done(cmd, newFilesOut([]string{outPath}, ""))
		},
	}
	addWriteFlags(cmd)
	return cmd
}

func pdfSplit() *cobra.Command {
	var span int
	cmd := &cobra.Command{
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outDir}, "would split into "+outDir))
			}
			if err := pdfx.Split(context.Background(), args[0], outDir, span); err != nil {
				return pdfErr("check the input PDF", err, args...)
			}
			files, _ := pdfx.ListDirFiles(outDir)
			return done(cmd, newFilesOut(files, ""))
		},
	}
	cmd.Flags().IntVar(&span, "span", 1, "pages per output file")
	addDirFlags(cmd)
	return cmd
}

func pdfCompress() *cobra.Command {
	cmd := &cobra.Command{
		Args: cobra.ExactArgs(1),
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
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, ""))
			}
			if err := pdfx.Compress(context.Background(), args[0], outPath); err != nil {
				return pdfErr("check the input PDF", err, args...)
			}
			return done(cmd, newFilesOut([]string{outPath}, ""))
		},
	}
	addWriteFlags(cmd)
	return cmd
}

func pdfRotate() *cobra.Command {
	var degrees int
	var pages string
	cmd := &cobra.Command{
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
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, ""))
			}
			if err := pdfx.Rotate(context.Background(), args[0], outPath, degrees, pageSel(pages)); err != nil {
				return pdfErr("use --degrees 90, 180 or 270", err, args...)
			}
			return done(cmd, newFilesOut([]string{outPath}, ""))
		},
	}
	addDegrees(cmd, &degrees)
	addPages(cmd, &pages, "without it every page is turned")
	addWriteFlags(cmd)
	return cmd
}

func pageSel(pages string) []string {
	if pages == "" {
		return nil
	}
	return []string{pages}
}

func pdfImageExtract() *cobra.Command {
	cmd := &cobra.Command{
		Long: `Save the pictures inside a PDF into a folder.

This saves the pictures the PDF holds. It does not draw the pages as pictures:
that needs CGO, and toolips stays CGO_ENABLED=0.`,
		Args: cobra.ExactArgs(1),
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
			if err := pdfx.ToImage(context.Background(), args[0], outDir, nil); err != nil {
				return pdfErr("check the input PDF", err, args...)
			}
			files, _ := pdfx.ListDirFiles(outDir)
			return done(cmd, newFilesOut(files, "saved the pictures inside the PDF; pages are not drawn as pictures"))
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
// what went wrong: a PDF that is too large, one that needs a password, a file
// that cannot be read or written (inputs are the files the command reads; any
// other file is one it writes), or else a PDF that is not valid. For that it
// keeps only the root cause of a pdfcpu error chain
// ("optimize: prepare PDF context: read context: xref table: X" becomes "X")
// so the message says what is wrong, not where pdfcpu was. A folder given as
// an input never gets here: requirePDFFiles has refused it.
func pdfErr(hint string, err error, inputs ...string) *out.Error {
	var pl *pdfx.PageLimitError
	if errors.As(err, &pl) {
		return out.E(out.CodePDFTooLarge, fmt.Sprintf("page list, move, extract and delete read PDFs of up to %d pages", pl.Limit), "%s", pl.Error())
	}
	if pdfx.IsTooLarge(err) {
		return out.E(out.CodePDFTooLarge,
			fmt.Sprintf("toolips reads PDFs up to %d MiB with streams up to %d MiB each", pdfx.Limits.InputBytes>>20, pdfx.Limits.DecodeBytes>>20),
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
	if path, cause, ok := fileError(err); ok {
		if slices.Contains(inputs, path) {
			return out.E(out.CodeReadFailed, "check that the file can be read", "cannot read %s: %s", path, cause)
		}
		return out.E(out.CodeWriteFailed, "check that the folder exists, can be written and has room", "cannot write %s: %s", path, cause)
	}
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		msg = msg[i+2:]
	}
	return out.E(out.CodePDFInvalid, hint, "%s", msg)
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

func pdfShow() *cobra.Command {
	return &cobra.Command{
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
		fmt.Fprintf(&b, "%s  PDF %s, %d pages, %s, %d bytes\n", out.SafeText(i.File), i.Version, i.Pages, i.PageSize, i.SizeBytes)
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
	return pdfPasswordCmd(".protected", pdfx.Protect)
}

func pdfDecrypt() *cobra.Command {
	return pdfPasswordCmd(".unlocked", pdfx.Unlock)
}

// pdfPasswordCmd builds encrypt and decrypt. The password comes from a file
// or stdin, never a flag value, so it does not show in the process list or
// shell history.
func pdfPasswordCmd(suffix string, fn func(context.Context, string, string, string) error) *cobra.Command {
	var pwFile string
	cmd := &cobra.Command{
		Long: `The password is read from --password-file (the first line), or from stdin
with --password-file -. It is never taken as a flag value, so it does not
appear in the process list or shell history.`,
		Args: cobra.ExactArgs(1),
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
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, "would write "+outPath))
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
			return done(cmd, newFilesOut([]string{outPath}, ""))
		},
	}
	cmd.Flags().StringVar(&pwFile, "password-file", "", flagDict["password-file"].usage)
	addWriteFlags(cmd)
	return cmd
}

func pdfPageExtract() *cobra.Command {
	return pdfPageCmd(".extracted", fmt.Sprintf(`Write a new PDF with only the pages in --pages, in the order given: "3,1-2"
puts page 3 first. Pages use the pdfcpu syntax: "1-3,5", "even", "odd",
"l" for the last page. Reads PDFs of up to %d pages.`, pdfx.Limits.Pages), pdfx.KeepPages)
}

func pdfPageDelete() *cobra.Command {
	return pdfPageCmd(".deleted", fmt.Sprintf(`Write a new PDF with every page except the ones in --pages. Pages use the
pdfcpu syntax: "1-3,5", "even", "odd", "l" for the last page. Reads PDFs of up
to %d pages.`, pdfx.Limits.Pages), pdfx.RemovePages)
}

func pdfPageCmd(suffix, long string, fn func(context.Context, string, string, string) error) *cobra.Command {
	var pages string
	cmd := &cobra.Command{
		Long: long,
		Args: cobra.ExactArgs(1),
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
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, "would write "+outPath))
			}
			if err := fn(context.Background(), args[0], outPath, pages); err != nil {
				return pdfErr("check the page list and the input PDF", err, args...)
			}
			return done(cmd, newFilesOut([]string{outPath}, ""))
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
--nup N puts N pages on each sheet; --booklet N arranges pages for folding.`,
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
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outPath}, "would write "+outPath))
			}
			if err := runPDFSteps(args[0], outPath, steps); err != nil {
				return pdfErr("check the flags and the input PDF", err, args...)
			}
			return done(cmd, newFilesOut([]string{outPath}, ""))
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
// result lives in a private temporary folder beside the output, removed at
// the end, so a failed run leaves nothing but the input.
func runPDFSteps(in, dest string, steps []pdfStep) error {
	ctx := context.Background()
	if len(steps) == 1 {
		return steps[0](ctx, in, dest)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dest), ".toolips-edit-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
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

package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pdfx"
)

// The body of `document pdf page list` and `document pdf page move`. The
// table in table.go gives each its name, usage line and short help.

// pageErr turns an error of the page functions into the error the command
// answers with: a mistake in the arguments is USAGE, the rest is a PDF that
// cannot be used.
func pageErr(err error, inputs ...string) error {
	var oe *out.Error
	if errors.As(err, &oe) {
		return err
	}
	if errors.Is(err, pdfx.ErrPageArg) {
		return out.Usage("%s", err.Error())
	}
	return pdfErr("check the input PDF", err, inputs...)
}

// signedHelp ends the help of every command that writes a changed copy of
// a PDF: the one rule for a signed input, the same in each.
const signedHelp = `A signed PDF is stopped, because no signature holds in a changed copy. A
person who agrees adds --yes; the result then says the signatures are no
longer valid. A dry run says when --yes is needed.`

// stopIfSigned is that rule: before a command writes a changed copy of the
// PDFs files, a signed one stops it until a person agrees (confirm: --yes,
// or y at the prompt; an agent gets CONFIRM_REQUIRED). doing names the
// change, such as "resizing its pages". It says whether one is signed. A
// file it cannot read is left to the command, which says what is wrong.
func stopIfSigned(cmd *cobra.Command, doing string, files ...string) (bool, error) {
	for _, f := range files {
		if signed, err := pdfx.Signed(context.Background(), f); err == nil && signed {
			return true, confirmSigned(cmd, doing, f)
		}
	}
	return false, nil
}

// confirmSigned is the stop of stopIfSigned for the signed file.
func confirmSigned(cmd *cobra.Command, doing, file string) error {
	return confirm(cmd,
		fmt.Sprintf("This PDF is signed. %s makes every signature in %s invalid.", upperFirst(doing), out.SafeText(file)),
		out.E(out.CodeConfirmRequired, "check with --dry-run, ask the user; once they agree, run it again with "+rerun("--yes"), "%s is signed: %s makes every signature in it invalid", file, doing),
		out.E(out.CodeConfirmRequired, "run it again and answer y, or use an unsigned copy", "nothing was written: you answered no"))
}

// signedNote is the note of a result whose input was signed.
func signedNote(signed bool) string {
	switch {
	case !signed:
		return ""
	case g.dryRun:
		return "the PDF is signed: the signatures would be no longer valid"
	}
	return "the PDF is signed: its signatures are no longer valid"
}

// pdfOut is the files part of the result of a command that writes the PDF
// outPath: its notes, a name that hides that it is a PDF, and the signed
// input.
func pdfOut(outPath string, signed bool, notes ...string) filesOut {
	return newFilesOut([]string{outPath}, joinNotes(joinNotes(notes...), pdfNameNote(outPath), signedNote(signed)))
}

// pdfNameNote says that the output is a PDF when its name does not.
func pdfNameNote(outPath string) string {
	if strings.EqualFold(filepath.Ext(outPath), ".pdf") {
		return ""
	}
	return "the output is a PDF, though its name does not end in .pdf"
}

// joinNotes joins the notes of a result that are not empty.
func joinNotes(notes ...string) string {
	var keep []string
	for _, n := range notes {
		if n != "" {
			keep = append(keep, n)
		}
	}
	return strings.Join(keep, "; ")
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func pdfPageList() *cobra.Command {
	var pages string
	cmd := &cobra.Command{
		Long: fmt.Sprintf(`List the pages of a PDF: for each page its number, its size in points as a
reader sees it (after the page's rotation) and its rotation in degrees. --pages
lists only the pages you choose; a selection that matches nothing lists none and
says so. Pages use the pdfcpu syntax: "1-3,5", "even", "odd", "l" for the last
page. Reads PDFs of up to %d pages.`, pdfx.Limits.Pages),
		Example: `  toolips document pdf page list a.pdf
  toolips document pdf page list a.pdf --pages 1-3 -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			list, err := pdfx.ListPages(context.Background(), args[0], pages)
			if err != nil {
				return pageErr(err, args...)
			}
			return done(cmd, pageListOut{File: args[0], Selection: pages, Count: list.Count, Pages: list.Pages})
		},
	}
	addPages(cmd, &pages, "without it every page is listed")
	return cmd
}

type pageListOut struct {
	File      string          `json:"-"`
	Selection string          `json:"-"`
	Count     int             `json:"page_count"`
	Pages     []pdfx.PageInfo `json:"pages"`
}

func (r pageListOut) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n", out.SafeText(r.File), pagesWord(r.Count))
	if len(r.Pages) == 0 {
		if r.Selection == "" {
			b.WriteString("the PDF has no pages\n")
		} else {
			fmt.Fprintf(&b, "no pages match %q\n", r.Selection)
		}
		return b.String()
	}
	b.WriteString("page  width  height  rotation\n")
	for _, p := range r.Pages {
		fmt.Fprintf(&b, "%-5d %-6s %-7s %d\n", p.Number, points(p.WidthPoints), points(p.HeightPoints), p.RotationDegrees)
	}
	return b.String()
}

func pagesWord(n int) string {
	if n == 1 {
		return "1 page"
	}
	return strconv.Itoa(n) + " pages"
}

func points(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func pdfPageMove() *cobra.Command {
	var pages string
	var after int
	cmd := &cobra.Command{
		Long: fmt.Sprintf(`Write a new PDF with the pages in --pages moved to just after page --after of
the input; 0 puts them first. Pages use the pdfcpu syntax: "1-3,5", "even",
"odd", "l" for the last page. The moved pages keep their own order. --after
names a page of the input, and it cannot be one of the pages being moved. To put
pages in any other order, use "document pdf page extract --pages 3,1-2".

Only the order of the pages changes. Bookmarks and links follow their pages;
the form, the page mode and the title and author stay. Page labels (the numbers
a reader shows, such as i, ii, 1, 2) belong to positions, not to pages: the
first page of the new file gets the first label, whichever page it is.

Reads PDFs of up to %d pages.

`+signedHelp+`
After a move the signatures stay in the file, and a reader shows them as
changed after signing.`, pdfx.Limits.Pages),
		Example: `  toolips document pdf page move a.pdf --pages 5 --after 0 --to b.pdf      # page 5 first
  toolips document pdf page move a.pdf --pages 2-3 --after 7 --to b.pdf`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			if pages == "" {
				return out.Usage("--pages is required")
			}
			if !cmd.Flags().Changed("after") {
				return out.Usage("--after is required: a page number, or 0 for the front")
			}
			outPath, _ := outTarget(cmd)
			if outPath == "" {
				outPath = pdfx.DefaultOut(args[0], ".moved", ".pdf")
			}
			if err := refuseOverwrite(cmd, outPath); err != nil {
				return err
			}
			var m pdfx.Move
			var err error
			if g.dryRun {
				m, err = pdfx.PlanMove(context.Background(), args[0], pages, after)
				if err == nil && m.Signed {
					err = confirmSigned(cmd, "moving its pages", args[0])
				}
			} else {
				m, err = pdfx.MovePages(context.Background(), args[0], outPath, pages, after)
				if errors.Is(err, pdfx.ErrSigned) {
					if err = confirmSigned(cmd, "moving its pages", args[0]); err == nil {
						m, err = pdfx.MovePagesInvalidatingSignatures(context.Background(), args[0], outPath, pages, after)
					}
				}
			}
			if err != nil {
				return pageErr(err, args...)
			}
			var notes []string
			if g.dryRun {
				notes = append(notes, "would write "+outPath)
			}
			if m.Unchanged {
				notes = append(notes, "the pages are already in this order")
			}
			return done(cmd, pageMoveOut{
				filesOut: pdfOut(outPath, m.Signed, notes...),
				Moved:    m.Moved, After: after, dry: g.dryRun,
			})
		},
	}
	addPages(cmd, &pages, "required")
	cmd.Flags().IntVar(&after, "after", 0, flagDict["after"].usage+"; required")
	addWriteFlags(cmd)
	return cmd
}

type pageMoveOut struct {
	filesOut
	Moved []int `json:"moved"`
	After int   `json:"after"`
	dry   bool
}

func (r pageMoveOut) Text() string {
	verb := "moved"
	if r.dry {
		verb = "would move"
	}
	what := "page"
	if len(r.Moved) > 1 {
		what = "pages"
	}
	to := "to the front"
	if r.After > 0 {
		to = "to after page " + strconv.Itoa(r.After)
	}
	s := fileResultText(r.Files) + fmt.Sprintf("%s %s %s %s\n", verb, what, strings.Join(pdfx.PageRuns(r.Moved), ","), to)
	if r.Note != "" {
		s += r.Note + "\n"
	}
	return s
}

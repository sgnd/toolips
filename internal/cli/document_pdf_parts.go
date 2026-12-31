package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pdfx"
)

// The body of `document pdf check`, `resize`, `crop`, `strip` and of the
// `image list`, `bookmark`, `attachment` and `form` areas. The table in
// table.go gives each its name, usage line and short help.

func pdfCheck() *cobra.Command {
	var strict bool
	cmd := &cobra.Command{
		Long: `Check that each PDF follows the PDF specification, and check each digital
signature in it. A PDF that cannot be read is PDF_INVALID (exit 2); a
signature whose bytes or certificate do not match is PDF_SIGNATURE_INVALID
(exit 2). What pdfcpu accepted but noted, such as a script that runs when
the file opens, is listed under warnings and does not fail the check.

The check reads the file the way the other commands do; --strict holds it to
the specification, which old or hand-made PDFs often miss. A signature is
checked on this machine only: no revocation list or time stamp server is
asked. One that cannot be checked in full here (a certificate not traced to
a trusted root, or signed bytes that cannot be read) is "unknown", listed
with the problems found; it does not fail the check, so read its problems.`,
		Example: `  toolips document pdf check contract.pdf
  toolips document pdf check a.pdf b.pdf --strict`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rs := newResults(cmd, args)
			res := checkOut{Files: []checkFile{}}
			for i, f := range args {
				if err := requirePDFFiles([]string{f}); err != nil {
					rs[i].Error = err
					continue
				}
				c, err := pdfx.CheckFile(context.Background(), f, strict)
				if err != nil {
					rs[i].Error = checkErr(err, f, strict)
					continue
				}
				res.Files = append(res.Files, checkFile{File: f, Valid: true, Check: c})
				if c.Invalid() {
					rs[i].Error = out.E(out.CodePDFSignatureBad, "ask the sender for a new copy: the file changed after it was signed, or the signature is broken",
						"%s has a signature that is not valid", f)
					continue
				}
				rs[i].OK = true
			}
			res.Results = rs
			return finish(cmd, res, rs)
		},
	}
	cmd.Flags().BoolVar(&strict, "strict", false, "hold the file to the PDF specification")
	return cmd
}

// checkErr is pdfErr for the check. With --strict the library's own words
// stay, after the plain ones: they name the rule that the file breaks.
func checkErr(err error, file string, strict bool) *out.Error {
	e := pdfErr("check the input PDF", err, file)
	if !strict || e.Code != out.CodePDFInvalid.Name || !looksLikePDF(file) {
		return e
	}
	if pdfx.Damaged(context.Background(), file) {
		e.Message += " (" + rootCause(err) + ")"
		return e
	}
	return out.E(out.CodePDFInvalid, "to check it as the other commands read it, run it without --strict",
		"%s does not follow the PDF specification: %s", file, rootCause(err))
}

// unchecked counts the signatures that could not be checked in full here.
func unchecked(sigs []pdfx.Signature) int {
	n := 0
	for _, s := range sigs {
		if s.Status == "unknown" {
			n++
		}
	}
	return n
}

type checkFile struct {
	File  string `json:"file"`
	Valid bool   `json:"valid"`
	pdfx.Check
}

type checkOut struct {
	Files   []checkFile   `json:"files"`
	Results []inputResult `json:"results"`
}

func (r checkOut) Text() string {
	var b strings.Builder
	next := 0
	for _, res := range r.Results {
		if res.Error != nil && res.Error.Code != out.CodePDFSignatureBad.Name {
			fmt.Fprintf(&b, "%s  failed: %s: %s\n", out.SafeText(res.Input), res.Error.Code, out.SafeText(res.Error.Message))
			continue
		}
		if next >= len(r.Files) {
			continue
		}
		f := r.Files[next]
		next++
		sigs := count(len(f.Signatures), "signature")
		if n := unchecked(f.Signatures); n > 0 {
			// "valid PDF" is the file's structure; say plainly that a
			// signature was not checked in full, so it never reads as valid.
			sigs += fmt.Sprintf(" (%d not checked in full: read its problems)", n)
		}
		fmt.Fprintf(&b, "%s  valid PDF, %s, %s\n", out.SafeText(f.File), count(len(f.Warnings), "warning"), sigs)
		for _, w := range f.Warnings {
			fmt.Fprintf(&b, "  warning   %s\n", out.SafeText(w))
		}
		for _, s := range f.Signatures {
			fmt.Fprintf(&b, "  signature %s: %s", out.SafeText(s.Field), s.Status)
			if s.Signer != "" {
				fmt.Fprintf(&b, ", by %s", out.SafeText(s.Signer))
			}
			if s.SignedAt != "" {
				fmt.Fprintf(&b, ", %s", s.SignedAt)
			}
			b.WriteString("\n")
			for _, p := range s.Problems {
				fmt.Fprintf(&b, "    %s\n", out.SafeText(p))
			}
		}
	}
	return b.String()
}

// count is "1 thing" or "n things".
func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// pdfWrite is the frame of a command that reads one PDF and writes one:
// it checks the input, picks the output (FILE.suffix.pdf beside the input
// unless --to says), refuses to replace a file without --overwrite, stops
// before a signed input (stopIfSigned, with doing), stops at a dry run, and
// turns an error of run into the answer. run gets the files part of its
// result, with the note of a signed input; a nil result is that part.
func pdfWrite(cmd *cobra.Command, args []string, suffix, doing string, check func() error, run func(in, outPath string, files filesOut) (any, error)) error {
	if err := requirePDFFiles(args); err != nil {
		return err
	}
	if check != nil {
		if err := check(); err != nil {
			return err
		}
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
	files := newFilesOut([]string{outPath}, signedNote(signed))
	res, err := run(args[0], outPath, files)
	if err != nil {
		return pageErr(err, args...)
	}
	if res == nil {
		res = files
	}
	return done(cmd, res)
}

func pdfResize() *cobra.Command {
	var paper, pages string
	var scale float64
	cmd := &cobra.Command{
		Long: `Write a new PDF with its pages set to one paper size (--paper), the content
of each scaled to fit and centred, or with its pages made larger or smaller
by a factor (--factor 0.5 halves them). Give one of the two. --paper takes
the names pdfcpu knows: A0 to A10, B0 to B10, Letter, Legal, Ledger,
Tabloid and more; a name it does not know is USAGE, and the message lists
them all.

` + signedHelp,
		Example: `  toolips document pdf resize letter.pdf --paper A4 --to a4.pdf
  toolips document pdf resize a.pdf --factor 0.5 --to half.pdf`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return pdfWrite(cmd, args, ".resized", "resizing its pages", func() error {
				if (paper == "") == !cmd.Flags().Changed("factor") {
					return out.Usage("give --paper or --factor, one of the two")
				}
				if paper != "" && !slices.Contains(pdfx.Papers, paper) {
					return out.Usage("--paper %q is not a paper size; use one of %s", paper, strings.Join(pdfx.Papers, ", "))
				}
				return checkPageSel(pages)
			}, func(in, o string, _ filesOut) (any, error) {
				return nil, pdfx.Resize(context.Background(), in, o, paper, scale, pageSel(pages))
			})
		},
	}
	cmd.Flags().StringVar(&paper, "paper", "", "set every page to this paper size, such as A4 or Letter")
	cmd.Flags().Float64Var(&scale, "factor", 0, fmt.Sprintf("make the pages this many times as large, above 0 and at most %g", pdfx.MaxScale))
	addPages(cmd, &pages, "without it every page is resized")
	addWriteFlags(cmd)
	return cmd
}

func pdfCrop() *cobra.Command {
	var margin, pages string
	cmd := &cobra.Command{
		Long: `Write a new PDF with a margin cut off each page. --margin is 1 to 4 numbers
in points (72 to the inch), or percentages under 50, in the order CSS uses:
"20" cuts 20 points on every side; "20 40" cuts 20 at the top and bottom and
40 at the left and right; "10 20 30" cuts 10 at the top, 20 at the sides and
30 at the bottom; "10 20 30 40" is top, right, bottom, left. "5%" cuts 5% of
the width at the sides and 5% of the height at the top and bottom.

The cut sets each page's crop box: a reader shows and prints only what is
inside it, but the content outside stays in the file.

` + signedHelp,
		Example: `  toolips document pdf crop scan.pdf --margin 20 --to cropped.pdf
  toolips document pdf crop scan.pdf --margin "5% 10%" --pages 2- --to cropped.pdf`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return pdfWrite(cmd, args, ".cropped", "cropping its pages", func() error {
				if margin == "" {
					return out.Usage("--margin is required")
				}
				return checkPageSel(pages)
			}, func(in, o string, _ filesOut) (any, error) {
				return nil, pdfx.Crop(context.Background(), in, o, margin, pageSel(pages))
			})
		},
	}
	cmd.Flags().StringVar(&margin, "margin", "", "what to cut off each side: 1 to 4 numbers in points, or percentages; required")
	addPages(cmd, &pages, "without it every page is cropped")
	addWriteFlags(cmd)
	return cmd
}

// checkPageSel refuses a page selection that is not one, before any work.
func checkPageSel(pages string) error {
	if pages == "" {
		return nil
	}
	if err := pdfx.CheckPages(pages); err != nil {
		return out.Usage("%s", err.Error())
	}
	return nil
}

func pdfStrip() *cobra.Command {
	var p pdfx.StripParts
	cmd := &cobra.Command{
		Long: `Write a new PDF without the parts that a file often carries unseen. Without
a flag every part below is removed; with flags only the parts they name.

  --metadata     the title, author and the other document information, and
                 the XMP metadata of the document and its pages
  --annotations  comments, links, highlights and stamps; the fields of a
                 form stay
  --scripts      JavaScript and launch actions, wherever they are (when the
                 file opens, on a page, a link or a field), and the actions
                 that run on events
  --empty-pages  pages that draw nothing: no content, or white space only,
                 and no annotation (a page of white drawn in white is not
                 found). The PDF keeps at least one page

Bookmarks, the form and the page labels stay. The answer counts what was
removed. Pictures are not touched: to remove the metadata of a picture,
use toolips image strip.

` + signedHelp,
		Example: `  toolips document pdf strip report.pdf --to clean.pdf
  toolips document pdf strip report.pdf --metadata --scripts --to clean.pdf`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !p.Metadata && !p.Annotations && !p.Scripts && !p.EmptyPages {
				p = pdfx.StripParts{Metadata: true, Annotations: true, Scripts: true, EmptyPages: true}
			}
			return pdfWrite(cmd, args, ".stripped", "removing parts of it", nil, func(in, o string, files filesOut) (any, error) {
				s, err := pdfx.Strip(context.Background(), in, o, p)
				if err != nil {
					return nil, err
				}
				return stripOut{filesOut: files, Removed: s}, nil
			})
		},
	}
	fl := cmd.Flags()
	fl.BoolVar(&p.Metadata, "metadata", false, "remove the document information and the XMP metadata")
	fl.BoolVar(&p.Annotations, "annotations", false, "remove comments, links and other annotations; form fields stay")
	fl.BoolVar(&p.Scripts, "scripts", false, "remove JavaScript and launch actions")
	fl.BoolVar(&p.EmptyPages, "empty-pages", false, "remove pages that draw nothing")
	addWriteFlags(cmd)
	return cmd
}

type stripOut struct {
	filesOut
	Removed pdfx.Stripped `json:"removed"`
}

func (r stripOut) Text() string {
	s := r.Removed
	meta := "no metadata"
	if s.Metadata {
		meta = "the metadata"
	}
	pages := "no empty pages"
	if len(s.EmptyPages) > 0 {
		pages = count(len(s.EmptyPages), "empty page") + " (" + strings.Join(pdfx.PageRuns(s.EmptyPages), ",") + ")"
	}
	return r.filesOut.Text() + fmt.Sprintf("removed %s, %s, %s, %s\n", meta, count(s.Annotations, "annotation"), count(s.Scripts, "script"), pages)
}

func pdfImageList() *cobra.Command {
	var pages string
	cmd := &cobra.Command{
		Long: `List the pictures a PDF holds, page by page: the object that holds each, its
name on the page, its size in pixels, bits per component, colour space, the
filter it is stored with (DCTDecode is JPEG) and its stored size in bytes. A
picture used on two pages is listed on each. To save them, use toolips
document pdf image extract.`,
		Example: `  toolips document pdf image list a.pdf
  toolips document pdf image list a.pdf --pages 1-3 -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			if err := checkPageSel(pages); err != nil {
				return err
			}
			list, err := pdfx.Images(context.Background(), args[0], pages)
			if err != nil {
				return pageErr(err, args...)
			}
			return done(cmd, imageListOut{File: args[0], Images: list, Count: len(list)})
		},
	}
	addPages(cmd, &pages, "without it every page is listed")
	return cmd
}

type imageListOut struct {
	File   string       `json:"-"`
	Images []pdfx.Image `json:"images"`
	Count  int          `json:"count"`
}

func (r imageListOut) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n", out.SafeText(r.File), count(r.Count, "picture"))
	if r.Count == 0 {
		return b.String()
	}
	b.WriteString("page  object  name      pixels     bits  colour      filter       bytes\n")
	for _, im := range r.Images {
		filter := im.Filter
		if filter == "" {
			filter = "-"
		}
		fmt.Fprintf(&b, "%-5d %-7d %-9s %-10s %-5d %-11s %-12s %d\n", im.Page, im.Object, out.SafeText(im.Name),
			fmt.Sprintf("%dx%d", im.Width, im.Height), im.Bits, out.SafeText(im.ColorSpace), out.SafeText(filter), im.Bytes)
	}
	return b.String()
}

func pdfBookmarkList() *cobra.Command {
	return &cobra.Command{
		Long: `List the bookmarks (the outline) of a PDF: each title with the page it opens,
the entries under it indented. In JSON the list is the same shape that
document pdf bookmark edit --from reads, so a list can be changed and
written back.`,
		Example: `  toolips document pdf bookmark list a.pdf
  toolips document pdf bookmark list a.pdf -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			bms, err := pdfx.Bookmarks(context.Background(), args[0])
			if err != nil {
				return pageErr(err, args...)
			}
			return done(cmd, bookmarkOut{File: args[0], Bookmarks: bms})
		},
	}
}

type bookmarkOut struct {
	File      string          `json:"-"`
	Bookmarks []pdfx.Bookmark `json:"bookmarks"`
}

func (r bookmarkOut) Text() string {
	var b strings.Builder
	if len(r.Bookmarks) == 0 {
		fmt.Fprintf(&b, "%s: no bookmarks\n", out.SafeText(r.File))
		return b.String()
	}
	var walk func(bms []pdfx.Bookmark, depth int)
	walk = func(bms []pdfx.Bookmark, depth int) {
		for _, m := range bms {
			fmt.Fprintf(&b, "%s%s  page %d\n", strings.Repeat("  ", depth), out.SafeText(m.Title), m.Page)
			walk(m.Children, depth+1)
		}
	}
	walk(r.Bookmarks, 0)
	return b.String()
}

func pdfBookmarkEdit() *cobra.Command {
	var from string
	var add bool
	cmd := &cobra.Command{
		Long: fmt.Sprintf(`Write a new PDF with the bookmarks of a JSON file in place of its own, or
after them with --add. The file is what document pdf bookmark list -o json
gives in its data, or only the list:

  {"bookmarks": [{"title": "Introduction", "page": 1},
                 {"title": "Details", "page": 3,
                  "children": [{"title": "Part A", "page": 4}]}]}

An empty list removes the bookmarks. Each page must be a page of the PDF,
the entries of one level in page order, and an entry under another opens
no page before it.
Up to %d bookmarks, %d levels deep, titles up to %d bytes.

`+signedHelp, pdfx.MaxBookmarks, pdfx.MaxBookmarkDepth, pdfx.MaxTitleBytes),
		Example: `  toolips document pdf bookmark edit a.pdf --from bookmarks.json --to b.pdf
  toolips document pdf bookmark edit a.pdf --from more.json --add --to b.pdf`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var bms []pdfx.Bookmark
			return pdfWrite(cmd, args, ".bookmarked", "changing its bookmarks", func() error {
				var err error
				bms, err = readBookmarks(cmd, from)
				return err
			}, func(in, o string, _ filesOut) (any, error) {
				return nil, pdfx.EditBookmarks(context.Background(), in, o, bms, add)
			})
		},
	}
	addFrom(cmd, &from, "the JSON file of bookmarks; required")
	cmd.Flags().BoolVar(&add, "add", false, "add the bookmarks after the ones the PDF has, instead of replacing them")
	addWriteFlags(cmd)
	return cmd
}

func addFrom(cmd *cobra.Command, p *string, what string) {
	cmd.Flags().StringVar(p, "from", "", flagDict["from"].usage+"; "+what)
}

// readFrom reads the file of --from ("-" is standard input), as the data
// commands read their input, under the same size limit.
func readFrom(cmd *cobra.Command, from string) ([]byte, error) {
	if from == "" {
		return nil, out.Usage("--from is required")
	}
	if from == "-" {
		from = ""
	}
	return readTextInput(cmd, nil, from)
}

// readBookmarks reads the bookmarks of --from: an object with "bookmarks",
// or the list itself. An unknown field is refused, so a misspelt "page"
// does not silently become page 0.
func readBookmarks(cmd *cobra.Command, from string) ([]pdfx.Bookmark, error) {
	b, err := readFrom(cmd, from)
	if err != nil {
		return nil, err
	}
	decode := func(v any) error {
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		return d.Decode(v)
	}
	var list []pdfx.Bookmark
	if bytes.HasPrefix(bytes.TrimSpace(b), []byte("[")) {
		err = decode(&list)
	} else {
		var wrap struct {
			Bookmarks *[]pdfx.Bookmark `json:"bookmarks"`
		}
		err = decode(&wrap)
		if err == nil && wrap.Bookmarks == nil {
			err = fmt.Errorf("it has no \"bookmarks\" list")
		}
		if wrap.Bookmarks != nil {
			list = *wrap.Bookmarks
		}
	}
	if err != nil {
		return nil, out.E(out.CodeJSONInvalid, "give a list of bookmarks as document pdf bookmark list -o json writes it", "the bookmarks of --from cannot be read: %v", err)
	}
	return list, nil
}

func pdfAttachmentList() *cobra.Command {
	return &cobra.Command{
		Long: fmt.Sprintf(`List the files embedded in a PDF: the name the PDF gives each, its
description, when it was changed, and its size in bytes. Each file is read
to count its size; a file over %d MiB, or more than %d files, is
PDF_TOO_LARGE.`, pdfx.Limits.DecodeBytes>>20, pdfx.MaxAttachments),
		Example: `  toolips document pdf attachment list a.pdf`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			list, err := pdfx.Attachments(context.Background(), args[0])
			if err != nil {
				return pageErr(err, args...)
			}
			return done(cmd, attachmentListOut{File: args[0], Attachments: list, Count: len(list)})
		},
	}
}

type attachmentListOut struct {
	File        string            `json:"-"`
	Attachments []pdfx.Attachment `json:"attachments"`
	Count       int               `json:"count"`
}

func (r attachmentListOut) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n", out.SafeText(r.File), count(r.Count, "attachment"))
	for _, a := range r.Attachments {
		fmt.Fprintf(&b, "  %s  %d bytes", out.SafeText(a.Name), a.Bytes)
		if a.Modified != "" {
			fmt.Fprintf(&b, "  %s", a.Modified)
		}
		if a.Description != "" {
			fmt.Fprintf(&b, "  %s", out.SafeText(a.Description))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func pdfAttachmentExtract() *cobra.Command {
	var names []string
	cmd := &cobra.Command{
		Long: fmt.Sprintf(`Save the files embedded in a PDF into a folder (--to-dir, FILE_attachments
beside the PDF unless given). --name saves only the files of that name, as
attachment list shows it; give it more than once for several.

Each file is written under the last part of its name: a name such as
"../../x" or "C:\x" is written as "x" inside the folder, never outside it,
and the characters a file name cannot hold on Windows become _. Two files of
the same name get " (2)" and so on. The files reach the folder only when
every one is written. Up to %d files of up to %d MiB each, %d MiB in all.
A file stored as is or packed with Flate (most are) is copied a piece at a
time, so a large one takes little memory; one packed another way is read
whole first, and may be up to %d MiB.`,
			pdfx.MaxAttachments, pdfx.Limits.DecodeBytes>>20, pdfx.MaxAttachmentBytes>>20, pdfx.MaxFilteredAttachment>>20),
		Example: `  toolips document pdf attachment extract a.pdf --to-dir files
  toolips document pdf attachment extract a.pdf --name data.csv --to-dir files`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			_, outDir := outTarget(cmd)
			if outDir == "" {
				outDir = strings.TrimSuffix(args[0], filepath.Ext(args[0])) + "_attachments"
			}
			if err := refuseFilledDir(cmd, outDir); err != nil {
				return err
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{outDir}, "would save the attachments into "+outDir))
			}
			written, err := pdfx.ExtractAttachments(context.Background(), args[0], outDir, names)
			if err != nil {
				return pageErr(err, args...)
			}
			files := make([]string, len(written))
			for i, w := range written {
				files[i] = filepath.Join(outDir, w)
			}
			note := ""
			if len(files) == 0 {
				note = "the PDF has no attachments; nothing was written"
			}
			return done(cmd, newFilesOut(files, note))
		},
	}
	cmd.Flags().StringArrayVar(&names, "name", nil, "save only the attachment of this name; more than once for several")
	addDirFlags(cmd)
	return cmd
}

func pdfFormShow() *cobra.Command {
	return &cobra.Command{
		Long: `List the fields of the form of a PDF: the id and name of each, its type
(text, date, checkbox, radio, combo or list), its value and default, the
options of a radio, combo or list field, whether it is locked, and its
pages. A field is set by its name with document pdf form edit.`,
		Example: `  toolips document pdf form show form.pdf
  toolips document pdf form show form.pdf -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requirePDFFiles(args); err != nil {
				return err
			}
			fields, err := pdfx.FormFields(context.Background(), args[0])
			if err != nil {
				return pageErr(err, args...)
			}
			return done(cmd, formOut{File: args[0], Fields: fields, Count: len(fields)})
		},
	}
}

type formOut struct {
	File   string           `json:"-"`
	Fields []pdfx.FormField `json:"fields"`
	Count  int              `json:"count"`
}

func (r formOut) Text() string {
	var b strings.Builder
	if r.Count == 0 {
		fmt.Fprintf(&b, "%s: no form\n", out.SafeText(r.File))
		return b.String()
	}
	fmt.Fprintf(&b, "%s: %s\n", out.SafeText(r.File), count(r.Count, "field"))
	for _, f := range r.Fields {
		v, _ := json.Marshal(f.Value)
		fmt.Fprintf(&b, "  %s  %s  %s", out.SafeText(f.Name), f.Type, out.SafeText(string(v)))
		if len(f.Options) > 0 {
			fmt.Fprintf(&b, "  options %s", out.SafeText(strings.Join(f.Options, ", ")))
		}
		if f.Locked {
			b.WriteString("  locked")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func pdfFormEdit() *cobra.Command {
	var from string
	cmd := &cobra.Command{
		Long: `Write a new PDF with fields of its form filled from a JSON file (--from, or
- for standard input): an object of field names (or ids) and values.

  {"name": "Ada Lovelace", "agree": true, "country": "Indonesia"}

A text, date, radio or combo field takes a string (a radio or a fixed combo
one of its options), a check box true or false, a list one option or a
list of them. A name that is no field, or a value of the wrong kind, is
USAGE, and nothing is written. Fields the file does not name keep their
value. document pdf form show lists the names, types and options.

` + signedHelp,
		Example: `  toolips document pdf form edit form.pdf --from values.json --to filled.pdf
  echo '{"name": "Ada Lovelace"}' | toolips document pdf form edit form.pdf --from - --to filled.pdf`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var values map[string]any
			return pdfWrite(cmd, args, ".filled", "filling its form", func() error {
				b, err := readFrom(cmd, from)
				if err != nil {
					return err
				}
				if err := json.Unmarshal(b, &values); err != nil || values == nil {
					return out.E(out.CodeJSONInvalid, "give an object of field names and values, such as {\"name\": \"Ada\"}", "the values of --from cannot be read as a JSON object")
				}
				return nil
			}, func(in, o string, files filesOut) (any, error) {
				set, err := pdfx.FillForm(context.Background(), in, o, values)
				if err != nil {
					return nil, err
				}
				return formEditOut{filesOut: files, Set: set}, nil
			})
		},
	}
	addFrom(cmd, &from, "the JSON file of field values; required")
	addWriteFlags(cmd)
	return cmd
}

type formEditOut struct {
	filesOut
	Set []string `json:"set"`
}

func (r formEditOut) Text() string {
	return r.filesOut.Text() + "set " + out.SafeText(strings.Join(r.Set, ", ")) + "\n"
}

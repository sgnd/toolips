package pdfx

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"github.com/sgnd/toolips/internal/filex"
)

// ErrPageArg marks a mistake in what the caller asked for (a page selection
// that is not valid or matches nothing, a place to move to that does not
// exist), as opposed to a PDF that cannot be read. Its message says what is
// wrong in words that do not name a flag.
var ErrPageArg = errors.New("page argument")

type argError string

func (e argError) Error() string        { return string(e) }
func (e argError) Is(target error) bool { return target == ErrPageArg }

// PageLimitError is a PDF with more pages than Limits.Pages allows.
type PageLimitError struct{ Pages, Limit int }

func (e *PageLimitError) Error() string {
	return fmt.Sprintf("the PDF has %d pages and Toolips reads up to %d", e.Pages, e.Limit)
}

// readPDF reads and validates inFile under Limits, including the page limit.
// pdfcpu counts the pages itself while it validates, so a wrong /Count in the
// file does not change the number checked here.
func readPDF(ctx context.Context, inFile string) (*model.Context, error) {
	f, err := os.Open(inFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readPDFFrom(ctx, f)
}

// readPDFFrom is readPDF for a file that is already open.
func readPDFFrom(ctx context.Context, f *os.File) (*model.Context, error) {
	c, err := api.ReadAndValidate(ctx, f, conf())
	if err != nil {
		return nil, err
	}
	if c.PageCount > Limits.Pages {
		return nil, &PageLimitError{Pages: c.PageCount, Limit: Limits.Pages}
	}
	return c, nil
}

// pageItem is one item of a page selection: even, odd, or a page number, a
// range or the last page ("3", "2-5", "2-", "-5", "l", "l-2", "2-l"), each
// may be negated with ! or n. pdfcpu's own check of a selection does not
// anchor every item, so it lets "2-3-4" through, and reads it as "2-3".
const pageItem = `(?:even|odd|[!n]?(?:-\d+|\d+(?:-\d*)?|\d*-l(?:-\d+)?|l(?:-\d+-?)?))`

var pageSelection = regexp.MustCompile(`^` + pageItem + `(?:,` + pageItem + `)*$`)

// CheckPages says whether sel is a page selection, in words that do not name
// a flag. The error is ErrPageArg.
func CheckPages(sel string) error {
	if !pageSelection.MatchString(sel) {
		return argError(fmt.Sprintf("page selection %q is not valid: use 1-3,5, even, odd or l for the last page", sel))
	}
	return nil
}

// parsePages is CheckPages, then pdfcpu's parse.
func parsePages(sel string) ([]string, error) {
	if err := CheckPages(sel); err != nil {
		return nil, err
	}
	return api.ParsePageSelection(sel)
}

// pageNumber is a page number in a selection item: a plain number, or a
// count back from the last page ("l-2").
var pageNumber = regexp.MustCompile(`l-\d+|\d+`)

// fitPages is the one range check of every page selection: each page an
// item names ("9", the 3 of "1-3", "l-4") must be a page of a PDF of count
// pages. pdfcpu clips a range to the pages there are and skips a page that
// is not there, so a command would change fewer pages than asked, or none,
// and still succeed. The error is ErrPageArg.
func fitPages(count int, sel string) error {
	for _, m := range pageNumber.FindAllString(sel, -1) {
		n, err := strconv.Atoi(strings.TrimPrefix(m, "l-"))
		if strings.HasPrefix(m, "l-") {
			n = count - n
		}
		if err != nil || n < 1 || n > count {
			unit := "pages"
			if count == 1 {
				unit = "page"
			}
			return argError(fmt.Sprintf("page selection %q names page %s, and the PDF has %d %s", sel, m, count, unit))
		}
	}
	return nil
}

// fitFile is fitPages for the selection pages of the PDF inFile; no
// selection chooses every page.
func fitFile(ctx context.Context, inFile string, pages []string) error {
	if len(pages) == 0 {
		return nil
	}
	f, err := os.Open(inFile)
	if err != nil {
		return err
	}
	defer f.Close()
	count, err := api.PageCount(ctx, f, conf())
	if err != nil {
		return err
	}
	return fitPages(count, strings.Join(pages, ","))
}

// FitPages is fitPages for the selection sel of the PDF inFile, for the
// CLI to run before a dry run. Its error is ErrPageArg when sel names a page
// the PDF does not have; any other error is the PDF's own, for the command
// to report.
func FitPages(ctx context.Context, inFile, sel string) (err error) {
	defer recoverPDF(&err)
	return fitFile(ctx, inFile, []string{sel})
}

// selectPages resolves a page selection ("2-3", "even", "l", "1-,!2") against
// a PDF of count pages and returns the page numbers in ascending order. An
// empty selection means every page when all is set, and no page otherwise.
func selectPages(count int, sel string, all bool) ([]int, error) {
	var parsed []string
	if sel != "" {
		var err error
		if parsed, err = parsePages(sel); err != nil {
			return nil, err
		}
		if err := fitPages(count, sel); err != nil {
			return nil, err
		}
	}
	set, err := api.PagesForSelection(count, parsed, all)
	if err != nil {
		return nil, argError(fmt.Sprintf("page selection %q is not valid: use 1-3,5, even, odd or l for the last page", sel))
	}
	var pages []int
	for n := 1; n <= count; n++ {
		if set[n] {
			pages = append(pages, n)
		}
	}
	return pages, nil
}

// PageInfo is one page as a reader sees it: its size in points, which is its
// crop box (or its media box where it has no crop box) times its user unit,
// after the page's rotation is applied.
type PageInfo struct {
	Number          int     `json:"number"`
	WidthPoints     float64 `json:"width_points"`
	HeightPoints    float64 `json:"height_points"`
	RotationDegrees int     `json:"rotation_degrees"`
}

// PageList is the pages of a PDF that a selection chose, and how many pages
// the whole PDF has.
type PageList struct {
	Count int
	Pages []PageInfo
}

// ListPages reads the size and rotation of the pages of inFile that sel
// chooses; an empty sel chooses all of them. A selection that matches
// nothing gives an empty list. Nothing is written.
func ListPages(ctx context.Context, inFile, sel string) (res PageList, err error) {
	defer recoverPDF(&err)
	c, err := readPDF(ctx, inFile)
	if err != nil {
		return PageList{}, err
	}
	chosen, err := selectPages(c.PageCount, sel, true)
	if err != nil {
		return PageList{}, err
	}
	pages, err := collectPages(ctx, c)
	if err != nil {
		return PageList{}, err
	}
	list := PageList{Count: c.PageCount, Pages: []PageInfo{}}
	for _, n := range chosen {
		p := pages[n-1]
		box, err := p.visibleBox(c)
		if err != nil {
			return PageList{}, fmt.Errorf("page %d: %w", n, err)
		}
		unit := p.userUnit(c)
		w, h := box.Width()*unit, box.Height()*unit
		rot := p.rotation(c)
		if rot%180 != 0 {
			w, h = h, w
		}
		list.Pages = append(list.Pages, PageInfo{Number: n, WidthPoints: round2(w), HeightPoints: round2(h), RotationDegrees: rot})
	}
	return list, nil
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// Move is what a move of pages does, or did.
type Move struct {
	Moved     []int // the pages that move, as numbered in the input, ascending
	Unchanged bool  // the pages are already in the new order
	Signed    bool  // the PDF is signed: a move makes its signatures invalid
	order     []int
}

// ErrSigned is the refusal to move the pages of a signed PDF (see MovePages).
var ErrSigned = errors.New("the PDF is signed, and moving its pages makes every signature in it invalid")

// Signed says whether inFile is signed or certified, as a move of its
// pages sees it (isSigned). Every command that writes a changed copy of a
// PDF asks it first: the copy's bytes are not the bytes a signature
// covers, so no signature holds in it.
func Signed(ctx context.Context, inFile string) (signed bool, err error) {
	defer recoverPDF(&err)
	c, err := readPDF(ctx, inFile)
	if err != nil {
		return false, err
	}
	return isSigned(c), nil
}

// isSigned says whether c holds a signature, or a certification that only
// holds while the file is unchanged: the signature flags of the form, a
// signed field, or a permissions entry in the catalogue.
func isSigned(c *model.Context) bool {
	_, certified := c.RootDict.Find("Perms")
	return c.SignatureExist || c.AppendOnly || hasSignedField(c) || certified
}

// hasSignedField says whether a signature field of c holds a signature.
// pdfcpu lists every signature field in c.Signatures, signed or not: a field
// that nobody has signed is a place to sign, and a move does not harm it.
// pdfcpu reads a field's type and value only where both sit on one level of
// the field tree, so the tree is also walked here (see signedField).
func hasSignedField(c *model.Context) bool {
	for _, increment := range c.Signatures {
		for _, field := range increment {
			if field.Signed {
				return true
			}
		}
	}
	o, ok := c.RootDict.Find("AcroForm")
	if !ok || o == nil {
		return false
	}
	form, err := c.DereferenceDict(o)
	if err != nil {
		return true
	}
	if form == nil {
		return false
	}
	fo, ok := form.Find("Fields")
	if !ok || fo == nil {
		return false
	}
	fields, err := c.DereferenceArray(fo)
	if err != nil {
		return true
	}
	seen := map[fieldVisit]bool{}
	for _, f := range fields {
		if signedField(c, f, nil, nil, 0, seen) {
			return true
		}
	}
	return false
}

// maxFieldDepth is the deepest field tree that signedField reads.
const maxFieldDepth = 32

// fieldVisit is a field object with what it inherits, as far as it matters
// to signedField: whether the inherited type is /Sig and whether an inherited
// value is set. A field met again with the same is read once.
type fieldVisit struct {
	obj      int
	sigType  bool
	valueSet bool
}

// signedField says whether the field o, or a field or widget under it, holds
// a signature: its field type is /Sig and its value is set, each taken from
// the nearest level of the tree that sets it (both are inherited, so the type
// may sit on a field and the value on its kid). ft and v are what o inherits.
// A field tree that is too deep or cannot be read counts as signed: the check
// does not pass what it could not read. A field met twice is read again when
// it inherits something else the second time, so the order of /Fields and a
// widget under two fields do not change the answer.
func signedField(c *model.Context, o types.Object, ft, v types.Object, depth int, seen map[fieldVisit]bool) bool {
	if depth > maxFieldDepth {
		return true
	}
	if ref, ok := o.(types.IndirectRef); ok {
		visit := fieldVisit{obj: ref.ObjectNumber.Value(), sigType: isSigType(c, ft), valueSet: valueSet(c, v)}
		if seen[visit] {
			return false
		}
		seen[visit] = true
	}
	d, err := c.DereferenceDict(o)
	if err != nil {
		return true
	}
	if d == nil {
		return false
	}
	if x, ok := d.Find("FT"); ok && x != nil {
		ft = x
	}
	if x, ok := d.Find("V"); ok {
		v = x
	}
	if isSigType(c, ft) && valueSet(c, v) {
		return true
	}
	ko, ok := d.Find("Kids")
	if !ok || ko == nil {
		return false
	}
	kids, err := c.DereferenceArray(ko)
	if err != nil {
		return true
	}
	for _, k := range kids {
		if signedField(c, k, ft, v, depth+1, seen) {
			return true
		}
	}
	return false
}

// valueSet says whether the field value v is set: present, not null, or
// unreadable (the check does not pass what it could not read).
func valueSet(c *model.Context, v types.Object) bool {
	if v == nil {
		return false
	}
	val, err := c.Dereference(v)
	return err != nil || val != nil
}

func isSigType(c *model.Context, o types.Object) bool {
	if o == nil {
		return false
	}
	o, err := c.Dereference(o)
	if err != nil {
		return false
	}
	n, ok := o.(types.Name)
	return ok && n == "Sig"
}

// PlanMove checks a move of the pages chosen by sel to just after page number
// after of the input (0 puts them first) and says what it would do. It reads
// inFile and writes nothing. The moved pages keep their own order. The moved
// pages are numbered as in the input, and so is after: it names the page they
// follow, which cannot be one of them.
func PlanMove(ctx context.Context, inFile, sel string, after int) (plan Move, err error) {
	defer recoverPDF(&err)
	c, err := readPDF(ctx, inFile)
	if err != nil {
		return Move{}, err
	}
	m, err := planMove(c, sel, after)
	if err != nil {
		return Move{}, err
	}
	if _, err := movablePages(ctx, c); err != nil {
		return Move{}, err
	}
	return m, nil
}

// movablePages is the pages of c, for a move. A page tree that lists one page
// object at two places is refused: a move gives each page the attributes of
// its place, and one object cannot hold the attributes of two places.
func movablePages(ctx context.Context, c *model.Context) ([]pageEntry, error) {
	pages, err := collectPages(ctx, c)
	if err != nil {
		return nil, err
	}
	at := make(map[int]int, len(pages))
	for i, p := range pages {
		n := p.ref.ObjectNumber.Value()
		if first, ok := at[n]; ok {
			return nil, fmt.Errorf("the page tree lists page object %d more than once (pages %d and %d)", n, first+1, i+1)
		}
		at[n] = i
	}
	return pages, nil
}

func planMove(c *model.Context, sel string, after int) (Move, error) {
	count := c.PageCount
	if sel == "" {
		return Move{}, argError("page selection is empty")
	}
	moved, err := selectPages(count, sel, false)
	if err != nil {
		return Move{}, err
	}
	if len(moved) == 0 {
		return Move{}, argError(fmt.Sprintf("no pages match %q: the PDF has %d pages", sel, count))
	}
	if after < 0 || after > count {
		return Move{}, argError(fmt.Sprintf("cannot move after page %d: the PDF has %d pages", after, count))
	}
	if slices.Contains(moved, after) {
		return Move{}, argError(fmt.Sprintf("cannot move after page %d: it is one of the pages being moved", after))
	}
	order := moveOrder(count, moved, after)
	return Move{Moved: moved, Unchanged: slices.IsSorted(order), Signed: isSigned(c), order: order}, nil
}

// MovePages checks the move as PlanMove does and writes inFile to outFile
// with the pages moved. It changes the order of the pages in the page tree of
// the document it read and writes that document, so everything that is not a
// page order stays as it was: the bookmarks and the links, which point at page
// objects, the page labels (which belong to positions, not pages), the page
// mode, the form and the document information.
//
// A signed PDF is refused with ErrSigned: after a move the bytes that each
// signature covers are not the bytes of the file, so every signature would
// read as broken.
func MovePages(ctx context.Context, inFile, outFile, sel string, after int) (Move, error) {
	return movePages(ctx, inFile, outFile, sel, after, false)
}

// MovePagesInvalidatingSignatures is MovePages for a person who has agreed
// that a move makes the signatures of a signed PDF invalid. They stay in the
// file, and a reader reports each as changed after it was signed.
func MovePagesInvalidatingSignatures(ctx context.Context, inFile, outFile, sel string, after int) (Move, error) {
	return movePages(ctx, inFile, outFile, sel, after, true)
}

func movePages(ctx context.Context, inFile, outFile, sel string, after int, allowSigned bool) (res Move, err error) {
	defer recoverPDF(&err)
	f, err := os.Open(inFile)
	if err != nil {
		return Move{}, err
	}
	defer f.Close()
	c, err := readPDFFrom(ctx, f)
	if err != nil {
		return Move{}, err
	}
	m, err := planMove(c, sel, after)
	if err != nil {
		return Move{}, err
	}
	pages, err := movablePages(ctx, c)
	if err != nil {
		return Move{}, err
	}
	if m.Signed && !allowSigned {
		return Move{}, ErrSigned
	}
	if err := reorderPages(c, pages, m.order); err != nil {
		return Move{}, err
	}
	if err := filex.Stage(outFile, func(tmp string) error { return writeContextFile(ctx, c, tmp) }); err != nil {
		return Move{}, err
	}
	return m, nil
}

// reorderPages puts the pages of c in the order given (page numbers of the
// input) under the page tree root, which becomes the only page tree node: the
// nodes in between are left out, so a page can move between them. A page that
// took a size, a rotation or resources from a node it leaves is given them.
// Which node that is comes from the walk of the tree, not from the page's
// /Parent, which is only a claim in the file and may name any node.
func reorderPages(c *model.Context, pages []pageEntry, order []int) error {
	rootRef, err := c.Pages()
	if err != nil {
		return err
	}
	root, err := c.DereferenceDict(*rootRef)
	if err != nil {
		return err
	}
	kids := make(types.Array, 0, len(order))
	for _, n := range order {
		p := pages[n-1]
		for _, a := range p.in.attributes() {
			if _, has := p.dict.Find(a.name); !has && *a.below && *a.val != nil {
				p.dict[a.name] = *a.val
			}
		}
		p.dict["Parent"] = *rootRef
		kids = append(kids, p.ref)
	}
	root["Kids"] = kids // pdfcpu writes /Count itself, and a move never changes it
	return nil
}

// moveOrder is the new order of the pages of a PDF of count pages: the pages
// that stay and are numbered up to after, then the moved pages (ascending),
// then the pages that stay after that. after is not one of moved.
func moveOrder(count int, moved []int, after int) []int {
	isMoved := make(map[int]bool, len(moved))
	for _, n := range moved {
		isMoved[n] = true
	}
	order := make([]int, 0, count)
	for n := 1; n <= after; n++ {
		if !isMoved[n] {
			order = append(order, n)
		}
	}
	order = append(order, moved...)
	for n := after + 1; n <= count; n++ {
		if !isMoved[n] {
			order = append(order, n)
		}
	}
	return order
}

// PageRuns writes a page order as pdfcpu page selections, joining each run of
// consecutive numbers: [4 5 1 2 3] is ["4-5" "1-3"].
func PageRuns(order []int) []string {
	var runs []string
	for i := 0; i < len(order); {
		j := i
		for j+1 < len(order) && order[j+1] == order[j]+1 {
			j++
		}
		if j == i {
			runs = append(runs, strconv.Itoa(order[i]))
		} else {
			runs = append(runs, strconv.Itoa(order[i])+"-"+strconv.Itoa(order[j]))
		}
		i = j + 1
	}
	return runs
}

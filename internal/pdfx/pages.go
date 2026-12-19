package pdfx

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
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
	return fmt.Sprintf("the PDF has %d pages and toolips reads up to %d", e.Pages, e.Limit)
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
	c, err := api.ReadAndValidate(ctx, f, conf())
	if err != nil {
		return nil, err
	}
	if c.PageCount > Limits.Pages {
		return nil, &PageLimitError{Pages: c.PageCount, Limit: Limits.Pages}
	}
	return c, nil
}

// selectPages resolves a page selection ("2-3", "even", "l", "1-,!2") against
// a PDF of count pages and returns the page numbers in ascending order. An
// empty selection means every page when all is set, and no page otherwise.
func selectPages(count int, sel string, all bool) ([]int, error) {
	bad := argError(fmt.Sprintf("page selection %q is not valid: use 1-3,5, even, odd or l for the last page", sel))
	parsed, err := api.ParsePageSelection(sel)
	if err != nil {
		return nil, bad
	}
	set, err := api.PagesForSelection(count, parsed, all)
	if err != nil {
		return nil, bad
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
func ListPages(ctx context.Context, inFile, sel string) (PageList, error) {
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
	order     []int
}

// PlanMove checks a move of the pages chosen by sel to just after page number
// after of the input (0 puts them first) and says what it would do. It reads
// inFile and writes nothing. The moved pages keep their own order. The moved
// pages are numbered as in the input, and so is after: it names the page they
// follow, which cannot be one of them.
func PlanMove(ctx context.Context, inFile, sel string, after int) (Move, error) {
	c, err := readPDF(ctx, inFile)
	if err != nil {
		return Move{}, err
	}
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
	return Move{Moved: moved, Unchanged: slices.IsSorted(order), order: order}, nil
}

// MovePages checks the move as PlanMove does and writes inFile to outFile
// with the pages moved.
func MovePages(ctx context.Context, inFile, outFile, sel string, after int) (Move, error) {
	m, err := PlanMove(ctx, inFile, sel, after)
	if err != nil {
		return Move{}, err
	}
	if err := ensureParent(outFile); err != nil {
		return Move{}, err
	}
	if err := api.CollectFile(ctx, inFile, outFile, PageRuns(m.order), conf()); err != nil {
		return Move{}, err
	}
	return m, nil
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

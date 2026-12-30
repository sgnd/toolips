package pdfx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// rawSpec describes a PDF built by hand, so a test knows every page: its
// media box (the width tells pages apart), its /Rotate, and what the page
// tree claims about itself.
type rawSpec struct {
	sizes      [][2]int       // media box of each page, in order
	rotate     map[int]int    // page number -> /Rotate on the page itself
	treeRotate *int           // /Rotate on the Pages node, inherited by the pages
	count      int            // /Count of the Pages node; 0 means len(sizes)
	pageExtra  map[int]string // page number -> more entries of that page's dict
	treeExtra  string         // more entries of the Pages node (an inherited /CropBox)
	catalog    string         // more entries of the catalog
	trailer    string         // more entries of the trailer (/Info n 0 R)
	extra      []string       // more objects, numbered from len(sizes)+3
}

func rawPDF(t testing.TB, s rawSpec) string {
	t.Helper()
	n := len(s.sizes)
	count := s.count
	if count == 0 {
		count = n
	}
	kids := make([]string, n)
	for i := range kids {
		kids[i] = fmt.Sprintf("%d 0 R", i+3)
	}
	tree := fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d %s", strings.Join(kids, " "), count, s.treeExtra)
	if s.treeRotate != nil {
		tree += fmt.Sprintf(" /Rotate %d", *s.treeRotate)
	}
	objs := []string{"<< /Type /Catalog /Pages 2 0 R " + s.catalog + " >>", tree + " >>"}
	for i, sz := range s.sizes {
		page := fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] %s", sz[0], sz[1], s.pageExtra[i+1])
		if r, ok := s.rotate[i+1]; ok {
			page += fmt.Sprintf(" /Rotate %d", r)
		}
		objs = append(objs, page+" >>")
	}
	return assemble(t, append(objs, s.extra...), s.trailer)
}

// assemble writes numbered objects (the first is object 1, the catalog) as a
// PDF with a classic cross-reference table.
func assemble(t testing.TB, objs []string, trailerExtra string) string {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	var offs []int
	for i, o := range objs {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R %s >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, trailerExtra, x)
	p := filepath.Join(t.TempDir(), "raw.pdf")
	if err := os.WriteFile(p, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// five is a PDF of five pages whose widths 101 to 105 name them.
func five(t testing.TB) string {
	return rawPDF(t, rawSpec{sizes: [][2]int{{101, 50}, {102, 50}, {103, 50}, {104, 50}, {105, 50}}})
}

func widths(t *testing.T, path string) []int {
	t.Helper()
	l, err := ListPages(context.Background(), path, "")
	if err != nil {
		t.Fatal(err)
	}
	var w []int
	for _, p := range l.Pages {
		w = append(w, int(p.WidthPoints))
	}
	return w
}

func TestMoveOrder(t *testing.T) {
	cases := []struct {
		name  string
		count int
		moved []int
		after int
		want  []int
	}{
		{"last two to the front", 5, []int{4, 5}, 0, []int{4, 5, 1, 2, 3}},
		{"one page later", 5, []int{2}, 4, []int{1, 3, 4, 2, 5}},
		{"first page to the end", 5, []int{1}, 5, []int{2, 3, 4, 5, 1}},
		{"two apart pages to the front keep their order", 5, []int{2, 4}, 0, []int{2, 4, 1, 3, 5}},
		{"moving to where it already is", 5, []int{2, 3}, 1, []int{1, 2, 3, 4, 5}},
		{"a block forward", 6, []int{1, 2}, 4, []int{3, 4, 1, 2, 5, 6}},
		{"pages on both sides of the target", 6, []int{1, 6}, 3, []int{2, 3, 1, 6, 4, 5}},
	}
	for _, c := range cases {
		if got := moveOrder(c.count, c.moved, c.after); !slices.Equal(got, c.want) {
			t.Errorf("%s: moveOrder(%d, %v, %d) = %v, want %v", c.name, c.count, c.moved, c.after, got, c.want)
		}
	}
}

func TestPageRuns(t *testing.T) {
	cases := []struct {
		order []int
		want  []string
	}{
		{[]int{4, 5, 1, 2, 3}, []string{"4-5", "1-3"}},
		{[]int{1, 3, 4, 2, 5}, []string{"1", "3-4", "2", "5"}},
		{[]int{7}, []string{"7"}},
		{[]int{1, 2, 3}, []string{"1-3"}},
		{nil, nil},
	}
	for _, c := range cases {
		if got := PageRuns(c.order); !slices.Equal(got, c.want) {
			t.Errorf("PageRuns(%v) = %v, want %v", c.order, got, c.want)
		}
	}
}

func TestListPagesSizesAndRotation(t *testing.T) {
	r180 := 180
	p := rawPDF(t, rawSpec{
		sizes:      [][2]int{{100, 200}, {300, 400}, {500, 600}},
		rotate:     map[int]int{2: 90, 3: -90},
		treeRotate: &r180,
	})
	l, err := ListPages(context.Background(), p, "")
	if err != nil {
		t.Fatal(err)
	}
	if l.Count != 3 || len(l.Pages) != 3 {
		t.Fatalf("count %d, pages %d, want 3 and 3", l.Count, len(l.Pages))
	}
	// Page 1 inherits 180 from the page tree. Page 2 turns a quarter, so its
	// width and height swap. Page 3 is -90, which reads as 270.
	want := []PageInfo{
		{Number: 1, WidthPoints: 100, HeightPoints: 200, RotationDegrees: 180},
		{Number: 2, WidthPoints: 400, HeightPoints: 300, RotationDegrees: 90},
		{Number: 3, WidthPoints: 600, HeightPoints: 500, RotationDegrees: 270},
	}
	if !slices.Equal(l.Pages, want) {
		t.Errorf("pages = %+v\nwant   %+v", l.Pages, want)
	}
}

// listedSizes is the width and height ListPages gives each page of a PDF.
func listedSizes(t *testing.T, path string) [][2]float64 {
	t.Helper()
	l, err := ListPages(context.Background(), path, "")
	if err != nil {
		t.Fatal(err)
	}
	var got [][2]float64
	for _, p := range l.Pages {
		got = append(got, [2]float64{p.WidthPoints, p.HeightPoints})
	}
	return got
}

// A viewer shows the crop box, not the media box. The crop box may be the
// page's own, inherited from the page tree, offset from the origin, or larger
// than the media box (the viewer then shows the media box).
func TestListPagesUsesTheCropBox(t *testing.T) {
	p := rawPDF(t, rawSpec{
		sizes: [][2]int{{102, 50}, {103, 50}, {104, 50}, {105, 50}, {106, 50}, {106, 50}, {106, 50}, {106, 50}},
		pageExtra: map[int]string{
			1: "/CropBox [0 0 40 30]",
			3: "/CropBox [10 10 50 40]",
			4: "/CropBox [0 0 500 500]",
			5: "/CropBox [-20 -20 40 30]",   // starts outside the media box: only [0 0 40 30] is shown
			6: "/CropBox [300 300 400 400]", // none of it on the media box: the media box is shown
			7: "/CropBox [300 0 400 30]",    // not across
			8: "/CropBox [0 300 100 400]",   // not up
		},
		treeExtra: "/CropBox [0 0 60 20]", // page 2 has none of its own
	})
	got := listedSizes(t, p)
	want := [][2]float64{{40, 30}, {60, 20}, {40, 30}, {105, 50}, {40, 30}, {106, 50}, {106, 50}, {106, 50}}
	if !slices.Equal(got, want) {
		t.Errorf("sizes %v, want %v (crop box of the page, inherited, offset, and larger than the media box)", got, want)
	}
}

// A box may name any two opposite corners.
func TestListPagesBoxesMayStartAtAnyCorner(t *testing.T) {
	p := rawPDF(t, rawSpec{
		sizes:     [][2]int{{102, 50}, {103, 50}},
		pageExtra: map[int]string{1: "/CropBox [40 30 0 0]", 2: "/CropBox [10 40 50 10]"},
	})
	got := listedSizes(t, p)
	want := [][2]float64{{40, 30}, {40, 30}}
	if !slices.Equal(got, want) {
		t.Errorf("sizes %v, want %v", got, want)
	}
	q := assemble(t, []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [200 100 0 0] >>",
	}, "")
	if got, want := listedSizes(t, q), [][2]float64{{200, 100}}; !slices.Equal(got, want) {
		t.Errorf("a media box from the top right corner: sizes %v, want %v", got, want)
	}
}

func TestListPagesCropBoxTurnsWithTheRotation(t *testing.T) {
	p := rawPDF(t, rawSpec{
		sizes:     [][2]int{{102, 50}},
		rotate:    map[int]int{1: 90},
		pageExtra: map[int]string{1: "/CropBox [0 0 40 30]"},
	})
	if got, want := listedSizes(t, p), [][2]float64{{30, 40}}; !slices.Equal(got, want) {
		t.Errorf("sizes %v, want %v", got, want)
	}
}

// A page that sets no box takes the box of its page tree node. A page before
// it that sets its own must not hand that box on.
func TestListPagesBoxesAreNotHandedToTheNextPage(t *testing.T) {
	p := assemble(t, []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /MediaBox [0 0 100 80] /CropBox [0 0 90 70] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /CropBox [0 0 150 150] >>",
		"<< /Type /Page /Parent 2 0 R >>",
	}, "")
	got := listedSizes(t, p)
	want := [][2]float64{{150, 150}, {90, 70}}
	if !slices.Equal(got, want) {
		t.Errorf("sizes %v, want %v", got, want)
	}
}

// A page's own media box does not drop the crop box its page tree node
// gives it: the two are inherited one by one.
func TestListPagesOwnMediaBoxKeepsAnInheritedCropBox(t *testing.T) {
	p := assemble(t, []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 /CropBox [0 0 60 20] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] >>",
	}, "")
	if got, want := listedSizes(t, p), [][2]float64{{60, 20}}; !slices.Equal(got, want) {
		t.Errorf("sizes %v, want %v", got, want)
	}
}

// UserUnit says how big one unit of the page is, in points: 2 means a page of
// 101 units is 202 points wide.
func TestListPagesMultipliesByTheUserUnit(t *testing.T) {
	p := rawPDF(t, rawSpec{
		sizes:     [][2]int{{101, 50}, {101, 50}},
		pageExtra: map[int]string{1: "/UserUnit 2", 2: "/UserUnit 0.5 /CropBox [0 0 40 30]"},
	})
	got := listedSizes(t, p)
	want := [][2]float64{{202, 100}, {20, 15}}
	if !slices.Equal(got, want) {
		t.Errorf("sizes %v, want %v", got, want)
	}
}

func TestListPagesSelection(t *testing.T) {
	cases := []struct {
		sel  string
		want []int // page numbers
	}{
		{"", []int{1, 2, 3, 4, 5}},
		{"2-3", []int{2, 3}},
		{"even", []int{2, 4}},
		{"odd", []int{1, 3, 5}},
		{"l", []int{5}},
		{"4-", []int{4, 5}},
		{"1-,!2", []int{1, 3, 4, 5}},
		{"!1-5", nil}, // real pages that leave none: an empty list, not an error
	}
	for _, c := range cases {
		l, err := ListPages(context.Background(), five(t), c.sel)
		if err != nil {
			t.Fatalf("%q: %v", c.sel, err)
		}
		if l.Count != 5 {
			t.Errorf("%q: count %d, want the whole PDF's 5", c.sel, l.Count)
		}
		var got []int
		for _, p := range l.Pages {
			got = append(got, p.Number)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: pages %v, want %v", c.sel, got, c.want)
		}
	}
}

func TestListPagesSyntaxError(t *testing.T) {
	_, err := ListPages(context.Background(), five(t), "two")
	if !errors.Is(err, ErrPageArg) {
		t.Fatalf("got %v, want ErrPageArg", err)
	}
}

func TestMovePagesOrder(t *testing.T) {
	cases := []struct {
		sel   string
		after int
		want  []int // widths after the move
	}{
		{"4-5", 0, []int{104, 105, 101, 102, 103}},
		{"2", 4, []int{101, 103, 104, 102, 105}},
		{"1", 5, []int{102, 103, 104, 105, 101}},
		{"4,2", 0, []int{102, 104, 101, 103, 105}}, // the moved pages keep their own order
		{"even", 5, []int{101, 103, 105, 102, 104}},
		{"l", 0, []int{105, 101, 102, 103, 104}},
	}
	for _, c := range cases {
		src := five(t)
		dst := filepath.Join(t.TempDir(), "out.pdf")
		if _, err := MovePages(context.Background(), src, dst, c.sel, c.after); err != nil {
			t.Fatalf("%q after %d: %v", c.sel, c.after, err)
		}
		if got := widths(t, dst); !slices.Equal(got, c.want) {
			t.Errorf("move %q after %d: widths %v, want %v", c.sel, c.after, got, c.want)
		}
		order := make([]int, len(c.want))
		for i, w := range c.want {
			order[i] = w - 100 // the width 101 to 105 names the page
		}
		sameInNewOrder(t, src, dst, order)
	}
}

func TestMovePagesReportsWhatMoved(t *testing.T) {
	src := five(t)
	dst := filepath.Join(t.TempDir(), "out.pdf")
	m, err := MovePages(context.Background(), src, dst, "4,2", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Moved, []int{2, 4}) || m.Unchanged {
		t.Errorf("got %+v, want moved [2 4] and a changed order", m)
	}
	sameInNewOrder(t, src, dst, []int{2, 4, 1, 3, 5})
	same := filepath.Join(t.TempDir(), "same.pdf")
	m, err = MovePages(context.Background(), src, same, "2-3", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Unchanged {
		t.Errorf("moving pages 2-3 after page 1 changes nothing, but Unchanged is false")
	}
	sameInNewOrder(t, src, same, []int{1, 2, 3, 4, 5})
}

func TestMovePagesRefusesWhatCannotBeMeant(t *testing.T) {
	cases := []struct {
		name  string
		sel   string
		after int
		want  string // part of the message
	}{
		{"a page past the end", "9", 0, `names page 9, and the PDF has 5 pages`},
		{"nothing matches", "!1-5", 0, `no pages match "!1-5"`},
		{"an empty selection", "", 0, "page selection is empty"},
		{"a syntax error", "x", 0, `"x"`},
		{"after the last page", "1", 6, "after page 6"},
		{"before the first page", "1", -1, "after page -1"},
		{"into the pages being moved", "2-3", 3, "one of the pages being moved"},
	}
	for _, c := range cases {
		src := five(t)
		dst := filepath.Join(t.TempDir(), "out.pdf")
		_, err := MovePages(context.Background(), src, dst, c.sel, c.after)
		if !errors.Is(err, ErrPageArg) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want ErrPageArg containing %q", c.name, err, c.want)
		}
		if _, statErr := os.Stat(dst); statErr == nil {
			t.Errorf("%s: wrote %s although the arguments were refused", c.name, dst)
		}
	}
}

func TestMovePagesNeverTouchesTheInput(t *testing.T) {
	src := five(t)
	before, _ := os.ReadFile(src)
	dst := filepath.Join(t.TempDir(), "sub", "dir", "out.pdf") // the folder does not exist yet
	if _, err := MovePages(context.Background(), src, dst, "1", 5); err != nil {
		t.Fatal(err)
	}
	sameInNewOrder(t, src, dst, []int{2, 3, 4, 5, 1})
	if after, _ := os.ReadFile(src); !bytes.Equal(before, after) {
		t.Error("the input file changed")
	}
	if _, err := os.Stat(dst); err != nil {
		t.Errorf("no output: %v", err)
	}
}

func TestListPagesStopsAtTheInputLimit(t *testing.T) {
	old := Limits
	Limits.InputBytes = 100
	defer func() { Limits = old }()
	if _, err := ListPages(context.Background(), five(t), ""); !IsTooLarge(err) {
		t.Errorf("got %v, want the input size limit error", err)
	}
	if _, err := MovePages(context.Background(), five(t), filepath.Join(t.TempDir(), "o.pdf"), "1", 0); !IsTooLarge(err) {
		t.Errorf("move: got %v, want the input size limit error", err)
	}
}

func TestListPagesHonoursCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ListPages(ctx, five(t), ""); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want context.Canceled", err)
	}
}

// A PDF can claim any page count (/Count). pdfcpu recounts, and the claim
// must not decide how much memory toolips asks for: a one-page file that says
// it has two billion pages is read as what it is, in little time and memory.
func TestHostilePageCountCostsNothing(t *testing.T) {
	p := rawPDF(t, rawSpec{sizes: [][2]int{{100, 100}}, count: 2_000_000_000})
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	withinTime(t, func() {
		l, err := ListPages(context.Background(), p, "")
		if err == nil && len(l.Pages) != 1 {
			t.Errorf("a one-page file listed %d pages", len(l.Pages))
		}
		_, _ = MovePages(context.Background(), p, filepath.Join(t.TempDir(), "o.pdf"), "1", 0)
	})
	runtime.ReadMemStats(&after)
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 256<<20 {
		t.Errorf("the page count claim made toolips allocate %d MiB", grew>>20)
	}
}

// The limit is the most pages that are read: a PDF of exactly that many is
// read, and one more is refused.
func TestPageCountLimitIsInclusive(t *testing.T) {
	old := Limits
	defer func() { Limits = old }()
	Limits.Pages = 5
	if l, err := ListPages(context.Background(), five(t), ""); err != nil || len(l.Pages) != 5 {
		t.Errorf("list at the limit: %d pages, %v; want 5 and no error", len(l.Pages), err)
	}
	atLimit, o := five(t), filepath.Join(t.TempDir(), "o.pdf")
	if _, err := MovePages(context.Background(), atLimit, o, "1", 0); err != nil {
		t.Errorf("move at the limit: %v", err)
	} else {
		sameInNewOrder(t, atLimit, o, []int{1, 2, 3, 4, 5})
	}
	six := rawPDF(t, rawSpec{sizes: [][2]int{{101, 50}, {102, 50}, {103, 50}, {104, 50}, {105, 50}, {106, 50}}})
	var pl *PageLimitError
	if _, err := ListPages(context.Background(), six, ""); !errors.As(err, &pl) || pl.Pages != 6 || pl.Limit != 5 {
		t.Errorf("list one over the limit: got %v, want a PageLimitError for 6 pages and a limit of 5", err)
	}
	if _, err := MovePages(context.Background(), six, filepath.Join(t.TempDir(), "o.pdf"), "1", 0); !errors.As(err, &pl) {
		t.Errorf("move one over the limit: got %v, want a PageLimitError", err)
	}
	for name, run := range map[string]func(in, out string) error{
		"extract": func(in, out string) error { return KeepPages(context.Background(), in, out, "2") },
		"delete":  func(in, out string) error { return RemovePages(context.Background(), in, out, "2") },
	} {
		if err := run(five(t), filepath.Join(t.TempDir(), "o.pdf")); err != nil {
			t.Errorf("%s at the limit: %v", name, err)
		}
		if err := run(six, filepath.Join(t.TempDir(), "o.pdf")); !errors.As(err, &pl) || pl.Pages != 6 || pl.Limit != 5 {
			t.Errorf("%s one over the limit: got %v, want a PageLimitError for 6 pages and a limit of 5", name, err)
		}
	}
}

// The pages the walk finds are the pages pdfcpu counted. A walk that finds
// another number stops, so a page number never names the wrong page.
func TestCollectPagesStopsWhenTheCountIsNotTheTree(t *testing.T) {
	c, err := readPDF(context.Background(), five(t))
	if err != nil {
		t.Fatal(err)
	}
	if pages, err := collectPages(context.Background(), c); err != nil || len(pages) != 5 {
		t.Fatalf("an honest count: %d pages, %v", len(pages), err)
	}
	for _, count := range []int{4, 6} {
		c.PageCount = count
		if _, err := collectPages(context.Background(), c); err == nil {
			t.Errorf("a count of %d for a tree of 5 pages was accepted", count)
		}
	}
}

func TestPageCountIsCapped(t *testing.T) {
	old := Limits
	Limits.Pages = 4
	defer func() { Limits = old }()
	if _, err := ListPages(context.Background(), five(t), ""); !IsTooLarge(err) {
		t.Errorf("list: got %v, want the page limit error", err)
	}
	if _, err := MovePages(context.Background(), five(t), filepath.Join(t.TempDir(), "o.pdf"), "1", 0); !IsTooLarge(err) {
		t.Errorf("move: got %v, want the page limit error", err)
	}
}

// FuzzListPages and FuzzMovePages feed arbitrary bytes and arbitrary page
// selections to the readers. Run them with a time limit, as docs/security
// records.
func FuzzListPages(f *testing.F) {
	for _, n := range []int{0, 100} {
		if b, err := os.ReadFile(bombPDF(f, n)); err == nil {
			f.Add(b, "")
		}
	}
	if b, err := os.ReadFile(five(f)); err == nil {
		f.Add(b, "2-3")
		f.Add(b, "even")
	}
	f.Add([]byte("%PDF-1.7\n%%EOF\n"), "1")
	f.Add(rootIsAPageBytes, "1")
	f.Fuzz(func(t *testing.T, data []byte, sel string) {
		p := filepath.Join(t.TempDir(), "f.pdf")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		withinTime(t, func() {
			// a panic that recoverPDF turned into an error is a finding: the
			// fuzzer would not see it otherwise
			if _, err := ListPages(context.Background(), p, sel); errors.Is(err, ErrStructure) {
				t.Errorf("a panic while listing %q: %v", sel, err)
			}
		})
	})
}

func FuzzMovePagesArguments(f *testing.F) {
	src, err := os.ReadFile(five(f))
	if err != nil {
		f.Fatal(err)
	}
	for _, s := range []string{"1", "2-3", "even", "l", "1-,!2", "x", "", "99999999999999999999-", "l-3-"} {
		f.Add(s, 0)
		f.Add(s, 5)
	}
	f.Fuzz(func(t *testing.T, sel string, after int) {
		d := t.TempDir()
		p := filepath.Join(d, "in.pdf")
		if err := os.WriteFile(p, src, 0o600); err != nil {
			t.Fatal(err)
		}
		withinTime(t, func() {
			m, err := MovePages(context.Background(), p, filepath.Join(d, "out.pdf"), sel, after)
			if err != nil {
				return
			}
			// A move that worked keeps every page exactly once.
			l, lerr := ListPages(context.Background(), filepath.Join(d, "out.pdf"), "")
			if lerr != nil || l.Count != 5 {
				t.Errorf("move %q after %d gave %v, %v", sel, after, l, lerr)
			}
			if len(m.Moved) == 0 {
				t.Errorf("move %q after %d moved nothing and did not fail", sel, after)
			}
			sameInNewOrder(t, p, filepath.Join(d, "out.pdf"), moveOrder(5, m.Moved, after))
		})
	})
}

// FuzzMovePagesBytes feeds arbitrary PDF bytes to a move and then lists the
// output: a PDF that lists must still list, page for page, after any move
// that worked. Its seeds are the page trees that name a wrong parent.
func FuzzMovePagesBytes(f *testing.F) {
	for _, w := range wrongParentPDFs {
		if b, err := os.ReadFile(assemble(f, w.objs, "")); err == nil {
			f.Add(b, "2", 0)
			f.Add(b, "1", 2)
		}
	}
	for _, p := range []string{five(f), richPDF(f)} {
		if b, err := os.ReadFile(p); err == nil {
			f.Add(b, "4", 0)
			f.Add(b, "1-2", 5)
		}
	}
	f.Add([]byte("%PDF-1.7\n%%EOF\n"), "1", 0)
	f.Add(rootIsAPageBytes, "1", 0)
	f.Fuzz(func(t *testing.T, data []byte, sel string, after int) {
		d := t.TempDir()
		in, outFile := filepath.Join(d, "in.pdf"), filepath.Join(d, "out.pdf")
		if err := os.WriteFile(in, data, 0o600); err != nil {
			t.Fatal(err)
		}
		withinTime(t, func() { checkMoveBytes(t, MovePages, in, outFile, sel, after) })
	})
}

// checkMoveBytes is the body of FuzzMovePagesBytes: a move of in either
// fails, without a panic that recoverPDF turned into an error (the fuzzer
// would not see that panic otherwise), or keeps every page that listed.
func checkMoveBytes(t testing.TB, move func(context.Context, string, string, string, int) (Move, error), in, outFile, sel string, after int) {
	t.Helper()
	before, lerr := ListPages(context.Background(), in, "")
	m, err := move(context.Background(), in, outFile, sel, after)
	if errors.Is(err, ErrStructure) {
		t.Errorf("move %q after %d: a panic was recovered: %v", sel, after, err)
		return
	}
	if err != nil || lerr != nil {
		return
	}
	sameInNewOrder(t, in, outFile, moveOrder(before.Count, m.Moved, after))
}

// fitPages is the one range check of a page selection: every page an item
// names must be a page of the PDF.
func TestFitPages(t *testing.T) {
	cases := []struct {
		sel string
		ok  bool
	}{
		{"1-5", true}, {"l", true}, {"l-4", true}, {"2-", true}, {"-5", true}, {"even,odd", true}, {"!2,n3", true}, {"2-l-1", true},
		{"6", false}, {"1-6", false}, {"-6", false}, {"6-", false}, {"l-5", false}, {"0", false}, {"!9", false}, {"1,99999999999999999999", false},
	}
	for _, c := range cases {
		err := fitPages(5, c.sel)
		if c.ok != (err == nil) || err != nil && !errors.Is(err, ErrPageArg) {
			t.Errorf("%q: got %v, want ok %t", c.sel, err, c.ok)
		}
	}
}

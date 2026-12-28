package pdfx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// A document with the parts that a move must not lose: a bookmark that points
// at page 4, page labels, a page mode, a title and an author, a link on page 2
// that points at page 5 and a text field on page 3. Pages 1 to 5 are 101 to
// 105 points wide. Objects 3 to 7 are the pages.
func richPDF(t testing.TB) string {
	return rawPDF(t, rawSpec{
		sizes: [][2]int{{101, 50}, {102, 50}, {103, 50}, {104, 50}, {105, 50}},
		catalog: "/PageMode /UseOutlines /Outlines 8 0 R " +
			"/PageLabels << /Nums [0 << /S /r >> 2 << /S /D /St 7 >>] >> " +
			"/AcroForm << /Fields [12 0 R] /DA (/Helv 0 Tf 0 g) /DR << /Font << /Helv 13 0 R >> >> >>",
		pageExtra: map[int]string{2: "/Annots [11 0 R]", 3: "/Annots [12 0 R]"},
		trailer:   "/Info 10 0 R",
		extra: []string{
			"<< /Type /Outlines /First 9 0 R /Last 9 0 R /Count 1 >>",
			"<< /Title (Chapter four) /Parent 8 0 R /Dest [6 0 R /Fit] >>",
			"<< /Title (The title) /Author (The author) >>",
			"<< /Type /Annot /Subtype /Link /Rect [0 0 10 10] /Border [0 0 0] /Dest [7 0 R /Fit] >>",
			"<< /Type /Annot /Subtype /Widget /FT /Tx /T (name) /V (Ann) /Rect [0 0 50 10] /P 5 0 R /DA (/Helv 0 Tf 0 g) >>",
			"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		},
	})
}

// openOutput reads a PDF that a move wrote, the way every command reads one.
func openOutput(t *testing.T, path string) *model.Context {
	t.Helper()
	c, err := readPDF(context.Background(), path)
	if err != nil {
		t.Fatalf("the output does not read back: %v", err)
	}
	return c
}

// sameInNewOrder checks a move the way a reader would: the output lists, and
// it lists with the size and the rotation of the input's pages, in the new
// order. order holds the page numbers of the input, in the order they have
// after the move.
func sameInNewOrder(t testing.TB, src, dst string, order []int) {
	t.Helper()
	in, err := ListPages(context.Background(), src, "")
	if err != nil {
		t.Errorf("the input does not list: %v", err)
		return
	}
	got, err := ListPages(context.Background(), dst, "")
	if err != nil {
		t.Errorf("the output does not list: %v", err)
		return
	}
	if len(got.Pages) != len(order) || got.Count != in.Count {
		t.Errorf("the output has %d pages (counts %d), want %d", len(got.Pages), got.Count, len(order))
		return
	}
	for i, n := range order {
		want := in.Pages[n-1]
		want.Number = i + 1
		if got.Pages[i] != want {
			t.Errorf("output page %d is %+v, want %+v (page %d of the input)", i+1, got.Pages[i], want, n)
		}
	}
}

// widthOfPage is how wide the page with this object is, so that a reference
// in the output can be followed to the page it names.
func widthOfPage(t *testing.T, c *model.Context, ref types.Object) int {
	t.Helper()
	pages, err := collectPages(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	r, ok := ref.(types.IndirectRef)
	if !ok {
		t.Fatalf("%v is not a reference", ref)
	}
	for _, p := range pages {
		if p.ref.ObjectNumber == r.ObjectNumber {
			box, err := p.visibleBox(c)
			if err != nil {
				t.Fatal(err)
			}
			return int(box.Width())
		}
	}
	t.Fatalf("%v is not a page", ref)
	return 0
}

func TestMovePagesKeepsTheRestOfTheDocument(t *testing.T) {
	src := richPDF(t)
	dst := filepath.Join(t.TempDir(), "out.pdf")
	// Page 4 (104) goes to the front.
	if _, err := MovePages(context.Background(), src, dst, "4", 0); err != nil {
		t.Fatal(err)
	}
	if got, want := widths(t, dst), []int{104, 101, 102, 103, 105}; !slices.Equal(got, want) {
		t.Fatalf("widths %v, want %v", got, want)
	}
	sameInNewOrder(t, src, dst, []int{4, 1, 2, 3, 5})
	c := openOutput(t, dst)

	t.Run("bookmarks follow their page", func(t *testing.T) {
		bms, err := pdfcpu.Bookmarks(context.Background(), c)
		if err != nil || len(bms) != 1 {
			t.Fatalf("bookmarks %v, %v; want one", bms, err)
		}
		if bms[0].Title != "Chapter four" || bms[0].PageFrom != 1 {
			t.Errorf("bookmark %q points at page %d, want %q at page 1 (where page 4 went)", bms[0].Title, bms[0].PageFrom, "Chapter four")
		}
	})

	t.Run("page mode and page labels stay", func(t *testing.T) {
		if m, _ := c.RootDict.Find("PageMode"); m != types.Name("UseOutlines") {
			t.Errorf("PageMode = %v, want /UseOutlines", m)
		}
		// Labels belong to positions: the first two pages are roman, the rest
		// decimal from 7, whichever pages are there.
		labels, err := c.DereferenceDict(c.RootDict["PageLabels"])
		if err != nil || labels == nil {
			t.Fatalf("PageLabels = %v, %v", labels, err)
		}
		nums, err := c.DereferenceArray(labels["Nums"])
		if err != nil || len(nums) != 4 {
			t.Fatalf("Nums = %v, %v; want two ranges", nums, err)
		}
		if first, _ := nums[0].(types.Integer); first != 0 {
			t.Errorf("first range starts at %v, want 0", nums[0])
		}
		if second, _ := nums[2].(types.Integer); second != 2 {
			t.Errorf("second range starts at %v, want 2", nums[2])
		}
	})

	t.Run("title and author stay", func(t *testing.T) {
		if c.Info == nil {
			t.Fatal("no Info dictionary")
		}
		info, err := c.DereferenceDict(*c.Info)
		if err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]string{"Title": "The title", "Author": "The author"} {
			s, err := c.DereferenceStringOrHexLiteral(info[key], model.V10, nil)
			if err != nil || s != want {
				t.Errorf("%s = %q, %v; want %q", key, s, err, want)
			}
		}
	})

	t.Run("a link still points at its page", func(t *testing.T) {
		pages, err := collectPages(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		// Page 2 (102) is now page 3.
		annots, err := c.DereferenceArray(pages[2].dict["Annots"])
		if err != nil || len(annots) != 1 {
			t.Fatalf("Annots of the page that was 102 wide = %v, %v", annots, err)
		}
		link, err := c.DereferenceDict(annots[0])
		if err != nil {
			t.Fatal(err)
		}
		dest, err := c.DereferenceArray(link["Dest"])
		if err != nil || len(dest) == 0 {
			t.Fatalf("Dest = %v, %v", dest, err)
		}
		if got := widthOfPage(t, c, dest[0]); got != 105 {
			t.Errorf("the link points at the page that is %d wide, want 105", got)
		}
	})

	t.Run("the form keeps its field", func(t *testing.T) {
		form, err := c.DereferenceDict(c.RootDict["AcroForm"])
		if err != nil || form == nil {
			t.Fatalf("AcroForm = %v, %v", form, err)
		}
		if fields, err := c.DereferenceArray(form["Fields"]); err != nil || len(fields) != 1 {
			t.Errorf("Fields = %v, %v; want one", fields, err)
		}
	})
}

// Pages inside nested page tree nodes, with attributes that only the nodes
// set, keep their size and rotation when they move.
func TestMovePagesFromANestedPageTree(t *testing.T) {
	src := assemble(t, []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [8 0 R 5 0 R 9 0 R] /Count 5 >>",
		"<< /Type /Page /Parent 8 0 R /CropBox [0 0 11 10] >>", // 3: sized by node 8
		"<< /Type /Page /Parent 8 0 R /CropBox [0 0 12 10] >>", // 4
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 13 10] >>",
		"<< /Type /Page /Parent 9 0 R /MediaBox [0 0 14 10] >>", // 6: turned by node 9
		"<< /Type /Page /Parent 9 0 R /MediaBox [0 0 15 10] >>",
		"<< /Type /Pages /Parent 2 0 R /Kids [3 0 R 4 0 R] /Count 2 /MediaBox [0 0 150 60] /Resources << /ProcSet [/PDF] >> >>",
		"<< /Type /Pages /Parent 2 0 R /Kids [6 0 R 7 0 R] /Count 2 /Rotate 90 >>",
	}, "")
	want := func(order ...int) []PageInfo {
		all := map[int]PageInfo{
			1: {WidthPoints: 11, HeightPoints: 10},
			2: {WidthPoints: 12, HeightPoints: 10},
			3: {WidthPoints: 13, HeightPoints: 10},
			4: {WidthPoints: 10, HeightPoints: 14, RotationDegrees: 90},
			5: {WidthPoints: 10, HeightPoints: 15, RotationDegrees: 90},
		}
		var out []PageInfo
		for i, n := range order {
			p := all[n]
			p.Number = i + 1
			out = append(out, p)
		}
		return out
	}
	list := func(path string) []PageInfo {
		l, err := ListPages(context.Background(), path, "")
		if err != nil {
			t.Fatal(err)
		}
		return l.Pages
	}
	if got := list(src); !slices.Equal(got, want(1, 2, 3, 4, 5)) {
		t.Fatalf("the input lists as %+v", got)
	}
	cases := []struct {
		sel   string
		after int
		order []int
	}{
		{"4-5", 0, []int{4, 5, 1, 2, 3}}, // out of one node to the front
		{"1", 5, []int{2, 3, 4, 5, 1}},   // out of a node to the end
		{"3", 1, []int{1, 3, 2, 4, 5}},   // between the pages of one node
		{"2,5", 3, []int{1, 3, 2, 5, 4}}, // across nodes
	}
	for _, c := range cases {
		dst := filepath.Join(t.TempDir(), "out.pdf")
		if _, err := MovePages(context.Background(), src, dst, c.sel, c.after); err != nil {
			t.Fatalf("%q after %d: %v", c.sel, c.after, err)
		}
		if got := list(dst); !slices.Equal(got, want(c.order...)) {
			t.Errorf("move %q after %d: pages %+v, want order %v", c.sel, c.after, got, c.order)
		}
		sameInNewOrder(t, src, dst, c.order)
		// The pages that were in node 8 took its resources, and only they did:
		// a page that left the node carries them itself.
		out := openOutput(t, dst)
		outPages, err := collectPages(context.Background(), out)
		if err != nil {
			t.Fatal(err)
		}
		outRoot, _ := out.Pages()
		for i, orig := range c.order {
			if parent, _ := outPages[i].dict["Parent"].(types.IndirectRef); parent.ObjectNumber != outRoot.ObjectNumber {
				t.Errorf("move %q after %d: the page that was page %d has parent %v, want the page tree root %v", c.sel, c.after, orig, outPages[i].dict["Parent"], *outRoot)
			}
			_, own := outPages[i].dict.Find("Resources")
			if want := orig <= 2; own != want {
				t.Errorf("move %q after %d: the page that was page %d has its own Resources: %t, want %t", c.sel, c.after, orig, own, want)
			}
		}
		// The page tree is one node whose count is the number of pages.
		root, _ := out.Pages()
		d, err := out.DereferenceDict(*root)
		if err != nil {
			t.Fatal(err)
		}
		if n, _ := d["Count"].(types.Integer); n != 5 {
			t.Errorf("move %q after %d: the page tree says %v pages, want 5", c.sel, c.after, d["Count"])
		}
	}
}

// wrongParentPDFs are page trees in which a page names the wrong node as its
// /Parent. Each holds two pages that list differently.
var wrongParentPDFs = []struct {
	name string
	objs []string
}{
	{"a page of a node names the root", []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Pages /Parent 2 0 R /Kids [5 0 R] /Count 1 /MediaBox [0 0 111 222] /Rotate 90 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 50 60] >>",
		"<< /Type /Page /Parent 2 0 R >>", // the page of the node, which names the root
	}},
	{"a node sets only the crop box and the root sets the media box", []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /MediaBox [0 0 300 300] >>",
		"<< /Type /Pages /Parent 2 0 R /Kids [5 0 R] /Count 1 /CropBox [0 0 100 90] /Resources << /ProcSet [/PDF] >> >>",
		"<< /Type /Page /Parent 2 0 R >>",
		"<< /Type /Page /Parent 2 0 R >>", // the page of the node, which names the root
	}},
	{"a page of the root names the node", []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /Rotate 180 >>",
		"<< /Type /Pages /Parent 2 0 R /Kids [5 0 R] /Count 1 /MediaBox [0 0 111 222] /Rotate 90 >>",
		"<< /Type /Page /Parent 3 0 R /MediaBox [0 0 50 60] >>", // a page of the root, which names the node
		"<< /Type /Page /Parent 3 0 R >>",
	}},
}

// A page's /Parent is a claim in the file, and readers find pages by walking
// /Kids. A page that names the wrong node as its parent still sits where the
// walk finds it, and keeps the size and rotation of the node it really sits
// in, whichever node it names.
func TestMovePagesWithAWrongParent(t *testing.T) {
	moves := []struct {
		sel   string
		after int
		order []int
	}{
		{"2", 0, []int{2, 1}},
		{"1", 2, []int{2, 1}},
		{"1", 0, []int{1, 2}},
	}
	for _, f := range wrongParentPDFs {
		// The input is the claim of the test: it lists the way the tree says.
		src := assemble(t, f.objs, "")
		if _, err := ListPages(context.Background(), src, ""); err != nil {
			t.Fatalf("%s: the input does not list: %v", f.name, err)
		}
		for _, m := range moves {
			dst := filepath.Join(t.TempDir(), "out.pdf")
			if _, err := MovePages(context.Background(), src, dst, m.sel, m.after); err != nil {
				t.Fatalf("%s: move %q after %d: %v", f.name, m.sel, m.after, err)
			}
			t.Run(fmt.Sprintf("%s, move %s after %d", f.name, m.sel, m.after), func(t *testing.T) {
				sameInNewOrder(t, src, dst, m.order)
			})
		}
	}
}

// signedPDF is a five-page PDF that holds a signature in the form the
// variant names. Its signature dictionary covers a byte range, as a real one
// does, so after a move the range would cover the bytes of another file.
func signedPDF(t testing.TB, variant string) string {
	const (
		sigField = "<< /FT /Sig /T (Signature1) /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /V 9 0 R /P 3 0 R >>"
		sigDict  = "<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /adbe.pkcs7.detached /ByteRange [0 100 200 100] /Contents <00000000> /M (D:20260101000000Z) /Name (A person) >>"
	)
	s := rawSpec{sizes: [][2]int{{101, 50}, {102, 50}, {103, 50}, {104, 50}, {105, 50}}}
	switch variant {
	case "signed field and flags":
		s.catalog = "/AcroForm << /Fields [8 0 R] /SigFlags 3 >>"
		s.pageExtra = map[int]string{1: "/Annots [8 0 R]"}
		s.extra = []string{sigField, sigDict}
	case "signed field, no flags":
		s.catalog = "/AcroForm << /Fields [8 0 R] >>"
		s.pageExtra = map[int]string{1: "/Annots [8 0 R]"}
		s.extra = []string{sigField, sigDict}
	case "flags only", "append only":
		// The form says signatures exist, or that the file may only be
		// appended to, whatever its fields are.
		flags := map[string]int{"flags only": 1, "append only": 2}[variant]
		s.catalog = fmt.Sprintf("/AcroForm << /Fields [8 0 R] /DA (/Helv 0 Tf 0 g) /DR << /Font << /Helv 9 0 R >> >> /SigFlags %d >>", flags)
		s.pageExtra = map[int]string{1: "/Annots [8 0 R]"}
		s.extra = []string{
			"<< /Type /Annot /Subtype /Widget /FT /Tx /T (name) /V (Ann) /Rect [0 0 50 10] /P 3 0 R /DA (/Helv 0 Tf 0 g) >>",
			"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		}
	case "empty signature field", "empty signature field, null value":
		// A place where a person may sign, which nobody has signed: pdfcpu
		// lists it with the signatures, and nothing in the file is signed.
		value := ""
		if variant == "empty signature field, null value" {
			value = " /V null"
		}
		s.catalog = "/AcroForm << /Fields [8 0 R] >>"
		s.pageExtra = map[int]string{1: "/Annots [8 0 R]"}
		s.extra = []string{"<< /FT /Sig /T (Signature1) /Type /Annot /Subtype /Widget /Rect [0 0 0 0]" + value + " /P 3 0 R >>"}
	case "signature on a kid":
		// The field says it is a signature field; its kid, a widget, holds
		// the signature. The kid inherits the field type.
		s.catalog = "/AcroForm << /Fields [8 0 R] >>"
		s.pageExtra = map[int]string{1: "/Annots [9 0 R]"}
		s.extra = []string{
			"<< /FT /Sig /T (Signature1) /Kids [9 0 R] >>",
			"<< /Parent 8 0 R /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /V 10 0 R /P 3 0 R >>",
			sigDict,
		}
	case "signature on the parent, type on the kid":
		s.catalog = "/AcroForm << /Fields [8 0 R] >>"
		s.pageExtra = map[int]string{1: "/Annots [9 0 R]"}
		s.extra = []string{
			"<< /T (Signature1) /V 10 0 R /Kids [9 0 R] >>",
			"<< /Parent 8 0 R /FT /Sig /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /P 3 0 R >>",
			sigDict,
		}
	case "empty signature field with a kid":
		s.catalog = "/AcroForm << /Fields [8 0 R] >>"
		s.pageExtra = map[int]string{1: "/Annots [9 0 R]"}
		s.extra = []string{
			"<< /FT /Sig /T (Signature1) /Kids [9 0 R] >>",
			"<< /Parent 8 0 R /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /P 3 0 R >>",
		}
	case "permissions":
		s.catalog = "/Perms << /DocMDP 8 0 R >>"
		s.extra = []string{sigDict}
	case "usage rights":
		s.catalog = "/Perms << /UR3 8 0 R >>"
		s.extra = []string{sigDict}
	default:
		t.Fatalf("no such variant %q", variant)
	}
	return rawPDF(t, s)
}

var signedVariants = []string{"signed field and flags", "signed field, no flags", "signature on a kid", "signature on the parent, type on the kid", "flags only", "append only", "permissions", "usage rights"}

// emptyFieldVariants are PDFs with a signature field that holds no signature.
var emptyFieldVariants = []string{"empty signature field", "empty signature field, null value", "empty signature field with a kid"}

// A signature field that nobody has signed is a form to fill in, not a
// signature that a move makes invalid: the move is not stopped, and it does
// not say that signatures are no longer valid.
func TestMovePagesDoesNotStopAtAnEmptySignatureField(t *testing.T) {
	for _, v := range emptyFieldVariants {
		src := signedPDF(t, v)
		m, err := PlanMove(context.Background(), src, "5", 0)
		if err != nil || m.Signed {
			t.Errorf("%s: plan %+v, %v; want not Signed and no error", v, m, err)
		}
		dst := filepath.Join(t.TempDir(), "out.pdf")
		m, err = MovePages(context.Background(), src, dst, "5", 0)
		if err != nil || m.Signed {
			t.Errorf("%s: move %+v, %v; want it to go through, not Signed", v, m, err)
			continue
		}
		sameInNewOrder(t, src, dst, []int{5, 1, 2, 3, 4})
	}
}

func TestMovePagesRefusesASignedPDF(t *testing.T) {
	for _, v := range signedVariants {
		src := signedPDF(t, v)
		dst := filepath.Join(t.TempDir(), "out.pdf")
		_, err := MovePages(context.Background(), src, dst, "5", 0)
		if !errors.Is(err, ErrSigned) {
			t.Errorf("%s: got %v, want ErrSigned", v, err)
		}
		if _, statErr := os.Stat(dst); statErr == nil {
			t.Errorf("%s: wrote %s although the PDF is signed", v, dst)
		}
	}
}

func TestPlanMoveSaysWhenThePDFIsSigned(t *testing.T) {
	for _, v := range signedVariants {
		m, err := PlanMove(context.Background(), signedPDF(t, v), "5", 0)
		if err != nil || !m.Signed {
			t.Errorf("%s: got %+v, %v; want Signed and no error (a plan only looks)", v, m, err)
		}
	}
	m, err := PlanMove(context.Background(), richPDF(t), "5", 0)
	if err != nil || m.Signed {
		t.Errorf("an unsigned PDF with a form: got %+v, %v; want not Signed", m, err)
	}
}

// A person who agreed gets the move, and the signatures stay in the file for
// a reader to report as changed.
func TestMovePagesInvalidatingSignaturesWritesTheMove(t *testing.T) {
	for _, v := range signedVariants {
		src := signedPDF(t, v)
		dst := filepath.Join(t.TempDir(), "out.pdf")
		m, err := MovePagesInvalidatingSignatures(context.Background(), src, dst, "5", 0)
		if err != nil {
			t.Errorf("%s: %v", v, err)
			continue
		}
		sameInNewOrder(t, src, dst, []int{5, 1, 2, 3, 4})
		if !m.Signed {
			t.Errorf("%s: the move does not say the PDF was signed", v)
		}
		if got, want := widths(t, dst), []int{105, 101, 102, 103, 104}; !slices.Equal(got, want) {
			t.Errorf("%s: widths %v, want %v", v, got, want)
		}
		if !isSigned(openOutput(t, dst)) {
			t.Errorf("%s: the output is not read as signed: the signature was dropped without being said", v)
		}
	}
}

// A page tree that lists one page object under two nodes would give that
// page the size and resources of its first place at both places after a
// move. Such a tree is refused, by a plan and by a move, and nothing is
// written.
func TestMovePagesRefusesAPageListedTwice(t *testing.T) {
	src := assemble(t, []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [5 0 R 6 0 R] /Count 3 >>",
		"<< /Type /Page /Parent 5 0 R >>",
		"<< /Type /Page /Parent 6 0 R >>",
		"<< /Type /Pages /Parent 2 0 R /Kids [3 0 R] /Count 1 /MediaBox [0 0 101 50] >>",
		"<< /Type /Pages /Parent 2 0 R /Kids [3 0 R 4 0 R] /Count 2 /MediaBox [0 0 202 50] >>",
	}, "")
	if _, err := PlanMove(context.Background(), src, "3", 0); err == nil || !strings.Contains(err.Error(), "page object 3 more than once (pages 1 and 2)") {
		t.Errorf("plan: got %v, want the refusal of a page listed twice", err)
	}
	dst := filepath.Join(t.TempDir(), "out.pdf")
	if _, err := MovePages(context.Background(), src, dst, "3", 0); err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Errorf("move: got %v, want the refusal of a page listed twice", err)
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("the move wrote a file")
	}
}

// A move that panics while it writes leaves no output and no temporary file:
// the output appears only when the whole file is written.
func TestAPanicWhileWritingLeavesNoOutput(t *testing.T) {
	old := writeContextFile
	defer func() { writeContextFile = old }()
	writeContextFile = func(_ context.Context, _ *model.Context, path string) error {
		if err := os.WriteFile(path, []byte("%PDF-1.7\nhalf"), 0o600); err != nil {
			return err
		}
		panic("the writer broke")
	}
	dir := t.TempDir()
	dst := filepath.Join(dir, "out.pdf")
	for name, run := range map[string]func() error{
		"move":    func() error { _, err := MovePages(context.Background(), five(t), dst, "5", 0); return err },
		"extract": func() error { return KeepPages(context.Background(), five(t), dst, "2") },
		"delete":  func() error { return RemovePages(context.Background(), five(t), dst, "2") },
	} {
		if err := run(); !errors.Is(err, ErrStructure) {
			t.Errorf("%s: got %v, want ErrStructure", name, err)
		}
		if ents, _ := os.ReadDir(dir); len(ents) != 0 {
			t.Errorf("%s: left %v in the output folder", name, ents)
		}
	}
}

// signedFieldsIn reads the PDF in which the widget 9, a kid of the signature
// field 8, holds the signature, and lists the fields of its form as fields
// gives them.
func signedFieldsIn(t *testing.T, fields func(c *model.Context) types.Array) *model.Context {
	t.Helper()
	c, err := readPDF(context.Background(), signedPDF(t, "signature on a kid"))
	if err != nil {
		t.Fatal(err)
	}
	form, err := c.DereferenceDict(c.RootDict["AcroForm"])
	if err != nil || form == nil {
		t.Fatalf("form: %v", err)
	}
	form.Update("Fields", fields(c))
	return c
}

// The walk of the form finds the signature of a widget whatever order the
// form lists its fields in, and also when another field reaches the widget
// first.
func TestHasSignedFieldWhateverTheOrderOfTheFields(t *testing.T) {
	ref := func(n int) types.IndirectRef { return *types.NewIndirectRef(n, 0) }
	for _, c := range []struct {
		name   string
		fields func(c *model.Context) types.Array
	}{
		{"field first", func(*model.Context) types.Array { return types.Array{ref(8), ref(9)} }},
		{"widget first", func(*model.Context) types.Array { return types.Array{ref(9), ref(8)} }},
		{"widget first under a text field", func(c *model.Context) types.Array {
			tx, err := c.IndRefForNewObject(types.Dict{"FT": types.Name("Tx"), "T": types.StringLiteral("name"), "Kids": types.Array{ref(9)}})
			if err != nil {
				t.Fatal(err)
			}
			return types.Array{*tx, ref(8)}
		}},
	} {
		if !hasSignedField(signedFieldsIn(t, c.fields)) {
			t.Errorf("%s: the signed widget is not found", c.name)
		}
	}
}

// fieldChain is a five-page PDF whose form holds one field tree, a chain of
// fields each the only kid of the one above, with the deepest at depth. The
// top one is a signature field, which the others inherit; none holds a
// signature.
func fieldChain(t testing.TB, depth int) string {
	s := rawSpec{sizes: [][2]int{{101, 50}, {102, 50}, {103, 50}, {104, 50}, {105, 50}}}
	s.catalog = "/AcroForm << /Fields [8 0 R] >>"
	s.pageExtra = map[int]string{1: fmt.Sprintf("/Annots [%d 0 R]", 8+depth)}
	for i := 0; i <= depth; i++ {
		field := fmt.Sprintf("<< /T (f%d) /Rect [0 0 0 0]", i)
		if i == 0 {
			field += " /FT /Sig"
		} else {
			field += fmt.Sprintf(" /Parent %d 0 R", 7+i)
		}
		if i < depth {
			field += fmt.Sprintf(" /Kids [%d 0 R]", 9+i)
		} else {
			field += " /Type /Annot /Subtype /Widget /P 3 0 R"
		}
		s.extra = append(s.extra, field+" >>")
	}
	return rawPDF(t, s)
}

// A field tree is read down to maxFieldDepth. One that goes deeper counts
// as signed: the check does not pass what it did not read.
func TestHasSignedFieldDepthLimit(t *testing.T) {
	for _, c := range []struct {
		depth  int
		signed bool
	}{
		{maxFieldDepth, false},
		{maxFieldDepth + 1, true},
	} {
		ctx, err := readPDF(context.Background(), fieldChain(t, c.depth))
		if err != nil {
			t.Fatalf("depth %d: %v", c.depth, err)
		}
		if got := hasSignedField(ctx); got != c.signed {
			t.Errorf("a field tree %d deep: signed %v, want %v", c.depth, got, c.signed)
		}
	}
}

// widget is what a field needs to be read as a widget on page 1 (object 3).
const widget = "/Type /Annot /Subtype /Widget /Rect [0 0 0 0] /P 3 0 R"

// sigValue is a signature dictionary, the value of a signed field.
const sigValue = "<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /adbe.pkcs7.detached /ByteRange [0 100 200 100] /Contents <00> >>"

// formPDF reads a one-page PDF whose form lists the field object 4, and the
// given objects as objects 4 and up.
func formPDF(t *testing.T, objs ...string) *model.Context {
	t.Helper()
	c, err := readPDF(context.Background(), rawPDF(t, rawSpec{sizes: [][2]int{{100, 50}}, catalog: "/AcroForm << /Fields [4 0 R] >>", extra: objs}))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The walk of the form takes a field's type and value from the nearest level
// that sets them, and counts a value as set only when it is there: a
// reference to a null or a missing object is no signature.
func TestHasSignedFieldReadsEachLevel(t *testing.T) {
	for _, c := range []struct {
		name string
		objs []string
		want bool
	}{
		{"a kid with its own type takes it over the parent's", []string{
			"<< /FT /Sig /T (S) /Kids [5 0 R] >>", "<< /Parent 4 0 R /FT /Btn /V 6 0 R " + widget + " >>", sigValue}, false},
		{"a widget two levels under a signature field", []string{
			"<< /FT /Sig /T (S) /Kids [5 0 R] >>", "<< /Parent 4 0 R /T (inner) /Kids [6 0 R] /Rect [0 0 0 0] >>", "<< /Parent 5 0 R /V 7 0 R " + widget + " >>", sigValue}, true},
		{"a value that is not a dictionary is set", []string{
			"<< /FT /Sig /T (S) /V (text) " + widget + " >>"}, true},
		{"a value that refers to a null object is not set", []string{
			"<< /FT /Sig /T (S) /Kids [5 0 R] >>", "<< /Parent 4 0 R /V 6 0 R " + widget + " >>", "null"}, false},
		{"a value that refers to a missing object is not set", []string{
			"<< /FT /Sig /T (S) /Kids [5 0 R] >>", "<< /Parent 4 0 R /V 40 0 R " + widget + " >>"}, false},
	} {
		if got := hasSignedField(formPDF(t, c.objs...)); got != c.want {
			t.Errorf("%s: signed %v, want %v", c.name, got, c.want)
		}
	}
}

// A type entry that holds null is read as no entry, so the kid keeps the
// signature type of its parent. The reader of a file drops such entries; a
// context built or changed in memory can hold them.
func TestHasSignedFieldReadsANullTypeAsNone(t *testing.T) {
	c := formPDF(t, "<< /FT /Sig /T (S) /Kids [5 0 R] >>", "<< /Parent 4 0 R /FT /Btn /V 6 0 R "+widget+" >>", sigValue)
	if hasSignedField(c) {
		t.Fatal("a button under a signature field is read as signed")
	}
	kid, err := c.DereferenceDict(*types.NewIndirectRef(5, 0))
	if err != nil || kid == nil {
		t.Fatalf("kid: %v", err)
	}
	kid["FT"] = nil
	if !hasSignedField(c) {
		t.Error("a kid whose type is null does not take the signature type of its parent")
	}
}

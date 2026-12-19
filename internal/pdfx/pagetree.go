package pdfx

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// inherited holds the page attributes a page takes from its page tree nodes
// when it sets none of its own. Each is the object as the nearest node that
// sets it wrote it; nil means no node set it. Each attribute is inherited on
// its own: a page that sets a /MediaBox still takes the /CropBox of its node.
// below says of each attribute that its nearest node is not the root of the
// page tree.
type inherited struct {
	resources, mediaBox, cropBox, rotate types.Object
	below                                [4]bool
}

// inheritable is one inherited attribute of a page: its name, its value, and
// whether the node that set it is below the root.
type inheritable struct {
	name  string
	val   *types.Object
	below *bool
}

// attributes lists the four attributes a page inherits.
func (in *inherited) attributes() [4]inheritable {
	return [4]inheritable{
		{"Resources", &in.resources, &in.below[0]}, {"MediaBox", &in.mediaBox, &in.below[1]},
		{"CropBox", &in.cropBox, &in.below[2]}, {"Rotate", &in.rotate, &in.below[3]},
	}
}

// with returns what a node's children inherit: this node's own attributes
// over the ones it inherits. It returns a copy, so one subtree never hands
// its attributes to its siblings. atRoot says that d is the root of the page
// tree.
func (in inherited) with(d types.Dict, atRoot bool) inherited {
	for _, a := range in.attributes() {
		if o, ok := d.Find(a.name); ok && o != nil {
			*a.val = o
			*a.below = !atRoot
		}
	}
	return in
}

// pageEntry is one page of a PDF: its object, its dictionary and the
// attributes it takes from its page tree nodes.
type pageEntry struct {
	ref  types.IndirectRef
	dict types.Dict
	in   inherited
}

// collectPages walks the page tree of c once, in page order, and returns its
// pages. It stops at a page tree that is deeper than pdfcpu's own limit, that
// holds a node twice, or whose pages are not the c.PageCount pages pdfcpu
// counted while it validated (which readPDF has held to Limits.Pages).
func collectPages(ctx context.Context, c *model.Context) ([]pageEntry, error) {
	root, err := c.Pages()
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, errors.New("the PDF has no page tree")
	}
	pages := make([]pageEntry, 0, max(c.PageCount, 0))
	if err := walkPageTree(ctx, c, *root, inherited{}, 0, model.NewPageTreeVisit(), &pages); err != nil {
		return nil, err
	}
	if len(pages) != c.PageCount {
		return nil, fmt.Errorf("the page tree holds %d pages, but the PDF counts %d", len(pages), c.PageCount)
	}
	return pages, nil
}

func walkPageTree(ctx context.Context, c *model.Context, ref types.IndirectRef, in inherited, depth int, visit *model.PageTreeVisit, pages *[]pageEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := c.CheckRecursionDepth("page tree", depth); err != nil {
		return err
	}
	d, err := c.DereferenceDict(ref)
	if err != nil {
		return err
	}
	if d == nil {
		return fmt.Errorf("page tree object %d is not a dictionary", ref.ObjectNumber.Value())
	}
	in = in.with(d, depth == 0)
	kidsObj, isNode := d.Find("Kids")
	if !isNode {
		if len(*pages) >= c.PageCount {
			return fmt.Errorf("the page tree holds more pages than the %d the PDF counts", c.PageCount)
		}
		*pages = append(*pages, pageEntry{ref: ref, dict: d, in: in})
		return nil
	}
	objNr := ref.ObjectNumber.Value()
	if err := visit.Enter(objNr); err != nil {
		return err
	}
	defer visit.Leave(objNr)
	kids, err := c.DereferenceArray(kidsObj)
	if err != nil {
		return fmt.Errorf("page tree object %d: Kids: %w", objNr, err)
	}
	for _, k := range kids {
		if k == nil {
			continue
		}
		kid, ok := k.(types.IndirectRef)
		if !ok {
			return fmt.Errorf("page tree object %d: a kid is not a reference", objNr)
		}
		if err := walkPageTree(ctx, c, kid, in, depth+1, visit, pages); err != nil {
			return err
		}
	}
	return nil
}

// number reads a number object (an integer, a real, or a reference to one).
func number(c *model.Context, o types.Object) (float64, bool) {
	o, err := c.Dereference(o)
	if err != nil {
		return 0, false
	}
	switch v := o.(type) {
	case types.Integer:
		return float64(v), true
	case types.Float:
		return v.Value(), true
	}
	return 0, false
}

// rectOf reads a box [llx lly urx ury] and puts its corners in order, as
// the PDF standard allows any two opposite corners. A missing box gives
// ok false; one that is not four numbers gives an error.
func rectOf(c *model.Context, o types.Object) (r types.Rectangle, ok bool, err error) {
	if o == nil {
		return r, false, nil
	}
	a, err := c.DereferenceArray(o)
	if err != nil {
		return r, false, err
	}
	if len(a) != 4 {
		return r, false, errors.New("a page box does not hold four numbers")
	}
	var v [4]float64
	for i := range v {
		n, isNum := number(c, a[i])
		if !isNum || math.IsNaN(n) || math.IsInf(n, 0) {
			return r, false, errors.New("a page box does not hold four numbers")
		}
		v[i] = n
	}
	return *types.NewRectangle(math.Min(v[0], v[2]), math.Min(v[1], v[3]), math.Max(v[0], v[2]), math.Max(v[1], v[3])), true, nil
}

// visibleBox is the part of the page a viewer shows: the crop box where
// the page has one, clipped to the media box, else the media box.
func (p pageEntry) visibleBox(c *model.Context) (types.Rectangle, error) {
	media, ok, err := rectOf(c, p.in.mediaBox)
	if err != nil {
		return media, fmt.Errorf("MediaBox: %w", err)
	}
	if !ok {
		return media, errors.New("the page has no media box")
	}
	crop, ok, err := rectOf(c, p.in.cropBox)
	if err != nil {
		return media, fmt.Errorf("CropBox: %w", err)
	}
	if !ok {
		return media, nil
	}
	cut := *types.NewRectangle(
		math.Max(media.LL.X, crop.LL.X), math.Max(media.LL.Y, crop.LL.Y),
		math.Min(media.UR.X, crop.UR.X), math.Min(media.UR.Y, crop.UR.Y))
	if cut.Width() <= 0 || cut.Height() <= 0 {
		return media, nil
	}
	return cut, nil
}

// rotation is the page's clockwise rotation in degrees, 0 to 359.
func (p pageEntry) rotation(c *model.Context) int {
	n, ok := number(c, p.in.rotate)
	if !ok {
		return 0
	}
	return ((int(math.Round(n)) % 360) + 360) % 360
}

// userUnit is the size of one unit of the page, in points. It belongs to the
// page alone and is never inherited. pdfcpu has refused a UserUnit that is not
// a positive number before the page is read.
func (p pageEntry) userUnit(c *model.Context) float64 {
	if o, ok := p.dict.Find("UserUnit"); ok {
		if n, isNum := number(c, o); isNum {
			return n
		}
	}
	return 1
}

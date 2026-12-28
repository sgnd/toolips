package pdfx

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/filter"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"github.com/sgnd/toolips/internal/filex"
)

// The functions here write a new PDF, or files out of one: resize, crop,
// strip, the bookmarks, the form, and the attachments.

// Papers are the paper sizes Resize takes, as pdfcpu names them.
var Papers = func() []string {
	var p []string
	for k := range types.PaperSize {
		p = append(p, k)
	}
	slices.Sort(p)
	return p
}()

// MaxScale is the largest factor Resize takes; a page 10 times larger is
// already over 5 metres wide for A4.
const MaxScale = 10.0

// Resize sets the pages of inFile that pages chooses (all when nil) to the
// paper size paper, their content scaled to fit, or scales them by scale
// when paper is empty.
func Resize(ctx context.Context, inFile, outFile, paper string, scale float64, pages []string) (err error) {
	defer recoverPDF(&err)
	desc := "form:" + paper
	if paper == "" {
		if scale <= 0 || scale > MaxScale {
			return argError(fmt.Sprintf("scale %g is not above 0 and at most %g", scale, MaxScale))
		}
		desc = "scale:" + strconv.FormatFloat(scale, 'f', -1, 64)
	} else if _, ok := types.PaperSize[paper]; !ok {
		return argError(fmt.Sprintf("paper %q is not one of %s", paper, strings.Join(Papers, ", ")))
	}
	r, err := pdfcpu.ParseResizeConfig(desc, types.POINTS)
	if err != nil {
		return argError(err.Error())
	}
	if err := refuseLocked(ctx, inFile); err != nil {
		return err
	}
	return filex.Stage(outFile, func(tmp string) error {
		return api.ResizeFile(ctx, inFile, tmp, pages, r, conf())
	})
}

// Crop cuts margin off the pages of inFile that pages chooses (all when
// nil). margin is 1 to 4 numbers in points, or percentages under 50 ("10",
// "10 20", "5%"), as CSS gives margins: all sides; top and bottom, then
// left and right; top, left and right, bottom; top, right, bottom, left.
func Crop(ctx context.Context, inFile, outFile, margin string, pages []string) (err error) {
	defer recoverPDF(&err)
	if n := len(strings.Fields(margin)); n < 1 || n > 4 || strings.ContainsAny(margin, "[]") {
		return argError(fmt.Sprintf("margin %q is not 1 to 4 numbers", margin))
	}
	b, err := api.Box(margin, types.POINTS)
	if err != nil {
		return argError(fmt.Sprintf("margin %q is not 1 to 4 numbers in points, or percentages under 50", margin))
	}
	if err := refuseLocked(ctx, inFile); err != nil {
		return err
	}
	return filex.Stage(outFile, func(tmp string) error {
		return api.CropFile(ctx, inFile, tmp, pages, b, conf())
	})
}

// StripParts says what Strip removes.
type StripParts struct {
	Metadata, Annotations, Scripts, EmptyPages bool
}

// Stripped is what Strip removed.
type Stripped struct {
	Metadata    bool  `json:"metadata"`
	Annotations int   `json:"annotations"`
	Scripts     int   `json:"scripts"`
	EmptyPages  []int `json:"empty_pages"`
}

// maxObjectDepth is how deep Strip looks into an object for scripts; a
// file nested deeper is refused, not half cleaned.
const maxObjectDepth = 64

// errTooDeep is a PDF whose objects nest deeper than maxObjectDepth.
var errTooDeep = errors.New("the PDF nests its objects too deep to be read through")

// Strip writes inFile to outFile without the parts p names:
//   - Metadata: the document information (title, author and the rest) and
//     the XMP metadata of the document and of each page;
//   - Annotations: comments, links, highlights and the like on each page,
//     but not the fields of a form, which are annotations too;
//   - Scripts: JavaScript and launch actions wherever they are (when the
//     file opens, on a page, a link or a field), and the additional actions
//     that run on events;
//   - EmptyPages: pages whose content draws nothing (no content, or content
//     of white space only) and that keep no annotation. A PDF keeps at least
//     one page. The rest of the document stays: bookmarks, the form, the
//     page labels.
func Strip(ctx context.Context, inFile, outFile string, p StripParts) (res Stripped, err error) {
	defer recoverPDF(&err)
	c, err := readPDF(ctx, inFile)
	if err != nil {
		return Stripped{}, err
	}
	if err := refuseEncrypted(c); err != nil {
		return Stripped{}, err
	}
	pages, err := collectPages(ctx, c)
	if err != nil {
		return Stripped{}, err
	}
	res.EmptyPages = []int{}
	if p.Metadata {
		res.Metadata = c.Info != nil || c.RootDict["Metadata"] != nil
		c.Info = nil
		delete(c.RootDict, "Metadata")
		for _, pg := range pages {
			res.Metadata = res.Metadata || pg.dict["Metadata"] != nil
			delete(pg.dict, "Metadata")
		}
	}
	if p.Scripts {
		for _, e := range c.Table {
			if e == nil || e.Free || e.Object == nil {
				continue
			}
			n, err := stripScripts(c, e.Object, 0)
			if err != nil {
				return Stripped{}, err
			}
			res.Scripts += n
		}
		// The document's script name tree: its actions are inert by now,
		// and the tree goes too.
		if nd, err := c.DereferenceDict(c.RootDict["Names"]); err == nil && nd["JavaScript"] != nil {
			delete(nd, "JavaScript")
			res.Scripts++
		}
		delete(c.Names, "JavaScript")
	}
	if p.Annotations {
		for _, pg := range pages {
			n, err := stripAnnotations(c, pg.dict)
			if err != nil {
				return Stripped{}, err
			}
			res.Annotations += n
		}
	}
	if p.EmptyPages {
		var keep []int
		for i, pg := range pages {
			empty, err := emptyPage(c, pg.dict, i+1)
			if err != nil {
				return Stripped{}, err
			}
			if empty {
				res.EmptyPages = append(res.EmptyPages, i+1)
			} else {
				keep = append(keep, i+1)
			}
		}
		if len(keep) == 0 {
			keep, res.EmptyPages = []int{1}, res.EmptyPages[1:]
		}
		if len(res.EmptyPages) > 0 {
			if err := keepPages(c, pages, keep); err != nil {
				return Stripped{}, err
			}
		}
	}
	return res, filex.Stage(outFile, func(tmp string) error { return writeContextFile(ctx, c, tmp) })
}

// keepPages leaves only the pages keep (page numbers, ascending) in the page
// tree of c, as a move does (reorderPages), and sets its page count.
func keepPages(c *model.Context, pages []pageEntry, keep []int) error {
	if err := reorderPages(c, pages, keep); err != nil {
		return err
	}
	rootRef, err := c.Pages()
	if err != nil {
		return err
	}
	root, err := c.DereferenceDict(*rootRef)
	if err != nil {
		return err
	}
	root["Count"] = types.Integer(len(keep))
	c.PageCount = len(keep)
	return nil
}

// scriptAction says whether o is an action that runs code or a program.
func scriptAction(c *model.Context, o types.Object) bool {
	d, err := c.DereferenceDict(o)
	if err != nil || d == nil {
		return false
	}
	s, _ := d["S"].(types.Name)
	return s == "JavaScript" || s == "Launch"
}

// stripScripts removes from o, and from the dictionaries and arrays written
// inside it, every additional action (AA), every script or launch action
// that an entry OpenAction, A or Next points to, and the code of a script
// action itself. It returns how many it removed. Objects that o points to
// are their own entries of the table, and are cleaned there.
func stripScripts(c *model.Context, o types.Object, depth int) (int, error) {
	if depth > maxObjectDepth {
		return 0, errTooDeep
	}
	var d types.Dict
	switch v := o.(type) {
	case types.Dict:
		d = v
	case types.StreamDict:
		d = v.Dict
	case types.Array:
		n := 0
		for _, e := range v {
			m, err := stripScripts(c, e, depth+1)
			if err != nil {
				return 0, err
			}
			n += m
		}
		return n, nil
	default:
		return 0, nil
	}
	n := 0
	if _, ok := d["AA"]; ok {
		delete(d, "AA")
		n++
	}
	for _, k := range []string{"OpenAction", "A", "Next"} {
		if v, ok := d[k]; ok && scriptAction(c, v) {
			delete(d, k)
			n++
		}
	}
	if s, _ := d["S"].(types.Name); s == "JavaScript" || s == "Launch" {
		for _, k := range []string{"JS", "F", "Win", "Mac", "Unix"} {
			delete(d, k)
		}
	}
	for _, v := range d {
		m, err := stripScripts(c, v, depth+1)
		if err != nil {
			return 0, err
		}
		n += m
	}
	return n, nil
}

// stripAnnotations removes from a page every annotation but the fields of a
// form, and returns how many it removed.
func stripAnnotations(c *model.Context, page types.Dict) (int, error) {
	o, ok := page["Annots"]
	if !ok {
		return 0, nil
	}
	arr, err := c.DereferenceArray(o)
	if err != nil {
		return 0, err
	}
	var keep types.Array
	for _, a := range arr {
		d, err := c.DereferenceDict(a)
		if err == nil && d != nil {
			if s, _ := d["Subtype"].(types.Name); s == "Widget" {
				keep = append(keep, a)
			}
		}
	}
	if len(keep) == 0 {
		delete(page, "Annots")
	} else {
		page["Annots"] = keep
	}
	return len(arr) - len(keep), nil
}

// emptyPage says whether a page draws nothing: it has no content, or only
// white space, and no annotation.
func emptyPage(c *model.Context, page types.Dict, nr int) (bool, error) {
	if a, ok := page["Annots"]; ok {
		if arr, err := c.DereferenceArray(a); err != nil || len(arr) > 0 {
			return false, nil
		}
	}
	if _, ok := page["Contents"]; !ok {
		return true, nil
	}
	b, err := c.PageContent(page, nr)
	if errors.Is(err, model.ErrNoContent) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return len(bytes.TrimFunc(b, func(r rune) bool { return unicode.IsSpace(r) || r == 0 })) == 0, nil
}

// Most bookmarks EditBookmarks takes, the deepest nesting, and the longest
// title in bytes.
const (
	MaxBookmarks     = 10_000
	MaxBookmarkDepth = 32
	MaxTitleBytes    = 1024
)

// EditBookmarks writes inFile to outFile with the outline bms: in place of
// the outline it had, or after its entries when add is set. An empty bms
// without add removes the outline.
func EditBookmarks(ctx context.Context, inFile, outFile string, bms []Bookmark, add bool) (err error) {
	defer recoverPDF(&err)
	c, err := readPDF(ctx, inFile)
	if err != nil {
		return err
	}
	if err := refuseEncrypted(c); err != nil {
		return err
	}
	count := 0
	if err := checkBookmarks(bms, c.PageCount, 1, 1, &count); err != nil {
		return err
	}
	if len(bms) == 0 {
		if add {
			return argError("there are no bookmarks to add")
		}
		delete(c.RootDict, "Outlines")
		return filex.Stage(outFile, func(tmp string) error { return writeContextFile(ctx, c, tmp) })
	}
	if add {
		had, err := pdfcpu.Bookmarks(ctx, c)
		if err != nil {
			return err
		}
		bms = append(fromPDFCPU(had), bms...)
		count = 0
		if err := checkBookmarks(bms, c.PageCount, 1, 1, &count); err != nil {
			return err
		}
	}
	return filex.Stage(outFile, func(tmp string) error {
		return api.AddBookmarksFile(ctx, inFile, tmp, toPDFCPU(bms), true, conf())
	})
}

// checkBookmarks checks bms against a PDF of pages pages, under a parent
// that opens page parent (1 at the top). The entries of one level are in
// page order and none opens a page before its parent's: an outline is read
// from top to bottom, and pdfcpu writes no other.
func checkBookmarks(bms []Bookmark, pages, parent, depth int, count *int) error {
	if depth > MaxBookmarkDepth {
		return argError(fmt.Sprintf("bookmarks nest deeper than %d levels", MaxBookmarkDepth))
	}
	prev := parent
	for _, b := range bms {
		*count++
		switch {
		case *count > MaxBookmarks:
			return argError(fmt.Sprintf("there are more than %d bookmarks", MaxBookmarks))
		case strings.TrimSpace(b.Title) == "":
			return argError(fmt.Sprintf("bookmark %d has no title", *count))
		case len(b.Title) > MaxTitleBytes:
			return argError(fmt.Sprintf("bookmark %d has a title over %d bytes", *count, MaxTitleBytes))
		case b.Page < 1 || b.Page > pages:
			return argError(fmt.Sprintf("bookmark %q opens page %d, but the PDF has %d pages", b.Title, b.Page, pages))
		case b.Page < prev:
			return argError(fmt.Sprintf("bookmark %q opens page %d, before page %d of the entry above it: list the bookmarks in page order", b.Title, b.Page, prev))
		}
		prev = b.Page
		if err := checkBookmarks(b.Children, pages, b.Page, depth+1, count); err != nil {
			return err
		}
	}
	return nil
}

func toPDFCPU(bms []Bookmark) []pdfcpu.Bookmark {
	res := make([]pdfcpu.Bookmark, 0, len(bms))
	for _, b := range bms {
		res = append(res, pdfcpu.Bookmark{Title: b.Title, PageFrom: b.Page, Kids: toPDFCPU(b.Children)})
	}
	return res
}

// FillForm writes inFile to outFile with the fields named in values (by
// name, or by id when no field has that name) set: a string for a text,
// date, radio or combo field, true or false for a check box, a list of
// strings (or one string) for a list. A name that matches no field, or a
// value of the wrong kind, is an argument error and nothing is written.
// It returns the fields it set, in the order of the form.
func FillForm(ctx context.Context, inFile, outFile string, values map[string]any) (set []string, err error) {
	defer recoverPDF(&err)
	if len(values) == 0 {
		return nil, argError("the data names no field")
	}
	fg, err := exportForm(ctx, inFile)
	if err != nil {
		return nil, err
	}
	if fg == nil {
		return nil, argError("the PDF has no form")
	}
	used := map[string]bool{}
	pick := func(name, id string) (any, bool) {
		for _, k := range []string{name, id} {
			if v, ok := values[k]; ok && k != "" {
				used[k] = true
				return v, true
			}
		}
		return nil, false
	}
	bad := func(name, want string) error {
		return argError(fmt.Sprintf("field %q takes %s", name, want))
	}
	for _, f := range fg.Forms {
		for _, x := range f.TextFields {
			if v, ok := pick(x.Name, x.ID); ok {
				s, ok := v.(string)
				if !ok {
					return nil, bad(x.Name, "a string")
				}
				x.Value = s
				set = append(set, x.Name)
			}
		}
		for _, x := range f.DateFields {
			if v, ok := pick(x.Name, x.ID); ok {
				s, ok := v.(string)
				if !ok {
					return nil, bad(x.Name, "a string")
				}
				x.Value = s
				set = append(set, x.Name)
			}
		}
		for _, x := range f.CheckBoxes {
			if v, ok := pick(x.Name, x.ID); ok {
				b, ok := v.(bool)
				if !ok {
					return nil, bad(x.Name, "true or false")
				}
				x.Value = b
				set = append(set, x.Name)
			}
		}
		for _, x := range f.RadioButtonGroups {
			if v, ok := pick(x.Name, x.ID); ok {
				s, ok := v.(string)
				if !ok || !slices.Contains(x.Options, s) {
					return nil, bad(x.Name, "one of "+strings.Join(x.Options, ", "))
				}
				x.Value = s
				set = append(set, x.Name)
			}
		}
		for _, x := range f.ComboBoxes {
			if v, ok := pick(x.Name, x.ID); ok {
				s, ok := v.(string)
				if !ok || (!x.Editable && !slices.Contains(x.Options, s)) {
					return nil, bad(x.Name, "one of "+strings.Join(x.Options, ", "))
				}
				x.Value = s
				set = append(set, x.Name)
			}
		}
		for _, x := range f.ListBoxes {
			if v, ok := pick(x.Name, x.ID); ok {
				vals, ok := stringList(v)
				if !ok || (!x.Multi && len(vals) > 1) || slices.ContainsFunc(vals, func(s string) bool { return !slices.Contains(x.Options, s) }) {
					return nil, bad(x.Name, "options of "+strings.Join(x.Options, ", "))
				}
				x.Values = vals
				set = append(set, x.Name)
			}
		}
	}
	var unknown []string
	for k := range values {
		if !used[k] {
			unknown = append(unknown, strconv.Quote(k))
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return nil, argError("no field is named " + strings.Join(unknown, ", "))
	}
	data, err := json.Marshal(fg)
	if err != nil {
		return nil, err
	}
	return set, filex.Stage(outFile, func(tmp string) error {
		in, err := os.Open(inFile)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(tmp)
		if err != nil {
			return err
		}
		if err := api.FillForm(ctx, in, bytes.NewReader(data), out, conf()); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

func stringList(v any) ([]string, bool) {
	switch x := v.(type) {
	case string:
		return []string{x}, true
	case []any:
		res := make([]string, 0, len(x))
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			res = append(res, s)
		}
		return res, true
	}
	return nil, false
}

// Limits on what ExtractAttachments writes: the most files and the most
// bytes in all. Each file is also held to Limits.DecodeBytes.
const (
	MaxAttachments     = 10_000
	MaxAttachmentBytes = 1 << 30
)

// ErrAttachmentsTooLarge is a PDF whose attachments are over
// MaxAttachments or MaxAttachmentBytes; IsTooLarge is true for it.
var ErrAttachmentsTooLarge = errors.New("the attachments are over the limit")

// MaxFilteredAttachment is the most an attachment packed with a filter
// other than Flate may decode to. Such a stream is decoded whole in memory
// by pdfcpu before a byte is written, so its cap is lower than the one of
// an unpacked or Flate stream, which is read a piece at a time.
const MaxFilteredAttachment = 64 << 20

// eachAttachment calls fn with each attachment of c, in the order of the
// file, and a reader of its bytes, one at a time. An unpacked or Flate
// stream is read from the file a piece at a time, so the memory it takes
// does not grow with its size. A reader that passes Limits.DecodeBytes, or
// all of them together MaxAttachmentBytes, fails with
// ErrAttachmentsTooLarge; so does a list of more than MaxAttachments. fn
// may leave its reader unread (a file it skips).
func eachAttachment(ctx context.Context, c *model.Context, fn func(a model.Attachment, r io.Reader) error) error {
	aa, err := c.ListAttachments(ctx)
	if err != nil {
		return err
	}
	if len(aa) > MaxAttachments {
		return ErrAttachmentsTooLarge
	}
	var total int64
	for _, a := range aa {
		if err := ctx.Err(); err != nil {
			return err
		}
		r, err := attachmentReader(ctx, c, a.ID)
		if err != nil {
			return err
		}
		lr := &capReader{r: r, left: min(Limits.DecodeBytes, MaxAttachmentBytes-total)}
		err = fn(a, lr)
		total += lr.read
		if err != nil {
			return err
		}
	}
	return nil
}

// capReader reads r up to left bytes; one byte more is
// ErrAttachmentsTooLarge. read counts the bytes it gave.
type capReader struct {
	r    io.Reader
	left int64
	read int64
}

func (l *capReader) Read(p []byte) (int, error) {
	if int64(len(p)) > l.left+1 {
		p = p[:l.left+1]
	}
	n, err := l.r.Read(p)
	if int64(n) > l.left {
		n = int(l.left)
		err = ErrAttachmentsTooLarge
	}
	l.left -= int64(n)
	l.read += int64(n)
	return n, err
}

// attachmentReader is a reader of the bytes of the attachment id of c (a
// key of its EmbeddedFiles name tree, as ListAttachments gives it).
func attachmentReader(ctx context.Context, c *model.Context, id string) (io.Reader, error) {
	tree := c.Names["EmbeddedFiles"]
	if tree == nil {
		return nil, errors.New("the PDF has no list of attachments")
	}
	v, ok, err := tree.Value(ctx, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("attachment %q is not in the list of attachments", id)
	}
	sd, err := attachmentStream(c, v)
	if err != nil {
		return nil, err
	}
	if sd == nil {
		return bytes.NewReader(nil), nil
	}
	switch fpl := sd.FilterPipeline; {
	case len(fpl) == 0:
		return bytes.NewReader(sd.Raw), nil
	case len(fpl) == 1 && fpl[0].Name == filter.Flate && fpl[0].DecodeParms == nil:
		zr, err := zlib.NewReader(bytes.NewReader(sd.Raw))
		if err != nil {
			return nil, err
		}
		return flateReader{zr}, nil
	}
	conf := c.Configuration
	old := conf.Limits.MaxDecodeBytes
	conf.Limits.MaxDecodeBytes = min(Limits.DecodeBytes, MaxFilteredAttachment)
	defer func() { conf.Limits.MaxDecodeBytes = old }()
	if err := c.DecodeStream(sd); err != nil {
		if errors.Is(err, filter.ErrDecodeLimitExceeded) {
			return nil, ErrAttachmentsTooLarge
		}
		return nil, err
	}
	return bytes.NewReader(sd.Content), nil
}

// attachmentStream is the stream of the file specification o: the entry F
// of its EF dictionary, or nil when it has none.
func attachmentStream(c *model.Context, o types.Object) (*types.StreamDict, error) {
	d, err := c.DereferenceDict(o)
	if err != nil || d == nil {
		return nil, err
	}
	ef, found := d.Find("EF")
	if !found || ef == nil {
		return nil, nil
	}
	efd, err := c.DereferenceDict(ef)
	if err != nil || efd == nil {
		return nil, err
	}
	f, found := efd.Find("F")
	if !found || f == nil {
		return nil, nil
	}
	sd, _, err := c.DereferenceStreamDict(f)
	return sd, err
}

// flateReader ends a Flate stream that stops early as its end, as pdfcpu
// does: many files carry a stream cut short of its checksum.
type flateReader struct{ r io.Reader }

func (f flateReader) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.EOF
	}
	return n, err
}

// AttachmentName is the name a file embedded as name is written under: its
// last part, after a / or a \, with the characters that a file name cannot
// hold on Windows, and control characters, as _. A name that is left empty,
// or is . or .., is "attachment". So no name can reach outside the folder.
func AttachmentName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(name, " .")
	if name == "" || name == "." || name == ".." || name == "/" {
		return "attachment"
	}
	return name
}

// ExtractAttachments writes the files embedded in inFile into outDir, each
// under AttachmentName of its name; a second file of the same name gets
// " (2)" before its extension, and so on. With names, only the files of
// those names (as the PDF gives them) are written, and a name that matches
// none is an argument error. The files reach outDir only when every one is
// written (filex.StageDir), and each is written through os.Root, which
// refuses any path that leaves the folder. It returns the names written;
// a PDF without attachments writes nothing, not even outDir.
func ExtractAttachments(ctx context.Context, inFile, outDir string, names []string) (written []string, err error) {
	defer recoverPDF(&err)
	c, err := readPDF(ctx, inFile)
	if err != nil {
		return nil, err
	}
	if err := refuseEncrypted(c); err != nil {
		return nil, err
	}
	stubs, err := c.ListAttachments(ctx)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		if !slices.ContainsFunc(stubs, func(a model.Attachment) bool { return a.FileName == n || a.ID == n }) {
			return nil, argError(fmt.Sprintf("the PDF has no attachment named %q", n))
		}
	}
	if len(stubs) == 0 {
		return nil, nil
	}
	err = filex.StageDir(outDir, func(dir string) error {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer root.Close()
		taken := map[string]bool{}
		return eachAttachment(ctx, c, func(a model.Attachment, r io.Reader) error {
			if len(names) > 0 && !slices.Contains(names, a.FileName) && !slices.Contains(names, a.ID) {
				return nil
			}
			given := a.FileName
			if given == "" {
				given = a.ID
			}
			name := unique(AttachmentName(given), taken)
			f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filex.Mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, r); err != nil {
				f.Close()
				return err
			}
			written = append(written, name)
			return f.Close()
		})
	})
	if err != nil {
		return nil, err
	}
	return written, nil
}

// unique is name, or name with " (2)", " (3)" and so on before its
// extension, whichever taken does not hold yet (case folded, as on macOS
// and Windows); it adds the name to taken.
func unique(name string, taken map[string]bool) string {
	ext := path.Ext(name)
	if ext == name {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	cand := name
	for i := 2; taken[strings.ToLower(cand)]; i++ {
		cand = stem + " (" + strconv.Itoa(i) + ")" + ext
	}
	taken[strings.ToLower(cand)] = true
	return cand
}

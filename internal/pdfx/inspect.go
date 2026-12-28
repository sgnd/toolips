package pdfx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"slices"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/form"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// The functions here read a PDF and change nothing: check, the pictures,
// the bookmarks, the attachments and the form fields.

// Check is what `document pdf check` finds in one PDF.
type Check struct {
	// Warnings are what pdfcpu accepted but noted, such as a script that
	// runs when the file opens.
	Warnings   []string    `json:"warnings"`
	Signatures []Signature `json:"signatures"`
}

// Signature is one digital signature and what the check of it found.
type Signature struct {
	Field  string `json:"field"`
	Page   int    `json:"page"`
	Signer string `json:"signer"`
	// Status is valid, invalid or unknown (the bytes match but the
	// signer cannot be traced to a trusted certificate here).
	Status   string   `json:"status"`
	SignedAt string   `json:"signed_at"`
	Problems []string `json:"problems"`
}

// Invalid says whether a signature of c is invalid.
func (c Check) Invalid() bool {
	return slices.ContainsFunc(c.Signatures, func(s Signature) bool { return s.Status == "invalid" })
}

// CheckFile validates inFile against the PDF specification (strict, or
// relaxed as the other commands read files) and checks each signature in
// it, with no network: no revocation list or time stamp server is asked.
// A file that does not pass is an error, as from any other command.
func CheckFile(ctx context.Context, inFile string, strict bool) (res Check, err error) {
	defer recoverPDF(&err)
	b, err := readAll(inFile)
	if err != nil {
		return Check{}, err
	}
	c := conf()
	if strict {
		c.ValidationMode = model.ValidationStrict
	}
	rep, err := api.ValidateWithReport(ctx, bytes.NewReader(b), c, nil)
	if err != nil {
		return Check{}, err
	}
	res = Check{Warnings: []string{}, Signatures: []Signature{}}
	for _, n := range rep.Notices() {
		res.Warnings = append(res.Warnings, n.Message)
	}
	sigs, err := api.ValidateSignaturesRaw(ctx, bytes.NewReader(b), true, conf())
	if errors.Is(err, pdfcpu.ErrNoSignatures) {
		return res, nil
	}
	if err != nil {
		return Check{}, err
	}
	for _, s := range sigs {
		st := "unknown"
		switch s.Status {
		case model.SignatureStatusValid:
			st = "valid"
		case model.SignatureStatusInvalid:
			st = "invalid"
		}
		sig := Signature{Field: s.Details.FieldName, Page: s.PageNr, Signer: s.Details.SignerName, Status: st, Problems: []string{}}
		if sig.Signer == "" {
			sig.Signer = s.Details.SignerIdentity
		}
		if !s.Details.SigningTime.IsZero() {
			sig.SignedAt = s.Details.SigningTime.UTC().Format("2006-01-02T15:04:05Z")
		}
		sig.Problems = append(sig.Problems, s.Problems...)
		res.Signatures = append(res.Signatures, sig)
	}
	return res, nil
}

// readAll reads inFile whole, at most Limits.InputBytes: the check reads
// it twice and keeps one copy.
func readAll(inFile string) ([]byte, error) {
	f, err := os.Open(inFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if fi.Size() > Limits.InputBytes {
		return nil, model.ErrInputSizeLimit
	}
	b := make([]byte, fi.Size())
	if _, err := f.ReadAt(b, 0); err != nil {
		return nil, err
	}
	return b, nil
}

// Image is one picture a PDF holds, on one page.
type Image struct {
	Page       int    `json:"page"`
	Object     int    `json:"object"`
	Name       string `json:"name"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Bits       int    `json:"bits"`
	ColorSpace string `json:"color_space"`
	Filter     string `json:"filter"`
	Bytes      int64  `json:"bytes"`
}

// Images lists the pictures on the pages of inFile that sel chooses (all
// when sel is empty), by page, then by object number.
func Images(ctx context.Context, inFile, sel string) (res []Image, err error) {
	defer recoverPDF(&err)
	c, err := readPDF(ctx, inFile)
	if err != nil {
		return nil, err
	}
	if err := refuseEncrypted(c); err != nil {
		return nil, err
	}
	pages, err := selectPages(c.PageCount, sel, true)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(inFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ii, err := api.Images(ctx, f, nil, conf())
	if err != nil {
		return nil, err
	}
	res = []Image{}
	for _, m := range ii {
		for _, im := range m {
			if !slices.Contains(pages, im.PageNr) {
				continue
			}
			res = append(res, Image{Page: im.PageNr, Object: im.ObjNr, Name: im.Name, Width: im.Width, Height: im.Height,
				Bits: im.Bpc, ColorSpace: im.Cs, Filter: im.Filter, Bytes: im.Size})
		}
	}
	slices.SortFunc(res, func(a, b Image) int {
		if a.Page != b.Page {
			return a.Page - b.Page
		}
		return a.Object - b.Object
	})
	return res, nil
}

// Bookmark is one entry of the outline of a PDF: its title, the page it
// opens, and the entries under it.
type Bookmark struct {
	Title    string     `json:"title"`
	Page     int        `json:"page"`
	Children []Bookmark `json:"children,omitempty"`
}

// Bookmarks reads the outline of inFile; a PDF without one has none.
func Bookmarks(ctx context.Context, inFile string) (res []Bookmark, err error) {
	defer recoverPDF(&err)
	c, err := readPDF(ctx, inFile)
	if err != nil {
		return nil, err
	}
	if err := refuseEncrypted(c); err != nil {
		return nil, err
	}
	bms, err := pdfcpu.Bookmarks(ctx, c)
	if err != nil {
		return nil, err
	}
	return fromPDFCPU(bms), nil
}

func fromPDFCPU(bms []pdfcpu.Bookmark) []Bookmark {
	res := make([]Bookmark, 0, len(bms))
	for _, b := range bms {
		res = append(res, Bookmark{Title: b.Title, Page: b.PageFrom, Children: fromPDFCPU(b.Kids)})
	}
	return res
}

// refuseEncrypted is errOwnerLocked for a PDF that opens without a password
// but is locked with one.
func refuseEncrypted(c *model.Context) error {
	if c.Encrypt != nil {
		return errOwnerLocked
	}
	return nil
}

// Attachment is one file embedded in a PDF.
type Attachment struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Modified    string `json:"modified,omitempty"`
	Bytes       int64  `json:"bytes"`
}

// Attachments lists the files embedded in inFile, in the order of the
// file. Each is read to count its bytes, under the limits of
// ExtractAttachments, and none is kept in memory.
func Attachments(ctx context.Context, inFile string) (res []Attachment, err error) {
	defer recoverPDF(&err)
	c, err := readPDF(ctx, inFile)
	if err != nil {
		return nil, err
	}
	if err := refuseEncrypted(c); err != nil {
		return nil, err
	}
	res = []Attachment{}
	err = eachAttachment(ctx, c, func(a model.Attachment, r io.Reader) error {
		n, err := io.Copy(io.Discard, r)
		if err != nil {
			return err
		}
		at := Attachment{Name: a.FileName, Description: a.Desc, Bytes: n}
		if at.Name == "" {
			at.Name = a.ID
		}
		if a.ModTime != nil {
			at.Modified = a.ModTime.UTC().Format("2006-01-02T15:04:05Z")
		}
		res = append(res, at)
		return nil
	})
	return res, err
}

// FormField is one field of the form of a PDF.
type FormField struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Type is text, date, checkbox, radio, combo or list.
	Type    string   `json:"type"`
	Value   any      `json:"value"`
	Default any      `json:"default"`
	Options []string `json:"options,omitempty"`
	Locked  bool     `json:"locked"`
	Pages   []int    `json:"pages"`
}

// FormFields reads the fields of the form of inFile; a PDF without a form
// has none.
func FormFields(ctx context.Context, inFile string) (res []FormField, err error) {
	defer recoverPDF(&err)
	fg, err := exportForm(ctx, inFile)
	if err != nil {
		return nil, err
	}
	res = []FormField{}
	if fg == nil {
		return res, nil
	}
	for _, f := range fg.Forms {
		for _, x := range f.TextFields {
			res = append(res, FormField{ID: x.ID, Name: x.Name, Type: "text", Value: x.Value, Default: x.Default, Locked: x.Locked, Pages: x.Pages})
		}
		for _, x := range f.DateFields {
			res = append(res, FormField{ID: x.ID, Name: x.Name, Type: "date", Value: x.Value, Default: x.Default, Locked: x.Locked, Pages: x.Pages})
		}
		for _, x := range f.CheckBoxes {
			res = append(res, FormField{ID: x.ID, Name: x.Name, Type: "checkbox", Value: x.Value, Default: x.Default, Locked: x.Locked, Pages: x.Pages})
		}
		for _, x := range f.RadioButtonGroups {
			res = append(res, FormField{ID: x.ID, Name: x.Name, Type: "radio", Value: x.Value, Default: x.Default, Options: x.Options, Locked: x.Locked, Pages: x.Pages})
		}
		for _, x := range f.ComboBoxes {
			res = append(res, FormField{ID: x.ID, Name: x.Name, Type: "combo", Value: x.Value, Default: x.Default, Options: x.Options, Locked: x.Locked, Pages: x.Pages})
		}
		for _, x := range f.ListBoxes {
			res = append(res, FormField{ID: x.ID, Name: x.Name, Type: "list", Value: nonNil(x.Values), Default: nonNil(x.Defaults), Options: x.Options, Locked: x.Locked, Pages: x.Pages})
		}
	}
	for i := range res {
		if res[i].Pages == nil {
			res[i].Pages = []int{}
		}
	}
	return res, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// exportForm reads the form of inFile; nil when it has none.
func exportForm(ctx context.Context, inFile string) (*form.FormGroup, error) {
	c, err := readPDF(ctx, inFile)
	if err != nil {
		return nil, err
	}
	if err := refuseEncrypted(c); err != nil {
		return nil, err
	}
	if c.Form == nil {
		return nil, nil
	}
	f, err := os.Open(inFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fg, err := api.ExportForm(ctx, f, "", conf())
	if errors.Is(err, api.ErrNoFormData) || errors.Is(err, api.ErrNoFormFieldsAffected) {
		return nil, nil
	}
	return fg, err
}

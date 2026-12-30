package pdfx

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// Info is a short summary of one PDF.
type Info struct {
	File      string `json:"file"`
	SizeBytes int64  `json:"size_bytes"`
	Version   string `json:"version"`
	Pages     int    `json:"pages"`
	PageSize  string `json:"page_size,omitempty"` // first page, in points, as a reader shows it

	Title     string `json:"title,omitempty"`
	Author    string `json:"author,omitempty"`
	Subject   string `json:"subject,omitempty"`
	Creator   string `json:"creator,omitempty"`
	Producer  string `json:"producer,omitempty"`
	Created   string `json:"created,omitempty"`
	Modified  string `json:"modified,omitempty"`
	Encrypted bool   `json:"encrypted"`
	// Locked says the PDF needs a password to open: then only File,
	// SizeBytes, Version and Encrypted are read, and Pages is 0.
	Locked bool `json:"locked"`
	Form   bool `json:"form"`
	// Signatures says the PDF holds a signature, or says it does: the same
	// rule that makes page move ask for --yes. An empty signature field is
	// not a signature.
	Signatures bool `json:"signatures"`
}

// ReadInfo reads the summary of inFile without changing it.
func ReadInfo(ctx context.Context, inFile string) (res Info, err error) {
	defer recoverPDF(&err)
	f, err := os.Open(inFile)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Info{}, err
	}
	pi, err := api.PDFInfo(ctx, f, inFile, nil, false, conf())
	if IsLocked(err) {
		return lockedInfo(f, inFile, st.Size())
	}
	if err != nil {
		return Info{}, err
	}
	info := Info{
		File: inFile, SizeBytes: st.Size(), Version: pi.Version, Pages: pi.PageCount,
		Title: pi.Title, Author: pi.Author, Subject: pi.Subject,
		Creator: pi.Creator, Producer: pi.Producer,
		Created: pdfDate(pi.CreationDate), Modified: pdfDate(pi.ModificationDate),
		Encrypted: pi.Encrypted, Form: pi.Form,
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return Info{}, err
	}
	c, err := api.ReadAndValidate(ctx, f, conf())
	if err != nil {
		return Info{}, err
	}
	info.Signatures = isSigned(c)
	info.PageSize = firstPageSize(ctx, c)
	return info, nil
}

// lockedInfo is what can be read of a PDF that needs a password to open:
// its size and the version in its header.
func lockedInfo(f *os.File, inFile string, size int64) (Info, error) {
	head := make([]byte, 1024)
	n, err := f.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		return Info{}, err
	}
	info := Info{File: inFile, SizeBytes: size, Encrypted: true, Locked: true}
	if _, v, ok := strings.Cut(string(head[:n]), "%PDF-"); ok && len(v) >= 3 {
		info.Version = v[:3]
	}
	return info, nil
}

// firstPageSize is the size of the first page in points as a reader shows it,
// as page list gives it ("612x792"), or "" when it cannot be read.
func firstPageSize(ctx context.Context, c *model.Context) string {
	pages, err := collectPages(ctx, c)
	if err != nil || len(pages) == 0 {
		return ""
	}
	p := pages[0]
	box, err := p.visibleBox(c)
	if err != nil {
		return ""
	}
	unit := p.userUnit(c)
	w, h := box.Width()*unit, box.Height()*unit
	if p.rotation(c)%180 != 0 {
		w, h = h, w
	}
	return fmt.Sprintf("%.0fx%.0f", w, h)
}

// pdfDate turns a PDF date ("D:20261118111924+07'00'") into RFC 3339, or
// returns it unchanged when it does not parse.
func pdfDate(s string) string {
	v := strings.TrimPrefix(s, "D:")
	v = strings.ReplaceAll(v, "'", "")
	for _, layout := range []string{"20060102150405-0700", "20060102150405Z", "20060102150405"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.Format(time.RFC3339)
		}
	}
	return s
}

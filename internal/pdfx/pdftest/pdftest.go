// Package pdftest writes small PDFs for tests, byte for byte the same at
// each run, so no binary fixture is kept in the repository and a test knows
// every part of the file it reads.
package pdftest

import (
	"bytes"
	"fmt"
)

// Sample is a PDF of three pages with every part the document pdf commands
// read: the title and author, an outline of three bookmarks (Introduction
// on page 1, Details on page 3 with Part A under it), two attachments
// (one whose name climbs out of its folder, ../escape.txt, and
// note.txt), a 2 by 2 RGB picture on page 1, a form with a text field
// "name" (value Ada) and a check box "agree" (off), a link and a comment on
// page 1, a script that runs when the file opens, and an empty page 2.
func Sample() []byte {
	return Assemble([]string{
		/* 1 */ "<< /Type /Catalog /Pages 2 0 R /Outlines 9 0 R /PageMode /UseOutlines" +
			" /Names << /EmbeddedFiles << /Names [(../escape.txt) 15 0 R (note.txt) 13 0 R] >>" +
			" /JavaScript << /Names [(hello) 17 0 R] >> >>" +
			" /AcroForm << /Fields [18 0 R 19 0 R] /DA (/Helv 0 Tf 0 g) /DR << /Font << /Helv 8 0 R >> >> >>" +
			" /OpenAction 17 0 R >>",
		/* 2 */ "<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 >>",
		/* 3 */ "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 6 0 R" +
			" /Resources << /Font << /F1 8 0 R >> /XObject << /Im1 7 0 R >> >>" +
			" /Annots [18 0 R 19 0 R 20 0 R 25 0 R] >>",
		/* 4 */ "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 21 0 R /Resources << >> >>",
		/* 5 */ "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 22 0 R /Resources << /Font << /F1 8 0 R >> >> >>",
		/* 6 */ Stream("", "BT /F1 24 Tf 72 700 Td (Page one) Tj ET q 20 0 0 20 72 600 cm /Im1 Do Q"),
		/* 7 */ Stream("/Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceRGB /BitsPerComponent 8",
			"\xff\x00\x00\x00\xff\x00\x00\x00\xff\xff\xff\xff"),
		/* 8 */ "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		/* 9 */ "<< /Type /Outlines /First 10 0 R /Last 11 0 R /Count 3 >>",
		/* 10 */ "<< /Title (Introduction) /Parent 9 0 R /Next 11 0 R /Dest [3 0 R /Fit] >>",
		/* 11 */ "<< /Title (Details) /Parent 9 0 R /Prev 10 0 R /First 12 0 R /Last 12 0 R /Count 1 /Dest [5 0 R /Fit] >>",
		/* 12 */ "<< /Title (Part A) /Parent 11 0 R /Dest [5 0 R /Fit] >>",
		/* 13 */ "<< /Type /Filespec /F (note.txt) /UF (note.txt) /Desc (A short note) /EF << /F 14 0 R >> >>",
		/* 14 */ Stream("/Type /EmbeddedFile /Params << /Size 13 >>", "hello, world\n"),
		/* 15 */ "<< /Type /Filespec /F (../escape.txt) /UF (../escape.txt) /EF << /F 16 0 R >> >>",
		/* 16 */ Stream("/Type /EmbeddedFile /Params << /Size 19 >>", "should stay inside\n"),
		/* 17 */ "<< /Type /Action /S /JavaScript /JS (app.alert\\('hello'\\);) >>",
		/* 18 */ "<< /Type /Annot /Subtype /Widget /FT /Tx /T (name) /V (Ada) /Rect [72 500 272 520] /P 3 0 R /F 4 /DA (/Helv 12 Tf 0 g) >>",
		/* 19 */ "<< /Type /Annot /Subtype /Widget /FT /Btn /T (agree) /V /Off /AS /Off /Rect [72 460 86 474] /P 3 0 R /F 4" +
			" /AP << /N << /Yes 23 0 R /Off 24 0 R >> >> >>",
		/* 20 */ "<< /Type /Annot /Subtype /Link /Rect [72 690 200 720] /Border [0 0 0] /A 17 0 R >>",
		/* 21 */ Stream("", ""),
		/* 22 */ Stream("", "BT /F1 24 Tf 72 700 Td (Page three) Tj ET"),
		/* 23 */ Stream("/Type /XObject /Subtype /Form /BBox [0 0 14 14]", "0 0 14 14 re f"),
		/* 24 */ Stream("/Type /XObject /Subtype /Form /BBox [0 0 14 14]", ""),
		/* 25 */ "<< /Type /Annot /Subtype /Text /Rect [300 700 320 720] /Contents (A comment) >>",
		/* 26 */ "<< /Title (Sample) /Author (Tester) /Producer (toolips test) >>",
	}, "/Info 26 0 R")
}

// Plain is a PDF of n pages of 612 by 792 points, each with one line of
// text, and nothing else.
func Plain(n int) []byte {
	kids := ""
	objs := []string{"<< /Type /Catalog /Pages 2 0 R >>", "", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"}
	for i := range n {
		page := len(objs) + 1
		kids += fmt.Sprintf("%d 0 R ", page)
		objs = append(objs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 3 0 R >> >> >>", page+1),
			Stream("", fmt.Sprintf("BT /F1 24 Tf 72 700 Td (Page %d) Tj ET", i+1)))
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, n)
	return Assemble(objs, "")
}

// Stream is a stream object with the entries dict (without << >>) and an
// unfiltered body.
func Stream(dict, body string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(body), body)
}

// Assemble writes numbered objects (the first is object 1, the catalog) as
// a PDF with a classic cross-reference table; trailer holds more entries of
// the trailer.
func Assemble(objs []string, trailer string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R %s >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, trailer, x)
	return b.Bytes()
}

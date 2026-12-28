package netx

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/mail"
	"net/textproto"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Limits of email read: the most bytes a packed report unpacks to, the
// most header fields, the most Received fields and DMARC records shown.
const (
	MaxUnpacked   = 32 << 20
	maxFields     = 1000
	maxReceived   = 100
	maxRecords    = 100_000
	maxFieldBytes = 8 << 10
)

// ErrMail is input that is neither mail headers nor a DMARC report, or
// one that cannot be read; its text says why.
var ErrMail = errors.New("mail")

type mailError struct{ msg string }

func (e mailError) Error() string        { return e.msg }
func (e mailError) Is(target error) bool { return target == ErrMail }

// ErrXML is XML that cannot be read as a DMARC report; it is also ErrMail.
var ErrXML = errors.New("xml")

type xmlError struct{ msg string }

func (e xmlError) Error() string        { return e.msg }
func (e xmlError) Is(target error) bool { return target == ErrXML || target == ErrMail }

// ErrTooLarge is a packed report that unpacks to more than MaxUnpacked.
var ErrTooLarge = errors.New("the report unpacks to more than 32 MiB")

// ReadMail reads b as a DMARC aggregate report (XML, or packed with gzip or
// zip) or as the header of a mail message, and returns a *Headers or a
// *DMARCReport.
func ReadMail(b []byte) (any, error) {
	b, err := unpack(b)
	if err != nil {
		return nil, err
	}
	t := bytes.TrimLeft(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), " \t\r\n")
	if bytes.HasPrefix(t, []byte("<")) {
		return ReadDMARC(t)
	}
	return ReadHeaders(b)
}

// unpack returns b unpacked when it is gzip, or the first .xml file of a
// zip archive; else b. At most MaxUnpacked bytes are unpacked.
func unpack(b []byte) ([]byte, error) {
	switch {
	case bytes.HasPrefix(b, []byte{0x1f, 0x8b}):
		zr, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, mailError{"the gzip data cannot be read: " + err.Error()}
		}
		return readCapped(zr)
	case bytes.HasPrefix(b, []byte("PK\x03\x04")):
		zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return nil, mailError{"the zip archive cannot be read: " + err.Error()}
		}
		for _, f := range zr.File {
			if strings.EqualFold(path.Ext(f.Name), ".xml") {
				rc, err := f.Open()
				if err != nil {
					return nil, mailError{"the zip archive cannot be read: " + err.Error()}
				}
				defer rc.Close()
				return readCapped(rc)
			}
		}
		return nil, mailError{"the zip archive holds no .xml file"}
	}
	return b, nil
}

func readCapped(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxUnpacked+1))
	if err != nil {
		return nil, mailError{"the packed data cannot be read: " + err.Error()}
	}
	if len(b) > MaxUnpacked {
		return nil, ErrTooLarge
	}
	return b, nil
}

// Headers is what the header of a message says.
type Headers struct {
	Kind       string `json:"kind"`
	From       string `json:"from"`
	To         string `json:"to,omitempty"`
	Cc         string `json:"cc,omitempty"`
	ReplyTo    string `json:"reply_to,omitempty"`
	ReturnPath string `json:"return_path,omitempty"`
	Subject    string `json:"subject"`
	Date       string `json:"date,omitempty"`
	MessageID  string `json:"message_id,omitempty"`
	// Received are the servers the message passed, first to last.
	Received       []Received  `json:"received"`
	Authentication []AuthCheck `json:"authentication"`
	DKIM           []DKIMSig   `json:"dkim"`
	Notes          []string    `json:"notes"`
}

// Received is one Received field: the server that sent, the one that took
// the message, how, and when; Delay is the seconds since the hop before.
type Received struct {
	From  string `json:"from,omitempty"`
	By    string `json:"by,omitempty"`
	With  string `json:"with,omitempty"`
	Date  string `json:"date,omitempty"`
	Delay *int64 `json:"delay_seconds,omitempty"`
}

// AuthCheck is one result of an Authentication-Results field (RFC 8601).
type AuthCheck struct {
	Server string `json:"server"`
	Method string `json:"method"`
	Result string `json:"result"`
	Detail string `json:"detail,omitempty"`
}

// DKIMSig is one DKIM-Signature field: the signing domain, selector and
// algorithm.
type DKIMSig struct {
	Domain    string `json:"domain"`
	Selector  string `json:"selector"`
	Algorithm string `json:"algorithm"`
}

// ReadHeaders reads the header of a message (the body, if any, is not
// read).
func ReadHeaders(b []byte) (*Headers, error) {
	tr := textproto.NewReader(bufio.NewReader(io.LimitReader(bytes.NewReader(b), int64(len(b)))))
	hdr, err := tr.ReadMIMEHeader()
	if err != nil && !(errors.Is(err, io.EOF) && len(hdr) > 0) {
		return nil, mailError{"this is neither mail headers nor a DMARC report: " + err.Error()}
	}
	n := 0
	for _, v := range hdr {
		n += len(v)
	}
	if n > maxFields {
		return nil, mailError{fmt.Sprintf("the header holds %d fields; at most %d are read", n, maxFields)}
	}
	if hdr.Get("From") == "" && hdr.Get("Received") == "" {
		return nil, mailError{"this is neither mail headers nor a DMARC report: it has no From or Received field"}
	}
	h := &Headers{Kind: "headers", Received: []Received{}, Authentication: []AuthCheck{}, DKIM: []DKIMSig{}, Notes: []string{}}
	get := func(k string) string { return clip(decodeWords(hdr.Get(k))) }
	h.From, h.To, h.Cc, h.ReplyTo = get("From"), get("To"), get("Cc"), get("Reply-To")
	h.ReturnPath, h.Subject, h.MessageID = get("Return-Path"), get("Subject"), get("Message-Id")
	if d, err := mail.ParseDate(hdr.Get("Date")); err == nil {
		h.Date = d.UTC().Format(time.RFC3339)
	}
	rec := hdr.Values("Received")
	if len(rec) > maxReceived {
		h.Notes = append(h.Notes, fmt.Sprintf("%d Received fields; the last %d are shown", len(rec), maxReceived))
		rec = rec[:maxReceived]
	}
	var prev *time.Time
	for i := len(rec) - 1; i >= 0; i-- {
		r, when := parseReceived(rec[i])
		if when != nil && prev != nil {
			d := int64(when.Sub(*prev).Seconds())
			r.Delay = &d
		}
		if when != nil {
			prev = when
		}
		h.Received = append(h.Received, r)
	}
	for _, v := range hdr.Values("Authentication-Results") {
		h.Authentication = append(h.Authentication, parseAuthResults(v)...)
	}
	for _, v := range hdr.Values("Dkim-Signature") {
		h.DKIM = append(h.DKIM, parseDKIM(v))
	}
	h.Notes = append(h.Notes, headerNotes(h)...)
	return h, nil
}

// decodeWords decodes RFC 2047 encoded words; text it cannot decode stays.
func decodeWords(s string) string {
	d, err := new(mime.WordDecoder).DecodeHeader(s)
	if err != nil {
		return s
	}
	return d
}

// clip cuts a field to maxFieldBytes.
func clip(s string) string {
	if len(s) > maxFieldBytes {
		return s[:maxFieldBytes] + "..."
	}
	return s
}

var receivedPart = regexp.MustCompile(`(?i)\b(from|by|with)\s+(\S+)`)

// parseReceived reads the from, by and with parts and the date after the
// last semicolon of a Received field.
func parseReceived(v string) (Received, *time.Time) {
	var r Received
	body, date := v, ""
	if i := strings.LastIndex(v, ";"); i >= 0 {
		body, date = v[:i], strings.TrimSpace(v[i+1:])
	}
	for _, m := range receivedPart.FindAllStringSubmatch(body, -1) {
		val := clip(strings.Trim(m[2], "()[]"))
		switch strings.ToLower(m[1]) {
		case "from":
			if r.From == "" {
				r.From = val
			}
		case "by":
			if r.By == "" {
				r.By = val
			}
		case "with":
			if r.With == "" {
				r.With = val
			}
		}
	}
	if t, err := mail.ParseDate(date); err == nil {
		t = t.UTC()
		r.Date = t.Format(time.RFC3339)
		return r, &t
	}
	return r, nil
}

var authResult = regexp.MustCompile(`(?i)^\s*([a-z0-9-]+)\s*=\s*([a-z]+)\b(.*)$`)

// parseAuthResults reads the server and each method=result of an
// Authentication-Results field.
func parseAuthResults(v string) []AuthCheck {
	parts := strings.Split(v, ";")
	server := strings.Fields(strings.TrimSpace(parts[0]))
	srv := ""
	if len(server) > 0 {
		srv = clip(server[0])
	}
	var out []AuthCheck
	for _, p := range parts[1:] {
		m := authResult.FindStringSubmatch(p)
		if m == nil || len(out) >= 32 {
			continue
		}
		out = append(out, AuthCheck{Server: srv, Method: strings.ToLower(m[1]), Result: strings.ToLower(m[2]), Detail: clip(strings.Join(strings.Fields(m[3]), " "))})
	}
	return out
}

// parseDKIM reads the d=, s= and a= tags of a DKIM-Signature field.
func parseDKIM(v string) DKIMSig {
	var d DKIMSig
	for _, tag := range strings.Split(v, ";") {
		k, val, ok := strings.Cut(tag, "=")
		if !ok {
			continue
		}
		val = clip(strings.Join(strings.Fields(val), ""))
		switch strings.TrimSpace(k) {
		case "d":
			d.Domain = val
		case "s":
			d.Selector = val
		case "a":
			d.Algorithm = val
		}
	}
	return d
}

// headerNotes states facts a reader of headers checks first: a Reply-To or
// a Return-Path of another domain than From, and failed checks.
func headerNotes(h *Headers) []string {
	var n []string
	from := domainOf(h.From)
	if rt := domainOf(h.ReplyTo); rt != "" && from != "" && rt != from {
		n = append(n, fmt.Sprintf("Reply-To is at %s, From at %s: replies go to another domain", rt, from))
	}
	if rp := domainOf(h.ReturnPath); rp != "" && from != "" && rp != from {
		n = append(n, fmt.Sprintf("Return-Path is at %s, From at %s", rp, from))
	}
	for _, a := range h.Authentication {
		if slices.Contains([]string{"spf", "dkim", "dmarc"}, a.Method) && a.Result != "pass" {
			n = append(n, fmt.Sprintf("%s is %s (as %s says)", strings.ToUpper(a.Method), a.Result, a.Server))
		}
	}
	return n
}

// domainOf is the domain of the first address in a field, lower case.
func domainOf(field string) string {
	if field == "" {
		return ""
	}
	addr := field
	if a, err := mail.ParseAddress(field); err == nil {
		addr = a.Address
	}
	addr = strings.Trim(addr, "<> ")
	if i := strings.LastIndex(addr, "@"); i >= 0 {
		return strings.ToLower(addr[i+1:])
	}
	return ""
}

// DMARCReport is an aggregate report (RFC 7489, appendix C), with totals.
type DMARCReport struct {
	Kind      string        `json:"kind"`
	Org       string        `json:"org"`
	Email     string        `json:"email,omitempty"`
	ReportID  string        `json:"report_id"`
	Begin     string        `json:"begin,omitempty"`
	End       string        `json:"end,omitempty"`
	Policy    DMARCPolicy   `json:"policy"`
	Records   []DMARCRecord `json:"records"`
	Messages  int64         `json:"messages"`
	Passed    int64         `json:"passed"`
	Failed    int64         `json:"failed"`
	Truncated bool          `json:"truncated,omitempty"`
}

// DMARCPolicy is the policy the domain published, as the reporter saw it.
type DMARCPolicy struct {
	Domain string `json:"domain" xml:"domain"`
	ADKIM  string `json:"adkim,omitempty" xml:"adkim"`
	ASPF   string `json:"aspf,omitempty" xml:"aspf"`
	P      string `json:"p" xml:"p"`
	SP     string `json:"sp,omitempty" xml:"sp"`
	Pct    string `json:"pct,omitempty" xml:"pct"`
}

// DMARCRecord is one row of the report: a source address and what
// happened to its messages.
type DMARCRecord struct {
	SourceIP    string `json:"source_ip"`
	Count       int64  `json:"count"`
	Disposition string `json:"disposition"`
	DKIM        string `json:"dkim"`
	SPF         string `json:"spf"`
	HeaderFrom  string `json:"header_from"`
	// Pass: DKIM or SPF passed aligned, so DMARC passed.
	Pass bool `json:"pass"`
}

type xmlFeedback struct {
	Meta struct {
		Org   string `xml:"org_name"`
		Email string `xml:"email"`
		ID    string `xml:"report_id"`
		Range struct {
			Begin int64 `xml:"begin"`
			End   int64 `xml:"end"`
		} `xml:"date_range"`
	} `xml:"report_metadata"`
	Policy  DMARCPolicy `xml:"policy_published"`
	Records []struct {
		Row struct {
			IP     string `xml:"source_ip"`
			Count  int64  `xml:"count"`
			Policy struct {
				Disposition string `xml:"disposition"`
				DKIM        string `xml:"dkim"`
				SPF         string `xml:"spf"`
			} `xml:"policy_evaluated"`
		} `xml:"row"`
		IDs struct {
			HeaderFrom string `xml:"header_from"`
		} `xml:"identifiers"`
	} `xml:"record"`
}

// ReadDMARC reads an aggregate report. A document that is not one (no
// feedback element, no report id) is ErrMail.
func ReadDMARC(b []byte) (*DMARCReport, error) {
	var f xmlFeedback
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = true
	var start xml.StartElement
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, xmlError{"the XML cannot be read as a DMARC report: " + err.Error()}
		}
		if s, ok := tok.(xml.StartElement); ok {
			start = s
			break
		}
	}
	if start.Name.Local != "feedback" {
		return nil, xmlError{fmt.Sprintf("the XML is not a DMARC report: its root is <%s>, not <feedback>", clip(start.Name.Local))}
	}
	if err := d.DecodeElement(&f, &start); err != nil {
		return nil, xmlError{"the XML cannot be read as a DMARC report: " + err.Error()}
	}
	if f.Meta.ID == "" {
		return nil, xmlError{"the XML is not a DMARC report: it has no report_id"}
	}
	r := &DMARCReport{Kind: "dmarc", Org: clip(f.Meta.Org), Email: clip(f.Meta.Email), ReportID: clip(f.Meta.ID), Policy: f.Policy, Records: []DMARCRecord{}}
	if f.Meta.Range.Begin > 0 {
		r.Begin = time.Unix(f.Meta.Range.Begin, 0).UTC().Format(time.RFC3339)
	}
	if f.Meta.Range.End > 0 {
		r.End = time.Unix(f.Meta.Range.End, 0).UTC().Format(time.RFC3339)
	}
	for i, x := range f.Records {
		if i == maxRecords {
			r.Truncated = true
			break
		}
		rec := DMARCRecord{
			SourceIP: clip(x.Row.IP), Count: max(x.Row.Count, 0),
			Disposition: clip(x.Row.Policy.Disposition), DKIM: clip(x.Row.Policy.DKIM), SPF: clip(x.Row.Policy.SPF),
			HeaderFrom: clip(x.IDs.HeaderFrom),
		}
		rec.Pass = rec.DKIM == "pass" || rec.SPF == "pass"
		r.Records = append(r.Records, rec)
		if r.Messages+rec.Count < r.Messages {
			continue // a count that would wrap the total is left out of it
		}
		r.Messages += rec.Count
		if rec.Pass {
			r.Passed += rec.Count
		} else {
			r.Failed += rec.Count
		}
	}
	return r, nil
}

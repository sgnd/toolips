package netx

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// sampleHeaders is the header of a message that passed two servers, with
// a Reply-To of another domain and a DKIM check that failed.
const sampleHeaders = "Received: from mx.example.net (mx.example.net [192.0.2.7])\r\n" +
	"\tby mail.example.org with ESMTPS id abc; Mon, 28 Dec 2026 10:00:30 +0000\r\n" +
	"Received: from laptop (unknown [198.51.100.2])\r\n" +
	"\tby mx.example.net with ESMTPSA id def; Mon, 28 Dec 2026 10:00:00 +0000\r\n" +
	"Authentication-Results: mail.example.org; spf=pass smtp.mailfrom=example.net;\r\n" +
	"\tdkim=fail header.d=example.net; dmarc=pass header.from=example.net\r\n" +
	"DKIM-Signature: v=1; a=rsa-sha256; d=example.net; s=sel1;\r\n" +
	"\th=from:to:subject; bh=abc=; b=def=\r\n" +
	"From: Ann <ann@example.net>\r\n" +
	"To: bob@example.org\r\n" +
	"Reply-To: ann@other.example\r\n" +
	"Return-Path: <bounce@example.net>\r\n" +
	"Subject: =?UTF-8?B?Q2Fmw6kgcGxhbnM=?=\r\n" +
	"Date: Mon, 28 Dec 2026 17:00:00 +0700\r\n" +
	"Message-ID: <1@example.net>\r\n" +
	"\r\n" +
	"Body text that is not read.\r\n"

func TestReadHeaders(t *testing.T) {
	got, err := ReadMail([]byte(sampleHeaders))
	if err != nil {
		t.Fatal(err)
	}
	d30 := int64(30)
	want := &Headers{
		Kind: "headers", From: "Ann <ann@example.net>", To: "bob@example.org", ReplyTo: "ann@other.example",
		ReturnPath: "<bounce@example.net>", Subject: "Café plans", Date: "2026-12-28T10:00:00Z", MessageID: "<1@example.net>",
		Received: []Received{
			{From: "laptop", By: "mx.example.net", With: "ESMTPSA", Date: "2026-12-28T10:00:00Z"},
			{From: "mx.example.net", By: "mail.example.org", With: "ESMTPS", Date: "2026-12-28T10:00:30Z", Delay: &d30},
		},
		Authentication: []AuthCheck{
			{Server: "mail.example.org", Method: "spf", Result: "pass", Detail: "smtp.mailfrom=example.net"},
			{Server: "mail.example.org", Method: "dkim", Result: "fail", Detail: "header.d=example.net"},
			{Server: "mail.example.org", Method: "dmarc", Result: "pass", Detail: "header.from=example.net"},
		},
		DKIM: []DKIMSig{{Domain: "example.net", Selector: "sel1", Algorithm: "rsa-sha256"}},
		Notes: []string{
			"Reply-To is at other.example, From at example.net: replies go to another domain",
			"DKIM is fail (as mail.example.org says)",
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

const sampleDMARC = `<?xml version="1.0" encoding="UTF-8"?>
<feedback>
  <report_metadata><org_name>example.com</org_name><email>dmarc@example.com</email>
    <report_id>r-1</report_id><date_range><begin>1798416000</begin><end>1798502399</end></date_range></report_metadata>
  <policy_published><domain>example.net</domain><adkim>r</adkim><aspf>r</aspf><p>quarantine</p><sp>none</sp><pct>100</pct></policy_published>
  <record><row><source_ip>192.0.2.7</source_ip><count>12</count>
    <policy_evaluated><disposition>none</disposition><dkim>pass</dkim><spf>fail</spf></policy_evaluated></row>
    <identifiers><header_from>example.net</header_from></identifiers></record>
  <record><row><source_ip>203.0.113.9</source_ip><count>3</count>
    <policy_evaluated><disposition>quarantine</disposition><dkim>fail</dkim><spf>fail</spf></policy_evaluated></row>
    <identifiers><header_from>example.net</header_from></identifiers></record>
</feedback>`

func TestReadDMARC(t *testing.T) {
	want := &DMARCReport{
		Kind: "dmarc", Org: "example.com", Email: "dmarc@example.com", ReportID: "r-1",
		Begin: "2026-12-28T00:00:00Z", End: "2026-12-28T23:59:59Z",
		Policy: DMARCPolicy{Domain: "example.net", ADKIM: "r", ASPF: "r", P: "quarantine", SP: "none", Pct: "100"},
		Records: []DMARCRecord{
			{SourceIP: "192.0.2.7", Count: 12, Disposition: "none", DKIM: "pass", SPF: "fail", HeaderFrom: "example.net", Pass: true},
			{SourceIP: "203.0.113.9", Count: 3, Disposition: "quarantine", DKIM: "fail", SPF: "fail", HeaderFrom: "example.net"},
		},
		Messages: 15, Passed: 12, Failed: 3,
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(sampleDMARC))
	_ = zw.Close()
	var zb bytes.Buffer
	z := zip.NewWriter(&zb)
	f, _ := z.Create("example.com!example.net!1798416000!1798502399.xml")
	_, _ = f.Write([]byte(sampleDMARC))
	_ = z.Close()
	for name, in := range map[string][]byte{"xml": []byte(sampleDMARC), "gzip": gz.Bytes(), "zip": zb.Bytes(), "bom": append([]byte("\xef\xbb\xbf\n"), sampleDMARC...)} {
		got, err := ReadMail(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestReadMailRefusals(t *testing.T) {
	var bomb bytes.Buffer
	zw := gzip.NewWriter(&bomb)
	_, _ = zw.Write(make([]byte, MaxUnpacked+1))
	_ = zw.Close()
	var empty bytes.Buffer
	ez := zip.NewWriter(&empty)
	ef, _ := ez.Create("readme.txt")
	_, _ = ef.Write([]byte("no report here"))
	_ = ez.Close()
	for name, c := range map[string]struct {
		in   string
		want error
		text string
	}{
		"not mail":        {"just some words\n", ErrMail, "neither"},
		"no From":         {"Subject: hi\r\n\r\n", ErrMail, "no From"},
		"other XML":       {"<html><body/></html>", ErrXML, "<html>"},
		"broken XML":      {"<feedback><report_metadata>", ErrXML, "cannot be read"},
		"no report id":    {"<feedback></feedback>", ErrXML, "report_id"},
		"an entity":       {`<!DOCTYPE feedback [<!ENTITY x "y">]><feedback>&x;</feedback>`, ErrXML, ""},
		"gzip bomb":       {bomb.String(), ErrTooLarge, ""},
		"zip without xml": {empty.String(), ErrMail, ".xml"},
		"bad gzip":        {"\x1f\x8b\x08junk", ErrMail, "gzip"},
	} {
		_, err := ReadMail([]byte(c.in))
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s: %v, want %v holding %q", name, err, c.want, c.text)
		}
	}
}

// Over maxFields the header is refused; over maxReceived the hops are cut
// and a note says so.
func TestReadHeadersCaps(t *testing.T) {
	many := strings.Repeat("X-A: 1\r\n", maxFields+1) + "From: a@b.example\r\n\r\n"
	if _, err := ReadHeaders([]byte(many)); !errors.Is(err, ErrMail) {
		t.Errorf("too many fields: %v", err)
	}
	hops := strings.Repeat("Received: from a by b; Mon, 28 Dec 2026 10:00:00 +0000\r\n", maxReceived+5) + "From: a@b.example\r\n\r\n"
	h, err := ReadHeaders([]byte(hops))
	if err != nil || len(h.Received) != maxReceived || !strings.Contains(strings.Join(h.Notes, ";"), "105 Received fields") {
		t.Errorf("hops %d, notes %q, %v", len(h.Received), h.Notes, err)
	}
}

// Any bytes as headers: no panic, and a result holds no field over the cap.
func FuzzReadHeaders(f *testing.F) {
	f.Add([]byte(sampleHeaders))
	f.Add([]byte("From: a\r\nReceived: ;\r\n\r\n"))
	f.Add([]byte("Authentication-Results: ;=;dkim=\r\nFrom: =?x?q?=?=\r\n\r\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		h, err := ReadHeaders(b)
		if err != nil {
			return
		}
		for _, s := range []string{h.From, h.To, h.Subject, h.ReplyTo} {
			if len(s) > maxFieldBytes+3 {
				t.Fatalf("a field of %d bytes", len(s))
			}
		}
		if len(h.Received) > maxReceived {
			t.Fatalf("%d hops", len(h.Received))
		}
	})
}

// Any bytes as a DMARC report: no panic; the totals add up.
func FuzzReadDMARC(f *testing.F) {
	f.Add([]byte(sampleDMARC))
	f.Add([]byte("<feedback><report_metadata><report_id>x</report_id></report_metadata><record><row><count>-5</count></row></record></feedback>"))
	f.Add([]byte("<feedback><record><row><count>9223372036854775807</count></row></record><record><row><count>9</count></row></record></feedback>"))
	f.Fuzz(func(t *testing.T, b []byte) {
		r, err := ReadDMARC(b)
		if err != nil {
			return
		}
		if r.Passed+r.Failed != r.Messages || r.Messages < 0 {
			t.Fatalf("totals %d + %d != %d", r.Passed, r.Failed, r.Messages)
		}
	})
}

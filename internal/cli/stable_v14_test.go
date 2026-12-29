//go:build unix

package cli

import (
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"

	"github.com/sgnd/toolips/internal/netx"
	"github.com/sgnd/toolips/internal/netx/netxtest"
)

// The commands that became stable in v1.4.0 keep the names and JSON types of
// their data fields until v2.0.0 (README, section "Stability"). Each command
// runs on a local fixture; every field of its data, nested ones too (an
// array's elements as "[]"), is listed with its JSON type and compared with
// testdata/stable/data-fields-v1.4.0.txt. A field added, renamed, removed or
// retyped fails here. TOOLIPS_GOLDEN=update writes the file from the runs.
// A field a run leaves out (omitempty) is not pinned. Unix only, as the
// snippet exec tests: exec runs the test binary as toolips (TestMain).
func TestStableDataFieldsV14(t *testing.T) {
	fixClock(t, "2026-12-28T10:00:00Z")
	tempConfig(t)
	t.Setenv(runAsToolips, "1")
	asCaller(t, true)
	oldICMP := netx.ListenICMP
	netx.ListenICMP = func() (netx.ICMPConn, bool, error) { return &echoICMP{}, true, nil }
	t.Cleanup(func() { netx.ListenICMP = oldICMP })

	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	pdf := samplePDF(t)
	png, png2 := at("a.png"), at("b.png")
	writeNoisePNG(t, png, 40, 30)
	writeNoisePNG(t, png2, 40, 31)
	qr := at("qr.png")
	mustOK(t, "image", "qr", "create", "hello", "--scale", "3", "--to", qr)
	leaf, _, key, _ := certFiles(t)
	pw := writeText(t, "pw.txt", "correct horse battery staple\n")
	hash := writeText(t, "pw.hash", mustOK(t, "security", "password", "hash", "--password-file", pw, "--algorithm", "bcrypt", "--cost", "10")["hash"].(string)+"\n")
	j := writeText(t, "a.json", `{"items":[{"name":"a","price":12.50},{"name":"b","price":5}],"ok":true}`)
	j2 := writeText(t, "b.json", `{"items":[{"name":"a","price":12.50},{"name":"c","price":5}],"ok":true,"new":null}`)
	jschema := writeText(t, "s.json", `{"type":"object","properties":{"n":{"type":"integer","minimum":1,"maximum":9},"e":{"format":"email"}}}`)
	y := writeText(t, "a.yaml", "# keep\nb: 1\na:\n  - x\n")
	y2 := writeText(t, "b.yaml", "b: 1\na:\n  - x\n  - y\n")
	x := writeText(t, "a.xml", `<feed><e id="1"><t>a</t></e><e id="2"><t>b</t></e></feed>`)
	tm := writeText(t, "a.toml", "z = 1\n[t]\nwhen = 1979-05-27T07:32:00Z\n")
	csv := writeText(t, "a.csv", "id,name,age\n1,ann,30\n2,bob,40\n3,cy,50\n")
	csv2 := writeText(t, "b.csv", "id,name,city\n1,ann,Oslo\n2,bobby,Rome\n4,dee,Bern\n")
	cschema := writeText(t, "c.json", `{"type":"object","properties":{"id":{"const":7},"tag":{"enum":["x"]}}}`)
	chart := writeText(t, "chart.csv", "label,value\na,1\nb,2\n")
	srt := writeText(t, "a.srt", srtFixture)
	notes := writeText(t, "notes.md", "intro\n# A\none\n# B\ntwo\n")
	eml := writeFile(t, "m.eml", "Received: from a.example by b.example with ESMTP; Mon, 28 Dec 2026 10:00:00 +0000\r\n"+
		"Authentication-Results: b.example; spf=fail smtp.mailfrom=a.example\r\n"+
		"From: Ann <ann@a.example>\r\nReply-To: x@c.example\r\nSubject: Hello\r\n\r\nbody\r\n")
	book := at("book.epub")
	writeEPUB(t, book,
		"META-INF/container.xml", `<container><rootfiles><rootfile full-path="content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"content.opf", `<package version="2.0"><metadata><title>Tiny</title><creator>Ann</creator></metadata><manifest><item id="a" href="a.xhtml"/></manifest><spine><itemref idref="a"/></spine></package>`,
		"a.xhtml", `<html><body><h1>Start</h1><p>Words here.</p></body></html>`)
	bookmarks := writeText(t, "b.json", `{"bookmarks": [{"title": "Start", "page": 1}]}`)
	form := writeText(t, "v.json", `{"name": "Grace Hopper", "agree": true}`)
	// The name servers of the zone (127.0.0.1) are asked on the fake's port,
	// so the answer does not depend on a DNS server of the machine.
	dns := netxtest.Serve(t, netxtest.Zone{NSCount: 2, Serial: 3, Signed: true})
	oldNSPort := netx.NSPort
	_, netx.NSPort, _ = net.SplitHostPort(dns)
	t.Cleanup(func() { netx.NSPort = oldNSPort })
	web, _ := webSite(t, true)
	smtp := smtpServer(t, "220 test.example ESMTP")
	// ip list and port list ask only a port this test listens on, never the
	// ports the machine happens to have open.
	open := listener(t)
	openPort, _ := strconv.Atoi(open)
	oldSweep := netx.SweepPorts
	netx.SweepPorts = []int{openPort}
	t.Cleanup(func() { netx.SweepPorts = oldSweep })

	cases := [][]string{
		{"document", "pdf", "check", pdf},
		{"document", "pdf", "resize", pdf, "--paper", "A4", "--to", at("r.pdf")},
		{"document", "pdf", "crop", pdf, "--margin", "10", "--to", at("c.pdf")},
		{"document", "pdf", "strip", pdf, "--to", at("s.pdf")},
		{"document", "pdf", "image", "list", pdf},
		{"document", "pdf", "bookmark", "list", pdf},
		{"document", "pdf", "bookmark", "edit", pdf, "--from", bookmarks, "--to", at("b.pdf")},
		{"document", "pdf", "attachment", "list", pdf},
		{"document", "pdf", "attachment", "extract", pdf, "--to-dir", at("att")},
		{"document", "pdf", "form", "show", pdf},
		{"document", "pdf", "form", "edit", pdf, "--from", form, "--to", at("f.pdf")},
		{"document", "markdown", "convert", markupFixtures + "doc.md", "--to", at("doc.html")},
		{"document", "markdown", "format", markupFixtures + "doc.md"},
		{"document", "html", "read", markupFixtures + "doc.html"},
		{"document", "html", "convert", markupFixtures + "doc.html", "--to", at("doc.md")},
		{"document", "html", "format", markupFixtures + "doc.html"},
		{"document", "mail", "read", markupFixtures + "message.eml"},
		{"document", "mail", "extract", markupFixtures + "message.eml", "--to-dir", at("mail")},
		{"document", "ebook", "read", book},
		{"image", "compare", png, png2},
		{"image", "qr", "read", qr},
		{"image", "barcode", "create", "TOOLIPS", "--to", at("bar.png")},
		{"image", "icon", "create", png, "--to", at("i.ico")},
		{"image", "chart", "create", chart, "--to", at("chart.svg")},
		{"image", "color", "convert", "#336699"},
		{"image", "color", "extract", png},
		{"network", "dns", "check", "example.test", "--server", dns, "--timeout", "500ms"},
		{"network", "domain", "check", "example.test", "--server", dns},
		{"network", "ip", "list", "127.0.0.1/32", "--yes", "--timeout", "300ms"},
		{"network", "port", "list", "127.0.0.1", "--ports", open},
		{"network", "route", "show", "127.0.0.1"},
		{"network", "email", "read", eml},
		{"network", "email", "test", "127.0.0.1", "--port", smtp},
		{"web", "page", "read", web.URL + "/dir/page"},
		{"web", "page", "extract", web.URL + "/dir/page"},
		{"web", "page", "check", web.URL + "/dir/page"},
		{"web", "site", "list", web.URL + "/"},
		{"security", "password", "check", "--password-file", pw, "--hash-file", hash},
		{"security", "password", "hash", "--password-file", pw},
		{"security", "certificate", "show", leaf},
		{"security", "certificate", "check", leaf, "--private-key", key},
		{"security", "certificate", "convert", leaf, "--format", "der", "--to", at("leaf.der")},
		{"text", "edit", " b \nA\n b \n", "--trim", "--unique", "--sort"},
		{"text", "query", `o(\w)`, "foo\nbor"},
		{"text", "split", "--file", notes, "--headings"},
		{"text", "create", "lorem", "--words", "3"},
		{"video", "subtitle", "convert", srt, "--format", "vtt"},
		{"video", "subtitle", "edit", srt, "--shift", "1s"},
		{"time", "show", "--zone", "UTC"},
		{"time", "convert", "2026-12-28 09:30", "--in", "Asia/Jakarta", "--zone", "UTC"},
		{"time", "compare", "2026-03-07 12:00", "2026-03-08 12:00", "--in", "America/New_York"},
		{"time", "cron", "show", "0 9 * * mon-fri", "--zone", "UTC", "--count", "2"},
		{"number", "convert", "2026"},
		{"number", "unit", "convert", "5 km", "mi"},
		{"data", "json", "show", j},
		{"data", "json", "query", "$.items[*].name", j},
		{"data", "json", "compare", j, j2},
		{"data", "json", "create", jschema, "--seed", "42"},
		{"data", "yaml", "format", y},
		{"data", "yaml", "check", y},
		{"data", "yaml", "compare", y, y2},
		{"data", "xml", "format", x},
		{"data", "xml", "check", x},
		{"data", "xml", "convert", x, "--format", "json"},
		{"data", "xml", "query", "//e/@id", x},
		{"data", "toml", "format", tm},
		{"data", "toml", "check", tm},
		{"data", "toml", "convert", tm, "--format", "json"},
		{"data", "csv", "format", csv},
		{"data", "csv", "check", csv},
		{"data", "csv", "edit", csv, "--drop", "age"},
		{"data", "csv", "split", csv, "--rows", "2", "--to-dir", at("parts")},
		{"data", "csv", "compare", csv, csv2, "--key", "id"},
		{"data", "csv", "create", cschema, "--count", "2", "--seed", "1"},
		{"snippet", "create", "sums", "--step", "file hash"},
		{"snippet", "edit", "sums", "--step", "file hash --algo md5"},
		{"snippet", "exec", "sums", notes},
		{"snippet", "list"},
		{"snippet", "show", "sums"},
		{"snippet", "rename", "sums", "small"},
		{"snippet", "remove", "small"},
		{"config", "set", "pretty", "true"},
		{"config", "get", "pretty"},
		{"config", "show"},
	}
	var got []string
	for _, args := range cases {
		name := commandName(args)
		code, env := runFailure(t, append(args, "-o", "json"))
		data, ok := env["data"].(map[string]any)
		if code != 0 || !ok {
			t.Errorf("%s: exit %d, error %v", name, code, env["error"])
			continue
		}
		fields := map[string]string{}
		walkFields("", data, fields)
		var lines []string
		for k, v := range fields {
			lines = append(lines, name+"\t"+k+" "+v)
		}
		sort.Strings(lines)
		got = append(got, lines...)
	}
	text := strings.Join(got, "\n") + "\n"
	p := filepath.Join("testdata", "stable", "data-fields-v1.4.0.txt")
	if os.Getenv("TOOLIPS_GOLDEN") == "update" {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if text != string(want) {
		a, b := lineSet(text), lineSet(string(want))
		for l := range a {
			if !b[l] {
				t.Errorf("new or changed field: %s", l)
			}
		}
		for l := range b {
			if !a[l] {
				t.Errorf("missing field: %s", l)
			}
		}
	}
}

// commandName is the longest start of args that names a command of the table.
func commandName(args []string) string {
	best := ""
	for _, c := range caps {
		var w []string
		for _, p := range []string{c.Type, c.Kind, c.Area, c.Verb} {
			if p != "" {
				w = append(w, p)
			}
		}
		if len(w) <= len(args) && strings.Join(w, " ") == strings.Join(args[:len(w)], " ") && len(w) > len(strings.Fields(best)) {
			best = strings.Join(w, " ")
		}
	}
	return best
}

// walkFields lists every field under path with its JSON type. A field that
// holds different types in different elements of an array (a value of any
// type, such as a JSON query match) is "any".
func walkFields(path string, v any, into map[string]string) {
	put := func(p, typ string) {
		if old, seen := into[p]; seen && old != typ {
			typ = "any"
		}
		into[p] = typ
	}
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			p := k
			if path != "" {
				p = path + "." + k
			}
			put(p, jsonType(e))
			if p != "steps[].data" { // snippet exec: a step's data is that command's own
				walkFields(p, e, into)
			}
		}
	case []any:
		for _, e := range x {
			put(path+"[]", jsonType(e))
			walkFields(path+"[]", e, into)
		}
	}
}

func lineSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		m[l] = true
	}
	return m
}

// echoICMP answers every echo request at once, as a host one hop away.
type echoICMP struct {
	pending [][]byte
	from    []net.Addr
}

func (f *echoICMP) SetTTL(int) error                { return nil }
func (f *echoICMP) SetReadDeadline(time.Time) error { return nil }
func (f *echoICMP) Close() error                    { return nil }

func (f *echoICMP) WriteTo(b []byte, dst net.Addr) (int, error) {
	m, err := icmp.ParseMessage(1, b)
	if err != nil {
		return 0, err
	}
	echo := m.Body.(*icmp.Echo)
	reply, _ := (&icmp.Message{Type: ipv4.ICMPTypeEchoReply, Body: &icmp.Echo{ID: echo.ID, Seq: echo.Seq}}).Marshal(nil)
	f.pending = append(f.pending, reply)
	f.from = append(f.from, dst)
	return len(b), nil
}

func (f *echoICMP) ReadFrom(b []byte) (int, net.Addr, error) {
	if len(f.pending) == 0 {
		return 0, nil, os.ErrDeadlineExceeded
	}
	n := copy(b, f.pending[0])
	from := f.from[0]
	f.pending, f.from = f.pending[1:], f.from[1:]
	return n, from, nil
}

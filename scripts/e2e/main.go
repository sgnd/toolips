// e2e checks the JSON that scripts/e2e.sh gets from the toolips binary. It
// is a Go program so the script needs no jq or Python on any system.
//
//	e2e result OK CODE SEEN < out.json   # one JSON object; ok is OK (true or false); error.code is CODE ("-" for none); the command id is added to SEEN
//	e2e missing SCHEMA SEEN              # print each command id of `toolips schema` (in SCHEMA) that SEEN lacks; exit 1 when one is missing
//	e2e silent SECONDS                   # listen on TCP and UDP on 127.0.0.1 and never answer, for SECONDS; print "TCP_ADDR UDP_ADDR" first
//	e2e certs DIR                        # write the fixed test certificates and keys into DIR: leaf.pem, chain.pem, leaf.key, other.key
//	e2e pdfs DIR                         # write the test PDF of pdftest.Sample into DIR as sample.pdf
//	e2e servers SECONDS                  # a DNS server of the test zone, a mail server, a web site and a DNS server that answers SERVFAIL on 127.0.0.1, for SECONDS; print "DNS_ADDR SMTP_ADDR WEB_ADDR FAILING_DNS_ADDR" first
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sgnd/toolips/internal/certx/certtest"
	"github.com/sgnd/toolips/internal/netx/netxtest"
	"github.com/sgnd/toolips/internal/pdfx/pdftest"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout io.Writer) error {
	switch {
	case len(args) == 4 && args[0] == "result":
		id, err := checkResult(stdin, args[1], args[2])
		if err != nil {
			return err
		}
		return appendLine(args[3], id)
	case len(args) == 3 && args[0] == "missing":
		return missing(args[1], args[2], stdout)
	case len(args) == 2 && args[0] == "silent":
		secs, err := strconv.Atoi(args[1])
		if err != nil || secs < 1 {
			return fmt.Errorf("SECONDS must be a whole number above 0, not %q", args[1])
		}
		return silent(time.Duration(secs)*time.Second, stdout)
	case len(args) == 2 && args[0] == "certs":
		return certs(args[1])
	case len(args) == 2 && args[0] == "pdfs":
		return os.WriteFile(filepath.Join(args[1], "sample.pdf"), pdftest.Sample(), 0o644)
	case len(args) == 2 && args[0] == "servers":
		secs, err := strconv.Atoi(args[1])
		if err != nil || secs < 1 {
			return fmt.Errorf("SECONDS must be a whole number above 0, not %q", args[1])
		}
		return servers(time.Duration(secs)*time.Second, stdout)
	}
	return errors.New("usage: e2e result OK CODE SEEN | e2e missing SCHEMA SEEN | e2e silent SECONDS | e2e certs DIR | e2e pdfs DIR | e2e servers SECONDS")
}

// certs writes the fixed certificate set of the tests: made at each run,
// so no key is kept in the repository.
func certs(dir string) error {
	s := certtest.New()
	for name, b := range map[string][]byte{
		"leaf.pem":  certtest.CertPEM(s.Leaf),
		"chain.pem": append(certtest.CertPEM(s.Leaf), certtest.CertPEM(s.CA)...),
		"leaf.key":  certtest.KeyPEM(s.LeafKey),
		"other.key": certtest.KeyPEM(certtest.Key(9)),
	} {
		if err := os.WriteFile(dir+"/"+name, b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// servers runs the test zone of netxtest (example.test with two name
// servers, missing.test that does not exist), its small mail server, a
// small web site and a DNS server that answers SERVFAIL on this computer
// for d, and prints the four addresses on one line first.
func servers(d time.Duration, stdout io.Writer) error {
	dnsAddr, stopDNS, err := netxtest.Start(netxtest.Zone{NSCount: 2, Serial: 1})
	if err != nil {
		return fmt.Errorf("the DNS server: %w", err)
	}
	defer stopDNS()
	smtpAddr, stopSMTP, err := netxtest.StartSMTP()
	if err != nil {
		return fmt.Errorf("the mail server: %w", err)
	}
	defer stopSMTP()
	web := httptest.NewServer(webSite())
	defer web.Close()
	failAddr, stopFail, err := netxtest.StartFailing()
	if err != nil {
		return fmt.Errorf("the failing DNS server: %w", err)
	}
	defer stopFail()
	if _, err := fmt.Fprintln(stdout, dnsAddr, smtpAddr, web.Listener.Addr(), failAddr); err != nil {
		return err
	}
	time.Sleep(d)
	return nil
}

// webSite is the site of the web checks: a robots.txt that disallows
// /private, no sitemap, three pages that link to each other, a redirect to
// another host and a JSON file.
func webSite() http.Handler {
	mux := http.NewServeMux()
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, body)
		}
	}
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "User-agent: *\nDisallow: /private\n")
	})
	mux.HandleFunc("/sitemap.xml", http.NotFound)
	mux.HandleFunc("/{$}", page(`<!doctype html><html lang="en"><head><title>Home</title><meta name="description" content="A made-up site."></head>`+
		`<body><nav><a href="/">Home</a></nav><main><h1>Home</h1><p>See <a href="/about">about</a> and <a href="/private/x">private</a>.</p></main></body></html>`))
	mux.HandleFunc("/about", page(`<title>About</title><main><h1>About</h1><ul><li>one</li><li>two</li></ul><a href="/">Home</a></main>`))
	mux.HandleFunc("/private/", page(`<title>Private</title>`))
	mux.HandleFunc("/away", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://other.invalid/", http.StatusFound)
	})
	mux.HandleFunc("/data.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"a":1}`)
	})
	return mux
}

// silent is a host that never answers, for the timeout checks: a TCP
// listener that accepts and keeps each connection without a word, and a
// UDP socket that reads DNS questions and drops them. It prints both
// addresses on one line, then holds them for d.
func silent(d time.Duration, stdout io.Writer) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer pc.Close()
	// The connections are held, and closed at the end, so none is closed
	// before the client gives up.
	var mu sync.Mutex
	var held []net.Conn
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			c.Close()
		}
	}()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, c)
			mu.Unlock()
		}
	}()
	go func() {
		buf := make([]byte, 512)
		for {
			if _, _, err := pc.ReadFrom(buf); err != nil {
				return
			}
		}
	}()
	if _, err := fmt.Fprintln(stdout, ln.Addr().String(), pc.LocalAddr().String()); err != nil {
		return err
	}
	time.Sleep(d)
	return nil
}

// envelope is the part of every JSON answer of toolips that the check reads.
type envelope struct {
	OK      *bool  `json:"ok"`
	Command string `json:"command"`
	Error   *struct {
		Code string `json:"code"`
	} `json:"error"`
}

// checkResult reads exactly one JSON object from r and checks its ok and
// error.code. It returns the command id the object names.
func checkResult(r io.Reader, wantOK, wantCode string) (string, error) {
	if wantOK != "true" && wantOK != "false" {
		return "", fmt.Errorf("OK must be true or false, not %q", wantOK)
	}
	dec := json.NewDecoder(r)
	var e envelope
	if err := dec.Decode(&e); err != nil {
		return "", fmt.Errorf("the output is not JSON: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", errors.New("the output holds more than one JSON value")
	}
	if e.OK == nil {
		return "", errors.New("the output has no ok field")
	}
	if got := fmt.Sprint(*e.OK); got != wantOK {
		return "", fmt.Errorf("ok is %s, want %s", got, wantOK)
	}
	gotCode := "-"
	if e.Error != nil {
		gotCode = e.Error.Code
	}
	if gotCode != wantCode {
		return "", fmt.Errorf("error code is %s, want %s", gotCode, wantCode)
	}
	if e.Command == "" {
		return "", errors.New("the output names no command")
	}
	return e.Command, nil
}

func appendLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(f, line); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// missing prints the ids in the schema file that the seen file lacks.
func missing(schemaPath, seenPath string, stdout io.Writer) error {
	b, err := os.ReadFile(schemaPath)
	if err != nil {
		return err
	}
	var schema struct {
		Data struct {
			Commands []struct {
				ID string `json:"id"`
			} `json:"commands"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &schema); err != nil {
		return fmt.Errorf("%s: %v", schemaPath, err)
	}
	if len(schema.Data.Commands) == 0 {
		return fmt.Errorf("%s lists no commands", schemaPath)
	}
	seen := map[string]bool{}
	f, err := os.Open(seenPath)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		seen[strings.TrimSpace(sc.Text())] = true
	}
	if err := sc.Err(); err != nil {
		return err
	}
	var lost []string
	for _, c := range schema.Data.Commands {
		if !seen[c.ID] {
			lost = append(lost, c.ID)
			fmt.Fprintln(stdout, c.ID)
		}
	}
	if len(lost) > 0 {
		return fmt.Errorf("%d commands were not run", len(lost))
	}
	return nil
}

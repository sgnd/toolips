package cli

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/netx"
	"github.com/sgnd/toolips/internal/netx/netxtest"
	"github.com/sgnd/toolips/internal/out"
)

// The network commands of batch 2, through the command line. Every server
// they reach is on this computer: no test uses the network.

func writeFile(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEmailReadHeadersText(t *testing.T) {
	p := writeFile(t, "m.eml", "Received: from a.example by b.example with ESMTP; Mon, 28 Dec 2026 10:00:00 +0000\r\n"+
		"Authentication-Results: b.example; spf=fail smtp.mailfrom=a.example\r\n"+
		"From: Ann <ann@a.example>\r\nReply-To: x@c.example\r\nSubject: Hello\r\n\r\nbody\r\n")
	code, text := runText(t, []string{"network", "email", "read", p})
	want := "From:        Ann <ann@a.example>\n" +
		"Reply-To:    x@c.example\n" +
		"Subject:     Hello\n" +
		"hop 1: from a.example by b.example with ESMTP, 2026-12-28T10:00:00Z\n" +
		"spf=fail (b.example)\n" +
		"note: Reply-To is at c.example, From at a.example: replies go to another domain\n" +
		"note: SPF is fail (as b.example says)\n"
	if code != 0 || text != want {
		t.Errorf("exit %d, text:\n%s\nwant:\n%s", code, text, want)
	}
}

func TestEmailReadDMARCText(t *testing.T) {
	p := writeFile(t, "r.xml", `<feedback><report_metadata><org_name>rep.example</org_name><report_id>9</report_id>`+
		`<date_range><begin>1798416000</begin><end>1798502399</end></date_range></report_metadata>`+
		`<policy_published><domain>a.example</domain><p>reject</p></policy_published>`+
		`<record><row><source_ip>192.0.2.1</source_ip><count>4</count><policy_evaluated><disposition>none</disposition><dkim>pass</dkim><spf>pass</spf></policy_evaluated></row></record>`+
		`</feedback>`)
	code, text := runText(t, []string{"network", "email", "read", p})
	want := "DMARC report 9 from rep.example, 2026-12-28T00:00:00Z to 2026-12-28T23:59:59Z\n" +
		"policy of a.example: p=reject\n" +
		"  192.0.2.1  4  none  dkim pass, spf pass\n" +
		"4 messages: 4 passed, 0 failed\n"
	if code != 0 || text != want {
		t.Errorf("exit %d, text:\n%s\nwant:\n%s", code, text, want)
	}
}

func TestEmailReadRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		code string
	}{
		"not mail":   {"hello\n", "DATA_UNSUPPORTED"},
		"broken XML": {"<feedback><x>", "XML_INVALID"},
		"other XML":  {"<html/>", "XML_INVALID"},
	} {
		code, env := runFailure(t, []string{"network", "email", "read", writeFile(t, "in", c.body), "-o", "json"})
		if e := errOf(env); code != 2 || e["code"] != c.code {
			t.Errorf("%s: exit %d, error %v; want %s", name, code, e, c.code)
		}
	}
	code, env := runFailure(t, []string{"network", "email", "read", filepath.Join(t.TempDir(), "none.eml"), "-o", "json"})
	if e := errOf(env); code != 3 || e["code"] != "INPUT_NOT_FOUND" {
		t.Errorf("a missing file: exit %d, error %v", code, e)
	}
}

func TestDomainCheckText(t *testing.T) {
	srv := netxtest.Serve(t, netxtest.Zone{NSCount: 2})
	for domain, want := range map[string]string{
		"example.test": "example.test  available: no\n  the name has name servers: it is registered\n  NS ns1.example.test\n  NS ns2.example.test\n",
		"missing.test": "missing.test  available: likely\n  the name does not exist in DNS; a name can be registered without name servers, so only the registry can say for sure\n",
	} {
		code, text := runText(t, []string{"network", "domain", "check", domain, "--server", srv})
		if code != 0 || text != want {
			t.Errorf("%s: exit %d, text:\n%s\nwant:\n%s", domain, code, text, want)
		}
	}
}

// dns check through the command: the resolver answers; the name servers
// it names (127.0.0.1, port 53 here) are reported in the problems when they
// do not answer, and the command still succeeds.
func TestDNSCheckCommand(t *testing.T) {
	srv := netxtest.Serve(t, netxtest.Zone{NSCount: 2, Serial: 3, Signed: true})
	code, env := runFailure(t, []string{"network", "dns", "check", "example.test", "--server", srv, "--timeout", "500ms", "-o", "json"})
	d := dataOf(env)
	if code != 0 || d["domain"] != "example.test" || len(d["ns"].([]any)) != 2 {
		t.Fatalf("exit %d, envelope %v", code, env)
	}
	if code, env := runFailure(t, []string{"network", "dns", "check", "missing.test", "--server", srv, "-o", "json"}); code != 3 || errOf(env)["code"] != "DOMAIN_NOT_FOUND" {
		t.Errorf("a missing domain: exit %d, %v", code, errOf(env))
	}
}

// Every DNS command with a server that refuses or does not exist.
func TestNewDNSCommandsUnreachable(t *testing.T) {
	for _, args := range [][]string{{"dns", "check", "example.test"}, {"domain", "check", "example.test"}} {
		code, env := runFailure(t, append(append([]string{"network"}, args...), "--server", "127.0.0.1:"+closedPort(t), "--timeout", "1s", "-o", "json"))
		if c := errOf(env)["code"]; code != 4 && code != 7 || (c != "HOST_UNREACHABLE" && c != "HOST_TIMEOUT") {
			t.Errorf("%v: exit %d, error %v", args, code, errOf(env))
		}
	}
}

// listener is a local TCP port that takes connections.
func listener(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	_, p, _ := net.SplitHostPort(l.Addr().String())
	return p
}

// port list of this computer runs for an agent; of another host it stops
// before any connection.
func TestPortList(t *testing.T) {
	asCaller(t, true)
	open, closed := listener(t), closedPort(t)
	code, text := runText(t, []string{"network", "port", "list", "127.0.0.1", "--ports", closed + "," + open})
	want := "127.0.0.1 (127.0.0.1): 1 open, 1 closed, 0 silent of 2\n  " + open + " open\n"
	if code != 0 || text != want {
		t.Errorf("exit %d, text:\n%s\nwant:\n%s", code, text, want)
	}
	code, env := runFailure(t, []string{"network", "port", "list", "192.0.2.1", "-o", "json"})
	if e := errOf(env); code != out.ExitRequired || e["code"] != "CONFIRM_REQUIRED" || !strings.Contains(e["hint"].(string), "--yes") {
		t.Errorf("another host: exit %d, error %v", code, e)
	}
	code, env = runFailure(t, []string{"network", "port", "list", "127.0.0.1", "--ports", "0", "-o", "json"})
	if code != 2 || errOf(env)["code"] != "USAGE" {
		t.Errorf("port 0: exit %d, %v", code, errOf(env))
	}
}

func TestIPList(t *testing.T) {
	asCaller(t, true)
	code, env := runFailure(t, []string{"network", "ip", "list", "127.0.0.0/30", "-o", "json"})
	if e := errOf(env); code != out.ExitRequired || e["code"] != "CONFIRM_REQUIRED" {
		t.Errorf("no --yes: exit %d, error %v", code, e)
	}
	code, env = runFailure(t, []string{"network", "ip", "list", "127.0.0.0/30", "--dry-run", "-o", "json"})
	meta, _ := env["meta"].(map[string]any)
	if need, _ := meta["would_need"].([]any); code != 0 || len(need) != 1 || need[0] != "--yes" {
		t.Errorf("dry run: exit %d, meta %v", code, meta)
	}
	open := listener(t)
	old := netx.SweepPorts
	n, _ := strconv.Atoi(open)
	netx.SweepPorts = []int{n}
	defer func() { netx.SweepPorts = old }()
	code, env = runFailure(t, []string{"network", "ip", "list", "127.0.0.0/30", "--yes", "--timeout", "300ms", "-o", "json"})
	devs, _ := dataOf(env)["devices"].([]any)
	if code != 0 || len(devs) == 0 || devs[0].(map[string]any)["address"] != "127.0.0.1" {
		t.Errorf("exit %d, data %v", code, dataOf(env))
	}
	for _, r := range []string{"8.8.8.0/24", "10.0.0.0/8", "fd00::/64", "x"} {
		if code, env := runFailure(t, []string{"network", "ip", "list", r, "--yes", "-o", "json"}); code != 2 || errOf(env)["code"] != "USAGE" {
			t.Errorf("%s: exit %d, %v", r, code, errOf(env))
		}
	}
}

func TestRouteShow(t *testing.T) {
	old := netx.ListenICMP
	netx.ListenICMP = func() (netx.ICMPConn, bool, error) { return nil, false, netx.ErrICMP }
	defer func() { netx.ListenICMP = old }()
	code, env := runFailure(t, []string{"network", "route", "show", "127.0.0.1", "-o", "json"})
	if e := errOf(env); code != 1 || e["code"] != "COMMAND_FAILED" || !strings.Contains(e["hint"].(string), "ping_group_range") {
		t.Errorf("no ICMP: exit %d, error %v", code, e)
	}
	for _, args := range [][]string{{"--hops", "0"}, {"--hops", "65"}, {"--probes", "0"}} {
		if code, env := runFailure(t, append([]string{"network", "route", "show", "127.0.0.1", "-o", "json"}, args...)); code != 2 || errOf(env)["code"] != "USAGE" {
			t.Errorf("%v: exit %d, %v", args, code, errOf(env))
		}
	}
	if code, env := runFailure(t, []string{"network", "route", "show", "::1", "-o", "json"}); code != 2 || errOf(env)["code"] != "USAGE" {
		t.Errorf("IPv6: exit %d, %v", code, errOf(env))
	}
}

// smtpServer answers a greeting, EHLO and QUIT, and fails the test on any
// other command: the default email test sends nothing.
func smtpServer(t *testing.T, greeting string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		_, _ = c.Write([]byte(greeting + "\r\n"))
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			switch v := strings.ToUpper(strings.Fields(line + " x")[0]); v {
			case "EHLO":
				_, _ = c.Write([]byte("250-test.example hello\r\n250 SIZE 1000\r\n"))
			case "QUIT":
				_, _ = c.Write([]byte("221 bye\r\n"))
				return
			default:
				t.Errorf("the test sent %q", strings.TrimSpace(line))
				_, _ = c.Write([]byte("500 no\r\n"))
			}
		}
	}()
	_, p, _ := net.SplitHostPort(l.Addr().String())
	return p
}

func TestEmailTest(t *testing.T) {
	port := smtpServer(t, "220 test.example ESMTP")
	code, text := runText(t, []string{"network", "email", "test", "127.0.0.1", "--port", port})
	want := "127.0.0.1:" + port + "  test.example ESMTP\n  extensions: SIZE 1000\n  problem: no STARTTLS: mail to this server travels unencrypted\n"
	if code != 0 || text != want {
		t.Errorf("exit %d, text:\n%s\nwant:\n%s", code, text, want)
	}
	port = smtpServer(t, "HTTP/1.1 400 Bad Request")
	code, env := runFailure(t, []string{"network", "email", "test", "127.0.0.1", "--port", port, "-o", "json"})
	if e := errOf(env); code != 5 || e["code"] != "SMTP_FAILED" {
		t.Errorf("not SMTP: exit %d, error %v", code, e)
	}
	code, env = runFailure(t, []string{"network", "email", "test", "127.0.0.1", "--port", closedPort(t), "-o", "json"})
	if e := errOf(env); code != 4 || e["code"] != "HOST_UNREACHABLE" {
		t.Errorf("a closed port: exit %d, error %v", code, e)
	}
}

// A mail server test that stops on an error never prints "no problems
// found": not for a server that is no mail server, one that cannot be
// reached, nor a TLS handshake (--tls) that fails.
func TestEmailTestFailureHasNoCleanVerdict(t *testing.T) {
	for _, c := range []struct {
		name string
		args func() []string
		code int
		err  string
	}{
		{"not a mail server", func() []string { return []string{"--port", smtpServer(t, "HTTP/1.1 400 Bad Request")} }, 5, "SMTP_FAILED"},
		{"a closed port", func() []string { return []string{"--port", closedPort(t)} }, 4, "HOST_UNREACHABLE"},
		{"--tls on a plain server", func() []string { return []string{"--port", plainServer(t), "--tls", "--timeout", "2s"} }, 5, "SMTP_FAILED"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, so, se := runTextErr(t, append([]string{"network", "email", "test", "127.0.0.1"}, c.args()...))
			if code != c.code || strings.Contains(so, "no problems found") || !strings.Contains(se, c.err) {
				t.Errorf("exit %d, stdout:\n%s\nstderr:\n%s\nwant exit %d, %s and no clean verdict", code, so, se, c.code, c.err)
			}
			code, env := runFailure(t, append([]string{"network", "email", "test", "127.0.0.1", "-o", "json"}, c.args()...))
			if code != c.code || env["ok"] != false || errOf(env)["code"] != c.err {
				t.Errorf("json: exit %d, envelope %v", code, env)
			}
		})
	}
}

// plainServer accepts connections and answers each first line with a line
// that is not TLS.
func plainServer(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = c.Write([]byte("220 plain text, no TLS\r\n"))
				_, _ = bufio.NewReader(c).ReadString('\n')
			}()
		}
	}()
	_, p, _ := net.SplitHostPort(l.Addr().String())
	return p
}

// No message is sent without --send, --sender and --recipient together,
// and an agent needs --yes; the stops come before any connection.
func TestEmailTestSendStops(t *testing.T) {
	asCaller(t, true)
	port := closedPort(t)
	for _, args := range [][]string{
		{"--send"},
		{"--recipient", "a@b.example"},
		{"--send", "--sender", "me@a.example"},
		{"--send", "--sender", "Me <me@a.example>", "--recipient", "a@b.example"},
		{"--send", "--sender", "me@a.example", "--recipient", "a@b.example\r\nRCPT TO:<x@y>"},
		{"--port", "x"},
		{"--helo", "x\r\nMAIL FROM:<a@b>"},
		{"--helo", ""},
	} {
		code, env := runFailure(t, append([]string{"network", "email", "test", "127.0.0.1", "--port", port, "-o", "json"}, args...))
		if code != 2 || errOf(env)["code"] != "USAGE" {
			t.Errorf("%q: exit %d, %v; want USAGE", args, code, errOf(env))
		}
	}
	code, env := runFailure(t, []string{"network", "email", "test", "127.0.0.1", "--port", port, "--send", "--sender", "me@a.example", "--recipient", "a@b.example", "-o", "json"})
	if e := errOf(env); code != out.ExitRequired || e["code"] != "CONFIRM_REQUIRED" {
		t.Errorf("--send without --yes: exit %d, error %v", code, e)
	}
}

func TestEmailReadKeepsEachValueOnOneLine(t *testing.T) {
	// The subject decodes to "hi", a carriage return, a line feed and
	// "X-Other: 1"; the text form keeps it on the Subject line.
	p := writeFile(t, "m.eml", "From: a@a.example\r\nSubject: =?utf-8?b?aGkNClgtT3RoZXI6IDE=?=\r\n\r\nbody\r\n")
	code, text := runText(t, []string{"network", "email", "read", p})
	want := "From:        a@a.example\n" +
		`Subject:     hi\r\nX-Other: 1` + "\n"
	if code != 0 || text != want {
		t.Errorf("exit %d, text:\n%s\nwant:\n%s", code, text, want)
	}
	code, env := runFailure(t, []string{"network", "email", "read", p, "-o", "json"})
	if got := dataOf(env)["subject"]; code != 0 || got != "hi\r\nX-Other: 1" {
		t.Errorf("exit %d, subject %q; want it as decoded", code, got)
	}
}

func TestPortListHelpNamesItsPace(t *testing.T) {
	long := portList().Long
	if !strings.Contains(long, "and 16 to any other host") || !strings.Contains(long, "terms of use") {
		t.Errorf("help:\n%s", long)
	}
}

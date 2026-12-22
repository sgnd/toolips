package secx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/sgnd/toolips/internal/out"
)

// Resolver is the part of net.Resolver that CheckDNS uses; tests pass a fake.
type Resolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

// DNSCheck is what a domain publishes for web and mail, and which mail
// records are missing or published more than once.
type DNSCheck struct {
	Domain   string   `json:"domain"`
	A        []string `json:"a"`
	AAAA     []string `json:"aaaa"`
	MX       []MXHost `json:"mx"`
	SPF      []string `json:"spf"`
	DMARC    string   `json:"dmarc,omitempty"`
	Problems []string `json:"problems"`
	NotFound bool     `json:"not_found,omitempty"`
	Error    string   `json:"error,omitempty"`
	// Err is the lookup error behind Error, for the caller to class it.
	Err error `json:"-"`
}

// MXHost is one mail server and its preference (lower is tried first).
type MXHost struct {
	Host string `json:"host"`
	Pref uint16 `json:"pref"`
}

func (d DNSCheck) Text() string { return d.render(true, true, true) }

// RecordsText shows the records only: what `network dns show` prints.
func (d DNSCheck) RecordsText() string { return d.render(true, true, false) }

// MailText shows the mail records and the facts mailProblems states about
// them: what `network email check` prints.
func (d DNSCheck) MailText() string { return d.render(false, true, true) }

func (d DNSCheck) render(web, mail, problems bool) string {
	if d.Error != "" {
		return fmt.Sprintf("%s  FAIL  %s\n", out.SafeText(d.Domain), out.SafeText(d.Error))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", out.SafeText(d.Domain))
	line := func(name string, vals []string) {
		if len(vals) == 0 {
			fmt.Fprintf(&b, "  %-6s -\n", name)
			return
		}
		for _, v := range vals {
			fmt.Fprintf(&b, "  %-6s %s\n", name, out.SafeText(v))
		}
	}
	if web {
		line("A", d.A)
		line("AAAA", d.AAAA)
	}
	if mail {
		var mx []string
		for _, m := range d.MX {
			if m.Host == "" {
				mx = append(mx, fmt.Sprintf("%d . (null MX: the domain publishes that it accepts no mail, RFC 7505)", m.Pref))
				continue
			}
			mx = append(mx, fmt.Sprintf("%d %s", m.Pref, m.Host))
		}
		line("MX", mx)
		line("SPF", d.SPF)
		var dmarc []string
		if d.DMARC != "" {
			dmarc = []string{d.DMARC}
		}
		line("DMARC", dmarc)
	}
	if problems {
		for _, p := range d.Problems {
			fmt.Fprintf(&b, "  %-6s %s\n", "fact", out.SafeText(p))
		}
	}
	return b.String()
}

// CheckDNS looks up domain with r (the system resolver when nil).
func CheckDNS(domain string, r Resolver, timeout time.Duration) DNSCheck {
	domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	res := DNSCheck{Domain: domain, A: []string{}, AAAA: []string{}, MX: []MXHost{}, SPF: []string{}, Problems: []string{}}
	if domain == "" {
		res.Error = "domain is required"
		return res
	}
	if r == nil {
		r = net.DefaultResolver
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	ips, ipErr := r.LookupIPAddr(ctx, domain)
	for _, ip := range ips {
		if ip.IP.To4() != nil {
			res.A = append(res.A, ip.IP.String())
		} else {
			res.AAAA = append(res.AAAA, ip.IP.String())
		}
	}
	mxs, mxErr := r.LookupMX(ctx, domain)
	for _, m := range mxs {
		res.MX = append(res.MX, MXHost{Host: strings.TrimSuffix(m.Host, "."), Pref: m.Pref})
	}
	sort.Slice(res.MX, func(i, j int) bool { return res.MX[i].Pref < res.MX[j].Pref })
	txt, txtErr := r.LookupTXT(ctx, domain)
	for _, t := range txt {
		if strings.HasPrefix(strings.ToLower(t), "v=spf1") {
			res.SPF = append(res.SPF, t)
		}
	}
	dtxt, dmarcErr := r.LookupTXT(ctx, "_dmarc."+domain)
	for _, t := range dtxt {
		if strings.HasPrefix(strings.ToLower(t), "v=dmarc1") {
			res.DMARC = t
			break
		}
	}

	// A lookup failure that is not "no such record" means the network or
	// resolver failed; report that instead of a list of missing records,
	// which would state as a fact what was not learned.
	for _, err := range []error{ipErr, mxErr, txtErr, dmarcErr} {
		if err != nil && !isNotFound(err) {
			res.Error = err.Error()
			res.Err = err
			return res
		}
	}
	if len(ips) == 0 && len(mxs) == 0 && len(txt) == 0 && isNotFound(ipErr) {
		res.NotFound = true
		res.Error = "no DNS records found for " + domain
		return res
	}
	res.Problems = mailProblems(res)
	return res
}

// mailProblems states facts about the mail records of a domain: which of
// MX, SPF and DMARC is missing, more than one SPF record, and a DMARC policy
// of p=none with what the RFC says it asks for. Facts about web addresses
// are for `network dns show`.
func mailProblems(d DNSCheck) []string {
	p := []string{}
	if len(d.MX) == 0 {
		p = append(p, "no MX record at "+d.Domain)
	}
	switch {
	case len(d.SPF) == 0:
		p = append(p, "no SPF record at "+d.Domain+" (no TXT record that starts with v=spf1)")
	case len(d.SPF) > 1:
		p = append(p, fmt.Sprintf("%d SPF records at %s; RFC 7208 allows one, and an SPF check of the domain gives permerror", len(d.SPF), d.Domain))
	}
	switch {
	case d.DMARC == "":
		p = append(p, "no DMARC record at _dmarc."+d.Domain)
	case dmarcTag(d.DMARC, "p") == "none":
		p = append(p, "the DMARC policy is p=none: the domain asks receivers for no specific action on mail that fails DMARC (RFC 7489, 6.3)")
	}
	return p
}

// dmarcTag is the value of tag name in a DMARC record, lower case and
// without spaces, or "" when the record has no such tag.
func dmarcTag(record, name string) string {
	for _, part := range strings.Split(record, ";") {
		k, v, ok := strings.Cut(part, "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), name) {
			return strings.ToLower(strings.TrimSpace(v))
		}
	}
	return ""
}

func isNotFound(err error) bool {
	var de *net.DNSError
	return errors.As(err, &de) && de.IsNotFound
}

// ResolverFor returns a resolver that asks server ("host:port", port 53 when
// left out) instead of the system's DNS settings.
func ResolverFor(server string) Resolver {
	if _, _, err := net.SplitHostPort(server); err != nil {
		server = net.JoinHostPort(server, "53")
	}
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, server)
		},
	}
}

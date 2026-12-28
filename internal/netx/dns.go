// Package netx holds the network commands of batch 2: the health of a
// domain's DNS, whether a domain name is taken, a sweep of the local
// network, the open ports of one host, the route to a host, an SMTP test,
// and the reading of mail headers and DMARC reports. Each connects only to
// the host the caller names, to that host's own name servers, or to the
// DNS resolver the caller names (or the system's); none asks a third-party
// service.
package netx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// Limits on the name servers dns check asks: the most NS hosts, and the
// most addresses of one host.
const (
	MaxNameServers = 8
	maxNSAddrs     = 2
)

// nsPort is the port the name servers of a domain are asked on; tests
// point it at a local server.
var nsPort = "53"

// ErrNoServer is a system whose DNS resolver cannot be read (no
// /etc/resolv.conf, as on Windows): the caller names one with --server.
var ErrNoServer = errors.New("the address of the system's DNS resolver cannot be read on this system")

// ErrNotFound is a name the resolver says does not exist (NXDOMAIN).
var ErrNotFound = errors.New("the domain does not exist")

// resolvConf is the file the system resolver is read from; tests change it.
var resolvConf = "/etc/resolv.conf"

// Server is the address of a DNS server as host:port: server as given
// (port 53 when it has none), or the first name server of the system.
func Server(server string) (string, error) {
	if server == "" {
		conf, err := dns.ClientConfigFromFile(resolvConf)
		if err != nil || len(conf.Servers) == 0 {
			return "", ErrNoServer
		}
		return net.JoinHostPort(conf.Servers[0], conf.Port), nil
	}
	if _, _, err := net.SplitHostPort(server); err == nil {
		return server, nil
	}
	return net.JoinHostPort(strings.Trim(server, "[]"), "53"), nil
}

// exchange asks addr the question name, qtype, over UDP and again over TCP
// when the answer was cut short. rd asks for recursion; do asks for DNSSEC
// records.
func exchange(ctx context.Context, addr, name string, qtype uint16, rd, do bool, timeout time.Duration) (*dns.Msg, error) {
	m := new(dns.Msg)
	m.SetQuestion(dns.Fqdn(name), qtype)
	m.RecursionDesired = rd
	m.SetEdns0(4096, do)
	c := &dns.Client{Timeout: timeout}
	r, _, err := c.ExchangeContext(ctx, m, addr)
	if err == nil && r.Truncated {
		c.Net = "tcp"
		r, _, err = c.ExchangeContext(ctx, m, addr)
	}
	return r, err
}

// DNSHealth is what dns check finds about a domain's DNS.
type DNSHealth struct {
	Domain   string       `json:"domain"`
	Server   string       `json:"server"`
	NS       []NameServer `json:"ns"`
	DNSSEC   DNSSEC       `json:"dnssec"`
	Problems []string     `json:"problems"`
}

// NameServer is one name server of the domain, as asked directly.
type NameServer struct {
	Host string `json:"host"`
	// Addresses are the addresses asked, at most two.
	Addresses []string `json:"addresses"`
	// Authoritative: the server answered the SOA question with authority for
	// the zone (the AA flag).
	Authoritative bool `json:"authoritative"`
	// Serial is the SOA serial it gave; 0 when it gave none.
	Serial uint32 `json:"serial"`
	// TransferOpen: it handed out the zone (AXFR) to this computer.
	TransferOpen bool   `json:"transfer_open"`
	Error        string `json:"error,omitempty"`
}

// DNSSEC says what the domain publishes for DNSSEC, and what the resolver
// said of it.
type DNSSEC struct {
	DNSKEY int `json:"dnskey"`
	DS     int `json:"ds"`
	// Validated is the AD flag of the resolver's answer: true when the
	// resolver checked the signatures. A resolver that does not check them
	// never sets it.
	Validated bool `json:"validated"`
}

// CheckDNS asks server (host:port, see Server) for the name servers of
// domain, then asks each of them for the SOA record and for a zone
// transfer, and asks server for the DNSKEY and DS records. A domain that
// does not exist is ErrNotFound; a server that does not answer is its
// error. What the name servers answer, or fail to, is stated in Problems.
func CheckDNS(ctx context.Context, domain, server string, timeout time.Duration) (DNSHealth, error) {
	h := DNSHealth{Domain: domain, Server: server, NS: []NameServer{}, Problems: []string{}}
	r, err := exchange(ctx, server, domain, dns.TypeNS, true, false, timeout)
	if err != nil {
		return h, err
	}
	switch r.Rcode {
	case dns.RcodeSuccess:
	case dns.RcodeNameError:
		return h, ErrNotFound
	default:
		return h, fmt.Errorf("the DNS server answered %s", dns.RcodeToString[r.Rcode])
	}
	var hosts []string
	for _, rr := range r.Answer {
		if ns, ok := rr.(*dns.NS); ok && !slices.Contains(hosts, ns.Ns) {
			hosts = append(hosts, ns.Ns)
		}
	}
	slices.Sort(hosts)
	if len(hosts) > MaxNameServers {
		h.Problems = append(h.Problems, fmt.Sprintf("the domain names %d name servers; the first %d were asked", len(hosts), MaxNameServers))
		hosts = hosts[:MaxNameServers]
	}
	switch len(hosts) {
	case 0:
		h.Problems = append(h.Problems, "no NS records: the name is not the top of a zone, or its delegation is missing")
	case 1:
		h.Problems = append(h.Problems, "only one name server; RFC 1034 asks for at least two, on different networks")
	}
	for _, host := range hosts {
		h.NS = append(h.NS, askNameServer(ctx, domain, server, host, timeout))
	}
	h.Problems = append(h.Problems, nsProblems(h.NS)...)
	h.DNSSEC, err = dnssecOf(ctx, domain, server, timeout)
	if err != nil {
		return h, err
	}
	h.Problems = append(h.Problems, dnssecProblems(h.DNSSEC)...)
	return h, nil
}

// askNameServer finds the addresses of host through server and asks the
// first that answers for the SOA record of domain, then for its zone.
func askNameServer(ctx context.Context, domain, server, host string, timeout time.Duration) NameServer {
	ns := NameServer{Host: strings.TrimSuffix(host, "."), Addresses: []string{}}
	for _, qt := range []uint16{dns.TypeA, dns.TypeAAAA} {
		r, err := exchange(ctx, server, host, qt, true, false, timeout)
		if err != nil {
			continue
		}
		for _, rr := range r.Answer {
			switch v := rr.(type) {
			case *dns.A:
				ns.Addresses = append(ns.Addresses, v.A.String())
			case *dns.AAAA:
				ns.Addresses = append(ns.Addresses, v.AAAA.String())
			}
		}
	}
	if len(ns.Addresses) > maxNSAddrs {
		ns.Addresses = ns.Addresses[:maxNSAddrs]
	}
	if len(ns.Addresses) == 0 {
		ns.Error = "its address cannot be found"
		return ns
	}
	var last error
	for _, a := range ns.Addresses {
		addr := net.JoinHostPort(a, nsPort)
		r, err := exchange(ctx, addr, domain, dns.TypeSOA, false, false, timeout)
		if err != nil {
			last = err
			continue
		}
		ns.Authoritative = r.Authoritative
		for _, rr := range r.Answer {
			if soa, ok := rr.(*dns.SOA); ok {
				ns.Serial = soa.Serial
			}
		}
		ns.TransferOpen = transferOpen(domain, addr, timeout)
		return ns
	}
	ns.Error = "it does not answer: " + last.Error()
	return ns
}

// transferOpen says whether addr hands out the zone of domain (AXFR). Only
// the first message is read; the connection is then closed.
func transferOpen(domain, addr string, timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false
	}
	t := &dns.Transfer{Conn: &dns.Conn{Conn: conn}, ReadTimeout: timeout, WriteTimeout: timeout}
	m := new(dns.Msg)
	m.SetAxfr(dns.Fqdn(domain))
	envs, err := t.In(m, addr)
	if err != nil {
		conn.Close()
		return false
	}
	open := false
	first := true
	for env := range envs {
		if first {
			first = false
			open = env.Error == nil && len(env.RR) > 0
			// The rest of the zone is not wanted: closing the connection
			// ends the reader, which then closes envs.
			conn.Close()
		}
	}
	conn.Close()
	return open
}

// nsProblems states what is wrong among the answers of the name servers.
func nsProblems(nss []NameServer) []string {
	var p []string
	serials := map[uint32]bool{}
	for _, ns := range nss {
		switch {
		case ns.Error != "":
			p = append(p, fmt.Sprintf("name server %s: %s", ns.Host, ns.Error))
		case !ns.Authoritative:
			p = append(p, fmt.Sprintf("name server %s does not answer with authority for the zone (a lame delegation)", ns.Host))
		}
		if ns.TransferOpen {
			p = append(p, fmt.Sprintf("name server %s hands out the whole zone to anyone (AXFR)", ns.Host))
		}
		if ns.Error == "" && ns.Serial != 0 {
			serials[ns.Serial] = true
		}
	}
	if len(serials) > 1 {
		p = append(p, "the name servers give different SOA serials: they do not hold the same copy of the zone")
	}
	return p
}

// dnssecOf asks server for the DNSKEY and DS records of domain, with the
// DNSSEC OK bit.
func dnssecOf(ctx context.Context, domain, server string, timeout time.Duration) (DNSSEC, error) {
	var d DNSSEC
	r, err := exchange(ctx, server, domain, dns.TypeDNSKEY, true, true, timeout)
	if err != nil {
		return d, err
	}
	d.Validated = r.AuthenticatedData
	for _, rr := range r.Answer {
		if _, ok := rr.(*dns.DNSKEY); ok {
			d.DNSKEY++
		}
	}
	r, err = exchange(ctx, server, domain, dns.TypeDS, true, true, timeout)
	if err != nil {
		return d, err
	}
	for _, rr := range r.Answer {
		if _, ok := rr.(*dns.DS); ok {
			d.DS++
		}
	}
	return d, nil
}

func dnssecProblems(d DNSSEC) []string {
	switch {
	case d.DS > 0 && d.DNSKEY == 0:
		return []string{"the parent zone holds a DS record, but the zone publishes no DNSKEY: resolvers that check DNSSEC cannot resolve it"}
	case d.DNSKEY > 0 && d.DS == 0:
		return []string{"the zone publishes DNSKEY records, but the parent zone holds no DS record: DNSSEC is not in force"}
	case d.DS == 0:
		return []string{"DNSSEC is off: the zone is not signed"}
	}
	return nil
}

// DomainCheck says whether a domain name looks taken, from DNS only.
type DomainCheck struct {
	Domain string `json:"domain"`
	Server string `json:"server"`
	// Available is "no" (the name has name servers), "likely" (the
	// resolver says the name does not exist) or "unknown" (it exists, with
	// no name servers of its own).
	Available string   `json:"available"`
	NS        []string `json:"ns"`
	Method    string   `json:"method"`
	Note      string   `json:"note"`
}

// CheckDomain asks server for the NS records of domain.
func CheckDomain(ctx context.Context, domain, server string, timeout time.Duration) (DomainCheck, error) {
	d := DomainCheck{Domain: domain, Server: server, NS: []string{}, Method: "dns"}
	r, err := exchange(ctx, server, domain, dns.TypeNS, true, false, timeout)
	if err != nil {
		return d, err
	}
	switch r.Rcode {
	case dns.RcodeNameError:
		d.Available = "likely"
		d.Note = "the name does not exist in DNS; a name can be registered without name servers, so only the registry can say for sure"
		return d, nil
	case dns.RcodeSuccess:
	default:
		return d, fmt.Errorf("the DNS server answered %s", dns.RcodeToString[r.Rcode])
	}
	for _, rr := range r.Answer {
		if ns, ok := rr.(*dns.NS); ok {
			d.NS = append(d.NS, strings.TrimSuffix(ns.Ns, "."))
		}
	}
	slices.Sort(d.NS)
	if len(d.NS) > 0 {
		d.Available = "no"
		d.Note = "the name has name servers: it is registered"
		return d, nil
	}
	d.Available = "unknown"
	d.Note = "the name exists in DNS but has no name servers of its own: it may be a name inside another zone"
	return d, nil
}

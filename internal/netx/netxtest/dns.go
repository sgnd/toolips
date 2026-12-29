// Package netxtest serves a small DNS zone on this computer for the tests
// of the network commands, so no test reaches the network.
package netxtest

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/miekg/dns"
)

// Zone is what the local test server answers: it is the resolver and the
// name servers of example.test at once (each name server is 127.0.0.1).
// missing.test does not exist; sub.example.test exists without name
// servers.
type Zone struct {
	AXFR    bool   // hand out the zone
	Serial  uint32 // the SOA serial
	NSCount int    // name servers of example.test: 0, 1 or 2
	Signed  bool   // DNSKEY and DS records
	Lame    bool   // answer SOA without the AA flag
}

// ServeDNS answers one question of the zone.
func (z Zone) ServeDNS(w dns.ResponseWriter, q *dns.Msg) {
	m := new(dns.Msg)
	m.SetReply(q)
	name, qt := strings.ToLower(q.Question[0].Name), q.Question[0].Qtype
	rr := func(s string) {
		r, err := dns.NewRR(s)
		if err != nil {
			panic(err)
		}
		m.Answer = append(m.Answer, r)
	}
	soa := "example.test. 300 IN SOA ns1.example.test. admin.example.test. " + itoa(z.Serial) + " 3600 600 86400 300"
	switch {
	case name == "missing.test.":
		m.Rcode = dns.RcodeNameError
	case name == "example.test." && qt == dns.TypeNS:
		for i := 1; i <= z.NSCount; i++ {
			rr("example.test. 300 IN NS ns" + itoa(uint32(i)) + ".example.test.")
		}
	case strings.HasPrefix(name, "ns") && qt == dns.TypeA:
		rr(name + " 300 IN A 127.0.0.1")
	case name == "example.test." && qt == dns.TypeSOA:
		m.Authoritative = !z.Lame
		rr(soa)
	case name == "example.test." && qt == dns.TypeAXFR:
		if !z.AXFR {
			m.Rcode = dns.RcodeRefused
			break
		}
		rr(soa)
		rr("www.example.test. 300 IN A 192.0.2.1")
		rr(soa)
	case name == "example.test." && qt == dns.TypeDNSKEY && z.Signed:
		rr("example.test. 300 IN DNSKEY 257 3 13 mdsswUyr3DPW132mOi8V9xESWE8jTo0dxCjjnopKl+GqJxpVXckHAeF+KkxLbxILfDLUT0rAK9iUzy1L53eKGQ==")
		m.AuthenticatedData = true
	case name == "example.test." && qt == dns.TypeDS && z.Signed:
		rr("example.test. 300 IN DS 2371 13 2 1F987CC6583E92DF0890718C42C0B5A1F5B6E8C6B40B5BFC1BB8B9E1B1C3E07C")
	case name == "sub.example.test.":
		// exists, no NS of its own
	}
	_ = w.WriteMsg(m)
}

func itoa(n uint32) string { return strconv.FormatUint(uint64(n), 10) }

// Serve starts z on a free local port over UDP and TCP until the test
// ends, and returns its address.
func Serve(t testing.TB, z Zone) string {
	t.Helper()
	addr, stop, err := Start(z)
	if err != nil {
		t.Skipf("no local DNS server: %v", err)
	}
	t.Cleanup(stop)
	return addr
}

// Start starts z on a free local port over UDP and TCP, and returns its
// address and the function that stops it. A port free for UDP may be taken
// for TCP (by another program, or a range Windows keeps for itself), so a
// few ports are tried.
func Start(z Zone) (string, func(), error) {
	pc, l, err := listenBoth()
	if err != nil {
		return "", nil, err
	}
	addr := pc.LocalAddr().String()
	udp := &dns.Server{PacketConn: pc, Handler: z}
	tcp := &dns.Server{Listener: l, Handler: z}
	go func() { _ = udp.ActivateAndServe() }()
	go func() { _ = tcp.ActivateAndServe() }()
	return addr, func() { _ = udp.Shutdown(); _ = tcp.Shutdown() }, nil
}

// listenBoth listens on one local port over UDP and TCP.
func listenBoth() (net.PacketConn, net.Listener, error) {
	var errs []error
	for range 20 {
		pc, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			return nil, nil, err
		}
		l, err := net.Listen("tcp", pc.LocalAddr().String())
		if err == nil {
			return pc, l, nil
		}
		pc.Close()
		errs = append(errs, err)
	}
	return nil, nil, fmt.Errorf("no local port free for both UDP and TCP: %w", errors.Join(errs...))
}

// StartFailing starts a DNS server on a free local UDP port that answers
// every question with SERVFAIL: a lookup that fails at once, the same way
// on every system. (A closed port is not that: whether the system reports
// it, and how fast, depends on the system and its load.)
func StartFailing() (string, func(), error) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		m := new(dns.Msg)
		m.SetRcode(q, dns.RcodeServerFailure)
		_ = w.WriteMsg(m)
	})}
	go func() { _ = srv.ActivateAndServe() }()
	return pc.LocalAddr().String(), func() { _ = srv.Shutdown() }, nil
}

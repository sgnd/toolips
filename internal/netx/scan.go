package netx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Limits of the sweep and the port list: the most addresses one sweep
// asks, the most ports one list asks, and how many connections are open
// at once: parallel on a local network, ParallelRemote to any other host.
const (
	MaxSweepAddrs  = 1024
	MaxPorts       = 1024
	parallel       = 64
	ParallelRemote = 16
)

// SweepPorts are the TCP ports a sweep knocks on: an answer of any kind,
// a connection or a refusal, says a device is there. Tests change them.
var SweepPorts = []int{22, 80, 443, 445, 139, 62078, 8080}

// CommonPorts are the ports port list asks when none are given, with the
// service each usually is.
var CommonPorts = map[int]string{
	21: "ftp", 22: "ssh", 23: "telnet", 25: "smtp", 53: "dns", 80: "http",
	110: "pop3", 143: "imap", 443: "https", 445: "smb", 465: "smtps",
	587: "submission", 993: "imaps", 995: "pop3s", 1433: "mssql",
	1521: "oracle", 2375: "docker", 3306: "mysql", 3389: "rdp",
	5432: "postgresql", 5900: "vnc", 6379: "redis", 8080: "http-alt",
	8443: "https-alt", 9200: "elasticsearch", 11211: "memcached",
	27017: "mongodb",
}

// localRanges are the ranges a sweep may ask: private, shared, loopback
// and link-local IPv4 (RFC 1918, 6598, 1122, 3927).
var localRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
}

// ErrRange is a sweep range that is not one: not IPv4, not a local
// range, or too large. Its text says which.
var ErrRange = errors.New("range")

type rangeError struct{ msg string }

func (e rangeError) Error() string        { return e.msg }
func (e rangeError) Is(target error) bool { return target == ErrRange }

// SweepRange reads cidr (a.b.c.d/n) as the range a sweep may ask: IPv4,
// inside one local range, at most MaxSweepAddrs addresses.
func SweepRange(cidr string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(cidr)
	if err != nil {
		return p, rangeError{fmt.Sprintf("%q is not a range such as 192.168.1.0/24", cidr)}
	}
	p = p.Masked()
	if !p.Addr().Is4() {
		return p, rangeError{"only IPv4 ranges are swept: an IPv6 network is too large to sweep"}
	}
	if size := 1 << (32 - p.Bits()); size > MaxSweepAddrs {
		return p, rangeError{fmt.Sprintf("%s holds %d addresses; a sweep asks at most %d (a /22)", p, size, MaxSweepAddrs)}
	}
	for _, r := range localRanges {
		if r.Bits() <= p.Bits() && r.Contains(p.Addr()) {
			return p, nil
		}
	}
	return p, rangeError{fmt.Sprintf("%s is not a local network: a sweep asks only private, shared, loopback and link-local ranges", p)}
}

// LocalRange is the range of this computer's first local IPv4 network
// that is up: its own prefix, or the /24 around its address when the
// prefix is larger than a sweep asks.
func LocalRange() (netip.Prefix, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return netip.Prefix{}, err
	}
	for _, in := range ifs {
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := in.Addrs()
		if err != nil {
			continue
		}
		if p, ok := rangeOf(addrs); ok {
			return p, nil
		}
	}
	return netip.Prefix{}, errors.New("this computer is on no local IPv4 network")
}

// rangeOf is the sweep range of the first local IPv4 address in addrs: its
// own prefix, or the /24 around it when the prefix is larger than a sweep
// asks.
func rangeOf(addrs []net.Addr) (netip.Prefix, bool) {
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.To4() == nil {
			continue
		}
		ip, _ := netip.AddrFromSlice(ipn.IP.To4())
		ones, _ := ipn.Mask.Size()
		if 32-ones > 10 {
			ones = 24
		}
		p, err := SweepRange(netip.PrefixFrom(ip, ones).Masked().String())
		if err == nil {
			return p, true
		}
	}
	return netip.Prefix{}, false
}

// Device is one address that answered a sweep.
type Device struct {
	Address string `json:"address"`
	// Open are the ports that took the connection; a device that only
	// refused has none.
	Open []int `json:"open"`
}

// Sweep knocks on SweepPorts of every address of p (but the network and
// broadcast addresses of a range larger than /31), at most parallel at
// once, and lists the addresses that answered, in order.
func Sweep(ctx context.Context, p netip.Prefix, timeout time.Duration) []Device {
	var addrs []netip.Addr
	for a := p.Addr(); p.Contains(a); a = a.Next() {
		addrs = append(addrs, a)
	}
	if len(addrs) > 2 {
		addrs = addrs[1 : len(addrs)-1]
	}
	found := make([]*Device, len(addrs))
	each(ctx, len(addrs), parallel, func(i int) {
		var open []int
		seen := false
		for _, port := range SweepPorts {
			up, isOpen := knock(ctx, netip.AddrPortFrom(addrs[i], uint16(port)).String(), timeout)
			seen = seen || up
			if isOpen {
				open = append(open, port)
			}
		}
		if seen {
			slices.Sort(open)
			found[i] = &Device{Address: addrs[i].String(), Open: nonNilInts(open)}
		}
	})
	devices := []Device{}
	for _, d := range found {
		if d != nil {
			devices = append(devices, *d)
		}
	}
	return devices
}

// knock connects to addr: up when anything answered (a connection or a
// refusal), open when the connection was taken.
func knock(ctx context.Context, addr string, timeout time.Duration) (up, open bool) {
	d := net.Dialer{Timeout: timeout}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err == nil {
		c.Close()
		return true, true
	}
	return refused(err), false
}

// each runs fn for 0..n-1, at most limit at once, and waits for all.
// A cancelled ctx stops starting new ones.
func each(ctx context.Context, n, limit int, fn func(i int)) {
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i := range n {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			fn(i)
		}()
	}
	wg.Wait()
}

func nonNilInts(s []int) []int {
	if s == nil {
		return []int{}
	}
	return s
}

// ParsePorts reads a list of ports and ranges, such as "22,80,8000-8010",
// in order and without repeats; at most MaxPorts.
func ParsePorts(s string) ([]int, error) {
	var ports []int
	seen := map[int]bool{}
	add := func(p int) error {
		if !seen[p] {
			if len(ports) == MaxPorts {
				return fmt.Errorf("more than %d ports", MaxPorts)
			}
			seen[p] = true
			ports = append(ports, p)
		}
		return nil
	}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := port(lo)
		if err != nil {
			return nil, err
		}
		b := a
		if isRange {
			if b, err = port(hi); err != nil {
				return nil, err
			}
			if b < a {
				return nil, fmt.Errorf("%q runs backwards", part)
			}
			if b-a >= MaxPorts {
				return nil, fmt.Errorf("more than %d ports", MaxPorts)
			}
		}
		for p := a; p <= b; p++ {
			if err := add(p); err != nil {
				return nil, err
			}
		}
	}
	return ports, nil
}

func port(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("%q is not a port from 1 to 65535", s)
	}
	return n, nil
}

// DefaultPorts are the keys of CommonPorts, in order.
func DefaultPorts() []int {
	var p []int
	for k := range CommonPorts {
		p = append(p, k)
	}
	slices.Sort(p)
	return p
}

// Port is one open port of PortList.
type Port struct {
	Port    int    `json:"port"`
	Service string `json:"service,omitempty"`
}

// PortList is what port list finds on one host.
type PortList struct {
	Host    string `json:"host"`
	Address string `json:"address"`
	Asked   int    `json:"asked"`
	Open    []Port `json:"open"`
	// Closed refused the connection; Silent gave no answer in time (a
	// firewall that drops, or no device).
	Closed int `json:"closed"`
	Silent int `json:"silent"`
}

// ListPorts connects to each of ports on addr (an IP address), at most
// portParallel(addr) at once.
func ListPorts(ctx context.Context, host string, addr netip.Addr, ports []int, timeout time.Duration) PortList {
	res := make([]int, len(ports)) // 0 silent, 1 closed, 2 open
	each(ctx, len(ports), portParallel(addr), func(i int) {
		up, open := knock(ctx, netip.AddrPortFrom(addr, uint16(ports[i])).String(), timeout)
		switch {
		case open:
			res[i] = 2
		case up:
			res[i] = 1
		}
	})
	l := PortList{Host: host, Address: addr.String(), Asked: len(ports), Open: []Port{}}
	for i, r := range res {
		switch r {
		case 2:
			l.Open = append(l.Open, Port{Port: ports[i], Service: CommonPorts[ports[i]]})
		case 1:
			l.Closed++
		default:
			l.Silent++
		}
	}
	slices.SortFunc(l.Open, func(a, b Port) int { return a.Port - b.Port })
	return l
}

// portParallel is how many connections port list keeps open at once to
// addr: parallel on a local range, ParallelRemote to any other host.
func portParallel(addr netip.Addr) int {
	addr = addr.Unmap()
	if addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() {
		return parallel
	}
	for _, r := range localRanges {
		if r.Contains(addr) {
			return parallel
		}
	}
	return ParallelRemote
}

// IsThisComputer says whether addr is one of this computer's own: a
// loopback address or one of an interface.
func IsThisComputer(addr netip.Addr) bool {
	if addr.IsLoopback() || addr.IsUnspecified() {
		return true
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(ipn.IP); ok && ip.Unmap() == addr.Unmap() {
				return true
			}
		}
	}
	return false
}

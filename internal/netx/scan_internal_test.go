package netx

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSweepRange(t *testing.T) {
	for in, want := range map[string]string{
		"192.168.1.0/24":  "",
		"192.168.1.77/24": "", // masked to the network
		"10.1.2.0/22":     "",
		"127.0.0.0/30":    "",
		"169.254.3.0/24":  "",
		"100.64.0.0/24":   "",
		"10.0.0.0/21":     "2048 addresses",
		"8.8.8.0/24":      "not a local network",
		"172.32.0.0/24":   "not a local network",
		"fd00::/120":      "only IPv4",
		"192.168.1.0":     "not a range",
		"":                "not a range",
	} {
		_, err := SweepRange(in)
		switch {
		case want == "" && err != nil:
			t.Errorf("%q: %v, want it taken", in, err)
		case want != "" && (!errors.Is(err, ErrRange) || !strings.Contains(err.Error(), want)):
			t.Errorf("%q: %v, want a range error holding %q", in, err, want)
		}
	}
}

func TestParsePorts(t *testing.T) {
	for in, want := range map[string][]int{
		"22":               {22},
		"80,22,80":         {80, 22},
		"8000-8003":        {8000, 8001, 8002, 8003},
		" 1, 65535 ":       {1, 65535},
		"1-1024":           nil, // filled below
		"0":                nil,
		"65536":            nil,
		"5-3":              nil,
		"a":                nil,
		"1-1025":           nil,
		"1-1000,2000-2100": nil,
	} {
		got, err := ParsePorts(in)
		switch in {
		case "1-1024":
			if err != nil || len(got) != 1024 || got[0] != 1 || got[1023] != 1024 {
				t.Errorf("%q: %d ports, %v", in, len(got), err)
			}
		default:
			if want == nil && err == nil {
				t.Errorf("%q: %v taken, want an error", in, got)
			}
			if want != nil && (err != nil || !slices.Equal(got, want)) {
				t.Errorf("%q: %v %v, want %v", in, got, err, want)
			}
		}
	}
}

// Any text: the ports are 1 to 65535, no more than MaxPorts, none twice.
func FuzzParsePorts(f *testing.F) {
	for _, s := range []string{"22,80", "1-1024", "5-3", "0", "1-65535", ",", "80-"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		ps, err := ParsePorts(s)
		if err != nil {
			return
		}
		if len(ps) == 0 || len(ps) > MaxPorts {
			t.Fatalf("%q: %d ports", s, len(ps))
		}
		seen := map[int]bool{}
		for _, p := range ps {
			if p < 1 || p > 65535 || seen[p] {
				t.Fatalf("%q: port %d out of range or twice", s, p)
			}
			seen[p] = true
		}
	})
}

// listen takes a free local TCP port and returns it, and a port that was
// free a moment ago (closed: it refuses).
func listen(t *testing.T) (open, closed int) {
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
	l2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed = l2.Addr().(*net.TCPAddr).Port
	l2.Close()
	return l.Addr().(*net.TCPAddr).Port, closed
}

func TestListPorts(t *testing.T) {
	open, closed := listen(t)
	l := ListPorts(context.Background(), "localhost", netip.MustParseAddr("127.0.0.1"), []int{closed, open}, time.Second)
	if l.Asked != 2 || len(l.Open) != 1 || l.Open[0].Port != open || l.Closed != 1 || l.Silent != 0 {
		t.Errorf("got %+v; want %d open and %d closed", l, open, closed)
	}
}

func TestSweep(t *testing.T) {
	open, closed := listen(t)
	old := SweepPorts
	SweepPorts = []int{closed, open}
	defer func() { SweepPorts = old }()
	devs := Sweep(context.Background(), netip.MustParsePrefix("127.0.0.0/30"), 300*time.Millisecond)
	i := slices.IndexFunc(devs, func(d Device) bool { return d.Address == "127.0.0.1" })
	if i < 0 || !slices.Equal(devs[i].Open, []int{open}) {
		t.Fatalf("devices %+v; want 127.0.0.1 with port %d open", devs, open)
	}
	if slices.ContainsFunc(devs, func(d Device) bool { return d.Address == "127.0.0.0" || d.Address == "127.0.0.3" }) {
		t.Errorf("devices %+v hold the network or broadcast address", devs)
	}
}

func TestIsThisComputer(t *testing.T) {
	for in, want := range map[string]bool{"127.0.0.1": true, "::1": true, "192.0.2.1": false, "2001:db8::1": false} {
		if got := IsThisComputer(netip.MustParseAddr(in)); got != want {
			t.Errorf("%s: %t, want %t", in, got, want)
		}
	}
}

func TestPortParallel(t *testing.T) {
	for in, want := range map[string]int{
		"127.0.0.1":       parallel,
		"::1":             parallel,
		"192.168.1.10":    parallel,
		"10.0.0.5":        parallel,
		"100.64.1.1":      parallel,
		"169.254.0.9":     parallel,
		"fd00::1":         parallel,
		"::ffff:10.0.0.1": parallel,
		"192.0.2.1":       ParallelRemote,
		"8.8.8.8":         ParallelRemote,
		"2001:db8::1":     ParallelRemote,
	} {
		if got := portParallel(netip.MustParseAddr(in)); got != want {
			t.Errorf("%s: %d at once, want %d", in, got, want)
		}
	}
}

func TestEachKeepsItsLimit(t *testing.T) {
	var mu sync.Mutex
	now, most := 0, 0
	each(context.Background(), 200, 5, func(int) {
		mu.Lock()
		now++
		most = max(most, now)
		mu.Unlock()
		time.Sleep(time.Millisecond)
		mu.Lock()
		now--
		mu.Unlock()
	})
	if most > 5 || most < 2 {
		t.Errorf("%d ran at once; want at most 5 (and more than one)", most)
	}
}

// A /31 has no network or broadcast address: both of its addresses are
// asked.
func TestSweepAsksBothAddressesOfA31(t *testing.T) {
	open, _ := listen(t)
	old := SweepPorts
	SweepPorts = []int{open}
	defer func() { SweepPorts = old }()
	devs := Sweep(context.Background(), netip.MustParsePrefix("127.0.0.0/31"), 300*time.Millisecond)
	if !slices.ContainsFunc(devs, func(d Device) bool { return d.Address == "127.0.0.1" }) {
		t.Errorf("devices %+v; want 127.0.0.1", devs)
	}
	devs = Sweep(context.Background(), netip.MustParsePrefix("127.0.0.1/32"), 300*time.Millisecond)
	if len(devs) != 1 || devs[0].Address != "127.0.0.1" {
		t.Errorf("a /32: devices %+v; want 127.0.0.1", devs)
	}
}

// A range of one port, such as 80-80, is that port.
func TestParsePortsRangeOfOne(t *testing.T) {
	if got, err := ParsePorts("80-80,443"); err != nil || !slices.Equal(got, []int{80, 443}) {
		t.Errorf("got %v %v, want [80 443]", got, err)
	}
}

// Open ports are listed in port order, whatever order they were asked in.
func TestListPortsOpenInOrder(t *testing.T) {
	a, _ := listen(t)
	b, _ := listen(t)
	lo, hi := min(a, b), max(a, b)
	l := ListPorts(context.Background(), "localhost", netip.MustParseAddr("127.0.0.1"), []int{hi, lo}, time.Second)
	if len(l.Open) != 2 || l.Open[0].Port != lo || l.Open[1].Port != hi {
		t.Errorf("open %+v; want %d then %d", l.Open, lo, hi)
	}
}

// A list stopped before it starts asks nothing: every port counts as
// silent.
func TestListPortsCancelledCountsSilent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l := ListPorts(ctx, "localhost", netip.MustParseAddr("127.0.0.1"), []int{1, 2, 3}, time.Second)
	if l.Asked != 3 || l.Silent != 3 || l.Closed != 0 || len(l.Open) != 0 {
		t.Errorf("got %+v; want 3 asked and 3 silent", l)
	}
}

// An address of one of this computer's interfaces is this computer.
func TestIsThisComputerKnowsItsInterfaces(t *testing.T) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Skip(err)
	}
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.IsLoopback() {
			continue
		}
		ip, _ := netip.AddrFromSlice(ipn.IP)
		if !IsThisComputer(ip) {
			t.Errorf("%s is an address of this computer", ip)
		}
		return
	}
	t.Skip("no interface address other than loopback")
}

// LocalRange answers a range that holds an IPv4 address of a non-loopback
// interface that is up, when such an address is in a local range.
func TestLocalRangeHoldsAnInterfaceAddress(t *testing.T) {
	ifs, err := net.Interfaces()
	if err != nil {
		t.Skip(err)
	}
	var mine []netip.Addr
	for _, in := range ifs {
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
				ip, _ := netip.AddrFromSlice(ipn.IP.To4())
				if _, err := SweepRange(ip.String() + "/32"); err == nil {
					mine = append(mine, ip)
				}
			}
		}
	}
	if len(mine) == 0 {
		t.Skip("this computer is on no local IPv4 network")
	}
	p, err := LocalRange()
	if err != nil || !p.IsValid() || !slices.ContainsFunc(mine, p.Contains) {
		t.Errorf("got %s %v; want a range holding one of %v", p, err, mine)
	}
	if _, err := SweepRange(p.String()); err != nil {
		t.Errorf("%s cannot be swept: %v", p, err)
	}
}

// rangeOf keeps a prefix of up to 1024 addresses (a /22) and sweeps the /24
// around an address of a larger one.
func TestRangeOfKeepsASmallPrefixAndCutsALargeOne(t *testing.T) {
	for in, want := range map[string]string{
		"10.1.2.3/22":    "10.1.0.0/22",
		"10.1.2.3/21":    "10.1.2.0/24",
		"172.16.9.40/16": "172.16.9.0/24",
		"192.168.1.7/26": "192.168.1.0/26",
	} {
		ip, ipn, err := net.ParseCIDR(in)
		if err != nil {
			t.Fatal(err)
		}
		ipn.IP = ip
		got, ok := rangeOf([]net.Addr{ipn})
		if !ok || got.String() != want {
			t.Errorf("rangeOf(%s) = %v %v, want %s", in, got, ok, want)
		}
	}
	if _, ok := rangeOf([]net.Addr{&net.IPNet{IP: net.ParseIP("2001:db8::1"), Mask: net.CIDRMask(64, 128)}}); ok {
		t.Error("rangeOf took an IPv6 address")
	}
}

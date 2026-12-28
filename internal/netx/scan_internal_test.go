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

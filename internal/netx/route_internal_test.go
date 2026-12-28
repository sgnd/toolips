package netx

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

// fakeICMP answers each echo request the way a route of routers and a host
// would: hop n of routers answers with time exceeded, the host (after the
// last router) with an echo reply. A router of "" answers nothing.
type fakeICMP struct {
	routers []string
	ttl     int
	pending [][]byte
	from    []net.Addr
}

func (f *fakeICMP) SetTTL(ttl int) error            { f.ttl = ttl; return nil }
func (f *fakeICMP) SetReadDeadline(time.Time) error { return nil }
func (f *fakeICMP) Close() error                    { return nil }

func (f *fakeICMP) WriteTo(b []byte, dst net.Addr) (int, error) {
	m, err := icmp.ParseMessage(1, b)
	if err != nil {
		return 0, err
	}
	echo := m.Body.(*icmp.Echo)
	switch {
	case f.ttl <= len(f.routers):
		r := f.routers[f.ttl-1]
		if r == "" {
			return len(b), nil
		}
		// A router quotes the IPv4 header and the request.
		quote := make([]byte, 20, 20+len(b))
		quote[0], quote[9] = 0x45, 1
		quote = append(quote, b...)
		reply, _ := (&icmp.Message{Type: ipv4.ICMPTypeTimeExceeded, Body: &icmp.TimeExceeded{Data: quote}}).Marshal(nil)
		f.pending = append(f.pending, reply)
		f.from = append(f.from, &net.UDPAddr{IP: net.ParseIP(r)})
	default:
		// A stale answer of another sequence comes first, and is skipped.
		stale, _ := (&icmp.Message{Type: ipv4.ICMPTypeEchoReply, Body: &icmp.Echo{ID: echo.ID, Seq: echo.Seq + 1000}}).Marshal(nil)
		reply, _ := (&icmp.Message{Type: ipv4.ICMPTypeEchoReply, Body: &icmp.Echo{ID: echo.ID, Seq: echo.Seq}}).Marshal(nil)
		f.pending = append(f.pending, stale, reply)
		f.from = append(f.from, dst, dst)
	}
	return len(b), nil
}

func (f *fakeICMP) ReadFrom(b []byte) (int, net.Addr, error) {
	if len(f.pending) == 0 {
		return 0, nil, os.ErrDeadlineExceeded
	}
	n := copy(b, f.pending[0])
	from := f.from[0]
	f.pending, f.from = f.pending[1:], f.from[1:]
	return n, from, nil
}

func withICMP(t *testing.T, c ICMPConn, err error) {
	t.Helper()
	old := ListenICMP
	ListenICMP = func() (ICMPConn, bool, error) { return c, true, err }
	t.Cleanup(func() { ListenICMP = old })
}

func TestTrace(t *testing.T) {
	withICMP(t, &fakeICMP{routers: []string{"10.0.0.1", "", "10.0.2.1"}}, nil)
	r, err := Trace(context.Background(), "host.test", netip.MustParseAddr("192.0.2.9"), 30, 2, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		addr string
		lost int
	}{{"10.0.0.1", 0}, {"", 2}, {"10.0.2.1", 0}, {"192.0.2.9", 0}}
	if !r.Reached || len(r.Hops) != len(want) {
		t.Fatalf("route %+v, want %d hops to the host", r, len(want))
	}
	for i, w := range want {
		h := r.Hops[i]
		if h.Hop != i+1 || h.Address != w.addr || h.Lost != w.lost || len(h.RTTms) != 2-w.lost || h.LossPercent != w.lost*50 {
			t.Errorf("hop %d: %+v, want address %q, %d lost", i+1, h, w.addr, w.lost)
		}
	}
}

// The host never answers: every hop up to the limit, not reached.
func TestTraceStopsAtTheLimit(t *testing.T) {
	withICMP(t, &fakeICMP{routers: []string{"10.0.0.1", "", "", "", ""}}, nil)
	r, err := Trace(context.Background(), "host.test", netip.MustParseAddr("192.0.2.9"), 3, 1, time.Second)
	if err != nil || r.Reached || len(r.Hops) != 3 {
		t.Errorf("route %+v %v; want 3 hops, not reached", r, err)
	}
}

func TestTraceWithoutICMP(t *testing.T) {
	withICMP(t, nil, ErrICMP)
	if _, err := Trace(context.Background(), "h", netip.MustParseAddr("192.0.2.9"), 3, 1, time.Second); !errors.Is(err, ErrICMP) {
		t.Errorf("got %v, want ErrICMP", err)
	}
}

func TestAnswerTo(t *testing.T) {
	echo := func(typ icmp.Type, seq int) []byte {
		b, _ := (&icmp.Message{Type: typ, Body: &icmp.Echo{ID: 1, Seq: seq}}).Marshal(nil)
		return b
	}
	quoted := func(seq int, hl int, proto byte) []byte {
		q := make([]byte, hl+8)
		q[0], q[9] = 0x40|byte(hl/4), proto
		q[hl] = byte(ipv4.ICMPTypeEcho)
		binary.BigEndian.PutUint16(q[hl+6:], uint16(seq))
		b, _ := (&icmp.Message{Type: ipv4.ICMPTypeTimeExceeded, Body: &icmp.TimeExceeded{Data: q}}).Marshal(nil)
		return b
	}
	for name, c := range map[string]struct {
		b          []byte
		seq        int
		echo, isOK bool
	}{
		"echo reply":          {echo(ipv4.ICMPTypeEchoReply, 7), 7, true, true},
		"echo request":        {echo(ipv4.ICMPTypeEcho, 7), 0, false, false},
		"time exceeded":       {quoted(9, 20, 1), 9, false, true},
		"with IP options":     {quoted(9, 24, 1), 9, false, true},
		"quotes a UDP packet": {quoted(9, 20, 17), 0, false, false},
		"cut short":           {quoted(9, 20, 1)[:30], 0, false, false},
		"garbage":             {[]byte{1, 2}, 0, false, false},
	} {
		seq, isEcho, ok := answerTo(c.b)
		if seq != c.seq || isEcho != c.echo || ok != c.isOK {
			t.Errorf("%s: %d %t %t, want %d %t %t", name, seq, isEcho, ok, c.seq, c.echo, c.isOK)
		}
	}
}

// Any bytes from the network: no panic.
func FuzzAnswerTo(f *testing.F) {
	b, _ := (&icmp.Message{Type: ipv4.ICMPTypeEchoReply, Body: &icmp.Echo{ID: 1, Seq: 2}}).Marshal(nil)
	f.Add(b)
	f.Add([]byte{11, 0, 0, 0, 0, 0, 0, 0, 0x45})
	f.Fuzz(func(t *testing.T, b []byte) { _, _, _ = answerTo(b) })
}

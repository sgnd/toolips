package netx

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

// MaxHops is the most hops route show takes.
const MaxHops = 64

// ErrICMP is a system that does not let this program send ICMP: neither
// the unprivileged ICMP socket (macOS; Linux when net.ipv4.ping_group_range
// holds the user's group) nor the raw one (root) can be opened.
var ErrICMP = errors.New("this system does not let toolips send ICMP echo requests")

// ICMPConn is the part of an ICMP socket Trace uses; tests pass a fake.
type ICMPConn interface {
	WriteTo(b []byte, dst net.Addr) (int, error)
	ReadFrom(b []byte) (int, net.Addr, error)
	SetReadDeadline(t time.Time) error
	SetTTL(ttl int) error
	Close() error
}

// sock is an ICMP socket of x/net.
type sock struct{ *icmp.PacketConn }

func (s sock) SetTTL(ttl int) error { return s.IPv4PacketConn().SetTTL(ttl) }

// ListenICMP opens an ICMP socket: the unprivileged one first, then the
// raw one; it says whether it is the unprivileged kind, which takes a UDP
// address. Tests replace it.
var ListenICMP = func() (ICMPConn, bool, error) {
	if c, err := icmp.ListenPacket("udp4", "0.0.0.0"); err == nil {
		return sock{c}, true, nil
	}
	c, err := icmp.ListenPacket("ip4:icmp", "0.0.0.0")
	if err != nil {
		return nil, false, ErrICMP
	}
	return sock{c}, false, nil
}

// Hop is one step of a route: the router (or the host) that answered, the
// time of each answer, and how many of the probes got none.
type Hop struct {
	Hop     int       `json:"hop"`
	Address string    `json:"address,omitempty"`
	RTTms   []float64 `json:"rtt_ms"`
	Lost    int       `json:"lost"`
	// LossPercent is Lost over the probes sent, 0 to 100.
	LossPercent int `json:"loss_percent"`
}

// Route is what route show finds on the way to a host.
type Route struct {
	Host    string `json:"host"`
	Address string `json:"address"`
	Hops    []Hop  `json:"hops"`
	Reached bool   `json:"reached"`
}

// Trace sends probes ICMP echo requests to dst for each time to live from
// 1 to maxHops and lists who answered: a router that drops the packet says
// so (time exceeded), the host answers the echo. It stops at the first hop
// the host answers. Each probe waits up to timeout.
func Trace(ctx context.Context, host string, dst netip.Addr, maxHops, probes int, timeout time.Duration) (Route, error) {
	r := Route{Host: host, Address: dst.String(), Hops: []Hop{}}
	c, udp, err := ListenICMP()
	if err != nil {
		return r, err
	}
	defer c.Close()
	var to net.Addr = &net.IPAddr{IP: dst.AsSlice()}
	if udp {
		to = &net.UDPAddr{IP: dst.AsSlice()}
	}
	id := os.Getpid() & 0xffff
	seq := 0
	buf := make([]byte, 1500)
	for ttl := 1; ttl <= maxHops; ttl++ {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		if err := c.SetTTL(ttl); err != nil {
			return r, err
		}
		h := Hop{Hop: ttl, RTTms: []float64{}}
		for range probes {
			seq = (seq + 1) & 0xffff
			from, reached, rtt, ok := probe(c, to, id, seq, buf, timeout)
			if !ok {
				h.Lost++
				continue
			}
			h.Address = from
			h.RTTms = append(h.RTTms, float64(rtt.Microseconds())/1000)
			r.Reached = r.Reached || reached
		}
		h.LossPercent = h.Lost * 100 / probes
		r.Hops = append(r.Hops, h)
		if r.Reached {
			break
		}
	}
	return r, nil
}

// probe sends one echo request and reads until its answer or the timeout:
// who answered, whether it was the host itself, and the time it took.
func probe(c ICMPConn, to net.Addr, id, seq int, buf []byte, timeout time.Duration) (from string, reached bool, rtt time.Duration, ok bool) {
	msg := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: id, Seq: seq, Data: []byte("toolips")}}
	b, err := msg.Marshal(nil)
	if err != nil {
		return "", false, 0, false
	}
	start := time.Now()
	if _, err := c.WriteTo(b, to); err != nil {
		return "", false, 0, false
	}
	deadline := start.Add(timeout)
	if err := c.SetReadDeadline(deadline); err != nil {
		return "", false, 0, false
	}
	for time.Now().Before(deadline) {
		n, peer, err := c.ReadFrom(buf)
		if err != nil {
			return "", false, 0, false
		}
		gotSeq, isEcho, match := answerTo(buf[:n])
		if !match || gotSeq != seq {
			continue
		}
		return peerIP(peer), isEcho, time.Since(start), true
	}
	return "", false, 0, false
}

// answerTo reads an ICMP message: the sequence number of the echo request
// it answers, whether it is the echo reply (else a router's time exceeded
// or unreachable, which quotes the request), and whether it is one of
// those at all. The identifier is not compared: the kernel puts its own in
// the requests of an unprivileged socket.
func answerTo(b []byte) (seq int, echo bool, ok bool) {
	m, err := icmp.ParseMessage(1, b)
	if err != nil {
		return 0, false, false
	}
	switch body := m.Body.(type) {
	case *icmp.Echo:
		if m.Type != ipv4.ICMPTypeEchoReply {
			return 0, false, false
		}
		return body.Seq, true, true
	case *icmp.TimeExceeded:
		return quotedSeq(body.Data)
	case *icmp.DstUnreach:
		return quotedSeq(body.Data)
	}
	return 0, false, false
}

// quotedSeq reads the sequence number of the echo request a router quotes:
// its IPv4 header, then at least the first 8 bytes of the ICMP message.
func quotedSeq(b []byte) (int, bool, bool) {
	if len(b) < 20 || b[0]>>4 != 4 {
		return 0, false, false
	}
	hl := int(b[0]&0x0f) * 4
	if hl < 20 || len(b) < hl+8 || b[9] != 1 || b[hl] != byte(ipv4.ICMPTypeEcho) {
		return 0, false, false
	}
	return int(binary.BigEndian.Uint16(b[hl+6:])), false, true
}

func peerIP(a net.Addr) string {
	switch v := a.(type) {
	case *net.UDPAddr:
		return v.IP.String()
	case *net.IPAddr:
		return v.IP.String()
	}
	return a.String()
}

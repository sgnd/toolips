package netx

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/toolips/internal/netx/netxtest"
)

// serveDNS starts z and points the name server port at it.
func serveDNS(t *testing.T, z netxtest.Zone) string {
	t.Helper()
	addr := netxtest.Serve(t, z)
	old := nsPort
	_, nsPort, _ = net.SplitHostPort(addr)
	t.Cleanup(func() { nsPort = old })
	return addr
}

func TestCheckDNS(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name string
		z    netxtest.Zone
		want []string // problems, by a word each holds
		open bool
	}{
		{"healthy and signed", netxtest.Zone{Serial: 7, NSCount: 2, Signed: true}, nil, false},
		{"open transfer, unsigned", netxtest.Zone{Serial: 7, NSCount: 2, AXFR: true}, []string{"AXFR", "AXFR", "DNSSEC is off"}, true},
		{"one name server", netxtest.Zone{Serial: 7, NSCount: 1, Signed: true}, []string{"only one"}, false},
		{"lame", netxtest.Zone{Serial: 7, NSCount: 2, Signed: true, Lame: true}, []string{"lame", "lame"}, false},
		{"no name servers", netxtest.Zone{Signed: true}, []string{"no NS records"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := serveDNS(t, c.z)
			h, err := CheckDNS(ctx, "example.test", srv, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if len(h.Problems) != len(c.want) {
				t.Fatalf("problems %q, want %d holding %q", h.Problems, len(c.want), c.want)
			}
			for i, w := range c.want {
				if !strings.Contains(h.Problems[i], w) {
					t.Errorf("problem %d %q does not hold %q", i, h.Problems[i], w)
				}
			}
			if len(h.NS) != c.z.NSCount {
				t.Fatalf("%d name servers, want %d", len(h.NS), c.z.NSCount)
			}
			for _, ns := range h.NS {
				if ns.Serial != c.z.Serial || ns.TransferOpen != c.open || ns.Authoritative == c.z.Lame || !slices.Equal(ns.Addresses, []string{"127.0.0.1"}) {
					t.Errorf("name server %+v; want serial %d, transfer open %t", ns, c.z.Serial, c.open)
				}
			}
			if c.z.Signed && (h.DNSSEC.DNSKEY != 1 || h.DNSSEC.DS != 1 || !h.DNSSEC.Validated) {
				t.Errorf("DNSSEC %+v, want one key, one DS, validated", h.DNSSEC)
			}
		})
	}
}

func TestCheckDNSNotFound(t *testing.T) {
	srv := serveDNS(t, netxtest.Zone{NSCount: 2})
	if _, err := CheckDNS(context.Background(), "missing.test", srv, 2*time.Second); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing domain: %v, want ErrNotFound", err)
	}
}

// A server that takes the question and never answers is a timeout.
func TestCheckDNSTimeout(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	_, err = CheckDNS(context.Background(), "example.test", pc.LocalAddr().String(), 200*time.Millisecond)
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		t.Errorf("a silent server: %v, want a timeout", err)
	}
}

// Name servers that give different serials do not hold the same zone; one
// that does not answer is named.
func TestNSProblems(t *testing.T) {
	got := nsProblems([]NameServer{
		{Host: "a", Authoritative: true, Serial: 1},
		{Host: "b", Authoritative: true, Serial: 2},
		{Host: "c", Error: "it does not answer"},
	})
	want := []string{"name server c: it does not answer", "the name servers give different SOA serials: they do not hold the same copy of the zone"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDNSSECProblems(t *testing.T) {
	for _, c := range []struct {
		d    DNSSEC
		want string
	}{
		{DNSSEC{DNSKEY: 1, DS: 1}, ""},
		{DNSSEC{DS: 1}, "no DNSKEY"},
		{DNSSEC{DNSKEY: 2}, "no DS record"},
		{DNSSEC{}, "DNSSEC is off"},
	} {
		got := strings.Join(dnssecProblems(c.d), "")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%+v: %q, want %q", c.d, got, c.want)
		}
	}
}

func TestCheckDomain(t *testing.T) {
	srv := serveDNS(t, netxtest.Zone{NSCount: 2})
	ctx := context.Background()
	for name, want := range map[string]string{"example.test": "no", "missing.test": "likely", "sub.example.test": "unknown"} {
		d, err := CheckDomain(ctx, name, srv, 2*time.Second)
		if err != nil || d.Available != want || d.Method != "dns" {
			t.Errorf("%s: %+v %v, want available %q", name, d, err, want)
		}
	}
}

func TestServer(t *testing.T) {
	old := resolvConf
	defer func() { resolvConf = old }()
	conf := filepath.Join(t.TempDir(), "resolv.conf")
	if err := os.WriteFile(conf, []byte("nameserver 192.0.2.53\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	resolvConf = conf
	for in, want := range map[string]string{"": "192.0.2.53:53", "192.0.2.1": "192.0.2.1:53", "192.0.2.1:5353": "192.0.2.1:5353", "::1": "[::1]:53", "[::1]:5353": "[::1]:5353", "dns.test": "dns.test:53"} {
		if got, err := Server(in); err != nil || got != want {
			t.Errorf("Server(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	resolvConf = filepath.Join(t.TempDir(), "none")
	if _, err := Server(""); !errors.Is(err, ErrNoServer) {
		t.Errorf("no resolv.conf: %v, want ErrNoServer", err)
	}
}

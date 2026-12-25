package secx_test

import (
	"regexp"
	"testing"
	"time"

	"github.com/sgnd/toolips/internal/secx"
)

var uuidForm = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-([47])[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestUUIDVersionAndVariant(t *testing.T) {
	seen := map[string]bool{}
	for _, v := range []int{4, 7} {
		for i := 0; i < 1000; i++ {
			u := secx.UUID(v, time.Now())
			m := uuidForm.FindStringSubmatch(u)
			if m == nil || m[1] != string(rune('0'+v)) {
				t.Fatalf("UUID(%d) = %q", v, u)
			}
			if seen[u] {
				t.Fatalf("UUID(%d) repeated %s", v, u)
			}
			seen[u] = true
		}
	}
}

// A version 7 UUID starts with its time in milliseconds (RFC 9562, 5.7).
func TestUUIDv7CarriesTheTime(t *testing.T) {
	at := time.UnixMilli(0x0190_1234_5678)
	u := secx.UUID(7, at)
	if u[:13] != "01901234-5678" {
		t.Errorf("UUID(7) = %s; want it to start with 01901234-5678", u)
	}
}

func TestRandomBytes(t *testing.T) {
	a, b := secx.RandomBytes(32), secx.RandomBytes(32)
	if len(a) != 32 || string(a) == string(b) {
		t.Errorf("RandomBytes gave %x and %x", a, b)
	}
}

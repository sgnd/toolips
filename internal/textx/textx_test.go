package textx_test

import (
	"bytes"
	"crypto/rand"
	"slices"
	"testing"

	"github.com/sgnd/toolips/internal/textx"
)

// RFC 4648 section 10 and well-known values.
func TestEncodeKnownValues(t *testing.T) {
	cases := []struct{ enc, in, want string }{
		{"base64", "foobar", "Zm9vYmFy"},
		{"base64", "fo", "Zm8="},
		{"base64url", "\xfb\xff", "-_8"},
		{"base32", "foobar", "MZXW6YTBOI======"},
		{"hex", "foo", "666f6f"},
		{"url", "a b&c=d/é", "a+b%26c%3Dd%2F%C3%A9"},
		{"html", `<a href="x">&'`, "&lt;a href=&#34;x&#34;&gt;&amp;&#39;"},
	}
	for _, c := range cases {
		got, err := textx.Encode(c.enc, []byte(c.in))
		if err != nil || got != c.want {
			t.Errorf("Encode(%s, %q) = %q, %v; want %q", c.enc, c.in, got, err, c.want)
		}
	}
}

func TestDecodeKnownValues(t *testing.T) {
	cases := []struct{ enc, in, want string }{
		{"base64", "Zm9v\nYmFy\n", "foobar"},
		{"base64url", "-_8=", "\xfb\xff"},
		{"base32", "mzxw6ytboi======", "foobar"},
		{"hex", "66 6F 6f", "foo"},
		{"url", "a+b%26c\n", "a b&c"},
		{"html", "&lt;b&gt; &copy; &unknown;", "<b> © &unknown;"},
	}
	for _, c := range cases {
		got, err := textx.Decode(c.enc, c.in)
		if err != nil || string(got) != c.want {
			t.Errorf("Decode(%s, %q) = %q, %v; want %q", c.enc, c.in, got, err, c.want)
		}
	}
}

func TestDecodeRefusesBadInput(t *testing.T) {
	for enc, in := range map[string]string{
		"base64": "Zm9v!", "base64url": "Zm+v", "base32": "189", "hex": "abc", "url": "%zz",
	} {
		if _, err := textx.Decode(enc, in); err == nil {
			t.Errorf("Decode(%s, %q) took bad input", enc, in)
		}
	}
}

func TestUnknownEncoding(t *testing.T) {
	if _, err := textx.Encode("rot13", nil); err == nil {
		t.Error("Encode took rot13")
	}
	if _, err := textx.Decode("rot13", ""); err == nil {
		t.Error("Decode took rot13")
	}
}

// Every encoding gives back the bytes it was given, for random bytes (the
// byte encodings) and for random text (url and html).
func TestRoundTrip(t *testing.T) {
	for i := 0; i < 200; i++ {
		b := make([]byte, i)
		_, _ = rand.Read(b)
		for _, enc := range textx.Encodings {
			in := b
			if enc == "url" || enc == "html" {
				in = bytes.ToValidUTF8(b, []byte("?"))
			}
			s, err := textx.Encode(enc, in)
			if err != nil {
				t.Fatal(err)
			}
			got, err := textx.Decode(enc, s)
			if err != nil || !bytes.Equal(got, in) {
				t.Fatalf("%s round trip of %x: %x, %v", enc, in, got, err)
			}
		}
	}
	if !slices.Contains(textx.Encodings, "base64") {
		t.Error("base64 is missing")
	}
}

// Package textx encodes and decodes bytes as text: base64, base64url,
// base32, hex, URL (percent) encoding and HTML entities. Standard library
// only.
package textx

import (
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html"
	"net/url"
	"strings"
)

// Encodings are the supported encodings, in the order help lists them.
var Encodings = []string{"base64", "base64url", "base32", "hex", "url", "html"}

// Encode returns data in the encoding enc.
func Encode(enc string, data []byte) (string, error) {
	switch enc {
	case "base64":
		return base64.StdEncoding.EncodeToString(data), nil
	case "base64url":
		return base64.RawURLEncoding.EncodeToString(data), nil
	case "base32":
		return base32.StdEncoding.EncodeToString(data), nil
	case "hex":
		return hex.EncodeToString(data), nil
	case "url":
		return url.QueryEscape(string(data)), nil
	case "html":
		return html.EscapeString(string(data)), nil
	}
	return "", unknown(enc)
}

// Decode reads s in the encoding enc. For base64, base64url, base32 and
// hex, white space (line breaks of wrapped output) is skipped, and
// base64url takes the text with or without its "=" padding. HTML never
// fails: text that is not an entity stays as it is.
func Decode(enc, s string) ([]byte, error) {
	switch enc {
	case "base64":
		return base64.StdEncoding.DecodeString(squeeze(s))
	case "base64url":
		return base64.RawURLEncoding.DecodeString(strings.TrimRight(squeeze(s), "="))
	case "base32":
		return base32.StdEncoding.DecodeString(strings.ToUpper(squeeze(s)))
	case "hex":
		return hex.DecodeString(squeeze(s))
	case "url":
		v, err := url.QueryUnescape(strings.TrimRight(s, "\r\n"))
		return []byte(v), err
	case "html":
		return []byte(html.UnescapeString(s)), nil
	}
	return nil, unknown(enc)
}

func unknown(enc string) error {
	return fmt.Errorf("encoding must be one of %s (got %q)", strings.Join(Encodings, ", "), enc)
}

// squeeze removes every space, tab and line break.
func squeeze(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		}
		return r
	}, s)
}

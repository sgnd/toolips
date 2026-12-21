package out

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// SafeText escapes terminal-control characters in untrusted strings (file
// names, header values, CT fields, DNS records) before they reach a
// terminal; a bidirectional control is written as \u202e. Only tab and
// newline pass through: a carriage return could overwrite a line already
// printed. A byte that is not UTF-8 is written as its value too (\x9b),
// because a terminal in 8-bit mode acts on a raw 0x9b as it acts on the
// escape sequence that starts with ESC [.
func SafeText(s string) string {
	if !needsSafe(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size, bad := next(s, i)
		switch {
		case bad && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i]) // a control below 0x80, or a byte that is not UTF-8
		case bad && r > 0xff:
			fmt.Fprintf(&b, `\u%04x`, r) // a bidirectional control
		case bad:
			fmt.Fprintf(&b, `\x%02x`, r) // a C1 control, which UTF-8 writes as two bytes
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

func needsSafe(s string) bool {
	for i := 0; i < len(s); {
		_, size, bad := next(s, i)
		if bad {
			return true
		}
		i += size
	}
	return false
}

// next reads the character at s[i]. bad says that a terminal may act on it:
// a control character, or a byte that is not UTF-8 (the character U+FFFD
// itself is three bytes and is text).
func next(s string, i int) (r rune, size int, bad bool) {
	r, size = utf8.DecodeRuneInString(s[i:])
	return r, size, isControl(r) || (r == utf8.RuneError && size == 1)
}

// isControl says whether a terminal acts on r rather than showing it: a C0
// or C1 control other than tab and newline, DEL, or a bidirectional
// embedding, override or isolate (U+202A to U+202E, U+2066 to U+2069), which
// changes the order the text after it is shown in.
func isControl(r rune) bool {
	return (r < 0x20 && r != '\t' && r != '\n') || r == 0x7f || (r >= 0x80 && r <= 0x9f) ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}

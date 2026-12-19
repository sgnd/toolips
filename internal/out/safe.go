package out

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// SafeText escapes terminal-control characters in untrusted strings (file
// names, header values, CT fields, scanned lines) before they reach a
// terminal. Only tab and newline pass through: a carriage return could
// overwrite a line already printed. A byte that is not UTF-8 is written as its
// value too (\x9b), because a terminal in 8-bit mode acts on a raw 0x9b as it
// acts on the escape sequence that starts with ESC [.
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

func isControl(r rune) bool {
	return (r < 0x20 && r != '\t' && r != '\n') || r == 0x7f || (r >= 0x80 && r <= 0x9f)
}

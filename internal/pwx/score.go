// Package pwx scores the strength of a password and hashes and checks
// passwords with bcrypt and Argon2id. It never sends a password anywhere
// and never keeps one.
package pwx

import (
	_ "embed"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// common.txt is Pwdb_top-1000.txt of SecLists (MIT licence), at commit
// 12274c98fdebe98c7a7284914436a472ed469aed of
// github.com/danielmiessler/SecLists: the 1000 passwords seen most often in
// leaked password lists, one per line.
//
//go:embed common.txt
var commonText string

var common = func() map[string]bool {
	m := map[string]bool{}
	for _, l := range strings.Split(commonText, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			m[strings.ToLower(l)] = true
		}
	}
	return m
}()

// Labels name the scores 0 to 4.
var Labels = []string{"very weak", "weak", "fair", "good", "strong"}

// Score is how strong a password is, and why.
type Score struct {
	Score    int      `json:"score"`
	Label    string   `json:"label"`
	Length   int      `json:"length"`
	Classes  []string `json:"classes"`
	Bits     float64  `json:"bits"`
	Findings []string `json:"findings"`
}

// The bit thresholds of the scores 1 to 4.
var thresholds = []float64{28, 36, 60, 80}

// minLength is the shortest password that may score above 1.
const minLength = 8

// Check scores a password. The method:
//
//  1. Each character is in a class: lower case, upper case, digit, symbol
//     (other ASCII) or other (any non-ASCII letter). The pool is the sum of
//     the sizes of the classes used: 26, 26, 10, 33 and 100.
//  2. Each character adds log2(pool) bits, but a character that continues a
//     run of three or more (the same character repeated, as in "aaa", or a
//     sequence up or down, as in "abc", "321" or "qwe" on a keyboard row)
//     adds 1 bit.
//  3. A password that is in the common list, also after it is put in lower
//     case, common letter swaps are undone (0 to o, 1 to i, 3 to e, 4 and @
//     to a, 5 and $ to s, 7 to t) and digits and symbols at its end are
//     taken off (when 4 or more letters are left), scores 0.
//  4. The score is 0 under 28 bits, 1 under 36, 2 under 60, 3 under 80 and
//     4 from 80. A password shorter than 8 characters scores at most 1.
func Check(pw string) Score {
	runes := []rune(pw)
	s := Score{Length: len(runes), Classes: []string{}, Findings: []string{}}
	pool, classes := poolOf(runes)
	s.Classes = classes
	weak := runMarks(runes)
	perChar := 0.0
	if pool > 0 {
		perChar = math.Log2(float64(pool))
	}
	bits, repeated := 0.0, 0
	for i := range runes {
		if weak[i] {
			bits++
			repeated++
			continue
		}
		bits += perChar
	}
	s.Bits = math.Round(bits*10) / 10
	for s.Score < len(thresholds) && bits >= thresholds[s.Score] {
		s.Score++
	}
	if repeated > 0 {
		s.Findings = append(s.Findings, "has repeated or sequential characters")
	}
	if s.Length < minLength {
		s.Findings = append(s.Findings, "is shorter than 8 characters")
		s.Score = min(s.Score, 1)
	}
	if IsCommon(pw) {
		s.Findings = append(s.Findings, "is a common password")
		s.Score = 0
	}
	if len(classes) == 1 && s.Length > 0 {
		s.Findings = append(s.Findings, "uses one kind of character")
	}
	s.Label = Labels[s.Score]
	return s
}

func poolOf(runes []rune) (int, []string) {
	var lower, upper, digit, symbol, other bool
	for _, r := range runes {
		switch {
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= '0' && r <= '9':
			digit = true
		case r < utf8.RuneSelf:
			symbol = true
		default:
			other = true
		}
	}
	pool, classes := 0, []string{}
	for _, c := range []struct {
		on   bool
		name string
		size int
	}{{lower, "lower", 26}, {upper, "upper", 26}, {digit, "digit", 10}, {symbol, "symbol", 33}, {other, "other", 100}} {
		if c.on {
			pool += c.size
			classes = append(classes, c.name)
		}
	}
	return pool, classes
}

// keyRows are the rows of a US keyboard, for sequences such as "qwe".
var keyRows = []string{"qwertyuiop", "asdfghjkl", "zxcvbnm", "1234567890"}

// step says whether b follows a in a run: the same character, the next or
// the one before in Unicode order, or a neighbour on a keyboard row.
func step(a, b rune, dir int) bool {
	switch dir {
	case 0:
		return a == b
	case 1, -1:
		return b-a == rune(dir)
	}
	la, lb := unicode.ToLower(a), unicode.ToLower(b)
	for _, row := range keyRows {
		i, j := strings.IndexRune(row, la), strings.IndexRune(row, lb)
		if i >= 0 && j >= 0 && j-i == dir/2 {
			return true
		}
	}
	return false
}

// runMarks marks each character that continues a run of three or more:
// a repeat, a sequence up or down, or a keyboard row forward or back.
func runMarks(runes []rune) []bool {
	weak := make([]bool, len(runes))
	for _, dir := range []int{0, 1, -1, 2, -2} {
		start := 0
		for i := 1; i <= len(runes); i++ {
			if i < len(runes) && step(runes[i-1], runes[i], dir) {
				continue
			}
			if i-start >= 3 {
				for k := start + 1; k < i; k++ {
					weak[k] = true
				}
			}
			start = i
		}
	}
	return weak
}

var unswap = strings.NewReplacer("0", "o", "1", "i", "3", "e", "4", "a", "@", "a", "5", "s", "$", "s", "7", "t")

// IsCommon says whether pw is in the common list, as it is or in the plain
// form of step 3 of Check.
func IsCommon(pw string) bool {
	low := strings.ToLower(pw)
	if common[low] {
		return true
	}
	plain := strings.TrimRightFunc(low, func(r rune) bool { return !unicode.IsLetter(r) })
	if len(plain) >= minPlain && common[plain] {
		return true
	}
	swapped := unswap.Replace(low)
	if common[swapped] {
		return true
	}
	plain = strings.TrimRightFunc(unswap.Replace(plain), func(r rune) bool { return !unicode.IsLetter(r) })
	return len(plain) >= minPlain && common[plain]
}

// minPlain is the shortest word left after the end is taken off that still
// counts: "p" and "mar" are in the list, "p8372946" is not common.
const minPlain = 4

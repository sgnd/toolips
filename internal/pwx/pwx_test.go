package pwx

import (
	"bytes"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// Known weak passwords: common ones, common ones with letter swaps and a
// number at the end, repeats, sequences, keyboard rows and short ones. Each
// must score 0 or 1.
var weakSet = []string{
	"password", "123456", "123456789", "qwerty", "iloveyou", "dragon",
	"P@ssw0rd!", "Passw0rd1", "monkey2024", "letmein!!", "Qwerty123",
	"aaaaaaaaaaaa", "abcdefghijkl", "1234567890", "qwertyuiop", "zyxwvuts",
	"Ab1!", "x7#Q", "11112222", "baseball", "sunshine1",
}

// Known strong passwords: long passphrases and long random strings of
// several kinds. Each must score 3 or 4.
var strongSet = []string{
	"correct horse battery staple",
	"Xk#9vT!q2Lm$8zR@",
	"tR7$wQ9!pZ2&vB4^",
	"blue-Kettle-49-sunrise-Ocean",
	"mY dog eats 7 orange socks!",
	"Gq8dV2nL5wJ3kP9z",
	"hunter-glacier-pepper-violin-71",
}

func TestCheckWeakSet(t *testing.T) {
	for _, pw := range weakSet {
		if s := Check(pw); s.Score > 1 {
			t.Errorf("%q scored %d (%s, %.1f bits), want 0 or 1", pw, s.Score, s.Label, s.Bits)
		}
	}
}

func TestCheckStrongSet(t *testing.T) {
	for _, pw := range strongSet {
		if s := Check(pw); s.Score < 3 {
			t.Errorf("%q scored %d (%s, %.1f bits, %v), want 3 or 4", pw, s.Score, s.Label, s.Bits, s.Findings)
		}
	}
}

// The parts of the method, each on a value worked out by hand.
func TestCheckMethod(t *testing.T) {
	for _, c := range []struct {
		pw       string
		bits     float64
		score    int
		classes  string
		findings string
	}{
		// 12 lower case letters, no run: 12 * log2(26) = 56.4.
		{"qmzvkrbnhwjt", 56.4, 2, "lower", "uses one kind of character"},
		// "aaaa" is one fresh character and three of a run: 4.7 + 3.
		{"aaaa", 7.7, 0, "lower", "has repeated or sequential characters;is shorter than 8 characters;is a common password;uses one kind of character"},
		// 8 characters of the four ASCII kinds, pool 95: 8 * 6.57 = 52.6.
		{"Gq8!dV2#", 52.6, 2, "lower,upper,digit,symbol", ""},
		// A non-ASCII letter adds a pool of 100.
		{"ÿÿÿÿ", 9.6, 0, "other", "has repeated or sequential characters;is shorter than 8 characters;uses one kind of character"},
		{"", 0, 0, "", "is shorter than 8 characters"},
	} {
		s := Check(c.pw)
		if s.Bits != c.bits || s.Score != c.score || strings.Join(s.Classes, ",") != c.classes || strings.Join(s.Findings, ";") != c.findings {
			t.Errorf("%q: got %.1f bits, score %d, classes %v, findings %v", c.pw, s.Bits, s.Score, s.Classes, s.Findings)
		}
		if s.Label != Labels[s.Score] {
			t.Errorf("%q: label %q for score %d", c.pw, s.Label, s.Score)
		}
	}
}

func TestIsCommon(t *testing.T) {
	for pw, want := range map[string]bool{
		"password": true, "PASSWORD": true, "p@ssw0rd": true, "password123!": true,
		"p8372946": false, "mar1999": false, "Xk#9vT!q": false,
	} {
		if got := IsCommon(pw); got != want {
			t.Errorf("IsCommon(%q) = %v, want %v", pw, got, want)
		}
	}
}

func TestHashAndVerify(t *testing.T) {
	for _, algo := range []string{"argon2id", "bcrypt"} {
		h, err := Hash("tR7$wQ9!pZ2&", algo, BcryptMin)
		if err != nil {
			t.Fatal(err)
		}
		if Algorithm(h) != algo || strings.Contains(h, "tR7$wQ9") {
			t.Errorf("%s: hash %q", algo, h)
		}
		if err := Verify("tR7$wQ9!pZ2&", h); err != nil {
			t.Errorf("%s: the right password: %v", algo, err)
		}
		if err := Verify("tR7$wQ9!pZ2*", h); !errors.Is(err, ErrMismatch) {
			t.Errorf("%s: a wrong password: %v", algo, err)
		}
		if h2, _ := Hash("tR7$wQ9!pZ2&", algo, BcryptMin); h2 == h {
			t.Errorf("%s: two hashes of one password are the same; the salt is not random", algo)
		}
	}
	if _, err := Hash(strings.Repeat("a", 73), "bcrypt", BcryptMin); !errors.Is(err, ErrTooLong) {
		t.Errorf("a password of 73 bytes: %v", err)
	}
}

// A hash from outside is read with its settings capped: none can make a
// check take more than 256 MiB or 16 passes.
func TestVerifyRefusesBadHashes(t *testing.T) {
	const salt, key = "c2FsdHNhbHRzYWx0c2FsdA", "a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2U"
	for _, h := range []string{
		"",
		"plain",
		"$2b$04$short",
		"$argon2id$v=19$m=65536,t=3,p=4$" + salt,
		"$argon2id$v=16$m=65536,t=3,p=4$" + salt + "$" + key,
		"$argon2id$v=19$m=4194304,t=3,p=4$" + salt + "$" + key,
		"$argon2id$v=19$m=65536,t=1000,p=4$" + salt + "$" + key,
		"$argon2id$v=19$m=262145,t=3,p=4$" + salt + "$" + key,
		"$argon2id$v=19$m=65536,t=17,p=4$" + salt + "$" + key,
		"$argon2id$v=19$m=65536,t=3,p=0$" + salt + "$" + key,
		"$argon2id$v=19$m=65536,t=3,p=300$" + salt + "$" + key,
		"$argon2id$v=19$m=65536,t=3$" + salt + "$" + key,
		"$argon2id$v=19$m=65536,t=3,p=4,p=4$" + salt + "$" + key,
		"$argon2id$v=19$m=65536,t=3,p=4$!!$" + key,
		"$argon2id$v=19$m=65536,t=3,p=4$" + salt + "$a2V5",
	} {
		if err := Verify("pw", h); !errors.Is(err, ErrHashInvalid) {
			t.Errorf("%q: %v, want ErrHashInvalid", h, err)
		}
	}
}

// The scorer takes any string: it never panics, its score is 0 to 4 and
// matches its label, and the same input gives the same answer.
func FuzzCheck(f *testing.F) {
	for _, s := range append(append([]string{"", "\xff", "aaa", "ÿ"}, weakSet...), strongSet...) {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, pw string) {
		s := Check(pw)
		if s.Score < 0 || s.Score > 4 || s.Label != Labels[s.Score] || s.Bits < 0 {
			t.Fatalf("%q: %+v", pw, s)
		}
		if Check(pw).Score != s.Score {
			t.Fatalf("%q: two answers", pw)
		}
		if IsCommon(pw) && s.Score != 0 {
			t.Fatalf("%q is common and scored %d", pw, s.Score)
		}
	})
}

// Settings at the caps are read; one step over is refused. The edges are
// counted from the help text (256 MiB, 16 passes), not from the constants.
func TestArgonSettingsCaps(t *testing.T) {
	const salt, key = "c2FsdHNhbHRzYWx0c2FsdA", "a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2U"
	for _, c := range []struct {
		settings string
		ok       bool
	}{
		{"m=262144,t=1,p=1", true},
		{"m=262145,t=1,p=1", false},
		{"m=8,t=16,p=1", true},
		{"m=8,t=17,p=1", false},
	} {
		_, err := parseArgon("$argon2id$v=19$" + c.settings + "$" + salt + "$" + key)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v, want read=%v", c.settings, err, c.ok)
		}
	}
}

// Each character lands in its class at the edges of the ranges: A and Z are
// upper case, 9 is a digit, U+007F is a symbol and U+0080 is other.
func TestCheckClassEdges(t *testing.T) {
	for pw, want := range map[string]string{
		"A":      "upper",
		"Z":      "upper",
		"9":      "digit",
		"\u007f": "symbol",
		"\u0080": "other",
	} {
		if got := strings.Join(Check(pw).Classes, ","); got != want {
			t.Errorf("%q: classes %q, want %q", pw, got, want)
		}
	}
}

// A run is three characters or more, in each direction: a repeat, a
// sequence down, and a keyboard row forward and back from its first key.
// Two characters are no run.
func TestCheckRunsOfThree(t *testing.T) {
	const runFinding = "has repeated or sequential characters"
	for pw, want := range map[string]bool{
		"aaa": true,
		"cba": true,
		"qwe": true,
		"ewq": true,
		"aa":  false,
		"qw":  false,
		"qe":  false,
	} {
		got := slices.Contains(Check(pw).Findings, runFinding)
		if got != want {
			t.Errorf("%q: run found %v, want %v", pw, got, want)
		}
	}
	// "qwe": one fresh character of the lower case pool and two of a run,
	// log2(26) + 2 = 6.7 bits.
	if s := Check("qwe"); s.Bits != 6.7 {
		t.Errorf("qwe: %.1f bits, want 6.7", s.Bits)
	}
}

// A common word of four letters with a letter swap and digits at its end
// is common: "l0ve99" is "love".
func TestIsCommonSwappedShortWord(t *testing.T) {
	if !IsCommon("l0ve99") {
		t.Error(`IsCommon("l0ve99") = false, want true`)
	}
}

// bcrypt takes a password of exactly 72 bytes and refuses 73.
func TestHashBcryptLengthEdge(t *testing.T) {
	pw := strings.Repeat("a", BcryptMaxBytes)
	h, err := Hash(pw, "bcrypt", BcryptMin)
	if err != nil {
		t.Fatalf("72 bytes: %v", err)
	}
	if err := Verify(pw, h); err != nil {
		t.Errorf("72 bytes: verify %v", err)
	}
	if _, err := Hash(pw+"a", "bcrypt", BcryptMin); !errors.Is(err, ErrTooLong) {
		t.Errorf("73 bytes: %v, want ErrTooLong", err)
	}
}

// The edges of the Argon2id settings read from a hash: 64 lanes, 8 KiB a
// lane, a salt of 8 to 64 bytes and a key of 16 to 128 bytes are read; one
// step past each is refused.
func TestArgonHashFieldEdges(t *testing.T) {
	b64 := func(n int) string { return base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{7}, n)) }
	salt, key := b64(16), b64(32)
	for _, c := range []struct {
		name, settings, salt, key string
		ok                        bool
	}{
		{"64 lanes", "m=512,t=1,p=64", salt, key, true},
		{"65 lanes", "m=520,t=1,p=65", salt, key, false},
		{"8 KiB a lane", "m=32,t=1,p=4", salt, key, true},
		{"under 8 KiB a lane", "m=31,t=1,p=4", salt, key, false},
		{"salt of 8", "m=8,t=1,p=1", b64(8), key, true},
		{"salt of 7", "m=8,t=1,p=1", b64(7), key, false},
		{"salt of 64", "m=8,t=1,p=1", b64(64), key, true},
		{"salt of 65", "m=8,t=1,p=1", b64(65), key, false},
		{"key of 16", "m=8,t=1,p=1", salt, b64(16), true},
		{"key of 15", "m=8,t=1,p=1", salt, b64(15), false},
		{"key of 128", "m=8,t=1,p=1", salt, b64(128), true},
		{"key of 129", "m=8,t=1,p=1", salt, b64(129), false},
	} {
		err := Verify("pw", "$argon2id$v=19$"+c.settings+"$"+c.salt+"$"+c.key)
		if c.ok && !errors.Is(err, ErrMismatch) {
			t.Errorf("%s: %v, want the hash read (ErrMismatch)", c.name, err)
		}
		if !c.ok && !errors.Is(err, ErrHashInvalid) {
			t.Errorf("%s: %v, want ErrHashInvalid", c.name, err)
		}
	}
}

// No entry of the common list that is four characters ending in a letter
// (the shortest word left once digits and symbols at the end are taken off)
// holds a character that the letter swaps change (0, 1, 3, 4, @, 5, $, 7).
func TestCommonShortEntriesHaveNoSwaps(t *testing.T) {
	for w := range common {
		r, _ := utf8.DecodeLastRuneInString(w)
		if len(w) == minPlain && unicode.IsLetter(r) && unswap.Replace(w) != w {
			t.Errorf("%q changes under the letter swaps", w)
		}
	}
}

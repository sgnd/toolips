// Package hashx computes file checksums and checks sha256sum-style lists.
package hashx

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Algos are the supported algorithms. sha1 and md5 are for checking old
// sums only: they are broken for security use.
var Algos = []string{"sha256", "sha512", "sha1", "md5"}

func newHash(algo string) (hash.Hash, error) {
	switch algo {
	case "sha256":
		return sha256.New(), nil
	case "sha512":
		return sha512.New(), nil
	case "sha1":
		return sha1.New(), nil
	case "md5":
		return md5.New(), nil
	default:
		return nil, fmt.Errorf("algorithm must be one of %s (got %q)", strings.Join(Algos, ", "), algo)
	}
}

// Sum returns the hex checksum of the file at path, read as a stream.
func Sum(path, algo string) (string, error) {
	return SumFile(path, algo, nil)
}

// SumFile is Sum, or the HMAC of the file under key when key is not nil.
func SumFile(path, algo string, key []byte) (string, error) {
	if _, err := newHash(algo); err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return SumReader(f, algo, key)
}

// SumReader returns the hex checksum of everything r holds, or its HMAC
// under key when key is not nil. An empty key is an HMAC with an empty key.
// The key is never part of an error.
func SumReader(r io.Reader, algo string, key []byte) (string, error) {
	h, err := newHash(algo)
	if err != nil {
		return "", err
	}
	if key != nil {
		h = hmac.New(func() hash.Hash { n, _ := newHash(algo); return n }, key)
	}
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Entry is one line of a sum file.
type Entry struct {
	Sum  string
	File string
}

// releaseWord starts the first line of the checksums.txt of a toolips
// release: "toolips-release v1.0.0 2027-01-05", its tag and its day.
const releaseWord = "toolips-release"

// ParseSumFile reads "<hex>  <name>" lines (the sha256sum format; a "*"
// before the name, for binary mode, is allowed). Blank lines, a byte order
// mark and CR line ends are skipped, and so is a first line
// "toolips-release TAG DAY", which the checksums.txt of a toolips release
// starts with. A list with no line to check is an error: a check of no file
// proves nothing, and a list cut short in a download would pass.
//
// It also reads the JSON answer of "toolips file hash" (what
// "toolips file hash FILE > sums" saves when the output is not a terminal):
// its data.files, each a file and its sum.
func ParseSumFile(r io.Reader) ([]Entry, error) {
	br := bufio.NewReader(r)
	if first, err := firstByte(br); err == nil && first == '{' {
		return parseHashJSON(br)
	}
	var out []Entry
	sc := bufio.NewScanner(br)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimRight(sc.Text(), "\r")
		if n == 1 {
			line = strings.TrimPrefix(line, "\ufeff")
			if f := strings.Fields(line); len(f) == 3 && f[0] == releaseWord {
				continue
			}
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		sum, name, ok := strings.Cut(line, " ")
		name = strings.TrimPrefix(strings.TrimPrefix(name, " "), "*")
		if !ok || name == "" || !isHex(sum) {
			return nil, fmt.Errorf("line %d is not \"<checksum>  <file>\"", n)
		}
		out = append(out, Entry{Sum: strings.ToLower(sum), File: name})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("the list holds no checksums")
	}
	return out, nil
}

// firstByte is the first byte of br after white space and a byte order
// mark; it reads nothing, so line numbers stay as they are.
func firstByte(br *bufio.Reader) (byte, error) {
	head, err := br.Peek(512)
	if len(head) == 0 {
		return 0, err
	}
	head = bytes.TrimLeft(bytes.TrimPrefix(head, []byte("\ufeff")), " \t\r\n")
	if len(head) == 0 {
		return 0, io.EOF
	}
	return head[0], nil
}

// ErrKeyed is a list of HMACs, saved from "toolips file hash --key-file":
// they are not checksums, so no file can be checked against them.
var ErrKeyed = errors.New("the list holds HMACs made with a key (file hash --key-file), not checksums")

// parseHashJSON reads the JSON answer of "toolips file hash".
func parseHashJSON(r io.Reader) ([]Entry, error) {
	var env struct {
		Command string `json:"command"`
		Data    struct {
			HMAC  bool `json:"hmac"`
			Files []struct {
				File string `json:"file"`
				Sum  string `json:"sum"`
			} `json:"files"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(r, 64<<20)).Decode(&env); err != nil || env.Command != "file.hash" {
		return nil, errors.New(`the list is JSON, but not the answer of "toolips file hash"`)
	}
	if env.Data.HMAC {
		return nil, ErrKeyed
	}
	var out []Entry
	for _, f := range env.Data.Files {
		if f.File == "" || !isHex(f.Sum) {
			return nil, fmt.Errorf("the entry for %q holds no checksum", f.File)
		}
		out = append(out, Entry{Sum: strings.ToLower(f.Sum), File: f.File})
	}
	if len(out) == 0 {
		return nil, errors.New("the list holds no checksums")
	}
	return out, nil
}

// AlgoForLength picks the algorithm from a hex checksum's length.
func AlgoForLength(n int) (string, error) {
	switch n {
	case 64:
		return "sha256", nil
	case 128:
		return "sha512", nil
	case 40:
		return "sha1", nil
	case 32:
		return "md5", nil
	default:
		return "", fmt.Errorf("a %d-character checksum matches no supported algorithm", n)
	}
}

// Status of one file in Verify.
const (
	StatusOK       = "ok"
	StatusMismatch = "mismatch"
	StatusMissing  = "missing"
	// StatusUnlisted is a file named to Verify that the list does not hold.
	StatusUnlisted = "unlisted"
)

// Result is the outcome for one file in Verify.
type Result struct {
	File   string `json:"file"`
	Algo   string `json:"algo,omitempty"`
	Status string `json:"status"`
}

// Verify checks the files of sumFile. File names in the list are relative
// to the folder that holds it, as sha256sum writes them. With no files
// named it checks every line of the list. Otherwise it checks the named
// files only, each at the path given, against its line of the list: the
// line of the same file on disk, else the line that writes the path as
// given, else the one line with its file name; a named file that has no
// line is StatusUnlisted.
func Verify(sumFile string, files []string) ([]Result, error) {
	f, err := os.Open(sumFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := ParseSumFile(f)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(sumFile)
	if len(files) == 0 {
		results := make([]Result, 0, len(entries))
		for _, e := range entries {
			r, err := check(e, e.File, filepath.Join(dir, e.File))
			if err != nil {
				return nil, err
			}
			results = append(results, r)
		}
		return results, nil
	}
	results := make([]Result, 0, len(files))
	for _, name := range files {
		e, ok := lineFor(entries, dir, name)
		if !ok {
			results = append(results, Result{File: name, Status: StatusUnlisted})
			continue
		}
		r, err := check(e, name, name)
		if err != nil {
			return nil, err
		}
		results = append(results, r)
	}
	return results, nil
}

// check compares the file at path with the checksum of line e; shown is the
// name the result gives.
func check(e Entry, shown, path string) (Result, error) {
	algo, err := AlgoForLength(len(e.Sum))
	if err != nil {
		return Result{}, fmt.Errorf("%s: %w", e.File, err)
	}
	r := Result{File: shown, Algo: algo}
	got, err := Sum(path, algo)
	switch {
	case err != nil:
		r.Status = StatusMissing
	case got == e.Sum:
		r.Status = StatusOK
	default:
		r.Status = StatusMismatch
	}
	return r, nil
}

// lineFor is the line of the list (in folder dir) for the file named name:
// the line of the same file on disk, else the line that writes name as it
// is given, else the one line whose file name is that of name.
func lineFor(entries []Entry, dir, name string) (Entry, bool) {
	if st, err := os.Stat(name); err == nil {
		for _, e := range entries {
			if lt, err := os.Stat(filepath.Join(dir, e.File)); err == nil && os.SameFile(st, lt) {
				return e, true
			}
		}
	}
	given := filepath.ToSlash(filepath.Clean(name))
	for _, e := range entries {
		if path.Clean(filepath.ToSlash(e.File)) == given {
			return e, true
		}
	}
	var found []Entry
	for _, e := range entries {
		if path.Base(filepath.ToSlash(e.File)) == filepath.Base(name) {
			found = append(found, e)
		}
	}
	if len(found) == 1 {
		return found[0], true
	}
	return Entry{}, false
}

func isHex(s string) bool {
	if s == "" {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

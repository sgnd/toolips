package hashx_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/hashx"
)

func TestSumKnownValues(t *testing.T) {
	p := filepath.Join(t.TempDir(), "abc.txt")
	if err := os.WriteFile(p, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"sha256": "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		"sha1":   "a9993e364706816aba3e25717850c26c9cd0d89d",
		"md5":    "900150983cd24fb0d6963f7d28e17f72",
	}
	for algo, sum := range want {
		got, err := hashx.Sum(p, algo)
		if err != nil || got != sum {
			t.Errorf("%s = %s, %v; want %s", algo, got, err, sum)
		}
	}
	if s, _ := hashx.Sum(p, "sha512"); len(s) != 128 {
		t.Errorf("sha512 length %d", len(s))
	}
	if _, err := hashx.Sum(p, "crc32"); err == nil {
		t.Error("unknown algorithm accepted")
	}
}

func TestVerify(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("abc"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "b.txt"), []byte("changed"), 0o644)
	sums := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  a.txt\n" +
		"BA7816BF8F01CFEA414140DE5DAE2223B00361A396177A9CB410FF61F20015AD *b.txt\n" +
		"\n" +
		"900150983cd24fb0d6963f7d28e17f72  gone.txt\n"
	sumFile := filepath.Join(dir, "checksums.txt")
	_ = os.WriteFile(sumFile, []byte(sums), 0o644)
	res, err := hashx.Verify(sumFile, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range res {
		got = append(got, r.File+"="+r.Status+"/"+r.Algo)
	}
	want := "a.txt=ok/sha256 b.txt=mismatch/sha256 gone.txt=missing/md5"
	if strings.Join(got, " ") != want {
		t.Errorf("got %v, want %s", got, want)
	}
}

func TestParseSumFileRejectsJunk(t *testing.T) {
	for _, in := range []string{"not a sum line\n", "zz  file\n", "abcd\n"} {
		if _, err := hashx.ParseSumFile(strings.NewReader(in)); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
}

// A list that names no file proves nothing: checking it must fail, as
// sha256sum -c does, so a cut or failed download of the list is not
// "verified".
func TestParseSumFileRefusesAnEmptyList(t *testing.T) {
	for _, in := range []string{"", "\n\n  \n", "\r\n"} {
		if _, err := hashx.ParseSumFile(strings.NewReader(in)); err == nil {
			t.Errorf("accepted the empty list %q", in)
		}
	}
	if _, err := hashx.ParseSumFile(strings.NewReader("900150983cd24fb0d6963f7d28e17f72  a.txt\n")); err != nil {
		t.Errorf("refused a list of one: %v", err)
	}
}

// statuses is "file=status" for each result, in order.
func statuses(res []hashx.Result) string {
	var got []string
	for _, r := range res {
		got = append(got, r.File+"="+r.Status)
	}
	return strings.Join(got, " ")
}

// The checksums.txt of the v0.5.1 release, as it was published, starts
// with the line "toolips-release v0.5.1 2026-12-22", which make dist writes
// and install.sh reads. Beside it is the install.sh of that release, the one
// file of the list that is small enough to keep here.
func TestVerifyReadsTheReleaseList(t *testing.T) {
	list := filepath.Join("testdata", "v0.5.1", "checksums.txt")
	res, err := hashx.Verify(list, nil)
	if err != nil {
		t.Fatalf("the release list is refused: %v", err)
	}
	want := "toolips_darwin_amd64.tar.gz=missing toolips_darwin_arm64.tar.gz=missing " +
		"toolips_linux_amd64.tar.gz=missing toolips_linux_arm64.tar.gz=missing " +
		"toolips_windows_amd64.zip=missing toolips_windows_arm64.zip=missing install.sh=ok"
	if got := statuses(res); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

// A person who downloaded one file checks that file only: the other files
// of the list are not missing. A file is found in the list by its path as
// the list writes it, or by its name alone.
func TestVerifyChecksTheNamedFilesOnly(t *testing.T) {
	list := filepath.Join("testdata", "v0.5.1", "checksums.txt")
	inst := filepath.Join("testdata", "v0.5.1", "install.sh")
	res, err := hashx.Verify(list, []string{inst})
	if err != nil {
		t.Fatal(err)
	}
	if got := statuses(res); got != inst+"=ok" {
		t.Errorf("one named file: got %s, want %s=ok", got, inst)
	}

	dir := t.TempDir()
	other := filepath.Join(dir, "notes.txt")
	_ = os.WriteFile(other, []byte("abc"), 0o644)
	changed := filepath.Join(dir, "install.sh")
	_ = os.WriteFile(changed, []byte("echo changed\n"), 0o644)
	gone := filepath.Join(dir, "toolips_linux_arm64.tar.gz")
	res, err = hashx.Verify(list, []string{other, changed, gone})
	if err != nil {
		t.Fatal(err)
	}
	want := other + "=unlisted " + changed + "=mismatch " + gone + "=missing"
	if got := statuses(res); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

// When two lines of a list have the same file name in other folders, a
// name alone matches neither: the file is named as the list writes it, or
// by a path to the same file.
func TestVerifyNamedFileByItsListPath(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"a", "b"} {
		_ = os.MkdirAll(filepath.Join(dir, d), 0o755)
		_ = os.WriteFile(filepath.Join(dir, d, "x.txt"), []byte("abc"), 0o644)
	}
	list := filepath.Join(dir, "sums.txt")
	_ = os.WriteFile(list, []byte("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  a/x.txt\n"+
		"0000000000000000000000000000000000000000000000000000000000000000  b/x.txt\n"), 0o644)
	res, err := hashx.Verify(list, []string{filepath.Join(dir, "a", "x.txt"), "x.txt", "a/x.txt"})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "a", "x.txt") + "=ok x.txt=unlisted a/x.txt=missing"
	if got := statuses(res); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

// The release line is read as the first line of a list only, and its
// shape is "toolips-release TAG DAY".
func TestParseSumFileReleaseLine(t *testing.T) {
	sum := "900150983cd24fb0d6963f7d28e17f72  a.txt\n"
	for _, ok := range []string{
		"toolips-release v1.0.0 2027-01-05\n" + sum,
		"\ufefftoolips-release v1.0.0 2027-01-05\r\n" + sum,
	} {
		if e, err := hashx.ParseSumFile(strings.NewReader(ok)); err != nil || len(e) != 1 {
			t.Errorf("%q: %v, %d entries; want one entry", ok, err, len(e))
		}
	}
	for _, bad := range []string{
		sum + "toolips-release v1.0.0 2027-01-05\n",
		"\n" + "toolips-release v1.0.0 2027-01-05\n" + sum,
		"toolips-release v1.0.0\n" + sum,
		"toolips-release\n" + sum,
		"toolips-release v1.0.0 2027-01-05\n",
	} {
		if _, err := hashx.ParseSumFile(strings.NewReader(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// The sha256sum format as other tools write it: "*" for binary mode, CRLF
// line ends, a byte order mark, names with spaces and letters of any
// language.
func TestParseSumFileCommonForms(t *testing.T) {
	in := "\ufeff900150983cd24fb0d6963f7d28e17f72 *фото 日本.png\r\n" +
		"900150983cd24fb0d6963f7d28e17f72  my file.txt\n"
	e, err := hashx.ParseSumFile(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(e) != 2 || e[0].File != "фото 日本.png" || e[1].File != "my file.txt" {
		t.Errorf("got %+v", e)
	}
}

// RFC 4231 test case 2 (HMAC-SHA-256 and HMAC-SHA-512) and RFC 2202 test
// case 2 (HMAC-SHA-1 and HMAC-MD5): key "Jefe".
func TestSumReaderHMACKnownValues(t *testing.T) {
	want := map[string]string{
		"sha256": "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843",
		"sha512": "164b7a7bfcf819e2e395fbe73b56e0a387bd64222e831fd610270cd7ea2505549758bf75c05a994a6d034f65f8f0e6fdcaeab1a34d4a6b4b636e070a38bce737",
		"sha1":   "effcdf6ae5eb2fa2d27416d5f184df9c259a7c79",
		"md5":    "750c783e6ab0b503eaa86e310a5db738",
	}
	for algo, sum := range want {
		got, err := hashx.SumReader(strings.NewReader("what do ya want for nothing?"), algo, []byte("Jefe"))
		if err != nil || got != sum {
			t.Errorf("hmac %s = %s, %v; want %s", algo, got, err, sum)
		}
	}
}

func TestSumReaderPlainMatchesSum(t *testing.T) {
	got, err := hashx.SumReader(strings.NewReader("abc"), "sha256", nil)
	if err != nil || got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("got %s, %v", got, err)
	}
	if _, err := hashx.SumReader(strings.NewReader("abc"), "crc32", nil); err == nil {
		t.Error("an unknown algorithm was taken")
	}
}

// The key never shows in an error.
func TestSumFileKeepsTheKeyOutOfErrors(t *testing.T) {
	_, err := hashx.SumFile(filepath.Join(t.TempDir(), "none"), "sha256", []byte("k3y-s3cret"))
	if err == nil || strings.Contains(err.Error(), "k3y-s3cret") {
		t.Errorf("got %v", err)
	}
	p := filepath.Join(t.TempDir(), "a")
	_ = os.WriteFile(p, []byte("what do ya want for nothing?"), 0o644)
	if s, err := hashx.SumFile(p, "sha256", []byte("Jefe")); err != nil || s != "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843" {
		t.Errorf("file hmac %s, %v", s, err)
	}
}

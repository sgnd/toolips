package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sgnd/toolips/internal/certx/certtest"
)

// The password and certificate commands of batch 2.

// A password that each test looks for in everything the commands print.
const secretPW = "Zq7!secret-Pass-4417"

func writeNamed(t *testing.T, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// runAll runs args with text and with JSON output and returns all they
// printed, on standard output and standard error.
func runAll(t *testing.T, args []string) string {
	t.Helper()
	_, so, se := runTextErr(t, args)
	_, env := runFailure(t, append(args, "-o", "json"))
	return so + se + strings.Join(flatten(env), " ")
}

func flatten(v any) []string {
	switch x := v.(type) {
	case map[string]any:
		var s []string
		for k, e := range x {
			s = append(append(s, k), flatten(e)...)
		}
		return s
	case []any:
		var s []string
		for _, e := range x {
			s = append(s, flatten(e)...)
		}
		return s
	case string:
		return []string{x}
	}
	return nil
}

func TestPasswordCheckText(t *testing.T) {
	for _, c := range []struct {
		pw, want string
	}{
		{"P@ssw0rd!", "strength  0 of 4, very weak\nlength    9\nclasses   lower, upper, digit, symbol\nbits      59.1\nfinding   is a common password\n"},
		{"qmzvkrbnhwjt", "strength  2 of 4, fair\nlength    12\nclasses   lower\nbits      56.4\nfinding   uses one kind of character\n"},
		{"correct horse battery staple", "strength  4 of 4, strong\nlength    28\nclasses   lower, symbol\nbits      164.7\n"},
	} {
		pwFile := writeText(t, "pw.txt", c.pw+"\n")
		code, s := runText(t, []string{"security", "password", "check", "--password-file", pwFile})
		if code != 0 || s != c.want {
			t.Errorf("%q: exit %d\ngot  %q\nwant %q", c.pw, code, s, c.want)
		}
	}
	code, env := runIn(t, "correct horse battery staple\n", []string{"security", "password", "check"})
	if d := dataOf(env); code != 0 || d["score"] != float64(4) || d["label"] != "strong" {
		t.Errorf("stdin: exit %d, %v", code, env)
	}
}

// Hash, then check: the right password matches, a wrong one is
// PASSWORD_WRONG (exit 4), a hash that cannot be read is
// PASSWORD_HASH_INVALID (exit 2).
func TestPasswordHashThenCheck(t *testing.T) {
	pwFile := writeText(t, "pw.txt", secretPW+"\n")
	wrong := writeText(t, "wrong.txt", "not-the-password\n")
	for _, args := range [][]string{
		{"--algorithm", "argon2id"},
		{"--algorithm", "bcrypt", "--cost", "10"},
	} {
		code, env := runFailure(t, append([]string{"security", "password", "hash", "--password-file", pwFile, "-o", "json"}, args...))
		hash, _ := dataOf(env)["hash"].(string)
		if code != 0 || hash == "" || dataOf(env)["algorithm"] != args[1] {
			t.Fatalf("%v: exit %d, %v", args, code, env)
		}
		hashFile := writeText(t, "hash.txt", hash+"\n")
		code, env = runFailure(t, []string{"security", "password", "check", "--password-file", pwFile, "--hash-file", hashFile, "-o", "json"})
		if code != 0 || dataOf(env)["match"] != true {
			t.Errorf("%v: the right password: exit %d, %v", args, code, env)
		}
		wantCode(t, []string{"security", "password", "check", "--password-file", wrong, "--hash-file", hashFile}, "PASSWORD_WRONG")
	}
	bad := writeText(t, "bad.txt", "$argon2id$v=19$m=99999999,t=3,p=4$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5a2V5\n")
	wantCode(t, []string{"security", "password", "check", "--password-file", pwFile, "--hash-file", bad}, "PASSWORD_HASH_INVALID")
	md5 := writeText(t, "md5.txt", "5f4dcc3b5aa765d61d8327deb882cf99\n")
	wantCode(t, []string{"security", "password", "check", "--password-file", pwFile, "--hash-file", md5}, "PASSWORD_HASH_INVALID")
}

func TestPasswordRefusals(t *testing.T) {
	pwFile := writeText(t, "pw.txt", secretPW+"\n")
	long := writeText(t, "long.txt", strings.Repeat("a", 73)+"\n")
	for _, args := range [][]string{
		{"security", "password", "check", "--password", secretPW},
		{"security", "password", "check", secretPW},
		{"security", "password", "hash", secretPW},
		{"security", "password", "check", "--hash-file", "-"},
		{"security", "password", "hash", "--password-file", pwFile, "--algorithm", "md5"},
		{"security", "password", "hash", "--password-file", pwFile, "--cost", "12"},
		{"security", "password", "hash", "--password-file", pwFile, "--algorithm", "bcrypt", "--cost", "40"},
		{"security", "password", "hash", "--password-file", long, "--algorithm", "bcrypt"},
	} {
		wantCode(t, args, "USAGE")
	}
	wantCode(t, []string{"security", "password", "check", "--password-file", filepath.Join(t.TempDir(), "none")}, "INPUT_NOT_FOUND")
}

// No answer and no error of the password commands holds the password: not
// in text, not in JSON, not on standard error, and not in a failure.
func TestPasswordNeverPrinted(t *testing.T) {
	pwFile := writeText(t, "pw.txt", secretPW+"\n")
	_, env := runFailure(t, []string{"security", "password", "hash", "--password-file", pwFile, "-o", "json"})
	hashFile := writeText(t, "hash.txt", dataOf(env)["hash"].(string)+"\n")
	otherHash := writeText(t, "other.txt", "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy\n")
	badHash := writeText(t, "bad.txt", "$argon2id$v=19$m=1,t=1,p=1$x$y\n")
	cert := writeNamed(t, "a.pem", certtest.CertPEM(certtest.New().Leaf))
	for _, args := range [][]string{
		{"security", "password", "check", "--password-file", pwFile},
		{"security", "password", "hash", "--password-file", pwFile},
		{"security", "password", "hash", "--password-file", pwFile, "--algorithm", "bcrypt", "--cost", "10"},
		{"security", "password", "check", "--password-file", pwFile, "--hash-file", hashFile},
		{"security", "password", "check", "--password-file", pwFile, "--hash-file", otherHash},
		{"security", "password", "check", "--password-file", pwFile, "--hash-file", badHash},
		{"security", "certificate", "convert", cert, "--to", filepath.Join(t.TempDir(), "a.pfx"), "--password-file", pwFile},
		{"security", "certificate", "show", cert, "--password-file", pwFile},
	} {
		if all := runAll(t, args); strings.Contains(all, secretPW) || strings.Contains(all, "secret-Pass") {
			t.Errorf("%v printed the password", args[:3])
		}
	}
}

// A secret file that cannot be opened is named by its flag: neither the
// message nor the command in the hint shows the path given, in text or in
// JSON, and the code still says what went wrong.
func TestSecretFilePathNotShown(t *testing.T) {
	const given = "Typed-In-Place-7q"
	missing := filepath.Join(t.TempDir(), "no-folder", given)
	folder := filepath.Join(t.TempDir(), given)
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	pwFile := writeText(t, "pw.txt", secretPW+"\n")
	cert := writeNamed(t, "a.pem", certtest.CertPEM(certtest.New().Leaf))
	in := writeText(t, "in.txt", "abc\n")
	for _, c := range []struct {
		args []string
		code string
	}{
		{[]string{"security", "password", "check", "--password-file", missing}, "INPUT_NOT_FOUND"},
		{[]string{"security", "password", "check", "--password-file", folder}, "READ_FAILED"},
		{[]string{"security", "password", "check", "--password-file", pwFile, "--hash-file", missing}, "INPUT_NOT_FOUND"},
		{[]string{"security", "certificate", "show", cert, "--password-file", missing}, "INPUT_NOT_FOUND"},
		{[]string{"text", "hash", in, "--key-file", missing}, "INPUT_NOT_FOUND"},
	} {
		if all := runAll(t, c.args); strings.Contains(all, given) {
			t.Errorf("%v showed the path given:\n%s", c.args[:3], all)
		}
		_, env := runFailure(t, append(c.args, "-o", "json"))
		e, _ := env["error"].(map[string]any)
		if e["code"] != c.code || !strings.Contains(e["hint"].(string), "-file FILE") {
			t.Errorf("%v: %v, want %s and a hint naming FILE", c.args[:3], e, c.code)
		}
	}
}

// The fixed certificate set as files: the leaf, the chain, the key, a key
// of another certificate.
func certFiles(t *testing.T) (leaf, chain, key, otherKey string) {
	t.Helper()
	s := certtest.New()
	leaf = writeNamed(t, "leaf.pem", certtest.CertPEM(s.Leaf))
	chain = writeNamed(t, "chain.pem", append(certtest.CertPEM(s.Leaf), certtest.CertPEM(s.CA)...))
	key = writeNamed(t, "leaf.key", certtest.KeyPEM(s.LeafKey))
	otherKey = writeNamed(t, "other.key", certtest.KeyPEM(certtest.Key(9)))
	return
}

func TestCertificateShowGolden(t *testing.T) {
	fixClock(t, "2027-01-01T00:00:00Z")
	leaf, _, _, _ := certFiles(t)
	want := `certificate 1
  subject    CN=www.example.test
  issuer     CN=Test CA,O=Toolips Test
  serial     1234
  valid      2026-01-01T00:00:00Z to 2100-01-01T00:00:00Z
  state      26663 days left
  names      www.example.test, example.test
  key        Ed25519 256
  signature  Ed25519
  sha256     4B:05:14:6F:83:A6:D8:6C:E5:63:04:D8:4B:9B:F7:E4:DE:AF:CB:63:91:03:3F:52:6E:3D:4F:5D:5F:EB:91:0C
`
	if code, s := runText(t, []string{"security", "certificate", "show", leaf}); code != 0 || s != want {
		t.Errorf("exit %d\ngot\n%s\nwant\n%s", code, s, want)
	}
	s := certtest.New()
	withKey := writeNamed(t, "ca.pem", append(certtest.CertPEM(s.CA), certtest.KeyPEM(s.CAKey)...))
	code, env := runFailure(t, []string{"security", "certificate", "show", withKey, "-o", "json"})
	d := dataOf(env)
	certs, _ := d["certificates"].([]any)
	keys, _ := d["keys"].([]any)
	if code != 0 || d["format"] != "pem" || len(certs) != 1 || len(keys) != 1 || keys[0] != "Ed25519 256" {
		t.Fatalf("with a key: exit %d, %v", code, env)
	}
	if c := certs[0].(map[string]any); c["ca"] != true || c["self_signed"] != true {
		t.Errorf("the CA: %v", c)
	}
	if bytes.Contains([]byte(strings.Join(flatten(env), " ")), []byte("PRIVATE KEY")) {
		t.Error("show printed the private key")
	}
}

func TestCertificateCheck(t *testing.T) {
	fixClock(t, "2027-01-01T00:00:00Z")
	leaf, chain, key, otherKey := certFiles(t)
	code, s := runText(t, []string{"security", "certificate", "check", chain, "--private-key", key, "--host", "example.test"})
	want := "ok    certificate 1 dates: valid until 2100-01-01T00:00:00Z\n" +
		"ok    certificate 2 dates: valid until 2100-01-01T00:00:00Z\n" +
		"ok    certificate 1 signed by 2: signed by the next certificate\n" +
		"ok    host: names example.test\n" +
		"ok    key: the private key belongs to certificate 1\n"
	if code != 0 || s != want {
		t.Errorf("exit %d\ngot  %q\nwant %q", code, s, want)
	}
	// A key mismatch exits 2 with its own code, and the checks are still in
	// data.
	code, env := runFailure(t, []string{"security", "certificate", "check", leaf, "--private-key", otherKey, "-o", "json"})
	checks, _ := dataOf(env)["checks"].([]any)
	if code != 2 || errOf(env)["code"] != "CERTIFICATE_KEY_MISMATCH" || len(checks) != 2 {
		t.Errorf("mismatch: exit %d, %v", code, env)
	}
	wantCode(t, []string{"security", "certificate", "check", leaf, "--host", "other.test"}, "CERTIFICATE_CHECK_FAILED")
	wantCode(t, []string{"security", "certificate", "check", leaf, "--days", "-1"}, "USAGE")
	wantCode(t, []string{"security", "certificate", "check", key}, "CERTIFICATE_INVALID")
	fixClock(t, "2099-06-01T00:00:00Z")
	wantCode(t, []string{"security", "certificate", "check", leaf, "--days", "400"}, "CERTIFICATE_CHECK_FAILED")
	if code, _ := runText(t, []string{"security", "certificate", "check", leaf, "--days", "100"}); code != 0 {
		t.Errorf("--days 100, 214 days before the end: exit %d", code)
	}
	fixClock(t, "2101-01-01T00:00:00Z")
	wantCode(t, []string{"security", "certificate", "check", leaf}, "CERTIFICATE_CHECK_FAILED")
}

// PEM to DER to PEM gives the same bytes; PEM with its key to PKCS#12 and
// back to PEM with --include-key too; a file with a key is mode 0600.
func TestCertificateConvertRoundTrip(t *testing.T) {
	leaf, chain, key, otherKey := certFiles(t)
	dir := t.TempDir()
	der := filepath.Join(dir, "a.der")
	if code, env := runFailure(t, []string{"security", "certificate", "convert", leaf, "--to", der, "-o", "json"}); code != 0 {
		t.Fatalf("to DER: exit %d, %v", code, env)
	}
	code, env := runFailure(t, []string{"security", "certificate", "convert", der, "--format", "pem", "-o", "json"})
	orig, _ := os.ReadFile(leaf)
	if code != 0 || dataOf(env)["text"] != string(orig) || dataOf(env)["from"] != "der" {
		t.Fatalf("back to PEM: exit %d, %v", code, env)
	}
	both := writeNamed(t, "both.pem", append(must(os.ReadFile(chain)), must(os.ReadFile(key))...))
	pwFile := writeText(t, "pw.txt", "pfx-pass\n")
	pfx := filepath.Join(dir, "a.pfx")
	if code, env := runFailure(t, []string{"security", "certificate", "convert", both, "--to", pfx, "--password-file", pwFile, "-o", "json"}); code != 0 || dataOf(env)["key_included"] != true {
		t.Fatalf("to PFX: exit %d, %v", code, env)
	}
	// Windows has no Unix modes: the file is kept private by its folder ACL there.
	if fi, _ := os.Stat(pfx); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("the PFX file is mode %o", fi.Mode().Perm())
	}
	back := filepath.Join(dir, "back.pem")
	if code, env := runFailure(t, []string{"security", "certificate", "convert", pfx, "--password-file", pwFile, "--to", back, "--include-key", "-o", "json"}); code != 0 {
		t.Fatalf("PFX to PEM: exit %d, %v", code, env)
	}
	if got := must(os.ReadFile(back)); !bytes.Equal(got, must(os.ReadFile(both))) {
		t.Errorf("PFX to PEM:\n%s", got)
	}
	// Windows has no Unix modes: the file is kept private by its folder ACL there.
	if fi, _ := os.Stat(back); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("the PEM with a key is mode %o", fi.Mode().Perm())
	}
	// Without --include-key the key is left out, and data.note says so.
	code, env = runFailure(t, []string{"security", "certificate", "convert", both, "--format", "pem", "-o", "json"})
	if text, _ := dataOf(env)["text"].(string); code != 0 || strings.Contains(text, "PRIVATE KEY") || !strings.Contains(dataOf(env)["note"].(string), "--include-key") {
		t.Errorf("no --include-key: exit %d, %v", code, env)
	}
	wrong := writeText(t, "wrong.txt", "nope\n")
	wantCode(t, []string{"security", "certificate", "show", pfx, "--password-file", wrong}, "PASSWORD_WRONG")
	wantCode(t, []string{"security", "certificate", "show", pfx}, "PASSWORD_WRONG")
	mismatch := writeNamed(t, "mismatch.pem", append(must(os.ReadFile(leaf)), must(os.ReadFile(otherKey))...))
	wantCode(t, []string{"security", "certificate", "convert", mismatch, "--to", filepath.Join(dir, "m.pfx"), "--password-file", pwFile}, "CERTIFICATE_KEY_MISMATCH")
	if fileExists(filepath.Join(dir, "m.pfx")) {
		t.Error("a refused convert wrote its file")
	}
	for _, args := range [][]string{
		{"security", "certificate", "convert", chain, "--to", filepath.Join(dir, "two.der")},
		{"security", "certificate", "convert", leaf, "--format", "der"},
		{"security", "certificate", "convert", leaf, "--to", filepath.Join(dir, "a.pfx2")},
		{"security", "certificate", "convert", leaf, "--to", filepath.Join(dir, "n.pfx")},
		{"security", "certificate", "convert", leaf, "--to", filepath.Join(dir, "x.der"), "--format", "pem"},
		{"security", "certificate", "convert", leaf, "--to", filepath.Join(dir, "x.der"), "--include-key"},
		{"security", "certificate", "show", "--password-file", "-"},
	} {
		wantCode(t, args, "USAGE")
	}
	wantCode(t, []string{"security", "certificate", "convert", leaf, "--to", der}, "OUTPUT_EXISTS")
	wantCode(t, []string{"security", "certificate", "show", writeText(t, "x.txt", "hello")}, "CERTIFICATE_INVALID")
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

// The help names what a user needs before writing a key file or a PKCS#12
// file: the rounds of the PKCS#12 lock, the Argon2id caps, and that the
// file mode does not apply on Windows.
func TestCertificateAndPasswordHelpNotes(t *testing.T) {
	for path, want := range map[string][]string{
		"security certificate convert": {"2048 rounds", "On Windows the\nmode does not apply"},
		"security password check":      {"256 MiB, 16 passes or 64 lanes"},
	} {
		c, _, err := newRoot().Find(strings.Fields(path))
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(c.Long, w) {
				t.Errorf("%s: the help lacks %q", path, w)
			}
		}
	}
}

// A hint that repeats the command shows the value of a secret-file flag as
// FILE, whatever step stopped the run.
func TestHintShowsSecretFileFlagsAsFILE(t *testing.T) {
	dir := t.TempDir()
	typed := "typed-in-the-wrong-place"
	for _, args := range [][]string{
		{"security", "certificate", "show", filepath.Join(dir, "missing.pem"), "--password-file", typed, "-o", "json"},
		{"document", "pdf", "decrypt", filepath.Join(dir, "missing.pdf"), "--password-file=" + typed, "--to", filepath.Join(dir, "o.pdf"), "-o", "json"},
	} {
		_, stdout, stderr := runTextErr(t, args)
		if strings.Contains(stdout+stderr, typed) {
			t.Errorf("%v: the answer repeats the secret-file value:\n%s%s", args[:3], stdout, stderr)
		}
	}
}

// The hash may come from standard input when the password comes from a
// file; when both would come from standard input the check is refused
// with that reason.
func TestPasswordCheckStdinTakesOneOfThem(t *testing.T) {
	pwFile := writeText(t, "pw.txt", secretPW+"\n")
	code, env := runFailure(t, []string{"security", "password", "hash", "--password-file", pwFile, "--algorithm", "bcrypt", "--cost", "10", "-o", "json"})
	hash, _ := dataOf(env)["hash"].(string)
	if code != 0 || hash == "" {
		t.Fatalf("hash: exit %d, %v", code, env)
	}
	code, env = runIn(t, hash+"\n", []string{"security", "password", "check", "--password-file", pwFile, "--hash-file", "-", "-o", "json"})
	if code != 0 || dataOf(env)["match"] != true {
		t.Errorf("hash on stdin: exit %d, %v", code, env)
	}
	for _, args := range [][]string{
		{"security", "password", "check", "--hash-file", "-"},
		{"security", "password", "check", "--hash-file", "-", "--password-file", "-"},
	} {
		code, env := runIn(t, hash+"\n", append(args, "-o", "json"))
		e := errOf(env)
		if msg, _ := e["message"].(string); code != 2 || e["code"] != "USAGE" || !strings.Contains(msg, "cannot both come from stdin") {
			t.Errorf("%v: exit %d, %v", args, code, e)
		}
	}
}

// The help of the hash command gives the Argon2id memory in MiB.
func TestPasswordHashHelpGivesMemoryInMiB(t *testing.T) {
	if long := securityPasswordHash().Long; !strings.Contains(long, "Argon2id uses 64 MiB of memory") {
		t.Errorf("help: %q", long)
	}
}

// --cost takes the top of its range: the next step is reading the password.
func TestPasswordHashCostTopIsTaken(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.txt")
	code, env := runFailure(t, []string{"security", "password", "hash", "--password-file", missing, "--algorithm", "bcrypt", "--cost", "16", "-o", "json"})
	if code == 0 || code == 2 {
		t.Errorf("exit %d, %v; want the missing file, not a usage error", code, errOf(env))
	}
}

// A password check with nothing on standard input says that, and how to
// give the password.
func TestPasswordCheckWithoutAPassword(t *testing.T) {
	code, env := runIn(t, "", []string{"security", "password", "check"})
	e := errOf(env)
	if hint, _ := e["hint"].(string); code != 2 || e["message"] != "no password was given: standard input was empty" || !strings.Contains(hint, "--password-file") {
		t.Errorf("exit %d, error %v", code, e)
	}
}

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/sgnd/toolips/internal/filex"
)

// keyPair writes a post-quantum identity file and its recipient file.
func keyPair(t *testing.T) (identity, recipient string) {
	t.Helper()
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	d := t.TempDir()
	identity, recipient = filepath.Join(d, "key.txt"), filepath.Join(d, "team.txt")
	if err := os.WriteFile(identity, []byte(id.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recipient, []byte("# team\n"+id.Recipient().String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return identity, recipient
}

func TestFileEncryptToHybridRecipients(t *testing.T) {
	identity, recipient := keyPair(t)
	d := t.TempDir()
	src := writeIn(t, d, "report.txt", "secret report")
	code, env := runFailure(t, []string{"file", "encrypt", src, "--recipient-file", recipient, "-o", "json"})
	if code != 0 {
		t.Fatalf("encrypt: exit %d %v", code, env)
	}
	enc := src + ".age"
	b, err := os.ReadFile(enc)
	if err != nil {
		t.Fatal(err)
	}
	// The one recipient stanza is the hybrid ML-KEM-768 with X25519 kind.
	if !bytes.HasPrefix(b, []byte("age-encryption.org/v1\n-> mlkem768x25519 ")) || bytes.Contains(b, []byte("secret report")) {
		t.Fatalf("header %q", b[:min(len(b), 60)])
	}
	if fi, _ := os.Stat(enc); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	out := filepath.Join(d, "again.txt")
	if code, env = runFailure(t, []string{"file", "decrypt", enc, "--identity-file", identity, "--to", out, "-o", "json"}); code != 0 {
		t.Fatalf("decrypt: exit %d %v", code, env)
	}
	if got, _ := os.ReadFile(out); string(got) != "secret report" {
		t.Fatalf("got %q", got)
	}
	// Another key does not open it, and nothing is written.
	other, _ := keyPair(t)
	none := filepath.Join(d, "none.txt")
	code, env = runFailure(t, []string{"file", "decrypt", enc, "--identity-file", other, "--to", none, "-o", "json"})
	if code != 4 || errOf(env)["code"] != "PASSWORD_WRONG" {
		t.Fatalf("other key: exit %d %v", code, env)
	}
	if _, err := os.Stat(none); !os.IsNotExist(err) {
		t.Fatal("wrote with the wrong key")
	}
	// The default name drops .age, and an existing file is not replaced.
	code, env = runFailure(t, []string{"file", "decrypt", enc, "--identity-file", identity, "-o", "json"})
	if code != 8 || errOf(env)["code"] != "OUTPUT_EXISTS" {
		t.Fatalf("onto the original: exit %d %v", code, env)
	}
}

func TestFileEncryptWithAPassphraseFile(t *testing.T) {
	d := t.TempDir()
	src := writeIn(t, d, "a.txt", "plain")
	pw := writeIn(t, d, "pw.txt", "correct horse battery\n")
	bad := writeIn(t, d, "bad.txt", "wrong\n")
	enc := filepath.Join(d, "a.bin")
	if code, env := runFailure(t, []string{"file", "encrypt", src, "--passphrase-file", pw, "--to", enc, "-o", "json"}); code != 0 {
		t.Fatalf("encrypt: exit %d %v", code, env)
	}
	if b, _ := os.ReadFile(enc); !bytes.Contains(b, []byte("-> scrypt ")) {
		t.Fatal("no scrypt stanza")
	}
	if code, env := runFailure(t, []string{"file", "decrypt", enc, "--passphrase-file", bad, "--to", filepath.Join(d, "x"), "-o", "json"}); code != 4 || errOf(env)["code"] != "PASSWORD_WRONG" {
		t.Fatalf("wrong passphrase: exit %d %v", code, env)
	}
	out := filepath.Join(d, "b.txt")
	if code, env := runFailure(t, []string{"file", "decrypt", enc, "--passphrase-file", pw, "--to", out, "-o", "json"}); code != 0 {
		t.Fatalf("decrypt: exit %d %v", code, env)
	}
	if got, _ := os.ReadFile(out); string(got) != "plain" {
		t.Fatalf("got %q", got)
	}
}

// Without a terminal and without --passphrase-file there is no passphrase:
// the command asks for the flag; no flag takes the passphrase itself.
func TestFileEncryptNeverTakesAPassphraseArgument(t *testing.T) {
	old := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	defer func() { stdinIsTerminal = old }()
	src := writeIn(t, t.TempDir(), "a.txt", "x")
	code, env := runFailure(t, []string{"file", "encrypt", src, "-o", "json"})
	if code != 2 || errOf(env)["code"] != "USAGE" || !strings.Contains(errOf(env)["message"].(string), "--passphrase-file") {
		t.Fatalf("exit %d %v", code, env)
	}
	if code, _ := runFailure(t, []string{"file", "encrypt", src, "--passphrase", "x", "-o", "json"}); code != 2 {
		t.Fatalf("--passphrase was taken: exit %d", code)
	}
	if _, err := os.Stat(src + ".age"); !os.IsNotExist(err) {
		t.Fatal("wrote a file")
	}
}

// At a terminal the passphrase is asked twice; two that differ stop.
func TestFileEncryptAsksTwice(t *testing.T) {
	old := readPassphraseTTY
	defer func() { readPassphraseTTY = old }()
	var confirmed bool
	readPassphraseTTY = func(confirm bool) (string, error) { confirmed = confirm; return "typed words", nil }
	src := writeIn(t, t.TempDir(), "a.txt", "x")
	if code, env := runFailure(t, []string{"file", "encrypt", src, "-o", "json"}); code != 0 || !confirmed {
		t.Fatalf("exit %d confirm %v %v", code, confirmed, env)
	}
}

func TestFileEncryptRefusesClassicKeys(t *testing.T) {
	// A classic X25519 recipient, the example of age's own README.
	d := t.TempDir()
	rec := writeIn(t, d, "r.txt", "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p\n")
	src := writeIn(t, d, "a.txt", "x")
	code, env := runFailure(t, []string{"file", "encrypt", src, "--recipient-file", rec, "-o", "json"})
	if code != 2 || errOf(env)["code"] != "USAGE" || !strings.Contains(errOf(env)["message"].(string), "post-quantum") {
		t.Fatalf("exit %d %v", code, env)
	}
	if hint, _ := errOf(env)["hint"].(string); !strings.Contains(hint, "age-keygen -pq") || !strings.Contains(hint, ageURL) {
		t.Errorf("hint %q does not say how to make a key pair and where the program comes from", hint)
	}
	empty := writeIn(t, d, "e.txt", "# nothing\n\n")
	if code, _ := runFailure(t, []string{"file", "encrypt", src, "--recipient-file", empty, "-o", "json"}); code != 2 {
		t.Fatalf("empty recipients: exit %d", code)
	}
}

// A changed byte in the payload fails the check, and nothing is written.
func TestFileDecryptChangedFile(t *testing.T) {
	identity, recipient := keyPair(t)
	d := t.TempDir()
	src := writeIn(t, d, "a.txt", strings.Repeat("payload ", 20000))
	enc := filepath.Join(d, "a.txt.age")
	if code, env := runFailure(t, []string{"file", "encrypt", src, "--recipient-file", recipient, "-o", "json"}); code != 0 {
		t.Fatalf("exit %d %v", code, env)
	}
	b, _ := os.ReadFile(enc)
	b[len(b)-10] ^= 1
	if err := os.WriteFile(enc, b, 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(d, "out.txt")
	code, env := runFailure(t, []string{"file", "decrypt", enc, "--identity-file", identity, "--to", out, "-o", "json"})
	if code != 2 || errOf(env)["code"] != "ENCRYPTED_FILE_INVALID" {
		t.Fatalf("exit %d %v", code, env)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("wrote part of a changed file")
	}
	if code, env := runFailure(t, []string{"file", "decrypt", src, "--identity-file", identity, "-o", "json"}); code != 2 || errOf(env)["code"] != "USAGE" {
		t.Fatalf("no .age and no --to: exit %d %v", code, env)
	}
}

// The age modules are in the third-party notices under their BSD licence.
func TestNoticesNameAge(t *testing.T) {
	n := repoFile(t, "THIRD_PARTY_NOTICES.md")
	for _, row := range []string{"| filippo.io/age | v1.4.0 | BSD-3-Clause |", "| filippo.io/hpke | v0.4.0 | BSD-3-Clause |"} {
		if !strings.Contains(n, row) {
			t.Errorf("no row %q", row)
		}
	}
}

// A file that appears at the output while the command runs is never
// replaced without --overwrite; with it, it is.
func TestFileCryptoNeverReplacesAFileThatAppears(t *testing.T) {
	d := t.TempDir()
	src := writeIn(t, d, "a.txt", "plain")
	pw := writeIn(t, d, "pw.txt", "words\n")
	to := filepath.Join(d, "a.txt.age")
	old := filex.BeforePlace
	defer func() { filex.BeforePlace = old }()
	filex.BeforePlace = func() { _ = os.WriteFile(to, []byte("theirs"), 0o600) }
	code, env := runFailure(t, []string{"file", "encrypt", src, "--passphrase-file", pw, "-o", "json"})
	if code != 8 || errOf(env)["code"] != "OUTPUT_EXISTS" {
		t.Fatalf("encrypt: exit %d %v", code, env)
	}
	if got, _ := os.ReadFile(to); string(got) != "theirs" {
		t.Fatalf("replaced: %q", got)
	}
	ents, _ := os.ReadDir(d)
	if len(ents) != 3 {
		t.Fatalf("left behind: %v", ents)
	}
	if code, env := runFailure(t, []string{"file", "encrypt", src, "--passphrase-file", pw, "--overwrite", "-o", "json"}); code != 0 {
		t.Fatalf("--overwrite: exit %d %v", code, env)
	}
	filex.BeforePlace = func() {}
	dec := filepath.Join(d, "dec.txt")
	filex.BeforePlace = func() { _ = os.WriteFile(dec, []byte("theirs"), 0o600) }
	if code, env := runFailure(t, []string{"file", "decrypt", to, "--passphrase-file", pw, "--to", dec, "-o", "json"}); code != 8 || errOf(env)["code"] != "OUTPUT_EXISTS" {
		t.Fatalf("decrypt: exit %d %v", code, env)
	}
	if got, _ := os.ReadFile(dec); string(got) != "theirs" {
		t.Fatalf("decrypt replaced: %q", got)
	}
}

// Recipient files are read whole or refused: no silent cut.
func TestRecipientFileLimits(t *testing.T) {
	_, recipient := keyPair(t)
	one, _ := os.ReadFile(recipient)
	d := t.TempDir()
	src := writeIn(t, d, "a.txt", "x")
	run := func(name, body string) (int, map[string]any) {
		p := writeIn(t, d, name, body)
		return runFailure(t, []string{"file", "encrypt", src, "--recipient-file", p, "--to", filepath.Join(d, name+".age"), "-o", "json"})
	}
	if code, env := run("hundred.txt", strings.Repeat(string(one), 100)); code != 0 {
		t.Fatalf("100 recipients: exit %d %v", code, env)
	}
	code, env := run("many.txt", strings.Repeat(string(one), 101))
	if code != 2 || !strings.Contains(errOf(env)["message"].(string), "more than 100") {
		t.Fatalf("101: exit %d %v", code, env)
	}
	if code, env := run("long.txt", strings.Repeat("x", 10_000)+"\n"); code != 2 || errOf(env)["code"] != "USAGE" {
		t.Fatalf("long line: exit %d %v", code, env)
	}
	if code, env := run("big.txt", strings.Repeat("# filler line\n", 80_000)); code != 2 || errOf(env)["code"] != "INPUT_TOO_LARGE" {
		t.Fatalf("big file: exit %d %v", code, env)
	}
}

// An identity file over 1 MiB is refused, not cut.
func TestIdentityFileOverTheLimit(t *testing.T) {
	identity, recipient := keyPair(t)
	d := t.TempDir()
	src := writeIn(t, d, "a.txt", "x")
	if code, env := runFailure(t, []string{"file", "encrypt", src, "--recipient-file", recipient, "-o", "json"}); code != 0 {
		t.Fatalf("exit %d %v", code, env)
	}
	key, _ := os.ReadFile(identity)
	big := writeIn(t, d, "big.txt", strings.Repeat("# filler line\n", 80_000)+string(key))
	code, env := runFailure(t, []string{"file", "decrypt", src + ".age", "--identity-file", big, "--to", filepath.Join(d, "o"), "-o", "json"})
	if code != 2 || errOf(env)["code"] != "INPUT_TOO_LARGE" {
		t.Fatalf("exit %d %v", code, env)
	}
}

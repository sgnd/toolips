package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/toolips/internal/out"
)

// runIn runs args with stdin and the JSON printer, and returns the exit code
// and the envelope.
func runIn(t *testing.T, stdin string, args []string) (int, map[string]any) {
	t.Helper()
	in := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(in, []byte(stdin), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	old := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = old }()
	return runFailure(t, append(args, "-o", "json"))
}

func TestTextEncodeJSON(t *testing.T) {
	code, env := runFailure(t, []string{"text", "encode", "foobar", "-o", "json"})
	d := dataOf(env)
	if code != 0 || env["command"] != "text.encode" || d["text"] != "Zm9vYmFy" || d["encoding"] != "base64" || d["bytes"] != float64(8) {
		t.Errorf("exit %d, env %v", code, env)
	}
	if _, ok := d["text_input"]; ok {
		t.Errorf("the input is echoed: %v", d)
	}
}

func TestTextEncodePlainOutput(t *testing.T) {
	code, s := runText(t, []string{"text", "encode", "a b", "--encoding", "url"})
	if code != 0 || s != "a+b\n" {
		t.Errorf("exit %d, %q", code, s)
	}
}

func TestTextEncodeReadsStdinAndFile(t *testing.T) {
	code, env := runIn(t, "foo", []string{"text", "encode", "--encoding", "hex"})
	if code != 0 || dataOf(env)["text"] != "666f6f" {
		t.Errorf("stdin: exit %d, %v", code, env)
	}
	code, env = runIn(t, "foo", []string{"text", "encode", "-", "--encoding", "hex"})
	if code != 0 || dataOf(env)["text"] != "666f6f" {
		t.Errorf("stdin -: exit %d, %v", code, env)
	}
	f := filepath.Join(t.TempDir(), "a.bin")
	_ = os.WriteFile(f, []byte{0, 1, 0xff}, 0o644)
	code, env = runFailure(t, []string{"text", "encode", "--file", f, "--encoding", "base32", "-o", "json"})
	if code != 0 || dataOf(env)["text"] != "AAA76===" {
		t.Errorf("file: exit %d, %v", code, env)
	}
}

func TestTextDecodeJSONAndText(t *testing.T) {
	code, env := runFailure(t, []string{"text", "decode", "Zm9vYmFy", "-o", "json"})
	if code != 0 || env["command"] != "text.decode" || dataOf(env)["text"] != "foobar" {
		t.Errorf("exit %d, %v", code, env)
	}
	code, s := runText(t, []string{"text", "decode", "&lt;b&gt;", "--encoding", "html"})
	if code != 0 || s != "<b>\n" {
		t.Errorf("exit %d, %q", code, s)
	}
}

// Encode then decode gives back the input, for every encoding, through the
// command line and a file of random bytes.
func TestTextEncodeDecodeRoundTrip(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "in.bin")
	for _, enc := range []string{"base64", "base64url", "base32", "hex", "url", "html"} {
		// url and html keep bytes as they are, so their input is text.
		data := []byte("h\x00llo \xff\xfe é <&> %20 +")
		if enc == "url" || enc == "html" {
			data = []byte("héllo <&> %20 + \"q\" 'a'\n")
		}
		_ = os.WriteFile(src, data, 0o644)
		code, env := runFailure(t, []string{"text", "encode", "--file", src, "--encoding", enc, "-o", "json"})
		if code != 0 {
			t.Fatalf("%s encode: exit %d %v", enc, code, env)
		}
		encoded, _ := dataOf(env)["text"].(string)
		dst := filepath.Join(dir, enc+".out")
		code, env = runIn(t, encoded, []string{"text", "decode", "--encoding", enc, "--to", dst})
		if code != 0 {
			t.Fatalf("%s decode: exit %d %v", enc, code, env)
		}
		got, _ := os.ReadFile(dst)
		if !bytes.Equal(got, data) {
			t.Errorf("%s round trip: %q, want %q", enc, got, data)
		}
	}
}

func TestTextDecodeErrors(t *testing.T) {
	wantCode(t, []string{"text", "decode", "Zm9v!"}, "ENCODING_INVALID")
	wantCode(t, []string{"text", "decode", "%zz", "--encoding", "url"}, "ENCODING_INVALID")
	wantCode(t, []string{"text", "encode", "a", "--encoding", "rot13"}, "USAGE")
	wantCode(t, []string{"text", "encode", "a", "--file", "b"}, "USAGE")
	wantCode(t, []string{"text", "encode", "--file", filepath.Join(t.TempDir(), "none")}, "INPUT_NOT_FOUND")
	// Bytes that are not text need --to: JSON cannot carry them as text.
	wantCode(t, []string{"text", "decode", "//79"}, "USAGE")
	wantCode(t, []string{"text", "encode", "--file", writeBytes(t, []byte{0xff}), "--encoding", "html"}, "USAGE")
}

// The error text of a decode never repeats the input.
func TestTextDecodeErrorKeepsTheInputOut(t *testing.T) {
	_, env := runFailure(t, []string{"text", "decode", "s3cret!value", "-o", "json"})
	if m, _ := errOf(env)["message"].(string); strings.Contains(m, "s3cret") {
		t.Errorf("message repeats the input: %q", m)
	}
}

func TestTextDecodeWritesAFile(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "out.bin")
	if code, env := runFailure(t, []string{"text", "decode", "//79", "--to", dst, "--dry-run", "-o", "json"}); code != 0 || fileExists(dst) {
		t.Fatalf("dry run: exit %d, %v", code, env)
	}
	code, env := runFailure(t, []string{"text", "decode", "//79", "--to", dst, "-o", "json"})
	got, _ := os.ReadFile(dst)
	if code != 0 || !bytes.Equal(got, []byte{0xff, 0xfe, 0xfd}) || dataOf(env)["bytes"] != float64(3) {
		t.Errorf("exit %d, %v, file %x", code, env, got)
	}
	wantCode(t, []string{"text", "decode", "//79", "--to", dst}, "OUTPUT_EXISTS")
	if code, _ := runFailure(t, []string{"text", "decode", "//79", "--to", dst, "--overwrite", "-o", "json"}); code != 0 {
		t.Errorf("--overwrite: exit %d", code)
	}
}

func writeBytes(t *testing.T, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "in.bin")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestTextInputOverTheLimit(t *testing.T) {
	old := maxTextInput
	maxTextInput = 8
	defer func() { maxTextInput = old }()
	code, env := runIn(t, "123456789", []string{"text", "encode"})
	if code != out.ExitInvalid || errOf(env)["code"] != "INPUT_TOO_LARGE" {
		t.Errorf("stdin: exit %d, %v", code, env)
	}
	f := filepath.Join(t.TempDir(), "big")
	_ = os.WriteFile(f, []byte("123456789"), 0o644)
	wantCode(t, []string{"text", "hash", "--file", f}, "INPUT_TOO_LARGE")
	wantCode(t, []string{"text", "decode", "MTIzNDU2Nzg5"}, "INPUT_TOO_LARGE")
	if code, _ := runIn(t, "12345678", []string{"text", "encode"}); code != 0 {
		t.Errorf("at the limit: exit %d", code)
	}
}

func TestTextHash(t *testing.T) {
	code, env := runFailure(t, []string{"text", "hash", "abc", "-o", "json"})
	d := dataOf(env)
	if code != 0 || env["command"] != "text.hash" || d["sum"] != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" || d["algo"] != "sha256" || d["hmac"] != false {
		t.Errorf("exit %d, %v", code, env)
	}
	code, s := runText(t, []string{"text", "hash", "abc", "--algo", "md5"})
	if code != 0 || s != "900150983cd24fb0d6963f7d28e17f72\n" {
		t.Errorf("text: exit %d, %q", code, s)
	}
	code, env = runIn(t, "abc", []string{"text", "hash", "--algo", "sha1"})
	if code != 0 || dataOf(env)["sum"] != "a9993e364706816aba3e25717850c26c9cd0d89d" {
		t.Errorf("stdin: exit %d, %v", code, env)
	}
	wantCode(t, []string{"text", "hash", "abc", "--algo", "crc32"}, "USAGE")
}

// RFC 4231 test case 2: key "Jefe".
func TestTextHashHMAC(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	_ = os.WriteFile(key, []byte("Jefe\n"), 0o600)
	code, env := runFailure(t, []string{"text", "hash", "what do ya want for nothing?", "--key-file", key, "-o", "json"})
	d := dataOf(env)
	if code != 0 || d["sum"] != "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843" || d["hmac"] != true {
		t.Errorf("exit %d, %v", code, env)
	}
	// The key from stdin, the text from an argument.
	code, env = runIn(t, "Jefe", []string{"text", "hash", "what do ya want for nothing?", "--key-file", "-"})
	if code != 0 || dataOf(env)["sum"] != "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843" {
		t.Errorf("key on stdin: exit %d, %v", code, env)
	}
	// stdin cannot hold both the key and the text.
	if code, env := runIn(t, "Jefe", []string{"text", "hash", "--key-file", "-"}); code != out.ExitInvalid || errOf(env)["code"] != "USAGE" {
		t.Errorf("key and text on stdin: exit %d, %v", code, env)
	}
	wantCode(t, []string{"text", "hash", "a", "--key-file", filepath.Join(dir, "none")}, "INPUT_NOT_FOUND")
	empty := filepath.Join(dir, "empty")
	_ = os.WriteFile(empty, nil, 0o600)
	wantCode(t, []string{"text", "hash", "a", "--key-file", empty}, "USAGE")
	// A key at the limit is used whole; one byte more is refused, never cut short.
	atLimit := filepath.Join(dir, "at-limit")
	_ = os.WriteFile(atLimit, []byte(strings.Repeat("k", maxKeyFile)), 0o600)
	if code, env := runFailure(t, []string{"text", "hash", "a", "--key-file", atLimit}); code != 0 {
		t.Errorf("key at the limit: exit %d, %v", code, env)
	}
	over := filepath.Join(dir, "over")
	_ = os.WriteFile(over, []byte(strings.Repeat("k", maxKeyFile+1)), 0o600)
	wantCode(t, []string{"text", "hash", "a", "--key-file", over}, "INPUT_TOO_LARGE")
}

// The key never shows in the output or an error.
func TestHMACKeyIsNeverPrinted(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	_ = os.WriteFile(key, []byte("k3y-s3cret-value\n"), 0o600)
	for _, args := range [][]string{
		{"text", "hash", "a", "--key-file", key, "-o", "json"},
		{"text", "hash", "a", "--key-file", key, "--algo", "nope", "-o", "json"},
		{"file", "hash", key, "--key-file", key, "-o", "json"},
	} {
		var buf bytes.Buffer
		oldP := out.P
		out.P = &out.Printer{Format: "json", Version: Version, Start: time.Now(), W: &buf, Err: &buf}
		executeArgs(args)
		out.P = oldP
		if strings.Contains(buf.String(), "k3y-s3cret") {
			t.Errorf("%v printed the key: %s", args, buf.String())
		}
	}
}

func TestFileHashHMAC(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.txt")
	_ = os.WriteFile(f, []byte("what do ya want for nothing?"), 0o644)
	key := filepath.Join(dir, "key")
	_ = os.WriteFile(key, []byte("Jefe"), 0o600)
	code, env := runFailure(t, []string{"file", "hash", f, "--key-file", key, "-o", "json"})
	d := dataOf(env)
	files, _ := d["files"].([]any)
	if code != 0 || d["hmac"] != true || len(files) != 1 || files[0].(map[string]any)["sum"] != "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843" {
		t.Errorf("exit %d, %v", code, env)
	}
	code, env = runFailure(t, []string{"file", "hash", f, "-o", "json"})
	if code != 0 || dataOf(env)["hmac"] != false {
		t.Errorf("plain: exit %d, %v", code, env)
	}
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-([47])[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestSecurityUUIDCreate(t *testing.T) {
	code, env := runFailure(t, []string{"security", "uuid", "create", "-o", "json"})
	d := dataOf(env)
	ids, _ := d["uuids"].([]any)
	if code != 0 || env["command"] != "security.uuid.create" || d["version"] != float64(4) || len(ids) != 1 {
		t.Fatalf("exit %d, %v", code, env)
	}
	if m := uuidRe.FindStringSubmatch(ids[0].(string)); m == nil || m[1] != "4" {
		t.Errorf("not a v4 UUID: %v", ids[0])
	}
	code, s := runText(t, []string{"security", "uuid", "create", "--version", "7", "--count", "3"})
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if code != 0 || len(lines) != 3 {
		t.Fatalf("exit %d, %q", code, s)
	}
	for _, l := range lines {
		if m := uuidRe.FindStringSubmatch(l); m == nil || m[1] != "7" {
			t.Errorf("not a v7 UUID: %q", l)
		}
	}
	wantCode(t, []string{"security", "uuid", "create", "--version", "5"}, "USAGE")
	wantCode(t, []string{"security", "uuid", "create", "--count", "0"}, "USAGE")
	wantCode(t, []string{"security", "uuid", "create", "--count", "1001"}, "USAGE")
}

func TestSecuritySecretCreate(t *testing.T) {
	code, env := runFailure(t, []string{"security", "secret", "create", "-o", "json"})
	d := dataOf(env)
	toks, _ := d["secrets"].([]any)
	if code != 0 || env["command"] != "security.secret.create" || d["bytes"] != float64(32) || d["encoding"] != "base64url" || len(toks) != 1 {
		t.Fatalf("exit %d, %v", code, env)
	}
	if s := toks[0].(string); len(s) != 43 || strings.ContainsAny(s, "+/=") {
		t.Errorf("32 bytes as base64url should be 43 characters: %q", s)
	}
	code, s := runText(t, []string{"security", "secret", "create", "--bytes", "16", "--encoding", "hex", "--count", "2"})
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if code != 0 || len(lines) != 2 || len(lines[0]) != 32 || lines[0] == lines[1] {
		t.Errorf("exit %d, %q", code, s)
	}
	wantCode(t, []string{"security", "secret", "create", "--bytes", "15"}, "USAGE")
	wantCode(t, []string{"security", "secret", "create", "--bytes", "1025"}, "USAGE")
	wantCode(t, []string{"security", "secret", "create", "--encoding", "html"}, "USAGE")
}

// Nothing on standard input is a missing text, not the empty text; "" is
// the empty text.
func TestTextHashNeedsAText(t *testing.T) {
	code, env := runIn(t, "", []string{"text", "hash"})
	if e := errOf(env); code != out.ExitInvalid || e["message"] != "no text was given: standard input was empty" {
		t.Errorf("empty stdin: exit %d, error %v", code, e)
	}
	code, env = runFailure(t, []string{"text", "hash", "", "-o", "json"})
	if d := dataOf(env); code != 0 || !strings.Contains(fmt.Sprint(d), "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855") {
		t.Errorf("\"\": exit %d, data %v", code, d)
	}
}

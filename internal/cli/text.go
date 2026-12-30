package cli

import (
	"bytes"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/filex"
	"github.com/sgnd/toolips/internal/hashx"
	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/textx"
)

// maxTextInput is the most bytes a `text` or `data` command reads from an argument,
// a file or stdin. A variable so a test can lower it.
var maxTextInput int64 = 16 << 20

// maxKeyFile is the most bytes read from an HMAC key file.
const maxKeyFile = 64 << 10

const textInputHelp = `The input is TEXT, or the whole of stdin when TEXT is left out or is "-",
or the file named by --file. It may be at most 16 MiB.`

func textEncode() *cobra.Command {
	var enc, file string
	cmd := &cobra.Command{
		Long: `Encode text or a file as base64, base64url (no padding), base32, hex, URL
(percent) encoding or HTML entities.

` + textInputHelp + `
The result is printed, or written to --to.`,
		Example: `  toolips text encode "hello world"                       # aGVsbG8gd29ybGQ=
  toolips text encode "a b&c" --encoding url              # a+b%26c
  toolips text encode --file logo.png --to logo.b64`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !slices.Contains(textx.Encodings, enc) {
				return encodingUsage()
			}
			data, err := readTextInput(cmd, args, file)
			if err != nil {
				return err
			}
			s, err := textx.Encode(enc, data)
			if err != nil {
				return encodingUsage()
			}
			return textResult(cmd, enc, []byte(s))
		},
	}
	addEncodingFlag(cmd, &enc, "base64")
	cmd.Flags().StringVar(&file, "file", "", flagDict["file"].usage)
	addWriteFlags(cmd)
	cmd.Annotations = map[string]string{"inputs": "text"}
	return cmd
}

func textDecode() *cobra.Command {
	var enc, file string
	cmd := &cobra.Command{
		Long: `Decode base64, base64url, base32, hex, URL (percent) encoding or HTML
entities back to text or bytes.

` + textInputHelp + `
Spaces and line breaks in base64, base64url, base32 and hex are skipped.
The result is printed when it is text (UTF-8); bytes that are not text need
--to, the file to write them to.
Input that is not valid in the encoding is ENCODING_INVALID (exit 2).`,
		Example: `  toolips text decode aGVsbG8gd29ybGQ=                     # hello world
  toolips text decode "a+b%26c" --encoding url            # a b&c
  toolips text decode --file logo.b64 --to logo.png`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !slices.Contains(textx.Encodings, enc) {
				return encodingUsage()
			}
			data, err := readTextInput(cmd, args, file)
			if err != nil {
				return err
			}
			// The error of a decoder quotes the bad input, which may be a
			// secret: the message names only the encoding.
			b, err := textx.Decode(enc, string(data))
			if err != nil {
				return out.E(out.CodeEncodingBad, "check that the input is "+enc+", or choose another --encoding", "the input is not valid %s", enc)
			}
			return textResult(cmd, enc, b)
		},
	}
	addEncodingFlag(cmd, &enc, "base64")
	cmd.Flags().StringVar(&file, "file", "", flagDict["file"].usage)
	addWriteFlags(cmd)
	cmd.Annotations = map[string]string{"inputs": "text"}
	return cmd
}

func textHash() *cobra.Command {
	var algo, file, keyFile string
	cmd := &cobra.Command{
		Long: `Print the checksum of a text (SHA-256 by default), or its HMAC with
--key-file.

` + textInputHelp + `
The text is hashed as given: an argument has no line break at the end,
stdin and a file are taken whole.
--key-file names a file that holds the HMAC key (its first line), or "-"
for stdin; the key is never printed. sha1 and md5 are for checking old
sums only; they are not safe for security use.`,
		Example: `  toolips text hash "hello world"
  printf 'hello world' | toolips text hash --algo sha512
  toolips text hash "payload" --key-file webhook.key      # HMAC-SHA-256`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !slices.Contains(hashx.Algos, algo) {
				return out.Usage("--algo must be one of %s", strings.Join(hashx.Algos, ", "))
			}
			if keyFile == "-" && file == "" && (len(args) == 0 || args[0] == "-") {
				return out.Usage("stdin cannot hold both the key and the text: pass the text as TEXT or --file")
			}
			key, err := readKey(cmd, keyFile)
			if err != nil {
				return err
			}
			data, err := readTextInput(cmd, args, file)
			if err != nil {
				return err
			}
			sum, err := hashx.SumReader(bytes.NewReader(data), algo, key)
			if err != nil {
				return out.E(out.CodeCommandFailed, "report it as a bug in Toolips", "hash failed")
			}
			return done(cmd, textSumOut{Algo: algo, HMAC: key != nil, Sum: sum})
		},
	}
	cmd.Flags().StringVar(&algo, "algo", "sha256", "sha256, sha512, sha1 or md5")
	cmd.Flags().StringVar(&file, "file", "", flagDict["file"].usage)
	cmd.Flags().StringVar(&keyFile, "key-file", "", flagDict["key-file"].usage)
	cmd.Annotations = map[string]string{"inputs": "text"}
	return cmd
}

type textSumOut struct {
	Algo string `json:"algo"`
	HMAC bool   `json:"hmac"`
	Sum  string `json:"sum"`
}

func (s textSumOut) Text() string { return s.Sum + "\n" }

type textOut struct {
	Encoding string   `json:"encoding"`
	Bytes    int      `json:"bytes"`
	Result   string   `json:"text,omitempty"`
	Files    []string `json:"files,omitempty"`
	Note     string   `json:"note,omitempty"`
}

func (t textOut) Text() string {
	if len(t.Files) > 0 || t.Note != "" {
		return newFilesOut(t.Files, t.Note).Text()
	}
	return out.SafeText(t.Result) + "\n"
}

func addEncodingFlag(cmd *cobra.Command, p *string, def string) {
	cmd.Flags().StringVar(p, "encoding", def, flagDict["encoding"].usage+strings.Join(textx.Encodings, ", "))
}

func encodingUsage() error {
	return out.Usage("--encoding must be one of %s", strings.Join(textx.Encodings, ", "))
}

// textResult prints b, or writes it to --to. Bytes that are not UTF-8 text
// are never printed: JSON would change them.
func textResult(cmd *cobra.Command, enc string, b []byte) error {
	if to, _ := outTarget(cmd); to == "" && !utf8.Valid(b) {
		return out.Usage("the result is bytes, not text: write it to a file with --to")
	}
	return writeOrPrint(cmd, b, func(files []string, note string) any {
		t := textOut{Encoding: enc, Bytes: len(b), Files: files, Note: note}
		if files == nil && note == "" {
			t.Result = string(b)
		}
		return t
	})
}

// writeOrPrint prints the result of a command, or writes b to --to (not
// over a file that exists, unless --overwrite). result makes the data: with
// no files and no note it is the printed result.
func writeOrPrint(cmd *cobra.Command, b []byte, result func(files []string, note string) any) error {
	to, _ := outTarget(cmd)
	if to == "" {
		return done(cmd, result(nil, ""))
	}
	if err := refuseOverwrite(cmd, to); err != nil {
		return err
	}
	if g.dryRun {
		return done(cmd, result(nil, "would write "+to))
	}
	if err := filex.Write(to, filex.Mode, func(w io.Writer) error {
		_, err := w.Write(b)
		return err
	}); err != nil {
		if e, ok := classify(err); ok {
			return e
		}
		return writeFailed(to, err)
	}
	return done(cmd, result([]string{to}, ""))
}

// readTextInput reads the input of a `text` command: the argument, the file
// of --file, or stdin, at most maxTextInput bytes.
func readTextInput(cmd *cobra.Command, args []string, file string) ([]byte, error) {
	arg := "-"
	if len(args) == 1 {
		arg = args[0]
	}
	if file != "" && len(args) == 1 {
		return nil, out.Usage("give TEXT or --file, not both")
	}
	tooLarge := out.E(out.CodeInputTooLarge, "split the input, or use a file command", "the input is over %d bytes", maxTextInput)
	if file == "" && arg != "-" {
		if int64(len(arg)) > maxTextInput {
			return nil, tooLarge
		}
		return []byte(arg), nil
	}
	var r io.Reader = cmd.InOrStdin()
	if file != "" {
		f, err := os.Open(file)
		if err != nil {
			if e, ok := classify(err, file); ok {
				return nil, e
			}
			return nil, out.E(out.CodeReadFailed, "check that the file can be read", "cannot read %s", file)
		}
		defer f.Close()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, maxTextInput+1))
	if err != nil {
		if e, ok := classify(err, file); ok && file != "" {
			return nil, e
		}
		return nil, out.E(out.CodeReadFailed, "check that the input can be read", "cannot read the input: %v", err)
	}
	if int64(len(b)) > maxTextInput {
		return nil, tooLarge
	}
	// Nothing on standard input is a missing input, not an empty text;
	// an empty text is given as "" (or as an empty --file).
	if len(b) == 0 && file == "" {
		return nil, out.Usage("no text was given: standard input was empty").
			WithHint("give the text as an argument, with --file FILE, or on standard input; \"\" is the empty text")
	}
	return b, nil
}

// readKey reads the HMAC key from path ("-" is stdin); nil when path is
// empty. The key is the first line; it is never part of an error.
func readKey(cmd *cobra.Command, path string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	k, err := readSecretLine(cmd, path, "key", "pass a file holding the HMAC key with --key-file, or - for stdin", maxKeyFile)
	if err != nil {
		return nil, err
	}
	return []byte(k), nil
}

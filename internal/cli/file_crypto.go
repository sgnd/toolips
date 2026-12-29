package cli

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/sgnd/toolips/internal/filex"
	"github.com/sgnd/toolips/internal/fsx"
	"github.com/sgnd/toolips/internal/out"
)

// Limits on what the key and passphrase files may hold.
const (
	maxPassphrase    = 1024
	maxKeyFileBytes  = 1 << 20 // room for 100 post-quantum recipients (about 2 KB each) and comments
	maxRecipientLine = 8 << 10
	maxRecipients    = 100
	encryptedFileExt = ".age"
)

// readPassphraseTTY asks a person at a terminal for a passphrase with no
// echo, twice when confirm is set. Without a terminal there is no one to
// ask, and the caller must give --passphrase-file.
var readPassphraseTTY = func(confirm bool) (string, error) {
	if !stdinIsTerminal() {
		return "", out.Usage("give the passphrase with --passphrase-file FILE (or - for standard input); it is never taken as an argument")
	}
	ask := func(prompt string) (string, error) {
		fmt.Fprint(os.Stderr, prompt)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	p, err := ask("Passphrase: ")
	if err != nil {
		return "", out.E(out.CodeReadFailed, "run it again at a terminal", "cannot read the passphrase: %v", err)
	}
	if confirm {
		again, err := ask("Passphrase again: ")
		if err != nil {
			return "", out.E(out.CodeReadFailed, "run it again at a terminal", "cannot read the passphrase: %v", err)
		}
		if again != p {
			return "", out.Usage("the two passphrases differ")
		}
	}
	if p == "" {
		return "", out.Usage("the passphrase is empty")
	}
	if len(p) > maxPassphrase {
		return "", out.E(out.CodeInputTooLarge, "use a shorter passphrase", "the passphrase is over %d bytes", maxPassphrase)
	}
	return p, nil
}

// beforePlace runs just before a finished result is moved to its name;
// tests make a file appear there.
var beforePlace = func() {}

// writePrivate writes the result of write into a private staging folder
// beside to, with mode 0600, and moves it to to only when write succeeded.
// Without --overwrite the move is the system's no-replace rename, so a
// file that appears at to while a long run goes on is never replaced.
func writePrivate(cmd *cobra.Command, to string, write func(io.Writer) error) error {
	dir, drop, err := filex.Scratch(to)
	if err != nil {
		return err
	}
	defer drop()
	tmp := filepath.Join(dir, "result")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	err = write(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	beforePlace()
	if ow, _ := cmd.Flags().GetBool("overwrite"); ow {
		return os.Rename(tmp, to)
	}
	if err := fsx.Move(tmp, to); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return out.E(out.CodeOutputExists, "to replace it, run "+rerun("--overwrite"), "%s appeared while the command ran; it was not replaced", to)
		}
		return err
	}
	return nil
}

func passphrase(cmd *cobra.Command, file string, confirm bool) (string, error) {
	if file != "" {
		return readSecretLine(cmd, file, "passphrase", "check the --passphrase-file path", maxPassphrase)
	}
	return readPassphraseTTY(confirm)
}

// readRecipients reads hybrid post-quantum recipients (age1pq1...), one a
// line; empty lines and lines that start with # are skipped. A classic
// X25519 recipient (age1...) is refused: it is not post-quantum.
func readRecipients(paths []string) ([]age.Recipient, error) {
	var rs []age.Recipient
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return nil, out.E(out.CodeInputNotFound, "check the --recipient-file path", "%s: cannot open the recipient file", p)
		}
		b, err := io.ReadAll(io.LimitReader(f, maxKeyFileBytes+1))
		f.Close()
		if err != nil {
			return nil, out.E(out.CodeReadFailed, "check the --recipient-file path", "%s: %v", p, err)
		}
		if len(b) > maxKeyFileBytes {
			return nil, out.E(out.CodeInputTooLarge, "split the recipients into several files", "%s is over %d KiB", p, maxKeyFileBytes>>10)
		}
		sc := bufio.NewScanner(bytes.NewReader(b))
		sc.Buffer(make([]byte, 0, 4096), maxRecipientLine)
		for n := 1; sc.Scan(); n++ {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if !strings.HasPrefix(line, "age1pq1") {
				return nil, out.Usage("%s line %d is not a post-quantum recipient (age1pq1...); make a key pair with `age-keygen -pq`", p, n)
			}
			r, err := age.ParseHybridRecipient(line)
			if err != nil {
				return nil, out.Usage("%s line %d: %v", p, n, err)
			}
			if rs = append(rs, r); len(rs) > maxRecipients {
				return nil, out.Usage("the recipient files hold more than %d recipients; encrypt to fewer", maxRecipients)
			}
		}
		if err := sc.Err(); err != nil {
			return nil, out.Usage("%s: a line is over %d bytes, longer than any recipient", p, maxRecipientLine)
		}
	}
	if len(rs) == 0 {
		return nil, out.Usage("the recipient files hold no recipient")
	}
	return rs, nil
}

func fileEncrypt() *cobra.Command {
	var recipientFiles []string
	var passFile string
	cmd := &cobra.Command{
		Long: `Encrypt a file in the age format (--to, FILE.age beside it unless given),
written with mode 0600; the input is not changed. Without --overwrite an
existing file is never replaced, also one that appears while it runs.

With --recipient-file, the file is encrypted to post-quantum public keys:
each line an age1pq1... recipient (ML-KEM-768 with X25519). Make a key pair
with "age-keygen -pq"; a classic age1... key is refused. Give the flag more
than once for several files.

Without it, the file is encrypted with a passphrase (scrypt): from
--passphrase-file (its first line, or - for standard input), or asked twice
at a terminal with no echo. A passphrase is never taken as an argument.

The age format derives a 256-bit ChaCha20-Poly1305 key from a 128-bit file
key, which the recipients' keys or the passphrase protect.`,
		Example: `  toolips file encrypt report.pdf --recipient-file team.txt`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireFiles(args); err != nil {
				return err
			}
			if len(recipientFiles) > 0 && passFile != "" {
				return out.Usage("give --recipient-file or --passphrase-file, not both")
			}
			to, _ := outTarget(cmd)
			if to == "" {
				to = args[0] + encryptedFileExt
			}
			if err := refuseOverwrite(cmd, to); err != nil {
				return err
			}
			var rs []age.Recipient
			if len(recipientFiles) > 0 {
				var err error
				if rs, err = readRecipients(recipientFiles); err != nil {
					return err
				}
			} else if !g.dryRun {
				p, err := passphrase(cmd, passFile, true)
				if err != nil {
					return err
				}
				r, err := age.NewScryptRecipient(p)
				if err != nil {
					return out.Usage("%v", err)
				}
				rs = []age.Recipient{r}
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{to}, "would encrypt "+args[0]+" to "+to))
			}
			in, err := os.Open(args[0])
			if err != nil {
				return out.E(out.CodeReadFailed, "check that the file can be read", "%v", err)
			}
			defer in.Close()
			err = writePrivate(cmd, to, func(w io.Writer) error {
				ew, err := age.Encrypt(w, rs...)
				if err != nil {
					return err
				}
				if _, err := io.Copy(ew, in); err != nil {
					return err
				}
				return ew.Close()
			})
			if err != nil {
				if e, ok := classify(err, args[0]); ok {
					return e
				}
				return writeFailed(to, err)
			}
			return done(cmd, newFilesOut([]string{to}, ""))
		},
	}
	cmd.Flags().StringArrayVar(&recipientFiles, "recipient-file", nil, flagDict["recipient-file"].usage)
	cmd.Flags().StringVar(&passFile, "passphrase-file", "", flagDict["passphrase-file"].usage)
	addTo(cmd)
	addOverwrite(cmd)
	return cmd
}

func fileDecrypt() *cobra.Command {
	var identityFile, passFile string
	cmd := &cobra.Command{
		Long: `Decrypt an age file (--to, FILE without .age beside it unless given). The
result is written through a private staging file and appears only when
the whole file was decrypted and checked; it never replaces a file without
--overwrite, also one that appears while it runs, and gets mode 0600.

With --identity-file, the keys in that file (age-keygen output, the
post-quantum AGE-SECRET-KEY-PQ-1... kind or the classic kind) are tried.
Without it, a passphrase file is read (--passphrase-file, or - for
standard input), or a passphrase is asked at a terminal with no echo. A
key or passphrase that does not open the file is PASSWORD_WRONG (exit 4);
a damaged or changed file is ENCRYPTED_FILE_INVALID (exit 2), and nothing
is written.`,
		Example: `  toolips file decrypt report.pdf.age --identity-file key.txt`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireFiles(args); err != nil {
				return err
			}
			if identityFile != "" && passFile != "" {
				return out.Usage("give --identity-file or --passphrase-file, not both")
			}
			to, _ := outTarget(cmd)
			if to == "" {
				if !strings.HasSuffix(args[0], encryptedFileExt) || len(args[0]) == len(encryptedFileExt) {
					return out.Usage("name the result with --to; %s does not end in .age", args[0])
				}
				to = strings.TrimSuffix(args[0], encryptedFileExt)
			}
			if err := refuseOverwrite(cmd, to); err != nil {
				return err
			}
			if g.dryRun {
				return done(cmd, newFilesOut([]string{to}, "would decrypt "+args[0]+" to "+to))
			}
			var ids []age.Identity
			if identityFile != "" {
				showArgAs(identityFile, "FILE")
				f, err := os.Open(identityFile)
				if err != nil {
					return out.E(out.CodeInputNotFound, "check the --identity-file path", "cannot open the identity file")
				}
				ids, err = age.ParseIdentities(io.LimitReader(f, maxKeyFileBytes))
				f.Close()
				if err != nil {
					return out.Usage("the identity file holds no key age reads")
				}
			} else {
				p, err := passphrase(cmd, passFile, false)
				if err != nil {
					return err
				}
				id, err := age.NewScryptIdentity(p)
				if err != nil {
					return out.Usage("%v", err)
				}
				ids = []age.Identity{id}
			}
			in, err := os.Open(args[0])
			if err != nil {
				return out.E(out.CodeReadFailed, "check that the file can be read", "%v", err)
			}
			defer in.Close()
			err = writePrivate(cmd, to, func(w io.Writer) error {
				r, err := age.Decrypt(in, ids...)
				if err != nil {
					return err
				}
				_, err = io.Copy(w, r)
				return err
			})
			var nomatch *age.NoIdentityMatchError
			switch {
			case err == nil:
				return done(cmd, newFilesOut([]string{to}, ""))
			case errors.As(err, &nomatch):
				return out.E(out.CodePasswordWrong, "check the key or passphrase; nothing was written", "no key or passphrase given opens %s", args[0])
			}
			if e, ok := classify(err, args[0]); ok && e.Code != out.CodeReadFailed.Name {
				return e
			}
			return out.E(out.CodeEncryptedInvalid, "check that the file is a whole age file; nothing was written", "%s: %v", args[0], err)
		},
	}
	cmd.Flags().StringVar(&identityFile, "identity-file", "", flagDict["identity-file"].usage)
	cmd.Flags().StringVar(&passFile, "passphrase-file", "", flagDict["passphrase-file"].usage)
	addTo(cmd)
	addOverwrite(cmd)
	return cmd
}

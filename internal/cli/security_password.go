package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/pwx"
)

// The password commands: check and hash. A password comes from
// --password-file or standard input, never from a flag value or an
// argument, and no answer or error holds it. Nothing goes over the network.

const maxPassword = 4096

const passwordInputHelp = `The password is the first line of --password-file, or of standard input when
--password-file is left out or is "-". It is never taken as an argument or a
flag value, so it does not show in the process list or shell history, and
no answer or error holds it. Nothing is sent over the network.`

// readPassword reads the password of a password command.
func readPassword(cmd *cobra.Command, path string) (string, error) {
	if path == "" {
		path = "-"
	}
	return readSecretLine(cmd, path, "password", "pass a file holding the password with --password-file, or pipe it on stdin", maxPassword)
}

func securityPasswordCheck() *cobra.Command {
	var pwFile, hashFile string
	cmd := &cobra.Command{
		Long: `Score how strong a password is, or with --hash-file check it against a bcrypt
or Argon2id hash.

The score is 0 (very weak) to 4 (strong), worked out on this machine:

  1. Each character is lower case, upper case, a digit, a symbol (other
     ASCII) or other (non-ASCII). The pool is the sum of the sizes of the
     kinds used: 26, 26, 10, 33 and 100.
  2. Each character adds log2(pool) bits; one that continues a run of three
     or more (a repeat as in "aaa", a sequence as in "abc" or "321", or a
     keyboard row as in "qwe") adds 1 bit.
  3. A password in the built-in list of the 1000 most common passwords
     scores 0, also after it is put in lower case, letter swaps (0 for o,
     1 for i, 3 for e, 4 or @ for a, 5 or $ for s, 7 for t) are undone and
     digits and symbols at its end are taken off.
  4. Under 28 bits is 0, under 36 is 1, under 60 is 2, under 80 is 3, and
     4 from 80. Under 8 characters scores at most 1.

The list is Pwdb_top-1000.txt of SecLists (MIT licence); see
THIRD_PARTY_NOTICES.md. A password is never looked up in a breach service.

With --hash-file the hash is the first line of that file: bcrypt ($2a$,
$2b$, $2y$) or Argon2id ($argon2id$). A password that does not match is
PASSWORD_WRONG (exit 4); a hash that cannot be read is
PASSWORD_HASH_INVALID (exit 2), as is an Argon2id hash whose settings ask
for more than 256 MiB, 16 passes or 64 lanes. At those caps one check takes
up to 256 MiB of memory and some seconds.

` + passwordInputHelp,
		Example: `  toolips security password check --password-file pw.txt
  printf '%s\n' "$PW" | toolips security password check
  toolips security password check --password-file pw.txt --hash-file hash.txt`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if hashFile == "-" && (pwFile == "" || pwFile == "-") {
				return out.Usage("the password and the hash cannot both come from stdin").
					WithHint("give one of them as a file: --password-file or --hash-file")
			}
			var hash string
			if hashFile != "" {
				h, err := readSecretLine(cmd, hashFile, "hash", "check --hash-file", maxPassword)
				if err != nil {
					return err
				}
				if pwx.Algorithm(h) == "" {
					return out.E(out.CodePasswordHashBad, "give a bcrypt ($2b$...) or Argon2id ($argon2id$...) hash", "the hash is not a bcrypt or Argon2id hash")
				}
				hash = h
			}
			pw, err := readPassword(cmd, pwFile)
			if err != nil {
				return err
			}
			if hash == "" {
				return done(cmd, passwordScoreOut(pwx.Check(pw)))
			}
			res := passwordMatchOut{Algorithm: pwx.Algorithm(hash)}
			switch err := pwx.Verify(pw, hash); {
			case err == nil:
				res.Match = true
				return done(cmd, res)
			case errors.Is(err, pwx.ErrMismatch):
				return softFail(cmd, res, out.E(out.CodePasswordWrong, "check the password and the hash file", "the password does not match the %s hash", res.Algorithm))
			default:
				return out.E(out.CodePasswordHashBad, "check the hash file", "%v", err)
			}
		},
	}
	cmd.Flags().StringVar(&pwFile, "password-file", "", flagDict["password-file"].usage)
	cmd.Flags().StringVar(&hashFile, "hash-file", "", "file holding a bcrypt or Argon2id hash to check the password against, or - for standard input")
	return cmd
}

var passwordAlgorithms = []string{"argon2id", "bcrypt"}

func securityPasswordHash() *cobra.Command {
	var pwFile, algo string
	var cost int
	cmd := &cobra.Command{
		Long: fmt.Sprintf(`Hash a password for storing: Argon2id (the default) or bcrypt.

Argon2id uses %d MiB of memory, %d passes, %d lanes, a 16-byte random salt
and a 32-byte key, and writes them into the hash ($argon2id$v=19$m=...).
bcrypt uses --cost (%d unless given, %d to %d) and reads at most 72 bytes:
a longer password is USAGE, never cut short. Each run gives another hash,
as the salt is random; `+"`toolips security password check --hash-file`"+`
checks a password against it.

`+passwordInputHelp, pwx.ArgonMemory/1024, pwx.ArgonTime, pwx.ArgonThreads, pwx.BcryptDefault, pwx.BcryptMin, pwx.BcryptMax),
		Example: `  toolips security password hash --password-file pw.txt
  toolips security password hash --password-file pw.txt --algorithm bcrypt --cost 12`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !slices.Contains(passwordAlgorithms, algo) {
				return out.Usage("--algorithm must be one of %s", strings.Join(passwordAlgorithms, ", "))
			}
			if cmd.Flags().Changed("cost") && algo != "bcrypt" {
				return out.Usage("--cost is for --algorithm bcrypt")
			}
			if cost < pwx.BcryptMin || cost > pwx.BcryptMax {
				return out.Usage("--cost must be between %d and %d", pwx.BcryptMin, pwx.BcryptMax)
			}
			pw, err := readPassword(cmd, pwFile)
			if err != nil {
				return err
			}
			h, err := pwx.Hash(pw, algo, cost)
			switch {
			case errors.Is(err, pwx.ErrTooLong):
				return out.Usage("the password is over %d bytes, the most bcrypt reads", pwx.BcryptMaxBytes).WithHint("use --algorithm argon2id")
			case err != nil:
				return out.E(out.CodeCommandFailed, "report it as a bug in Toolips", "hash failed")
			}
			return done(cmd, passwordHashOut{Algorithm: algo, Hash: h})
		},
	}
	cmd.Flags().StringVar(&pwFile, "password-file", "", flagDict["password-file"].usage)
	cmd.Flags().StringVar(&algo, "algorithm", "argon2id", "the hash: "+strings.Join(passwordAlgorithms, " or "))
	cmd.Flags().IntVar(&cost, "cost", pwx.BcryptDefault, fmt.Sprintf("the bcrypt cost, %d to %d", pwx.BcryptMin, pwx.BcryptMax))
	return cmd
}

type passwordScoreOut pwx.Score

func (s passwordScoreOut) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "strength  %d of 4, %s\n", s.Score, s.Label)
	fmt.Fprintf(&b, "length    %d\n", s.Length)
	fmt.Fprintf(&b, "classes   %s\n", strings.Join(s.Classes, ", "))
	fmt.Fprintf(&b, "bits      %.1f\n", s.Bits)
	for _, f := range s.Findings {
		fmt.Fprintf(&b, "finding   %s\n", f)
	}
	return b.String()
}

type passwordMatchOut struct {
	Algorithm string `json:"algorithm"`
	Match     bool   `json:"match"`
}

func (m passwordMatchOut) Text() string {
	if !m.Match {
		return ""
	}
	return "the password matches the " + m.Algorithm + " hash\n"
}

type passwordHashOut struct {
	Algorithm string `json:"algorithm"`
	Hash      string `json:"hash"`
}

func (h passwordHashOut) Text() string { return h.Hash + "\n" }

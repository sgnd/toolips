package cli

import (
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/out"
	"github.com/sgnd/toolips/internal/secx"
	"github.com/sgnd/toolips/internal/textx"
)

func jwtShow() *cobra.Command {
	return &cobra.Command{
		Long: `Show a JWT's header and claims, with readable exp, iat and nbf times.

The token is read from FILE, or from stdin when FILE is left out or is "-",
never from an argument, so it does not show in the process list or shell
history. A leading "Bearer " is removed. The signature is not checked, and
the token never leaves this machine.`,
		Example: `  toolips security jwt show token.txt
  cat token.txt | toolips security jwt show`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "-"
			if len(args) == 1 {
				path = args[0]
			}
			tok, err := readSecretLine(cmd, path, "token", "pass a file holding the token, or pipe it on stdin", 64<<10)
			if err != nil {
				return err
			}
			res, err := secx.DecodeJWT(tok, time.Now())
			if err != nil {
				return out.E(out.CodeJWTInvalid, "pass a compact JWT: header.payload.signature", "%v", err)
			}
			return done(cmd, res)
		},
	}
}

const maxCreateCount = 1000

func uuidCreate() *cobra.Command {
	var version, count int
	cmd := &cobra.Command{
		Long: `Print random UUIDs: version 4 (random, the default) or version 7 (the time
in milliseconds, then random bits, so they sort by the time they were made).

The random bits come from the operating system's secure random source.
--count makes up to 1000 at once, one per line.`,
		Example: `  toolips security uuid create
  toolips security uuid create --version 7 --count 5`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if version != 4 && version != 7 {
				return out.Usage("--version must be 4 or 7")
			}
			if err := checkCount(count); err != nil {
				return err
			}
			res := uuidOut{Version: version, UUIDs: make([]string, count)}
			for i := range res.UUIDs {
				res.UUIDs[i] = secx.UUID(version, time.Now())
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().IntVar(&version, "version", 4, "UUID version: 4 (random) or 7 (time, then random)")
	cmd.Flags().IntVar(&count, "count", 1, flagDict["count"].usage)
	return cmd
}

func secretCreate() *cobra.Command {
	var size, count int
	var enc string
	cmd := &cobra.Command{
		Long: `Print random secrets for API keys, tokens and passwords that a program
reads: --bytes random bytes (32 by default, 16 to 1024) from the operating
system's secure random source, written in --encoding (base64url by default).

--count makes up to 1000 at once, one per line. A secret is printed to
standard output only; Toolips keeps no copy.`,
		Example: `  toolips security secret create
  toolips security secret create --bytes 16 --encoding hex --count 3`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if size < 16 || size > 1024 {
				return out.Usage("--bytes must be between 16 and 1024")
			}
			if !slices.Contains(secretEncodings, enc) {
				return out.Usage("--encoding must be one of %s", strings.Join(secretEncodings, ", "))
			}
			if err := checkCount(count); err != nil {
				return err
			}
			res := secretOut{Bytes: size, Encoding: enc, Secrets: make([]string, count)}
			for i := range res.Secrets {
				s, err := textx.Encode(enc, secx.RandomBytes(size))
				if err != nil {
					return out.E(out.CodeCommandFailed, "report it as a bug in Toolips", "encode failed")
				}
				res.Secrets[i] = s
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().IntVar(&size, "bytes", 32, "random bytes in each secret, 16 to 1024")
	cmd.Flags().StringVar(&enc, "encoding", "base64url", flagDict["encoding"].usage+strings.Join(secretEncodings, ", "))
	cmd.Flags().IntVar(&count, "count", 1, flagDict["count"].usage)
	return cmd
}

// secretEncodings are the encodings of textx that make a secret of plain
// characters; url and html would leave the random bytes as they are.
var secretEncodings = []string{"base64url", "base64", "base32", "hex"}

func checkCount(n int) error {
	if n < 1 || n > maxCreateCount {
		return out.Usage("--count must be between 1 and %d", maxCreateCount)
	}
	return nil
}

type uuidOut struct {
	Version int      `json:"version"`
	UUIDs   []string `json:"uuids"`
}

func (u uuidOut) Text() string { return strings.Join(u.UUIDs, "\n") + "\n" }

type secretOut struct {
	Bytes    int      `json:"bytes"`
	Encoding string   `json:"encoding"`
	Secrets  []string `json:"secrets"`
}

func (s secretOut) Text() string { return strings.Join(s.Secrets, "\n") + "\n" }

package cli

import (
	"crypto"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sgnd/toolips/internal/certx"
	"github.com/sgnd/toolips/internal/filex"
	"github.com/sgnd/toolips/internal/out"
)

// The certificate commands: show, check and convert. They read local files
// only; no certificate is fetched, and no revocation list or OCSP server is
// asked.

const certInputHelp = `The input is FILE, or the whole of stdin when FILE is left out or is "-", at
most 16 MiB: PEM (any number of certificates and unlocked private keys),
DER (one certificate, or an unlocked PKCS#8 key) or PKCS#12 (.pfx, .p12).
A PKCS#12 file is opened with the password of --password-file, or with no
password when it is left out; a wrong one is PASSWORD_WRONG (exit 4). A
password-locked PEM key is not read. Input that holds no certificate or key
is CERTIFICATE_INVALID (exit 2). Nothing is fetched over the network.`

// keyFileMode is the mode of a written file that holds a private key.
const keyFileMode = 0o600

// readCertInput reads the input and the PKCS#12 password of a certificate
// command.
func readCertInput(cmd *cobra.Command, args []string, pwFile string) (*certx.Bundle, string, error) {
	if pwFile == "-" && (len(args) == 0 || args[0] == "-") {
		return nil, "", out.Usage("the input and the password cannot both come from stdin").
			WithHint("give the certificate as FILE, or the password as --password-file FILE")
	}
	b, err := readDataBytes(cmd, args)
	if err != nil {
		return nil, "", err
	}
	pw := ""
	if pwFile != "" {
		if pw, err = readSecretLine(cmd, pwFile, "password", "check --password-file", maxPassword); err != nil {
			return nil, "", err
		}
	}
	bd, err := certx.Parse(b, pw)
	if err != nil {
		return nil, "", certError(err)
	}
	return bd, pw, nil
}

func certError(err error) error {
	switch {
	case errors.Is(err, certx.ErrPassword):
		return out.E(out.CodePasswordWrong, "give the password of the PKCS#12 file with --password-file", "the PKCS#12 file is not opened by the password given")
	case errors.Is(err, certx.ErrEncryptedKey):
		return out.E(out.CodeCertInvalid, "unlock the key first, for example with `openssl pkey`", "%v", err)
	case errors.Is(err, certx.ErrKeyMismatch):
		return out.E(out.CodeCertKeyMismatch, "give the private key of the first certificate", "%v", err)
	}
	return out.E(out.CodeCertInvalid, "give a PEM, DER or PKCS#12 certificate file", "the input is not a certificate or key that can be read: %v", err)
}

func securityCertificateShow() *cobra.Command {
	var pwFile string
	cmd := &cobra.Command{
		Long: `Show the certificates of a file: subject, issuer, serial, dates and days
left, names (DNS, IP, email, URI), key algorithm and size, signature
algorithm, whether it is a CA or self-signed, and its SHA-256 fingerprint.
A private key in the file is counted and named by kind, never printed.

` + certInputHelp,
		Example: `  toolips security certificate show server.pem
  toolips security certificate show bundle.pfx --password-file pw.txt`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			bd, _, err := readCertInput(cmd, args, pwFile)
			if err != nil {
				return err
			}
			res := certShowOut{Format: bd.Format, Certificates: []certx.Info{}, Keys: []string{}}
			now := timeNow()
			for _, c := range bd.Certs {
				res.Certificates = append(res.Certificates, certx.Describe(c, now))
			}
			for _, k := range bd.Keys {
				res.Keys = append(res.Keys, keyName(k))
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().StringVar(&pwFile, "password-file", "", flagDict["password-file"].usage)
	return cmd
}

func keyName(k crypto.PrivateKey) string {
	alg, bits := certx.KeyKind(k)
	if bits > 0 {
		return fmt.Sprintf("%s %d", alg, bits)
	}
	return alg
}

func securityCertificateCheck() *cobra.Command {
	var pwFile, keyFile, host string
	var days int
	cmd := &cobra.Command{
		Long: `Check a certificate file, with every check listed and none stopping the
others:

  dates   each certificate is valid now; with --days N, it does not end
          within N days
  chain   each certificate is signed by the one after it, in the order of
          the file (the leaf first)
  host    with --host, the first certificate names that host or IP address
          in its subject alternative names (the common name does not count)
  key     the private key of --private-key, or else the first key in the input,
          belongs to the first certificate

A key that does not belong is CERTIFICATE_KEY_MISMATCH (exit 2); any other
failed check is CERTIFICATE_CHECK_FAILED (exit 2). The chain is checked as
given: no system roots are read and no revocation is asked.

` + certInputHelp,
		Example: `  toolips security certificate check server.pem --private-key server.key
  toolips security certificate check fullchain.pem --host example.com --days 30`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if days < 0 || days > 3650 {
				return out.Usage("--days must be between 0 and 3650")
			}
			if keyFile == "-" && (len(args) == 0 || args[0] == "-" || pwFile == "-") {
				return out.Usage("only one input can come from stdin").WithHint("give the others as files")
			}
			bd, _, err := readCertInput(cmd, args, pwFile)
			if err != nil {
				return err
			}
			if len(bd.Certs) == 0 {
				return out.E(out.CodeCertInvalid, "give a file that holds a certificate", "the input holds no certificate")
			}
			opts := certx.CheckOptions{Now: timeNow(), Days: days, Host: host}
			if keyFile != "" {
				kb, err := readCertKeyFile(cmd, keyFile)
				if err != nil {
					return err
				}
				opts.Key = kb
			}
			res := certCheckOut{Checks: certx.Run(bd, opts)}
			res.OK = true
			keyBad := false
			for _, c := range res.Checks {
				if !c.OK {
					res.OK = false
					keyBad = keyBad || c.Name == "key"
				}
			}
			switch {
			case keyBad:
				return softFail(cmd, res, out.E(out.CodeCertKeyMismatch, "give the private key of the first certificate", "the private key does not belong to certificate 1"))
			case !res.OK:
				return softFail(cmd, res, out.E(out.CodeCertCheckFailed, "see the checks that failed", "%s", res.failed()))
			}
			return done(cmd, res)
		},
	}
	cmd.Flags().StringVar(&pwFile, "password-file", "", flagDict["password-file"].usage)
	cmd.Flags().StringVar(&keyFile, "private-key", "", "file holding the private key (PEM or DER) to match with the first certificate")
	cmd.Flags().StringVar(&host, "host", "", "the host name or IP address the first certificate must name")
	cmd.Flags().IntVar(&days, "days", 0, "fail when a certificate ends within this many days; 0 checks only that it is valid now")
	return cmd
}

// readCertKeyFile reads the first private key of path.
func readCertKeyFile(cmd *cobra.Command, path string) (crypto.PrivateKey, error) {
	b, err := readDataBytes(cmd, []string{path})
	if err != nil {
		return nil, err
	}
	bd, err := certx.Parse(b, "")
	if err != nil {
		return nil, certError(err)
	}
	if len(bd.Keys) == 0 {
		return nil, out.E(out.CodeCertInvalid, "give a file that holds the private key", "%s holds no private key", path)
	}
	return bd.Keys[0], nil
}

var certFormats = []string{certx.PEM, certx.DER, certx.PFX}

// certExt is the format an output name says: .pem and .crt are PEM, .der
// and .cer DER, .pfx and .p12 PKCS#12.
func certExt(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pem", ".crt":
		return certx.PEM
	case ".der", ".cer":
		return certx.DER
	case ".pfx", ".p12":
		return certx.PFX
	}
	return ""
}

func securityCertificateConvert() *cobra.Command {
	var pwFile, format string
	var withKey bool
	cmd := &cobra.Command{
		Long: `Convert a certificate file between PEM, DER and PKCS#12 (PFX).

The target is the extension of --to (.pem or .crt for PEM, .der or .cer for
DER, .pfx or .p12 for PKCS#12), or --format. Only PEM is printed; DER and
PKCS#12 need --to.

  PEM      every certificate; the private keys only with --include-key
  DER      one certificate: an input with more is USAGE
  PKCS#12  the first certificate with its key and the others as its chain,
           locked with the password of --password-file (AES-256-CBC with
           PBKDF2-HMAC-SHA-256 and 2048 rounds, the OpenSSL 3 default, which
           OpenSSL 1.1.1 and later read; use a long random password); a key
           that does not belong to the first certificate is
           CERTIFICATE_KEY_MISMATCH (exit 2)

The same --password-file opens a PKCS#12 input. A file that holds a private
key is written with mode 0600, readable by its owner only. On Windows the
mode does not apply: the file takes the access rules of its folder, so
write it to a folder only you can read.

` + certInputHelp,
		Example: `  toolips security certificate convert server.pem --to server.der
  toolips security certificate convert server.der --to server.pem
  toolips security certificate convert server-and-key.pem --to server.pfx --password-file pw.txt
  toolips security certificate convert bundle.pfx --password-file pw.txt --to bundle.pem --include-key`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			to, _ := outTarget(cmd)
			target, err := certTarget(to, format)
			if err != nil {
				return err
			}
			if target != certx.PEM && to == "" {
				return out.Usage("%s is binary: give --to FILE", strings.ToUpper(target))
			}
			if target == certx.PFX && pwFile == "" {
				return out.Usage("PKCS#12 needs a password: give --password-file")
			}
			if withKey && target != certx.PEM {
				return out.Usage("--include-key is for PEM; PKCS#12 always holds the key and DER never")
			}
			bd, pw, err := readCertInput(cmd, args, pwFile)
			if err != nil {
				return err
			}
			if len(bd.Certs) == 0 {
				return out.E(out.CodeCertInvalid, "give a file that holds a certificate", "the input holds no certificate")
			}
			if target == certx.DER && len(bd.Certs) > 1 {
				return out.Usage("DER holds one certificate and the input holds %d", len(bd.Certs)).
					WithHint("write PEM instead, or split the file first")
			}
			b, err := certx.Write(bd, target, pw, withKey)
			if err != nil {
				return certError(err)
			}
			res := certConvertOut{From: bd.Format, Format: target, CertificateCount: len(bd.Certs), Bytes: len(b)}
			hasKey := len(bd.Keys) > 0 && (target == certx.PFX || withKey)
			res.KeyIncluded = hasKey
			if len(bd.Keys) > 0 && !hasKey {
				res.Note = "the private key is left out"
				if target == certx.PEM {
					res.Note += "; add --include-key to write it"
				}
			}
			if to == "" {
				res.Result = string(b)
				return done(cmd, res)
			}
			if err := refuseOverwrite(cmd, to); err != nil {
				return err
			}
			if g.dryRun {
				res.Note = "would write " + to
				return done(cmd, res)
			}
			mode := filex.Mode
			if hasKey {
				mode = keyFileMode
			}
			if err := filex.Write(to, mode, func(w io.Writer) error {
				_, err := w.Write(b)
				return err
			}); err != nil {
				if e, ok := classify(err); ok {
					return e
				}
				return writeFailed(to, err)
			}
			res.Files = []string{to}
			return done(cmd, res)
		},
	}
	cmd.Flags().StringVar(&pwFile, "password-file", "", flagDict["password-file"].usage)
	cmd.Flags().StringVar(&format, "format", "", flagDict["format"].usage+": "+strings.Join(certFormats, ", "))
	cmd.Flags().BoolVar(&withKey, "include-key", false, "write the private keys too (PEM only), in a file of mode 0600 (on Windows: the folder's access rules)")
	addWriteFlags(cmd)
	return cmd
}

// certTarget is the format to write: the extension of --to, or --format;
// both given must agree.
func certTarget(to, format string) (string, error) {
	if format != "" && !slices.Contains(certFormats, format) {
		return "", out.Usage("--format must be one of %s (got %q)", strings.Join(certFormats, ", "), format)
	}
	ext := ""
	if to != "" {
		if ext = certExt(to); ext == "" && format == "" {
			return "", out.Usage("%s has no extension that names pem, der or pfx; add one, or use --format", to)
		}
	}
	switch {
	case ext != "" && format != "" && ext != format:
		return "", out.Usage("--to %s says %s but --format says %s; use one of them", to, ext, format)
	case format != "":
		return format, nil
	case ext != "":
		return ext, nil
	}
	return "", out.Usage("name the format to write: --format pem, or a --to file with the extension of the format").
		WithHint("for example `toolips security certificate convert server.pem --to server.der`")
}

type certShowOut struct {
	Format       string       `json:"format"`
	Certificates []certx.Info `json:"certificates"`
	Keys         []string     `json:"keys"`
}

func (s certShowOut) Text() string {
	var b strings.Builder
	for i, c := range s.Certificates {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "certificate %d\n", i+1)
		row := func(k, v string) {
			if v != "" {
				fmt.Fprintf(&b, "  %-10s %s\n", k, out.SafeText(v))
			}
		}
		row("subject", c.Subject)
		row("issuer", c.Issuer)
		row("serial", c.Serial)
		row("valid", c.NotBefore+" to "+c.NotAfter)
		state := fmt.Sprintf("%d days left", c.DaysLeft)
		switch {
		case c.Expired:
			state = "expired"
		case c.NotYetValid:
			state = "not valid yet"
		}
		row("state", state)
		names := slices.Concat(c.DNSNames, c.IPAddresses, c.Emails, c.URIs)
		row("names", strings.Join(names, ", "))
		key := c.KeyAlgorithm
		if c.KeyBits > 0 {
			key = fmt.Sprintf("%s %d", key, c.KeyBits)
		}
		row("key", key)
		row("signature", c.SignatureAlgorithm)
		var kind []string
		if c.CA {
			kind = append(kind, "CA")
		}
		if c.SelfSigned {
			kind = append(kind, "self-signed")
		}
		row("kind", strings.Join(kind, ", "))
		row("sha256", c.SHA256)
	}
	for i, k := range s.Keys {
		if i == 0 && len(s.Certificates) > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "private key %d  %s\n", i+1, k)
	}
	return b.String()
}

type certCheckOut struct {
	OK     bool          `json:"ok"`
	Checks []certx.Check `json:"checks"`
}

func (c certCheckOut) failed() string {
	var bad []string
	for _, ch := range c.Checks {
		if !ch.OK {
			bad = append(bad, ch.Name+": "+ch.Detail)
		}
	}
	return strings.Join(bad, "; ")
}

func (c certCheckOut) Text() string {
	var b strings.Builder
	for _, ch := range c.Checks {
		mark := "ok  "
		if !ch.OK {
			mark = "FAIL"
		}
		fmt.Fprintf(&b, "%s  %s: %s\n", mark, ch.Name, out.SafeText(ch.Detail))
	}
	return b.String()
}

type certConvertOut struct {
	From             string   `json:"from"`
	Format           string   `json:"format"`
	CertificateCount int      `json:"certificate_count"`
	KeyIncluded      bool     `json:"key_included"`
	Bytes            int      `json:"bytes"`
	Result           string   `json:"text,omitempty"`
	Files            []string `json:"files,omitempty"`
	Note             string   `json:"note,omitempty"`
}

func (d certConvertOut) Text() string {
	if d.Result != "" {
		// Only the PEM, so it can be piped; data.note says what was left out.
		return out.SafeText(d.Result)
	}
	return newFilesOut(d.Files, d.Note).Text()
}

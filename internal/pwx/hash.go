package pwx

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

// The Argon2id settings of Hash: 64 MiB, 3 passes, 4 lanes, a 16-byte
// random salt and a 32-byte key, written into the hash so a check reads them
// from there.
const (
	ArgonMemory  = 64 * 1024 // KiB
	ArgonTime    = 3
	ArgonThreads = 4
	argonSaltLen = 16
	argonKeyLen  = 32
)

// The bcrypt costs Hash takes; 12 unless given.
const (
	BcryptMin     = 10
	BcryptMax     = 16
	BcryptDefault = 12
	// BcryptMaxBytes is the longest password bcrypt reads; it does not cut
	// one short, Hash refuses it.
	BcryptMaxBytes = 72
)

// Limits on the settings read from an Argon2id hash, so a hash from outside
// cannot make a check take minutes or gigabytes. They sit well above the
// settings in common use (19 to 64 MiB, 1 to 4 passes).
const (
	maxArgonMemory  = 256 * 1024 // KiB: 256 MiB
	maxArgonTime    = 16
	maxArgonThreads = 64
)

var (
	// ErrTooLong is a password over 72 bytes given to bcrypt.
	ErrTooLong = errors.New("bcrypt reads at most 72 bytes of a password")
	// ErrMismatch is a password that does not match the hash.
	ErrMismatch = errors.New("the password does not match the hash")
	// ErrHashInvalid is a hash that is not a bcrypt or Argon2id hash this
	// package can read.
	ErrHashInvalid = errors.New("not a bcrypt or Argon2id hash")
)

// Hash hashes pw with algo, "argon2id" or "bcrypt" (at cost).
func Hash(pw, algo string, cost int) (string, error) {
	switch algo {
	case "bcrypt":
		if len(pw) > BcryptMaxBytes {
			return "", ErrTooLong
		}
		b, err := bcrypt.GenerateFromPassword([]byte(pw), cost)
		if err != nil {
			return "", err
		}
		return string(b), nil
	case "argon2id":
		salt := make([]byte, argonSaltLen)
		if _, err := rand.Read(salt); err != nil {
			return "", err
		}
		key := argon2.IDKey([]byte(pw), salt, ArgonTime, ArgonMemory, ArgonThreads, argonKeyLen)
		return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, ArgonMemory, ArgonTime, ArgonThreads,
			base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
	}
	return "", fmt.Errorf("unknown algorithm %q", algo)
}

// Algorithm names the algorithm of a hash: "bcrypt", "argon2id" or "".
func Algorithm(hash string) string {
	switch {
	case strings.HasPrefix(hash, "$argon2id$"):
		return "argon2id"
	case strings.HasPrefix(hash, "$2a$"), strings.HasPrefix(hash, "$2b$"), strings.HasPrefix(hash, "$2y$"):
		return "bcrypt"
	}
	return ""
}

// Verify checks pw against hash. It answers nil on a match, ErrMismatch on
// a password that does not match, and ErrHashInvalid (wrapped) on a hash it
// cannot read. The comparison takes the same time wherever the keys differ.
func Verify(pw, hash string) error {
	switch Algorithm(hash) {
	case "bcrypt":
		err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw))
		switch {
		case err == nil:
			return nil
		case errors.Is(err, bcrypt.ErrMismatchedHashAndPassword):
			return ErrMismatch
		case errors.Is(err, bcrypt.ErrPasswordTooLong):
			return ErrMismatch
		}
		return fmt.Errorf("%w: %v", ErrHashInvalid, err)
	case "argon2id":
		p, err := parseArgon(hash)
		if err != nil {
			return err
		}
		key := argon2.IDKey([]byte(pw), p.salt, p.time, p.memory, p.threads, uint32(len(p.key)))
		if subtle.ConstantTimeCompare(key, p.key) != 1 {
			return ErrMismatch
		}
		return nil
	}
	return ErrHashInvalid
}

type argonParams struct {
	memory, time uint32
	threads      uint8
	salt, key    []byte
}

func parseArgon(hash string) (argonParams, error) {
	bad := func(why string) (argonParams, error) {
		return argonParams{}, fmt.Errorf("%w: Argon2id %s", ErrHashInvalid, why)
	}
	f := strings.Split(hash, "$")
	if len(f) != 6 || f[0] != "" || f[1] != "argon2id" {
		return bad("needs $argon2id$v=19$m=...,t=...,p=...$SALT$KEY")
	}
	if f[2] != "v="+strconv.Itoa(argon2.Version) {
		return bad("version is not 19")
	}
	var p argonParams
	seen := map[string]bool{}
	for _, kv := range strings.Split(f[3], ",") {
		k, v, ok := strings.Cut(kv, "=")
		n, err := strconv.ParseUint(v, 10, 32)
		if !ok || err != nil || seen[k] {
			return bad("settings are not m=N,t=N,p=N")
		}
		seen[k] = true
		switch k {
		case "m":
			p.memory = uint32(n)
		case "t":
			p.time = uint32(n)
		case "p":
			if n > maxArgonThreads {
				return bad("lanes are over 64")
			}
			p.threads = uint8(n)
		default:
			return bad("settings are not m=N,t=N,p=N")
		}
	}
	switch {
	case len(seen) != 3:
		return bad("settings are not m=N,t=N,p=N")
	case p.time < 1 || p.time > maxArgonTime:
		return bad("passes are not 1 to 16")
	case p.threads < 1:
		return bad("lanes are not 1 to 64")
	case p.memory < 8*uint32(p.threads) || p.memory > maxArgonMemory:
		return bad("memory is not 8 KiB a lane to 256 MiB")
	}
	var err error
	if p.salt, err = base64.RawStdEncoding.DecodeString(f[4]); err != nil || len(p.salt) < 8 || len(p.salt) > 64 {
		return bad("salt is not 8 to 64 bytes of base64")
	}
	if p.key, err = base64.RawStdEncoding.DecodeString(f[5]); err != nil || len(p.key) < 16 || len(p.key) > 128 {
		return bad("key is not 16 to 128 bytes of base64")
	}
	return p, nil
}

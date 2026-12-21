package pdfx

import (
	"context"
	"errors"

	"github.com/pdfcpu/pdfcpu/pkg/api"

	"github.com/sgnd/toolips/internal/filex"
)

// Protect encrypts inFile with AES-256. The password is needed to open the
// result and to change it (user and owner password are the same).
func Protect(ctx context.Context, inFile, outFile, password string) (err error) {
	defer recoverPDF(&err)
	if password == "" {
		return errors.New("password is empty")
	}
	c := conf()
	c.UserPW, c.OwnerPW = password, password
	c.EncryptUsingAES = true
	c.EncryptKeyLength = 256
	return filex.Stage(outFile, func(tmp string) error { return api.EncryptFile(ctx, inFile, tmp, c) })
}

// Unlock removes the password from inFile.
func Unlock(ctx context.Context, inFile, outFile, password string) (err error) {
	defer recoverPDF(&err)
	c := conf()
	c.UserPW, c.OwnerPW = password, password
	return filex.Stage(outFile, func(tmp string) error { return api.DecryptFile(ctx, inFile, tmp, c) })
}

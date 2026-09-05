package utils

// Token generation for the student page link and the scan code.
//
// Two separate values on purpose: the page token is the URL key and can be
// rotated if a link leaks, while the QR code is permanent so screenshots and
// printouts stay valid forever.

import (
	"crypto/rand"
	"math/big"
	"strings"
)

// QRCodeAlphabet is Crockford-style base32 with I, L, O, U, 0 and 1 removed:
// an instructor may have to read a code off a phone screen and type it, and
// those glyphs are the ones people get wrong. 30 symbols ** 8 chars is ~6.6e11.
const QRCodeAlphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"

const base62Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

const (
	qrCodeLength         = 8
	publicTokenLength    = 22
	storedFileNameLength = 32
)

// randomString draws n characters uniformly from alphabet using crypto/rand.
// rand.Int over the exact alphabet length is unbiased, so no rejection loop.
func randomString(alphabet string, n int) (string, error) {
	var b strings.Builder
	b.Grow(n)
	max := big.NewInt(int64(len(alphabet)))
	for i := 0; i < n; i++ {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(alphabet[idx.Int64()])
	}
	return b.String(), nil
}

// NewQRCode returns a student's permanent scan code. Permanent by design:
// screenshots and printouts must stay valid, so this is generated once and
// never rotated. Rotate the public token instead.
func NewQRCode() (string, error) { return randomString(QRCodeAlphabet, qrCodeLength) }

// NewPublicToken returns the unguessable key for a student's page URL
// (~131 bits). This is the value to rotate if a link leaks.
func NewPublicToken() (string, error) { return randomString(base62Alphabet, publicTokenLength) }

// NewStoredFileName returns the on-disk basename for an uploaded file: 32
// random hex characters plus the caller's already-validated extension.
//
// Generated rather than derived from the upload, because the client-supplied
// filename must never become a path component — that is the path-traversal
// guard. The original name is kept in the database for the download header only.
func NewStoredFileName(ext string) (string, error) {
	name, err := randomString("0123456789abcdef", storedFileNameLength)
	if err != nil {
		return "", err
	}
	return name + ext, nil
}

// NormalizeQRCode cleans a hand-typed code: upper-case, and strip the spaces
// and dashes people add for readability. Characters outside the alphabet are
// left in place so the lookup fails loudly rather than silently matching.
func NormalizeQRCode(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, " ", "")
	return s
}

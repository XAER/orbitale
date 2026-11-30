// Package secrets encrypts integration credentials at rest with AES-256-GCM.
//
// The key comes from ORBITALE_SECRET_KEY (32 bytes, base64 or hex) or, when
// unset, from <data dir>/secret.key, which is generated on first start with
// mode 0600. Losing the key means re-entering the secrets, nothing else.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const prefix = "enc:v1:"

// Box seals and opens strings.
type Box struct{ aead cipher.AEAD }

// New builds a box from a 32-byte key.
func New(key []byte) (*Box, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("secret key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// ParseKey accepts a key as base64 (std or URL, padded or not) or hex.
func ParseKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	if b, err := hex.DecodeString(s); err == nil && len(b) == 32 {
		return b, nil
	}
	return nil, errors.New("secret key must be 32 bytes encoded as base64 or hex (generate one with: openssl rand -base64 32)")
}

// Load returns the box for envKey if set, else for the key file in dataDir,
// creating the file when it does not exist. created reports a new file.
func Load(envKey, dataDir string) (box *Box, created bool, err error) {
	if envKey != "" {
		key, err := ParseKey(envKey)
		if err != nil {
			return nil, false, fmt.Errorf("ORBITALE_SECRET_KEY: %w", err)
		}
		box, err := New(key)
		return box, false, err
	}
	path := filepath.Join(dataDir, "secret.key")
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		key, err := ParseKey(string(raw))
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", path, err)
		}
		box, err := New(key)
		return box, false, err
	case errors.Is(err, os.ErrNotExist):
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, false, err
		}
		if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(key)+"\n"), 0o600); err != nil {
			return nil, false, err
		}
		box, err := New(key)
		return box, true, err
	default:
		return nil, false, err
	}
}

// IsSealed reports whether s was produced by Seal.
func IsSealed(s string) bool { return strings.HasPrefix(s, prefix) }

// Seal encrypts plaintext. The empty string stays empty.
func (b *Box) Seal(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := b.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return prefix + base64.RawStdEncoding.EncodeToString(out), nil
}

// ErrWrongKey means the value was sealed with another key.
var ErrWrongKey = errors.New("secret was encrypted with a different key")

// Open decrypts a value from Seal. Values without the prefix are returned
// as they are, so plaintext written by hand still works.
func (b *Box) Open(sealed string) (string, error) {
	rest, ok := strings.CutPrefix(sealed, prefix)
	if !ok {
		return sealed, nil
	}
	raw, err := base64.RawStdEncoding.DecodeString(rest)
	if err != nil || len(raw) < b.aead.NonceSize() {
		return "", errors.New("malformed encrypted secret")
	}
	n := b.aead.NonceSize()
	pt, err := b.aead.Open(nil, raw[:n], raw[n:], nil)
	if err != nil {
		return "", ErrWrongKey
	}
	return string(pt), nil
}

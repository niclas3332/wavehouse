// Package secret encrypts stored secrets (cookies.txt, API keys, OAuth
// tokens) with AES-256-GCM and hashes session tokens, both keyed by APP_SECRET.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
)

// Box encrypts and decrypts with a key derived from APP_SECRET.
type Box struct {
	aead    cipher.AEAD
	hashKey []byte
}

// New derives the keys from the app secret.
func New(appSecret string) *Box {
	enc := sha256.Sum256([]byte("wavehouse/encrypt/" + appSecret))
	block, err := aes.NewCipher(enc[:])
	if err != nil {
		panic(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	h := sha256.Sum256([]byte("wavehouse/hash/" + appSecret))
	return &Box{aead: aead, hashKey: h[:]}
}

// Seal encrypts plain (random nonce prepended).
func (b *Box) Seal(plain []byte) []byte {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		panic(err)
	}
	return b.aead.Seal(nonce, nonce, plain, nil)
}

// Open decrypts data made by Seal.
func (b *Box) Open(data []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(data) < n {
		return nil, errors.New("secret: data too short")
	}
	return b.aead.Open(nil, data[:n], data[n:], nil)
}

// Hash returns the keyed hash under which a token is stored.
func (b *Box) Hash(token string) string {
	m := hmac.New(sha256.New, b.hashKey)
	m.Write([]byte(token))
	return hex.EncodeToString(m.Sum(nil))
}

// RandomToken returns n random bytes, base64url encoded.
func RandomToken(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

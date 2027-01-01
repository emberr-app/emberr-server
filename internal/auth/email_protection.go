package auth

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"

	"golang.org/x/crypto/blake2b"
	"golang.org/x/crypto/nacl/secretbox"

	"github.com/emberr-app/emberr-server/internal/store"
)

const (
	EmailEncryptionKeyLength = 32
	EmailHashKeyLength       = 64
	emailNonceLength         = 24
)

type EncryptedEmail struct {
	Ciphertext []byte
	Nonce      []byte
}

type EmailProtector struct {
	encryptionKey [EmailEncryptionKeyLength]byte
	hashKey       [EmailHashKeyLength]byte
}

func NewEmailProtector(encryptionKey [EmailEncryptionKeyLength]byte, hashKey [EmailHashKeyLength]byte) EmailProtector {
	return EmailProtector{encryptionKey: encryptionKey, hashKey: hashKey}
}

func (protector EmailProtector) Encrypt(email string) EncryptedEmail {
	var nonce [emailNonceLength]byte
	rand.Read(nonce[:])
	ciphertext := secretbox.Seal(nil, []byte(NormalizeEmail(email)), &nonce, &protector.encryptionKey)
	return EncryptedEmail{Ciphertext: ciphertext, Nonce: nonce[:]}
}

// Protect returns the email in the form the database stores: its keyed hash and its locked copy.
func (protector EmailProtector) Protect(email string) store.ProtectedEmail {
	encryptedEmail := protector.Encrypt(email)
	return store.ProtectedEmail{
		Hash:       protector.Hash(email),
		Ciphertext: encryptedEmail.Ciphertext,
		Nonce:      encryptedEmail.Nonce,
	}
}

func (protector EmailProtector) Decrypt(encryptedEmail EncryptedEmail) (string, error) {
	if len(encryptedEmail.Nonce) != emailNonceLength {
		return "", fmt.Errorf("decrypt email: nonce is %d bytes, want %d", len(encryptedEmail.Nonce), emailNonceLength)
	}
	nonce := [emailNonceLength]byte(encryptedEmail.Nonce)
	email, opened := secretbox.Open(nil, encryptedEmail.Ciphertext, &nonce, &protector.encryptionKey)
	if !opened {
		return "", errors.New("decrypt email: wrong key or damaged data")
	}
	return string(email), nil
}

func (protector EmailProtector) Hash(email string) string {
	return base64.StdEncoding.EncodeToString(protector.keyedHash(NormalizeEmail(email)))
}

func (protector EmailProtector) keyedHash(message string) []byte {
	hasher, _ := blake2b.New256(protector.hashKey[:])
	hasher.Write([]byte(message))
	return hasher.Sum(nil)
}

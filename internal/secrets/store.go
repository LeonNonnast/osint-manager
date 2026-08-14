// Package secrets provides encrypted-at-rest storage for the
// OSINT Case Manager's API keys, tokens, and other configuration
// secrets. Secrets are encrypted with AES-256-GCM using a master key
// supplied at construction time (the production deployment reads
// it from the SECRET_MASTER_KEY environment variable).
//
// Design choices:
//
//   - The ciphertext blob on disk is `nonce || ciphertext || tag` so a
//     row can be decrypted without a separate nonce column. This keeps
//     the SQLite schema small and removes a join from the read path.
//   - The store is a pure value (no goroutines, no I/O at construction
//     time beyond the master key length check). Persistence is handled
//     by the SQLite-backed implementation.
//   - The interface is the smallest possible surface that satisfies
//     NON-37's requirements: Get, Set, List. The audit proxy (NON-38)
//     will inject secrets at runtime through a different API; the
//     store does not need to know about that.
package secrets

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

// Sentinel errors. Callers use errors.Is to discriminate.
var (
	// ErrSecretNotFound is returned by Get when the named secret is
	// not in the store. Implementations MUST wrap this sentinel.
	ErrSecretNotFound = errors.New("secrets: not found")

	// ErrInvalidMasterKey is returned by NewMasterKey when the key
	// material is too short to drive AES-256. The minimum length
	// matches the AES-256 key size (32 bytes).
	ErrInvalidMasterKey = errors.New("secrets: master key must be at least 32 bytes")

	// ErrDecrypt is returned when the stored ciphertext cannot be
	// authenticated against the master key (tampering, wrong key,
	// truncated blob).
	ErrDecrypt = errors.New("secrets: decrypt failed")
)

// MasterKey is the symmetric key used to encrypt and decrypt
// secret values. It must be at least 32 bytes long (AES-256). The
// caller is responsible for sourcing the key material from a
// trustworthy location (env var, secret manager) and for keeping it
// out of source control.
type MasterKey []byte

// NewMasterKey returns a MasterKey from the supplied bytes. It
// rejects keys shorter than the AES-256 key size. Callers should
// source the bytes from a CSPRNG-backed secret store; this
// constructor does not check entropy.
func NewMasterKey(b []byte) (MasterKey, error) {
	if len(b) < 32 {
		return nil, fmt.Errorf("%w (got %d bytes, need 32)", ErrInvalidMasterKey, len(b))
	}
	return MasterKey(b), nil
}

// MasterKeyFromEnv reads the master key from the named environment
// variable. Returns ErrInvalidMasterKey (wrapped) if the variable is
// unset, empty, or shorter than 32 bytes.
func MasterKeyFromEnv(name string) (MasterKey, error) {
	v, ok := lookupEnv(name)
	if !ok || v == "" {
		return nil, fmt.Errorf("%w: %s is empty", ErrInvalidMasterKey, name)
	}
	return NewMasterKey([]byte(v))
}

// Encrypt seals plaintext with key and returns a self-describing
// blob of the form `nonce || ciphertext || tag`. The nonce is
// freshly drawn from crypto/rand for every call so two writes of
// the same value produce different ciphertexts.
//
// The function is exposed because tests in non-SQLite environments
// (in-memory fakes, golden files) need it directly.
func Encrypt(key MasterKey, plaintext []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("secrets: read nonce: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, plaintext, nil)
	// nonce is already 12 bytes; sealed is ciphertext||tag (16 bytes).
	out := make([]byte, 0, len(nonce)+len(sealed))
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

// Decrypt opens a blob produced by Encrypt. It returns ErrDecrypt
// (wrapped) if the blob is too short, the authentication tag does
// not verify, or the key is wrong.
func Decrypt(key MasterKey, blob []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(blob) < gcm.NonceSize() {
		return nil, fmt.Errorf("%w: blob too short", ErrDecrypt)
	}
	nonce := blob[:gcm.NonceSize()]
	sealed := blob[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDecrypt, err)
	}
	return plain, nil
}

func newGCM(key MasterKey) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secrets: new cipher: %w", err)
	}
	return cipher.NewGCM(block)
}

// Secret is a name plus decrypted value as returned by the store's
// Get method. The store hides the encrypted blob from callers.
type Secret struct {
	Name  string
	Value string
}

// Store is the abstract interface to a secret store. The SQLite
// implementation lives in this package as well; future backends
// (HashiCorp Vault, OS keychain) can be added without touching
// the rest of the application.
type Store interface {
	// Get returns the decrypted plaintext for name, or
	// ErrSecretNotFound (wrapped) if the secret does not exist.
	Get(ctx context.Context, name string) (string, error)

	// Set encrypts and stores value under name, creating or
	// overwriting the existing row. The on-disk ciphertext is
	// always different across calls because the nonce is fresh.
	Set(ctx context.Context, name, value string) error

	// List returns the names of all stored secrets sorted
	// lexicographically. Values are never returned by List; use
	// Get to retrieve them.
	List(ctx context.Context) ([]string, error)
}

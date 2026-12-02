package remotes

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"fmt"

	"github.com/google/uuid"
)

// sealFormat is the first byte of a sealed value.
const sealFormat byte = 1

// Purposes bound into the associated data of a sealed value.
const purposeSecret = "secret"

// Sealer encrypts secrets at rest with AES-256-GCM under a key derived
// with HKDF-SHA256 from the master key and an info string naming the use.
// The id of the row and a purpose are the associated data, so a sealed
// value cannot be moved to another row or field. Without a master key it
// refuses to seal: nothing is ever stored in clear.
type Sealer struct{ aead cipher.AEAD }

// NewSealer derives the key of info from master; an empty master gives a
// sealer that refuses every operation.
func NewSealer(master []byte, info string) (*Sealer, error) {
	if len(master) == 0 {
		return &Sealer{}, nil
	}
	key, err := hkdf.Key(sha256.New, master, nil, info, 32)
	if err != nil {
		return nil, fmt.Errorf("credential key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("credential key: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("credential key: %w", err)
	}
	return &Sealer{aead: aead}, nil
}

// OK reports whether the sealer has a key.
func (s *Sealer) OK() bool { return s != nil && s.aead != nil }

func aad(id uuid.UUID, purpose string) []byte { return append(id[:], purpose...) }

// Seal encrypts plain for the row id and purpose (ErrNoMasterKey without a key).
func (s *Sealer) Seal(plain []byte, id uuid.UUID, purpose string) ([]byte, error) {
	if !s.OK() {
		return nil, ErrNoMasterKey
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("seal: %w", err)
	}
	out := append([]byte{sealFormat}, nonce...)
	return s.aead.Seal(out, nonce, plain, aad(id, purpose)), nil
}

// Open decrypts a value sealed for id and purpose (ErrSealed when it
// cannot).
func (s *Sealer) Open(stored []byte, id uuid.UUID, purpose string) ([]byte, error) {
	if !s.OK() || len(stored) < 1 || stored[0] != sealFormat || len(stored) < 1+s.aead.NonceSize() {
		return nil, ErrSealed
	}
	n := s.aead.NonceSize()
	out, err := s.aead.Open(nil, stored[1:1+n], stored[1+n:], aad(id, purpose))
	if err != nil {
		return nil, ErrSealed
	}
	return out, nil
}

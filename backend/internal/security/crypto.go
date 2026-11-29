package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
)

var (
	ErrMissingMasterKey  = errors.New("master encryption key is not configured")
	ErrInvalidCiphertext = errors.New("invalid or corrupted ciphertext")
)

// SecretsProvider seals and unseals sensitive credentials (e.g. database passwords)
// so plaintext secrets are never persisted in PostgreSQL or returned via APIs.
type SecretsProvider interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
	ProviderName() string
}

// AESGCMProvider implements SecretsProvider using AES-256-GCM authenticated encryption.
type AESGCMProvider struct {
	key  [32]byte
	name string
}

// NewSecretsProvider initializes a SecretsProvider from RECOVERX_MASTER_KEY, or derives a
// development key from fallbackSecret when running in non-production environments.
func NewSecretsProvider(fallbackSecret string) (SecretsProvider, error) {
	raw := os.Getenv("RECOVERX_MASTER_KEY")
	name := "env-master-key"
	if raw == "" {
		if fallbackSecret == "" {
			return nil, ErrMissingMasterKey
		}
		raw = "recoverx-dev-kdf:" + fallbackSecret
		name = "dev-derived-secrets-provider"
	}
	sum := sha256.Sum256([]byte(raw))
	return &AESGCMProvider{key: sum, name: name}, nil
}

func (p *AESGCMProvider) ProviderName() string {
	return p.name
}

// Encrypt encrypts plaintext using AES-256-GCM with a random 12-byte nonce and returns
// a versioned base64 string ("v1:<base64>").
func (p *AESGCMProvider) Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, err := aes.NewCipher(p.key[:])
	if err != nil {
		return "", fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("create gcm: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt decrypts a "v1:<base64>" AES-256-GCM payload.
func (p *AESGCMProvider) Decrypt(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	if len(ciphertext) < 4 || ciphertext[:3] != "v1:" {
		return "", ErrInvalidCiphertext
	}
	raw, err := base64.StdEncoding.DecodeString(ciphertext[3:])
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidCiphertext, err)
	}
	block, err := aes.NewCipher(p.key[:])
	if err != nil {
		return "", fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("create gcm: %w", err)
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return "", ErrInvalidCiphertext
	}
	nonce, payload := raw[:nonceSize], raw[nonceSize:]
	plain, err := gcm.Open(nil, nonce, payload, nil)
	if err != nil {
		return "", fmt.Errorf("%w: authentication tag mismatch", ErrInvalidCiphertext)
	}
	return string(plain), nil
}

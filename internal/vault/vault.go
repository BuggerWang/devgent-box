package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/argon2"
)

const encPrefix = "ENC[v1:"
const encSuffix = "]"

// Vault encrypts and decrypts sensitive credentials using AES-256-GCM.
// Keys are either derived via Argon2id from a user-provided passphrase or
// loaded from a locally generated 32-byte key file (0600 permissions).
type Vault struct {
	aead cipher.AEAD
	mode string
}

// Open initializes the local vault inside dir.
func Open(dir string, passphrase string) (*Vault, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create vault dir: %w", err)
	}

	var key []byte
	var mode string

	if passphrase != "" {
		saltPath := filepath.Join(dir, "vault.salt")
		salt, err := os.ReadFile(saltPath)
		if errors.Is(err, os.ErrNotExist) {
			salt = make([]byte, 16)
			if _, err := io.ReadFull(rand.Reader, salt); err != nil {
				return nil, fmt.Errorf("generate salt: %w", err)
			}
			if err := os.WriteFile(saltPath, salt, 0o600); err != nil {
				return nil, fmt.Errorf("write salt: %w", err)
			}
		} else if err != nil {
			return nil, fmt.Errorf("read salt: %w", err)
		}
		key = argon2.IDKey([]byte(passphrase), salt, 3, 64*1024, 2, 32)
		mode = "argon2id+aes-256-gcm"
	} else {
		keyPath := filepath.Join(dir, "master.key")
		raw, err := os.ReadFile(keyPath)
		if errors.Is(err, os.ErrNotExist) {
			key = make([]byte, 32)
			if _, err := io.ReadFull(rand.Reader, key); err != nil {
				return nil, fmt.Errorf("generate master key: %w", err)
			}
			encoded := base64.StdEncoding.EncodeToString(key)
			if err := os.WriteFile(keyPath, []byte(encoded), 0o600); err != nil {
				return nil, fmt.Errorf("write master key: %w", err)
			}
		} else if err != nil {
			return nil, fmt.Errorf("read master key: %w", err)
		} else {
			key, err = base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
			if err != nil || len(key) != 32 {
				return nil, errors.New("corrupted master.key in vault directory")
			}
		}
		mode = "aes-256-gcm"
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init gcm: %w", err)
	}
	return &Vault{aead: aead, mode: mode}, nil
}

func (v *Vault) Mode() string {
	return v.mode
}

func (v *Vault) Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if IsEncrypted(plaintext) {
		return plaintext, nil
	}
	nonce := make([]byte, v.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	ciphertext := v.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return encPrefix + base64.StdEncoding.EncodeToString(ciphertext) + encSuffix, nil
}

func (v *Vault) Decrypt(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if !IsEncrypted(value) {
		return value, nil
	}
	b64 := strings.TrimSuffix(strings.TrimPrefix(value, encPrefix), encSuffix)
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	ns := v.aead.NonceSize()
	if len(raw) < ns {
		return "", errors.New("ciphertext too short")
	}
	plain, err := v.aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt ciphertext: %w", err)
	}
	return string(plain), nil
}

func IsEncrypted(v string) bool {
	return strings.HasPrefix(v, encPrefix) && strings.HasSuffix(v, encSuffix)
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func DigestSummary(data []byte) string {
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%d bytes · sha256:%s", len(data), hex.EncodeToString(sum[:])[:10])
}

func RandomToken(prefix string) (string, error) {
	buf := make([]byte, 24)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

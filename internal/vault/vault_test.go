package vault

import (
	"testing"
)

func TestVaultEncryptDecrypt(t *testing.T) {
	dir := t.TempDir()
	v, err := Open(dir, "test-passphrase-123")
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	secret := "postgres://user:supersecret@10.0.0.1:5432/app"
	enc, err := v.Encrypt(secret)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if !IsEncrypted(enc) {
		t.Fatalf("expected encrypted prefix, got %q", enc)
	}
	if enc == secret {
		t.Fatalf("expected ciphertext to differ from plaintext")
	}
	dec, err := v.Decrypt(enc)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if dec != secret {
		t.Fatalf("expected %q, got %q", secret, dec)
	}

	// Re-open with same passphrase should decrypt persisted ciphertext
	v2, err := Open(dir, "test-passphrase-123")
	if err != nil {
		t.Fatalf("reopen vault: %v", err)
	}
	dec2, err := v2.Decrypt(enc)
	if err != nil || dec2 != secret {
		t.Fatalf("reopened decrypt failed: err=%v val=%q", err, dec2)
	}
}

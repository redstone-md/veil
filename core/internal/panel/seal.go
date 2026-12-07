// Package panel holds the panel's server-side building blocks that are not
// storage: sealing of user private keys at rest.
package panel

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
)

const secretSize = 32 // AES-256

// LoadOrCreateSecret returns the panel's sealing secret from path, creating it
// (32 random bytes, mode 0600) when the file does not exist. An existing file
// of the wrong size is an error rather than being overwritten, since that
// would orphan every sealed key.
func LoadOrCreateSecret(path string) ([]byte, error) {
	b, err := readKeyFile(path)
	if err == nil {
		return checkSecret(b, path)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("panel: read secret: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("panel: create secret dir: %w", err)
	}
	secret := make([]byte, secretSize)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("panel: generate secret: %w", err)
	}
	// O_EXCL: if another process created the file first, use its secret.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		b, err := readKeyFile(path)
		if err != nil {
			return nil, fmt.Errorf("panel: read secret: %w", err)
		}
		return checkSecret(b, path)
	}
	if err != nil {
		return nil, fmt.Errorf("panel: create secret: %w", err)
	}
	// Synced before use: losing the key after a crash would orphan every
	// user key sealed with it.
	_, err = f.Write(secret)
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		f.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("panel: write secret: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("panel: write secret: %w", err)
	}
	return secret, nil
}

// readKeyFile reads a file of key material. On Unix it first takes group and
// other access away if the file has any, as a restored or copied key may: a
// key readable by every local user is no secret.
func readKeyFile(path string) ([]byte, error) {
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			if err := os.Chmod(path, perm&^0o077); err != nil {
				return nil, fmt.Errorf("panel: restrict %s to its owner: %w", path, err)
			}
			slog.Warn("key file was readable by other users; restricted it to its owner", "path", path, "mode", perm)
		}
	}
	return os.ReadFile(path)
}

func checkSecret(b []byte, path string) ([]byte, error) {
	if len(b) != secretSize {
		return nil, fmt.Errorf("panel: secret %s is %d bytes, want %d", path, len(b), secretSize)
	}
	return b, nil
}

func newGCM(secret []byte) (cipher.AEAD, error) {
	if len(secret) != secretSize {
		return nil, fmt.Errorf("panel: secret is %d bytes, want %d", len(secret), secretSize)
	}
	block, err := aes.NewCipher(secret)
	if err != nil {
		return nil, fmt.Errorf("panel: cipher: %w", err)
	}
	return cipher.NewGCM(block)
}

// Seal encrypts plaintext with AES-256-GCM under secret. The random nonce is
// prepended to the returned ciphertext.
func Seal(secret, plaintext []byte) ([]byte, error) {
	gcm, err := newGCM(secret)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("panel: nonce: %w", err)
	}
	return gcm.Seal(nonce, nonce, plaintext, nil), nil
}

// Unseal reverses Seal. A wrong secret or any modification of sealed fails.
func Unseal(secret, sealed []byte) ([]byte, error) {
	gcm, err := newGCM(secret)
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcm.NonceSize() {
		return nil, errors.New("panel: sealed data too short")
	}
	nonce, ct := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	pt, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, fmt.Errorf("panel: unseal: %w", err)
	}
	return pt, nil
}

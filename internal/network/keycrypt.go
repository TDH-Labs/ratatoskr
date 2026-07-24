package network

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"

	"golang.org/x/crypto/scrypt"
)

// Passphrase-based encryption for the exported network private key. Plain
// export (GET /api/network/export-key, loopback-only) meant one exposure of
// the backup blob — a proxy log, a browser cache, a shoulder-surf — was a
// whole-network compromise (forge any roster, admit/revoke anyone). scrypt
// is deliberately expensive (interactive parameters, ~100ms) since the only
// thing protecting the key from an offline guessing attack against a leaked
// export is however long a guess costs.
const (
	scryptN       = 1 << 15 // CPU/memory cost
	scryptR       = 8
	scryptP       = 1
	scryptKeyLen  = 32 // AES-256
	scryptSaltLen = 16
)

func deriveKey(passphrase string, salt []byte) ([]byte, error) {
	key, err := scrypt.Key([]byte(passphrase), salt, scryptN, scryptR, scryptP, scryptKeyLen)
	if err != nil {
		return nil, &NetworkError{"Could not derive encryption key"}
	}
	return key, nil
}

// encryptSeed returns (base64 ciphertext, hex salt) for seed under passphrase.
// The salt is random per call; the nonce is prepended to the ciphertext (GCM
// convention), so nothing but the passphrase itself needs to be remembered.
func encryptSeed(seed []byte, passphrase string) (ciphertextB64, saltHex string, err error) {
	salt := make([]byte, scryptSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", "", &NetworkError{"Could not generate salt"}
	}
	key, err := deriveKey(passphrase, salt)
	if err != nil {
		return "", "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", "", &NetworkError{"Could not initialize cipher"}
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", "", &NetworkError{"Could not initialize cipher"}
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", "", &NetworkError{"Could not generate nonce"}
	}
	ciphertext := gcm.Seal(nonce, nonce, seed, nil)
	return base64.StdEncoding.EncodeToString(ciphertext), hex.EncodeToString(salt), nil
}

// decryptSeed reverses encryptSeed. GCM's authentication tag makes a wrong
// passphrase (or corrupted/tampered input) fail cleanly here, never produce
// garbage that looks like a valid seed.
func decryptSeed(ciphertextB64, saltHex, passphrase string) ([]byte, error) {
	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		return nil, &NetworkError{"Invalid salt"}
	}
	ciphertext, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return nil, &NetworkError{"Invalid encrypted key"}
	}
	key, err := deriveKey(passphrase, salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, &NetworkError{"Could not initialize cipher"}
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, &NetworkError{"Could not initialize cipher"}
	}
	if len(ciphertext) < gcm.NonceSize() {
		return nil, &NetworkError{"Invalid encrypted key"}
	}
	nonce, ct := ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():]
	seed, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, &NetworkError{"Incorrect passphrase or corrupted export"}
	}
	return seed, nil
}

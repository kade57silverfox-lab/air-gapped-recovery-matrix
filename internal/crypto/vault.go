// Package crypto implements the sealed-backup format used across the
// Air-Gapped Recovery Matrix.
//
// Threat model: a recovery config/backup file travels over an untrusted
// LAN (the very network being recovered may be compromised). We need:
//
//   1. Confidentiality  -> AES-256-GCM
//   2. Integrity         -> GCM auth tag (tamper detection on the ciphertext)
//   3. Authenticity      -> Ed25519 signature over the *entire* sealed
//                           envelope, so even a valid-looking GCM blob
//                           can't be swapped in wholesale unless it was
//                           signed by a site's private key (which, in
//                           the field, only unlocks via YubiKey/HSM auth
//                           — see internal/yubikey).
//
// File format (all fields big-endian, all binary):
//
//   MAGIC(4)="ARM1" | VERSION(1) | NONCE(12) | CIPHERTEXT_LEN(4) |
//   CIPHERTEXT(N) | SIG_LEN(2) | SIGNATURE(S)
//
// The signature covers MAGIC..CIPHERTEXT (everything except itself).
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	magic         = "ARM1"
	formatVersion = 1
	keySize       = 32 // AES-256
	nonceSize     = 12 // GCM standard nonce size
)

var (
	ErrBadMagic     = errors.New("crypto: not an ARM sealed vault (bad magic)")
	ErrBadVersion   = errors.New("crypto: unsupported vault format version")
	ErrTampered     = errors.New("crypto: authentication failed — ciphertext or signature does not match (possible tampering)")
	ErrBadSignature = errors.New("crypto: signature verification failed")
)

// KeyPair holds the symmetric encryption key plus the Ed25519 signing
// identity for a single recovery site.
type KeyPair struct {
	AESKey     [keySize]byte
	SignPub    ed25519.PublicKey
	SignPriv   ed25519.PrivateKey // nil when only public material is loaded (e.g. verifier-only nodes)
}

// GenerateKeyPair creates a brand new site key. In the field, SignPriv
// should be generated ON the YubiKey/HSM and never exist in plaintext on
// disk (see internal/yubikey.GenerateOnDevice). This software-only path
// exists for local dev/testing and for sites without hardware tokens yet.
func GenerateKeyPair() (*KeyPair, error) {
	var kp KeyPair
	if _, err := io.ReadFull(rand.Reader, kp.AESKey[:]); err != nil {
		return nil, fmt.Errorf("crypto: generating AES key: %w", err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("crypto: generating signing key: %w", err)
	}
	kp.SignPub, kp.SignPriv = pub, priv
	return &kp, nil
}

// Seal encrypts plaintext with AES-256-GCM and signs the resulting
// envelope with Ed25519, returning the final on-disk vault bytes.
func Seal(kp *KeyPair, plaintext []byte, aad []byte) ([]byte, error) {
	if kp.SignPriv == nil {
		return nil, errors.New("crypto: seal requires a private signing key (use YubiKey-backed signer in the field)")
	}

	block, err := aes.NewCipher(kp.AESKey[:])
	if err != nil {
		return nil, fmt.Errorf("crypto: creating AES cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto: creating GCM mode: %w", err)
	}

	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("crypto: generating nonce: %w", err)
	}

	ciphertext := gcm.Seal(nil, nonce, plaintext, aad)

	// Assemble envelope: MAGIC | VERSION | NONCE | LEN(ciphertext) | ciphertext
	envelope := make([]byte, 0, 4+1+nonceSize+4+len(ciphertext))
	envelope = append(envelope, []byte(magic)...)
	envelope = append(envelope, formatVersion)
	envelope = append(envelope, nonce...)

	lenBuf := make([]byte, 4)
	binary.BigEndian.PutUint32(lenBuf, uint32(len(ciphertext)))
	envelope = append(envelope, lenBuf...)
	envelope = append(envelope, ciphertext...)

	// Sign the whole envelope so far.
	digest := sha256.Sum256(envelope)
	sig := ed25519.Sign(kp.SignPriv, digest[:])

	sigLenBuf := make([]byte, 2)
	binary.BigEndian.PutUint16(sigLenBuf, uint16(len(sig)))

	out := make([]byte, 0, len(envelope)+2+len(sig))
	out = append(out, envelope...)
	out = append(out, sigLenBuf...)
	out = append(out, sig...)
	return out, nil
}

// Open verifies the Ed25519 signature, then decrypts + authenticates
// the AES-256-GCM payload. Both checks must pass before any plaintext
// is returned — a failed signature check never leaks decrypted bytes.
func Open(kp *KeyPair, vault []byte, aad []byte) ([]byte, error) {
	if len(vault) < 4+1+nonceSize+4 {
		return nil, ErrBadMagic
	}
	if string(vault[0:4]) != magic {
		return nil, ErrBadMagic
	}
	if vault[4] != formatVersion {
		return nil, ErrBadVersion
	}

	nonce := vault[5 : 5+nonceSize]
	ctLenOff := 5 + nonceSize
	ctLen := binary.BigEndian.Uint32(vault[ctLenOff : ctLenOff+4])
	ctStart := ctLenOff + 4
	ctEnd := ctStart + int(ctLen)
	if ctEnd > len(vault) {
		return nil, errors.New("crypto: malformed vault (ciphertext length overruns buffer)")
	}
	ciphertext := vault[ctStart:ctEnd]

	sigLenOff := ctEnd
	if sigLenOff+2 > len(vault) {
		return nil, errors.New("crypto: malformed vault (missing signature length)")
	}
	sigLen := binary.BigEndian.Uint16(vault[sigLenOff : sigLenOff+2])
	sigStart := sigLenOff + 2
	sigEnd := sigStart + int(sigLen)
	if sigEnd > len(vault) {
		return nil, errors.New("crypto: malformed vault (signature overruns buffer)")
	}
	sig := vault[sigStart:sigEnd]

	signedPortion := vault[:sigLenOff]
	digest := sha256.Sum256(signedPortion)

	if kp.SignPub == nil {
		return nil, errors.New("crypto: no public key loaded to verify signature")
	}
	if !ed25519.Verify(kp.SignPub, digest[:], sig) {
		return nil, ErrBadSignature
	}

	block, err := aes.NewCipher(kp.AESKey[:])
	if err != nil {
		return nil, fmt.Errorf("crypto: creating AES cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto: creating GCM mode: %w", err)
	}

	plaintext, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, ErrTampered
	}
	return plaintext, nil
}

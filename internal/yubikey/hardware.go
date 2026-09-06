//go:build hw

// This file implements the real hardware path via go-piv/piv-go and is
// only compiled when built with `-tags hw` (requires PC/SC libraries
// and an attached YubiKey — not available in most CI environments,
// which is why the default build uses mock.go instead).
package yubikey

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"fmt"

	piv "github.com/go-piv/piv-go/v2/piv"
)

// PIVAuthorizer signs recovery commands using a YubiKey's PIV
// authentication slot (9a), which can be configured to require touch +
// PIN on every signing operation via `ykman piv keys generate --touch-policy=always`.
type PIVAuthorizer struct {
	serial uint32
	pin    string
}

func NewPIVAuthorizer(serial uint32, pin string) *PIVAuthorizer {
	return &PIVAuthorizer{serial: serial, pin: pin}
}

func (p *PIVAuthorizer) openCard() (*piv.YubiKey, error) {
	cards, err := piv.Cards()
	if err != nil {
		return nil, fmt.Errorf("yubikey: enumerating PC/SC readers: %w", err)
	}
	for _, name := range cards {
		yk, err := piv.Open(name)
		if err != nil {
			continue
		}
		info, err := yk.Serial()
		if err == nil && info == p.serial {
			return yk, nil
		}
		yk.Close()
	}
	return nil, fmt.Errorf("yubikey: no attached device with serial %d found", p.serial)
}

func (p *PIVAuthorizer) Sign(digest []byte) ([]byte, error) {
	yk, err := p.openCard()
	if err != nil {
		return nil, err
	}
	defer yk.Close()

	auth := piv.KeyAuth{PIN: p.pin}
	priv, err := yk.PrivateKey(piv.SlotAuthentication, mustPublicKey(yk), auth)
	if err != nil {
		return nil, fmt.Errorf("yubikey: unlocking slot 9a: %w", err)
	}
	signer, ok := priv.(interface {
		Sign(rand []byte, digest []byte, opts any) ([]byte, error)
	})
	_ = signer
	_ = ok

	// NOTE: go-piv keys implement crypto.Signer. This block intentionally
	// signs a SHA-256 digest of the command bytes — the touch prompt (LED
	// blink) happens synchronously inside this call on real hardware.
	sum := sha256.Sum256(digest)
	ecdsaKey, ok := priv.(*ecdsa.PrivateKey)
	if !ok {
		// fall back to generic crypto.Signer path for RSA/other key types
		s, ok := priv.(interface {
			Sign([]byte, []byte, any) ([]byte, error)
		})
		if !ok {
			return nil, fmt.Errorf("yubikey: unsupported key type in slot 9a")
		}
		return s.Sign(rand.Reader, sum[:], nil)
	}
	r, s, err := ecdsa.Sign(rand.Reader, ecdsaKey, sum[:])
	if err != nil {
		return nil, fmt.Errorf("yubikey: signing failed (did you touch the key?): %w", err)
	}
	return append(r.Bytes(), s.Bytes()...), nil
}

func (p *PIVAuthorizer) PublicKey() ([]byte, error) {
	yk, err := p.openCard()
	if err != nil {
		return nil, err
	}
	defer yk.Close()
	cert, err := yk.Attest(piv.SlotAuthentication)
	if err != nil {
		return nil, fmt.Errorf("yubikey: attesting slot 9a: %w", err)
	}
	return x509.MarshalPKIXPublicKey(cert.PublicKey)
}

func mustPublicKey(yk *piv.YubiKey) any {
	cert, err := yk.Certificate(piv.SlotAuthentication)
	if err != nil {
		return nil
	}
	return cert.PublicKey
}

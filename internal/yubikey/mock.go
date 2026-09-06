//go:build !hw

// Default build target: no PC/SC / hardware dependency. Uses an
// in-process Ed25519 signer so the rest of the system, tests, and CI
// can exercise the full authorization flow without a physical YubiKey.
//
// MockAuthorizer deliberately prints a loud warning any time it's used,
// so nobody mistakes a demo run for a hardware-secured one.
package yubikey

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"log"
)

type MockAuthorizer struct {
	priv         ed25519.PrivateKey
	pub          ed25519.PublicKey
	requireTouch bool // simulated — see Sign()
}

// NewMockAuthorizer creates a software-only stand-in for a YubiKey.
// Never use this in a real recovery scenario — it exists so the
// project is runnable/testable without hardware attached.
func NewMockAuthorizer() (*MockAuthorizer, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("yubikey(mock): generating key: %w", err)
	}
	return &MockAuthorizer{priv: priv, pub: pub, requireTouch: true}, nil
}

func (m *MockAuthorizer) Sign(digest []byte) ([]byte, error) {
	log.Println("⚠️  yubikey: MOCK authorizer in use — NOT hardware-backed. " +
		"Build with `-tags hw` and an attached YubiKey for real deployments.")
	return ed25519.Sign(m.priv, digest), nil
}

func (m *MockAuthorizer) PublicKey() ([]byte, error) {
	return m.pub, nil
}

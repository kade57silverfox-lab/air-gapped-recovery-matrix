package tests

import (
	"bytes"
	"testing"

	"github.com/yourname/airgap-recovery-matrix/internal/crypto"
)

func TestSealOpenRoundTrip(t *testing.T) {
	kp, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatalf("keygen failed: %v", err)
	}

	plaintext := []byte(`{"hostname":"recovery-node-01","dns":"10.0.0.53"}`)
	aad := []byte("site=warehouse-a")

	sealed, err := crypto.Seal(kp, plaintext, aad)
	if err != nil {
		t.Fatalf("seal failed: %v", err)
	}

	opened, err := crypto.Open(kp, sealed, aad)
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	if !bytes.Equal(opened, plaintext) {
		t.Fatalf("round trip mismatch: got %q want %q", opened, plaintext)
	}
}

func TestTamperedCiphertextIsRejected(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	sealed, _ := crypto.Seal(kp, []byte("sensitive backup contents"), nil)

	// Flip a byte in the middle of the ciphertext (simulates a
	// man-in-the-middle on the recovery LAN substituting bytes).
	tampered := make([]byte, len(sealed))
	copy(tampered, sealed)
	tampered[len(tampered)/2] ^= 0xFF

	if _, err := crypto.Open(kp, tampered, nil); err == nil {
		t.Fatal("expected tampered vault to fail verification, but it opened successfully")
	}
}

func TestWrongKeyIsRejected(t *testing.T) {
	kpA, _ := crypto.GenerateKeyPair()
	kpB, _ := crypto.GenerateKeyPair()

	sealed, _ := crypto.Seal(kpA, []byte("site A only"), nil)

	if _, err := crypto.Open(kpB, sealed, nil); err == nil {
		t.Fatal("expected vault sealed by site A to fail verification under site B's key")
	}
}

func TestMalformedVaultIsRejected(t *testing.T) {
	kp, _ := crypto.GenerateKeyPair()
	garbage := []byte("this is not a valid ARM vault at all")
	if _, err := crypto.Open(kp, garbage, nil); err != crypto.ErrBadMagic {
		t.Fatalf("expected ErrBadMagic, got %v", err)
	}
}

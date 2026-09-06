// Package yubikey gates destructive recovery operations (re-image, wipe,
// restore-from-backup) behind a hardware-backed signature from a YubiKey
// PIV slot. The idea: a stolen laptop or a compromised recovery
// controller process alone is NOT enough to trigger a destructive
// action — the operator must physically touch a YubiKey and, depending
// on slot policy, enter a PIN.
//
// Real hardware access goes through github.com/go-piv/piv-go, which
// wraps PC/SC. Build tag `nohw` swaps in an in-memory mock signer so
// the rest of the codebase (and CI, which has no attached hardware) can
// be developed and tested without a physical device — see mock.go.
package yubikey

import "fmt"

// Authorizer signs a command digest using a hardware-backed (or, in
// tests, software-mocked) private key and reports whether the
// resulting signature is valid for the site's trusted public key.
type Authorizer interface {
	// Sign requires physical touch confirmation on real hardware and
	// blocks until the operator touches the key or a timeout elapses.
	Sign(commandDigest []byte) (signature []byte, err error)
	// PublicKey returns the PIV slot's public key for out-of-band
	// enrollment into a site's trust store.
	PublicKey() ([]byte, error)
}

// Command represents a single destructive action pending authorization.
type Command struct {
	Action string // "reimage" | "wipe" | "restore"
	Target string // hostname/MAC of the affected recovery target
	Nonce  []byte // fresh per-attempt, prevents signature replay
}

// Digest returns the exact bytes that get signed — kept as a single
// canonical function so the TUI, CLI, and API all authorize identical
// content and can't be tricked into signing something different from
// what's displayed to the operator.
func (c Command) Digest() []byte {
	return []byte(fmt.Sprintf("ARM-COMMAND-V1|%s|%s|%x", c.Action, c.Target, c.Nonce))
}

// RequireAuthorization signs the command digest via the given
// Authorizer and returns an error if the operator declines, the device
// isn't present, or the touch times out. Callers MUST NOT proceed with
// a destructive action unless this returns a nil error.
func RequireAuthorization(auth Authorizer, cmd Command) ([]byte, error) {
	sig, err := auth.Sign(cmd.Digest())
	if err != nil {
		return nil, fmt.Errorf("yubikey: authorization denied for %s on %s: %w", cmd.Action, cmd.Target, err)
	}
	return sig, nil
}

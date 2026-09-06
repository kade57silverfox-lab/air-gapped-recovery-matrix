# Security model

## Threat model

**In scope — this design defends against:**

- A network-level attacker on the recovery LAN substituting a
  malicious backup or boot image (defended by AES-256-GCM + Ed25519
  signing in `internal/crypto`; a tampered vault fails `Open()` and is
  never trusted — see `tests/crypto_test.go::TestTamperedCiphertextIsRejected`).
- A stolen or borrowed recovery laptop being used to trigger a
  destructive action (re-image/wipe/restore) without physical
  possession of the site's YubiKey (`internal/yubikey`).
- Replay of a previously-valid signed command (`yubikey.Command.Nonce`
  is fresh per attempt and included in the signed digest).
- Accidental inclusion of an unsigned/corrupted boot image in the PXE
  menu (`internal/pxe` skips any `BootEntry` with `Verified == false`
  and logs the omission directly in the generated menu file).
- Path traversal via a crafted TFTP filename (`internal/tftp` rejects
  any request containing `..` or an absolute path before touching the
  filesystem).

**Out of scope for v1 — known limitations, not oversights:**

- **Compromise of the recovery laptop itself.** If the controller
  process or its filesystem is already compromised before a recovery
  session starts, cryptographic verification of *inbound* artifacts
  doesn't help — the attacker already controls the thing doing the
  verifying. Mitigation: treat the recovery laptop as a hardened,
  single-purpose device; keep its own disk encrypted; don't reuse it
  for general browsing.
- **Physical access to an unlocked, already-authenticated session.**
  YubiKey touch-per-operation raises the bar but doesn't eliminate risk
  from someone with hands-on access to an unattended, unlocked laptop
  mid-session.
- **Confidentiality of DHCP/TFTP/DNS traffic on the wire.** These
  protocols are plaintext by specification (RFC 2131, RFC 1350, RFC
  1035) and are not wrapped in TLS/IPsec in v1 — the sensitive
  artifacts (backups, images) are protected at the *application layer*
  (crypto/vault format) specifically because the transport layer can't
  be trusted end-to-end on legacy PXE clients.
- **Availability (DoS).** A malicious or malfunctioning host flooding
  DHCP DISCOVERs isn't specifically rate-limited in v1.
- **Side-channel timing attacks against `ed25519.Verify` /
  `AESGCM.decrypt`.** Both underlying libraries (Go stdlib,
  `cryptography` in Python) are relied upon for constant-time behavior;
  this project doesn't add its own countermeasures.

## Key management

- **Ed25519 signing key**: in production, generated and held *on* the
  YubiKey/HSM (`internal/yubikey`), never exported as plaintext. The
  software-only `siteKeyFile` path (`controller keygen`) exists for
  local development and demo purposes and is clearly documented as
  such in code and CLI output.
- **AES-256-GCM encryption key**: currently stored alongside the public
  signing key in the site key file. For a production deployment, this
  should be split into its own access-controlled artifact (e.g.
  encrypted at rest with a passphrase, or itself wrapped by the
  HSM) — tracked as a stretch goal in `docs/ARCHITECTURE.md`.
- **Key rotation**: not automated in v1. Recommended cadence: rotate
  per-site keys at least annually or after any suspected LAN compromise,
  and re-seal all active backups under the new key.

## What "verified" means in the PXE menu

`internal/pxe.BootEntry.Verified` must only ever be set to `true` after
a successful `crypto.Open()` call against the boot image bundle using
the site's trusted public key — never based on filename, file
extension, or presence in a particular directory. The reference
`cmd/controller` wiring in `main.go` currently hardcodes `Verified:
true` for the single bundled recovery image as a placeholder; a
production build should replace that with an actual `crypto.Open()`
check against a signed manifest before the controller starts serving
that entry over TFTP.

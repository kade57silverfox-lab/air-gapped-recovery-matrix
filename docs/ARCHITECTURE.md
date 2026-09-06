# Architecture

## Design constraints, made explicit

This project is scoped by four hard constraints. Every architectural
decision traces back to one of them:

1. **No internet access, ever, during recovery.** All binaries are
   statically linked (Go's default) and all Python dependencies are
   expected to be pre-installed on the recovery laptop *before* it goes
   into the field (`pip download -r scripts/requirements.txt -d vendor/`
   as a pre-trip step — see `docs/RUNBOOK.md`).
2. **No trust in the recovery LAN.** The network being recovered may be
   the same network that was compromised. Every artifact that crosses
   the wire (boot images, backups, configs) is sealed with AES-256-GCM
   + Ed25519 *before* it's exposed to that network, and verified before
   it's trusted.
3. **No dependency on a GUI.** The Bubble Tea TUI is the interface of
   record. The React dashboard is read-only and optional.
4. **No software-only authorization for destructive actions.** Re-image,
   wipe, and restore all require a signature from `internal/yubikey`,
   which by default requires physical touch on real hardware.

## Component responsibilities

| Component | Responsibility | Deliberately does NOT do |
|---|---|---|
| `internal/dhcp` | Hand out short leases + PXE options (66/67) to booting clients | DHCP relay, lease persistence across restarts, IPv6 |
| `internal/tftp` | Serve boot files read-only | Accept writes/uploads from the LAN |
| `internal/dns` | Resolve a small fixed zone for the recovery LAN | Recursive resolution, forwarding (nothing to forward to) |
| `internal/pxe` | Generate PXELINUX menus, excluding unverified entries | Build/sign boot images itself (that's an offline, pre-trip step) |
| `internal/crypto` | Seal/open backups with authenticated encryption + signatures | Key management/rotation policy (see SECURITY.md) |
| `internal/yubikey` | Gate destructive actions behind hardware-backed signatures | Store the AES backup-encryption key (that stays in the site key file / HSM, separately) |
| `internal/tui` | Primary operator interface | Talk to the network directly (reads controller state only) |
| `webui/` (React) | Optional read-only status view | Trigger any destructive action |
| `scripts/*.py` | Offline config authoring, backup spot-checks, post-drill analytics | Run as a long-lived service — these are one-shot CLI tools |

## Why Go for the controller, Python for tooling

Go gives a single static binary you can drop onto a bare recovery
laptop — no interpreter, no `pip install`, no version drift between the
laptop you built it on and the one you're standing in front of a dead
server with. That matters most for the *daemon* (DHCP/TFTP/DNS/PXE),
which has to "just work" the moment it's plugged in.

Python is used deliberately for the *edges*: parsing a technician's
hand-written config notes, spot-checking a backup vault, and
post-incident analytics. These are exactly the tasks where Python's
fast iteration and rich data-handling libraries (pandas, PyYAML) pay
off, and where a slightly heavier runtime dependency is an acceptable
trade-off because these scripts run *before or after* the outage, not
during the minute-to-minute of a live recovery.

## Cross-implementation verification

`internal/crypto` (Go) and `scripts/validate_backup.py` (Python)
independently implement the exact same sealed-vault wire format. This
is intentional: a backup sealed by the Go controller must be verifiable
by the Python script on a machine that only has Python available, and
vice versa. Keeping two independent implementations of the same format
in sync is also a cheap way to catch spec bugs — see `tests/crypto_test.go`
for the Go-side proof (round trip, tampered ciphertext, wrong key,
malformed vault all behave correctly) and the equivalent flow exercised
against real Go-sealed vaults during development of the Python script.

## Stretch goals / explicitly out of scope for v1

- **Rust/ratatui TUI** as an alternative to the Go/Bubble Tea one, for
  environments that want a second-language reference implementation.
- **Multi-controller failover** (two recovery laptops on the same LAN
  segment) — currently single-controller only.
- **IPv6** support across DHCP/DNS.
- **Signed, delta-based backup chains** (currently each backup is a
  full, independently-sealed vault).

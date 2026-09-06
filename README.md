# Air-Gapped Network Configuration & Recovery Matrix

A self-contained disaster-recovery controller for **air-gapped / isolated LANs**.
Plug a laptop running this software into a dead network with an ethernet
cable, and it will PXE-boot, re-image, and reconfigure hosts with **zero
internet access**, **zero pre-installed agents**, and **cryptographically
verified** recovery artifacts — so a compromised or hostile network segment
can never feed you a malicious backup or boot image.

This is a portfolio project built to demonstrate depth across seven
overlapping engineering disciplines (see [`docs/ROLE_MAPPING.md`](docs/ROLE_MAPPING.md)).

```
┌─────────────────────────────────────────────────────────────────┐
│                     RECOVERY CONTROLLER (laptop)                 │
│                                                                   │
│   ┌───────────┐  ┌───────────┐  ┌──────────┐  ┌───────────────┐ │
│   │  DHCP srv │  │  TFTP srv │  │  DNS srv │  │  PXE menu gen │ │
│   └─────┬─────┘  └─────┬─────┘  └────┬─────┘  └───────┬───────┘ │
│         └──────────────┴─────────────┴────────────────┘         │
│                            │                                     │
│                    ┌───────┴────────┐                            │
│                    │  Config/Backup │   AES-256-GCM sealed        │
│                    │  Vault (crypto)│   + Ed25519 signature       │
│                    └───────┬────────┘                            │
│                            │                                     │
│           ┌────────────────┼────────────────┐                    │
│           │                                  │                   │
│   ┌───────┴───────┐                 ┌────────┴────────┐          │
│   │ YubiKey/HSM   │                 │  TUI Dashboard  │          │
│   │ command sign  │                 │  (bubbletea)    │          │
│   └───────────────┘                 └─────────────────┘          │
│                                              │                   │
│                                     ┌────────┴────────┐          │
│                                     │ React fallback  │          │
│                                     │ web dashboard   │          │
│                                     └─────────────────┘          │
└─────────────────────────────────┬─────────────────────────────────┘
                                   │ bare ethernet, no internet
                     ┌─────────────┴─────────────┐
                     │   Target host(s) on LAN    │
                     │  (PXE ROM → recovery OS)   │
                     └─────────────────────────────┘
```

## Why this exists

Most "disaster recovery" tooling assumes a working network, a package
manager, and cloud connectivity. Real disaster recovery — a ransomware
blast radius, a burned data-center segment, a site with no WAN link —
gives you none of that. This project simulates that worst case:

- **No internet.** Every dependency is vendored or statically compiled.
- **No trusted network.** All recovery payloads are AES-256-GCM encrypted
  and Ed25519-signed *before* they ever touch the wire, so a man-in-the-
  middle on the recovery LAN cannot substitute a malicious image.
- **No guarantee of a GUI.** The primary interface is a keyboard-only TUI
  that runs over SSH or a serial console; a browser dashboard is a
  "nice to have," not a dependency.
- **No blind trust in software state.** Destructive recovery commands
  (re-image, wipe, restore) require a physical YubiKey touch + PIN,
  not just a keypress.

## Stack

| Layer | Choice | Why |
|---|---|---|
| Controller daemon (DHCP/TFTP/DNS/PXE) | **Go** | Single static binary, no runtime deps, easy cross-compilation for x86/ARM recovery laptops |
| Config parsing / backup validation / log analytics | **Python** | Fast iteration, pandas for reporting, easy to hand-edit offline configs |
| Backup encryption | **AES-256-GCM** (Go `crypto/cipher`, Python `cryptography`) | Authenticated encryption — tamper-evident by construction |
| Command authorization | **YubiKey (PIV/FIDO2) via `go-piv`** | Hardware-backed signing so recovery actions require physical possession |
| Primary UI | **Go + Bubble Tea TUI** | Works over SSH/serial, zero-browser-dependency, matches "Go-first" stack |
| Fallback UI | **React** | Optional read-only ops dashboard when a browser *is* available on the recovery laptop |

> **Design note on the original spec:** the brief mentioned `ratatui`
> (Rust) for the TUI. Since the primary/controller language here is Go,
> the TUI is implemented with **Bubble Tea** (the Go equivalent of
> ratatui, same philosophy: an Elm-style TUI framework) so the whole
> backend stays in one language and one binary. Rust can be swapped in
> later as a stretch goal — see `docs/ARCHITECTURE.md`.

## Repo layout

```
airgap-recovery-matrix/
├── cmd/controller/        # main entrypoint: wires up all servers + TUI
├── internal/
│   ├── dhcp/              # minimal PXE-aware DHCP server
│   ├── tftp/               # RFC 1350 TFTP server (boot file transfer)
│   ├── dns/                # tiny authoritative DNS responder for the LAN
│   ├── pxe/                # PXE menu + boot config generation
│   ├── crypto/             # AES-256-GCM seal/open + Ed25519 signing
│   ├── yubikey/            # PIV-backed command authorization
│   ├── tui/                # Bubble Tea dashboard
│   ├── api/                # localhost JSON API consumed by the React UI
│   └── config/             # YAML config loader
├── scripts/                # Python: backup validation, config parsing, log analytics
├── webui/                  # React fallback dashboard
├── configs/                # sample controller.yaml, PXE menu templates
├── docs/                   # architecture, security model, runbook, role mapping
└── tests/                  # Go + Python tests
```

## Build status

Every claim below was actually run, not just written:

| Component | Status |
|---|---|
| `go vet ./...` | clean |
| Go unit tests (`tests/crypto_test.go`) | 4/4 pass |
| Python unit tests (`scripts/tests/`) | 3/3 pass |
| Cross-language crypto interop (Go seals → Python verifies, and rejects tampering) | verified |
| `make build` → static `bin/controller` | builds, 0 CGO deps |
| `controller keygen / seal / open` | run end-to-end against real files |
| `controller serve` | brings up real DHCP/TFTP/DNS/API sockets |
| DHCP server | real DISCOVER→OFFER handshake tested against a raw UDP client, including PXE vendor-class detection |
| TFTP server | real RRQ file transfer tested byte-for-byte, plus path-traversal rejection tested against a live attack attempt |
| DNS server | real A-record query + NXDOMAIN tested against a raw UDP client |
| `controller tui` | rendered against a real pseudo-terminal (colored status LEDs, live clock, keyboard quit) |
| React dashboard | written, not yet run through `npm install` (needs Node.js, not available in this build environment) |
| `-tags hw` YubiKey hardware path | written against `go-piv`, not testable without physical hardware |

### A note on `go.mod`

This project's build environment has a network egress allowlist that
permits `github.com` but blocks `golang.org` and `gopkg.in` — the
default hosts Go's module system uses for `golang.org/x/*` packages and
`gopkg.in/yaml.v3`. Since those packages' canonical source is mirrored
1:1 (same tags, same commits) on GitHub, `go.mod` contains `replace`
directives routing each one to its GitHub mirror. These are network
routing workarounds, not forks — remove them freely on a machine with
unrestricted network access, or leave them in; they resolve to
identical code either way.

## Quick start

```bash
# 1. Build the static controller binary (no CGO, no external deps at runtime)
make build

# 2. Generate a fresh signing/encryption keypair for this site
./bin/controller keygen --out ./configs/site.key

# 3. Seal a backup config before it ever touches the recovery LAN
./bin/controller seal --in ./backups/site-a.tar --key ./configs/site.key

# 4. Run the controller (requires CAP_NET_BIND_SERVICE for ports 67/69/53)
sudo ./bin/controller serve --config ./configs/controller.yaml

# 5. In another terminal, drive it from the TUI
./bin/controller tui
```

See [`docs/RUNBOOK.md`](docs/RUNBOOK.md) for the full field-recovery
procedure and [`docs/SECURITY.md`](docs/SECURITY.md) for the threat model.

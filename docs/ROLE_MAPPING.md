# How this project maps to each target role

Use this file directly in interviews / on your portfolio page — it's
written to be lifted almost verbatim into bullet points.

## 1. Software Engineer
- Designed a modular Go service (`internal/dhcp`, `internal/tftp`,
  `internal/dns`, `internal/pxe`) with clean interfaces so each network
  protocol server can be tested and swapped independently.
- Wrote table-driven unit tests (`tests/crypto_test.go`) and structured
  the codebase for static linking / reproducible builds via `Makefile`.

## 2. Software Developer
- Implemented three low-level network protocols (DHCP, TFTP, DNS) from
  RFC spec using raw UDP sockets rather than a framework, including
  PXE-specific DHCP options (option 66/67, vendor class identifier).
- Built a CLI (`controller keygen|seal|open|serve|tui`) with subcommands,
  flags, and structured error handling.

## 3. Data Analyst
- `scripts/log_analyzer.py` ingests recovery-session logs (JSON lines),
  builds a pandas DataFrame, and reports MTTR (mean time to recovery),
  failure-mode breakdowns, and per-host success rates, exporting a
  CSV + summary table.
- Backup validation reports (`scripts/validate_backup.py`) produce
  structured pass/fail records suitable for trend analysis over many
  recovery drills.

## 4. IT Support
- Core use case *is* IT support: get a downed machine back to a known
  good state over a bare LAN cable with no internet, no domain
  controller, and no cloud dependency.
- `docs/RUNBOOK.md` is a literal field runbook a level-1 technician
  could follow during an incident, including a PXE-boot troubleshooting
  decision tree.

## 5. Cyber Security
- Recovery payloads are sealed with AES-256-GCM (authenticated
  encryption — confidentiality *and* integrity) and signed with
  Ed25519, so a compromised network segment cannot substitute a
  malicious backup or boot image without detection.
- Destructive operations require a hardware YubiKey touch, implementing
  a "physical possession" factor on top of any software credential —
  see `internal/yubikey` and `docs/SECURITY.md` for the full threat
  model (including what this design does *not* protect against).

## 6. Full Stack Engineer
- Backend: Go services for networking + crypto; Python for offline
  tooling and analytics.
- Frontend: a keyboard-driven TUI (`internal/tui`, Bubble Tea) as the
  primary interface, plus a React dashboard (`webui/`) as an optional
  browser-based view — same JSON API (`internal/api`) backing both.

## 7. UI/UX Design & Research
- Two UI surfaces designed for two very different contexts of use:
  a **zero-dependency terminal UI** for emergency/no-browser scenarios,
  and a **richer visual dashboard** for calmer post-incident review.
- `docs/UX_NOTES.md` documents the research behind the design: incident
  responders are stressed, working over SSH/serial with high latency,
  and need status at a glance — informing high-contrast color coding,
  single-key actions, and a strict "no destructive action without
  confirmation + hardware key" interaction pattern.

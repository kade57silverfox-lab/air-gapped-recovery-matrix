# Field Runbook: Emergency Network Recovery

This is a level-1-technician-readable procedure for using the Recovery
Matrix on-site. Follow it top to bottom during an actual incident;
skip to the troubleshooting tree if something doesn't match.

## Before you leave the office (pre-trip checklist)

- [ ] `make build` on a machine WITH internet access — confirms the
      static binary builds cleanly before you're offline.
- [ ] `pip download -r scripts/requirements.txt -d vendor/` — pre-fetch
      Python wheels so `pip install` works offline in the field.
- [ ] Confirm the site's signed recovery image bundle is present under
      `assets/pxe-images/` and has a matching `.vault` signature file.
- [ ] Confirm your YubiKey is enrolled for this site
      (`controller keygen` was already run for this site and the
      public key matches what's on the YubiKey — see `docs/SECURITY.md`).
- [ ] Charge the recovery laptop. Obviously. But it happens.

## On site

### 1. Physical connection
Connect the recovery laptop directly to the affected LAN segment via
ethernet. Do **not** connect it to any other network at the same time
— disable Wi-Fi. The controller assumes it is the only DHCP/DNS
authority on this segment; a second DHCP server (rogue or legitimate)
will cause PXE clients to get inconsistent leases.

### 2. Start the controller
```bash
sudo ./bin/controller serve --config ./configs/<site>.yaml
```
Watch the log output for:
```
dhcp: listening on 0.0.0.0:67, pool ...
tftp: serving ./tftproot on 0.0.0.0:69 (read-only)
dns: authoritative server for N records on 0.0.0.0:53
api: local dashboard API on http://127.0.0.1:8080
```
If any of these lines is missing, see Troubleshooting below.

### 3. Open the dashboard
```bash
./bin/controller tui
```
This is the primary interface. It works over SSH into the recovery
laptop if you're not physically at the keyboard.

### 4. PXE boot the target host
Power on (or reboot) the affected machine with its NIC set to PXE
boot first in firmware boot order. Watch the TUI's "DHCP LEASES / PXE
CLIENTS" panel — a new row should appear within a few seconds.

### 5. Select a recovery action
Use ↑/↓ to select the host, then the action key (e.g. `r` to re-image).
**You will be prompted to confirm and touch your YubiKey.** This is
not optional and cannot be bypassed — if the YubiKey isn't present,
the action will not proceed.

### 6. Verify and log the outcome
On completion, confirm the host boots into a known-good state. Append
a line to the session log (`drill-<date>.jsonl` or `incident-<date>.jsonl`)
so it can be analyzed later with `scripts/log_analyzer.py`.

## Troubleshooting decision tree

**"controller serve" exits immediately with a bind error**
→ You're not running as root / without `CAP_NET_BIND_SERVICE`. Ports
  67, 69, and 53 are privileged. Re-run with `sudo`.

**Target host doesn't appear in DHCP leases at all**
→ Check the physical link (link light on both NICs).
→ Confirm Wi-Fi is disabled on the recovery laptop — a second network
  path can route DHCP broadcasts away from this segment.
→ Confirm the target's firmware actually has PXE boot enabled and
  ordered before local disk.

**Target gets an IP but boot fails / times out at TFTP**
→ Check `internal/tftp` logs for "file not found" — the bootfile name
  in `configs/<site>.yaml` (`pxe.bootfile_name`) must exactly match a
  file that exists under `tftp.root`.
→ Check for "SECURITY: rejected suspicious path" — this means
  something sent a malformed/traversal filename; investigate the
  source before proceeding.

**PXE menu is missing an expected recovery option**
→ Check the generated `tftproot/pxelinux.cfg/default` file for a
  `# SKIPPED (unverified/unsigned)` comment next to that entry's
  label. This means its signature didn't verify — re-seal the image
  bundle with the correct site key before retrying (see
  `docs/SECURITY.md`, "What verified means").

**"seal"/"open" command reports SIGNATURE INVALID or authentication failure**
→ Do not proceed with that vault. This is the system working as
  designed — it means the file was corrupted or tampered with.
  Re-obtain the backup from a trusted source.

**YubiKey touch prompt never appears / times out**
→ Confirm the device is physically seated and its LED is lit.
→ Confirm you built with `-tags hw` (the default build uses a
  software mock and will never prompt for a real touch — see
  `internal/yubikey/mock.go`).

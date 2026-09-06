#!/usr/bin/env python3
"""
validate_backup.py — offline verification of sealed recovery backups.

This is the Python-side counterpart to internal/crypto (Go). It exists
because field technicians often need to *spot-check* a backup vault on
a laptop that only has Python available (e.g. a minimal recovery image
without a Go toolchain), and because having two independent
implementations of the same wire format is a good sanity check against
implementation bugs in either language.

Wire format (must match internal/crypto/vault.go exactly):

    MAGIC(4)="ARM1" | VERSION(1) | NONCE(12) | CIPHERTEXT_LEN(4,BE) |
    CIPHERTEXT(N) | SIG_LEN(2,BE) | SIGNATURE(S)

The Ed25519 signature covers everything up to (but not including)
itself: MAGIC..CIPHERTEXT.

Usage:
    python3 validate_backup.py --vault site-a.tar.vault --key site.key
    python3 validate_backup.py --vault-dir ./backups --key site.key --report report.csv
"""
from __future__ import annotations

import argparse
import base64
import csv
import json
import struct
import sys
from dataclasses import dataclass, asdict
from pathlib import Path
from typing import Optional

from cryptography.hazmat.primitives.ciphers.aead import AESGCM
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
from cryptography.exceptions import InvalidSignature
import hashlib

MAGIC = b"ARM1"
VERSION = 1
NONCE_LEN = 12


@dataclass
class ValidationResult:
    path: str
    valid: bool
    reason: str
    plaintext_bytes: Optional[int] = None


class VaultFormatError(ValueError):
    pass


def load_site_key(key_path: Path) -> dict:
    """Load the JSON key file produced by `controller keygen`."""
    with open(key_path) as f:
        data = json.load(f)
    required = {"aes_key_b64", "sign_pub_b64"}
    if not required.issubset(data):
        raise VaultFormatError(f"key file missing fields: {required - set(data)}")
    return data


def parse_vault(raw: bytes) -> dict:
    if len(raw) < 4 + 1 + NONCE_LEN + 4:
        raise VaultFormatError("vault too short to contain a valid header")
    if raw[0:4] != MAGIC:
        raise VaultFormatError(f"bad magic: expected {MAGIC!r}, got {raw[0:4]!r}")
    version = raw[4]
    if version != VERSION:
        raise VaultFormatError(f"unsupported version {version}")

    nonce = raw[5 : 5 + NONCE_LEN]
    ct_len_off = 5 + NONCE_LEN
    (ct_len,) = struct.unpack(">I", raw[ct_len_off : ct_len_off + 4])
    ct_start = ct_len_off + 4
    ct_end = ct_start + ct_len
    if ct_end > len(raw):
        raise VaultFormatError("ciphertext length overruns buffer")
    ciphertext = raw[ct_start:ct_end]

    sig_len_off = ct_end
    if sig_len_off + 2 > len(raw):
        raise VaultFormatError("missing signature length field")
    (sig_len,) = struct.unpack(">H", raw[sig_len_off : sig_len_off + 2])
    sig_start = sig_len_off + 2
    sig_end = sig_start + sig_len
    if sig_end > len(raw):
        raise VaultFormatError("signature overruns buffer")
    signature = raw[sig_start:sig_end]

    signed_portion = raw[:sig_len_off]

    return {
        "nonce": nonce,
        "ciphertext": ciphertext,
        "signature": signature,
        "signed_portion": signed_portion,
    }


def validate(vault_path: Path, key: dict, aad: bytes = b"") -> ValidationResult:
    try:
        raw = vault_path.read_bytes()
        parsed = parse_vault(raw)
    except (VaultFormatError, OSError) as e:
        return ValidationResult(str(vault_path), False, f"malformed vault: {e}")

    # 1. Verify Ed25519 signature over the digest of the signed portion
    #    (Go side signs SHA-256(signed_portion), so we must match that).
    pub_bytes = base64.b64decode(key["sign_pub_b64"])
    pub_key = Ed25519PublicKey.from_public_bytes(pub_bytes)
    digest = hashlib.sha256(parsed["signed_portion"]).digest()
    try:
        pub_key.verify(parsed["signature"], digest)
    except InvalidSignature:
        return ValidationResult(str(vault_path), False, "SIGNATURE INVALID — possible tampering or wrong key")

    # 2. Decrypt + authenticate with AES-256-GCM
    aes_key = base64.b64decode(key["aes_key_b64"])
    aesgcm = AESGCM(aes_key)
    try:
        plaintext = aesgcm.decrypt(parsed["nonce"], parsed["ciphertext"], aad or None)
    except Exception as e:  # cryptography raises InvalidTag on auth failure
        return ValidationResult(str(vault_path), False, f"AEAD authentication failed: {e}")

    return ValidationResult(str(vault_path), True, "ok", plaintext_bytes=len(plaintext))


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--vault", type=Path, help="single vault file to validate")
    ap.add_argument("--vault-dir", type=Path, help="directory of *.vault files to validate")
    ap.add_argument("--key", type=Path, required=True, help="site key JSON file")
    ap.add_argument("--report", type=Path, help="write a CSV report of results here")
    args = ap.parse_args()

    if not args.vault and not args.vault_dir:
        ap.error("provide --vault or --vault-dir")

    key = load_site_key(args.key)

    targets = []
    if args.vault:
        targets.append(args.vault)
    if args.vault_dir:
        targets.extend(sorted(args.vault_dir.glob("*.vault")))

    if not targets:
        print("no vault files found", file=sys.stderr)
        return 1

    results = [validate(t, key) for t in targets]

    ok = sum(1 for r in results if r.valid)
    print(f"\n{'FILE':<40} {'STATUS':<8} REASON")
    print("-" * 80)
    for r in results:
        status = "PASS" if r.valid else "FAIL"
        print(f"{Path(r.path).name:<40} {status:<8} {r.reason}")
    print("-" * 80)
    print(f"{ok}/{len(results)} vault(s) verified successfully\n")

    if args.report:
        with open(args.report, "w", newline="") as f:
            writer = csv.DictWriter(f, fieldnames=["path", "valid", "reason", "plaintext_bytes"])
            writer.writeheader()
            for r in results:
                writer.writerow(asdict(r))
        print(f"wrote report: {args.report}")

    return 0 if ok == len(results) else 2


if __name__ == "__main__":
    raise SystemExit(main())

#!/usr/bin/env python3
"""
parse_offline_config.py — normalize hand-edited, offline network configs
into the YAML schema the Go controller expects (configs/controller.yaml).

Field technicians often arrive on-site with scrawled notes, a CSV export
from a spreadsheet, or a legacy INI file rather than clean YAML. This
tool accepts several loose input formats and produces a validated,
canonical controller.yaml — catching typos (bad IPs, overlapping DHCP
ranges, missing bootfile name) before the controller ever starts,
rather than failing halfway through an incident.

Supported inputs: .ini, .csv (host inventory), .yaml/.yml (pass-through
+ validation only).

Usage:
    python3 parse_offline_config.py --in site-notes.ini --out controller.yaml
    python3 parse_offline_config.py --in hosts.csv --dns-zone-out dns_zone.yaml
"""
from __future__ import annotations

import argparse
import configparser
import csv
import ipaddress
import sys
from pathlib import Path

import yaml


class ConfigValidationError(ValueError):
    pass


def parse_ini(path: Path) -> dict:
    cp = configparser.ConfigParser()
    cp.read(path)

    if "controller" not in cp:
        raise ConfigValidationError("INI file missing [controller] section")
    c = cp["controller"]

    cfg = {
        "interface": c.get("interface", "eth0"),
        "server_ip": c.get("server_ip"),
        "dhcp": {
            "range_start": c.get("dhcp_range_start"),
            "range_end": c.get("dhcp_range_end"),
            "subnet_mask": c.get("subnet_mask", "255.255.255.0"),
            "lease_minutes": c.getint("lease_minutes", fallback=30),
        },
        "tftp": {
            "root": c.get("tftp_root", "./tftproot"),
            "port": c.getint("tftp_port", fallback=69),
        },
        "pxe": {
            "title": c.get("pxe_title", "Recovery Matrix"),
            "timeout_secs": c.getint("pxe_timeout_secs", fallback=10),
            "default_entry": 0,
            "bootfile_name": c.get("bootfile_name", "pxelinux.0"),
        },
        "dns_zone": {},
    }

    if "dns" in cp:
        cfg["dns_zone"] = dict(cp["dns"])

    return cfg


def parse_hosts_csv(path: Path) -> dict:
    """Turns a `hostname,ip` inventory CSV into a DNS zone fragment."""
    zone = {}
    with open(path, newline="") as f:
        reader = csv.DictReader(f)
        for row in reader:
            hostname = (row.get("hostname") or row.get("name") or "").strip()
            ip = (row.get("ip") or row.get("address") or "").strip()
            if not hostname or not ip:
                continue
            try:
                ipaddress.IPv4Address(ip)
            except ipaddress.AddressValueError:
                print(f"warning: skipping invalid IP {ip!r} for host {hostname!r}", file=sys.stderr)
                continue
            zone[hostname] = ip
    return {"dns_zone": zone}


def validate_controller_config(cfg: dict) -> list[str]:
    """Returns a list of human-readable problems; empty list == valid."""
    errors = []

    def require_ip(path: str, value):
        try:
            ipaddress.IPv4Address(value)
        except (ipaddress.AddressValueError, TypeError, ValueError):
            errors.append(f"{path}: {value!r} is not a valid IPv4 address")

    if not cfg.get("server_ip"):
        errors.append("server_ip is required")
    else:
        require_ip("server_ip", cfg["server_ip"])

    dhcp = cfg.get("dhcp", {})
    for field in ("range_start", "range_end", "subnet_mask"):
        if not dhcp.get(field):
            errors.append(f"dhcp.{field} is required")
        else:
            require_ip(f"dhcp.{field}", dhcp[field])

    if dhcp.get("range_start") and dhcp.get("range_end"):
        try:
            start = ipaddress.IPv4Address(dhcp["range_start"])
            end = ipaddress.IPv4Address(dhcp["range_end"])
            if int(end) < int(start):
                errors.append("dhcp.range_end must be >= dhcp.range_start")
            pool_size = int(end) - int(start) + 1
            if pool_size > 4096:
                errors.append(f"dhcp pool of {pool_size} addresses looks unintentionally large for a recovery LAN")
        except ipaddress.AddressValueError:
            pass  # already reported above

    pxe = cfg.get("pxe", {})
    if not pxe.get("bootfile_name"):
        errors.append("pxe.bootfile_name is required (PXE ROMs need this to find the boot loader)")

    if not cfg.get("tftp", {}).get("root"):
        errors.append("tftp.root is required")

    return errors


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--in", dest="input", type=Path, required=True)
    ap.add_argument("--out", type=Path, help="write normalized controller.yaml here")
    ap.add_argument("--dns-zone-out", type=Path, help="write just the DNS zone fragment here")
    args = ap.parse_args()

    suffix = args.input.suffix.lower()
    if suffix == ".ini":
        cfg = parse_ini(args.input)
    elif suffix == ".csv":
        cfg = parse_hosts_csv(args.input)
    elif suffix in (".yaml", ".yml"):
        with open(args.input) as f:
            cfg = yaml.safe_load(f)
    else:
        print(f"error: unsupported input type {suffix}", file=sys.stderr)
        return 1

    if "dhcp" in cfg:  # only full controller configs get full validation
        errors = validate_controller_config(cfg)
        if errors:
            print("VALIDATION FAILED:", file=sys.stderr)
            for e in errors:
                print(f"  - {e}", file=sys.stderr)
            return 2
        print("validation OK")

    if args.out:
        with open(args.out, "w") as f:
            yaml.safe_dump(cfg, f, sort_keys=False)
        print(f"wrote {args.out}")

    if args.dns_zone_out and "dns_zone" in cfg:
        with open(args.dns_zone_out, "w") as f:
            yaml.safe_dump({"dns_zone": cfg["dns_zone"]}, f, sort_keys=False)
        print(f"wrote {args.dns_zone_out}")

    if not args.out and not args.dns_zone_out:
        print(yaml.safe_dump(cfg, sort_keys=False))

    return 0


if __name__ == "__main__":
    raise SystemExit(main())

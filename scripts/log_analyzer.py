#!/usr/bin/env python3
"""
log_analyzer.py — data-analyst layer of the Recovery Matrix.

Every recovery session emits structured JSON-lines events (one per
line) to a session log, e.g.:

    {"ts":"2026-08-20T14:03:11Z","event":"pxe_boot","host":"wh-a-07","result":"ok"}
    {"ts":"2026-08-20T14:04:52Z","event":"restore","host":"wh-a-07","result":"ok","duration_s":101}
    {"ts":"2026-08-20T14:05:10Z","event":"restore","host":"wh-a-11","result":"fail","reason":"vault signature invalid"}

This script aggregates one or many such logs (e.g. from repeated
quarterly recovery drills) into:
  - per-host success rate
  - mean/median time-to-recovery (MTTR)
  - a breakdown of failure reasons (useful for spotting a bad batch of
    backups, a flaky NIC, or a training gap)
  - a trend chart (recovery success rate over successive drills) as CSV
    ready to hand to a spreadsheet or BI tool

Usage:
    python3 log_analyzer.py --logs drill-2026-Q1.jsonl drill-2026-Q2.jsonl \
        --summary-out summary.csv --trend-out trend.csv
"""
from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

import pandas as pd


def load_events(paths: list[Path]) -> pd.DataFrame:
    rows = []
    for p in paths:
        drill_label = p.stem
        with open(p) as f:
            for lineno, line in enumerate(f, start=1):
                line = line.strip()
                if not line:
                    continue
                try:
                    rec = json.loads(line)
                except json.JSONDecodeError as e:
                    print(f"warning: {p}:{lineno}: skipping malformed line ({e})", file=sys.stderr)
                    continue
                rec["drill"] = drill_label
                rows.append(rec)
    if not rows:
        raise SystemExit("no events loaded — check your --logs paths")
    df = pd.DataFrame(rows)
    df["ts"] = pd.to_datetime(df["ts"], errors="coerce", utc=True)
    return df


def per_host_summary(df: pd.DataFrame) -> pd.DataFrame:
    restores = df[df["event"] == "restore"].copy()
    if restores.empty:
        return pd.DataFrame(columns=["host", "attempts", "successes", "success_rate", "mean_duration_s"])

    grouped = restores.groupby("host").agg(
        attempts=("result", "count"),
        successes=("result", lambda s: (s == "ok").sum()),
        mean_duration_s=("duration_s", "mean"),
    )
    grouped["success_rate"] = (grouped["successes"] / grouped["attempts"]).round(3)
    return grouped.reset_index().sort_values("success_rate")


def failure_breakdown(df: pd.DataFrame) -> pd.DataFrame:
    fails = df[(df["event"] == "restore") & (df["result"] == "fail")]
    if fails.empty or "reason" not in fails.columns:
        return pd.DataFrame(columns=["reason", "count"])
    return (
        fails.groupby("reason")
        .size()
        .reset_index(name="count")
        .sort_values("count", ascending=False)
    )


def trend_by_drill(df: pd.DataFrame) -> pd.DataFrame:
    restores = df[df["event"] == "restore"].copy()
    if restores.empty:
        return pd.DataFrame(columns=["drill", "attempts", "success_rate", "mttr_s"])
    grouped = restores.groupby("drill").agg(
        attempts=("result", "count"),
        successes=("result", lambda s: (s == "ok").sum()),
        mttr_s=("duration_s", "mean"),
    )
    grouped["success_rate"] = (grouped["successes"] / grouped["attempts"]).round(3)
    return grouped.reset_index()


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--logs", nargs="+", type=Path, required=True, help="one or more .jsonl session logs")
    ap.add_argument("--summary-out", type=Path, help="per-host summary CSV")
    ap.add_argument("--failures-out", type=Path, help="failure-reason breakdown CSV")
    ap.add_argument("--trend-out", type=Path, help="per-drill trend CSV")
    args = ap.parse_args()

    df = load_events(args.logs)

    summary = per_host_summary(df)
    failures = failure_breakdown(df)
    trend = trend_by_drill(df)

    print("=== Per-host recovery summary ===")
    print(summary.to_string(index=False) if not summary.empty else "(no restore events found)")
    print("\n=== Failure reason breakdown ===")
    print(failures.to_string(index=False) if not failures.empty else "(no failures recorded)")
    print("\n=== Trend across drills ===")
    print(trend.to_string(index=False) if not trend.empty else "(no drills to compare)")

    if args.summary_out:
        summary.to_csv(args.summary_out, index=False)
        print(f"\nwrote {args.summary_out}")
    if args.failures_out:
        failures.to_csv(args.failures_out, index=False)
        print(f"wrote {args.failures_out}")
    if args.trend_out:
        trend.to_csv(args.trend_out, index=False)
        print(f"wrote {args.trend_out}")

    return 0


if __name__ == "__main__":
    raise SystemExit(main())

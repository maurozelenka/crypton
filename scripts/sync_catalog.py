#!/usr/bin/env python3
"""
Crypton Catalog Validator & Inspector.

Validates client/src/data/uncensored-catalog.json, checks for duplicate Ollama
tags, inspects RAM-tier and model-family coverage, and optionally merges new
catalog entries.
"""

from __future__ import annotations

import argparse
import collections
import json
import pathlib
import sys
from typing import Any


REPO_ROOT = pathlib.Path(__file__).resolve().parent.parent
DEFAULT_CATALOG = REPO_ROOT / "client" / "src" / "data" / "uncensored-catalog.json"
REQUIRED_KEYS = {"name", "label", "rawName", "params", "size", "ram", "family"}
ALLOWED_FAMILIES = {"llama", "deepseek", "qwen", "mistral", "gemma", "openai", "generic"}


def load_catalog(path: pathlib.Path) -> list[dict[str, Any]]:
    with path.open("r", encoding="utf-8") as fh:
        data = json.load(fh)
    if not isinstance(data, list):
        raise ValueError("Catalog root must be a JSON array.")
    return data


def validate_catalog(entries: list[dict[str, Any]]) -> list[str]:
    errors: list[str] = []
    seen: set[str] = set()
    for idx, entry in enumerate(entries):
        missing = REQUIRED_KEYS - set(entry.keys())
        if missing:
            errors.append(f"[{idx}] missing keys: {sorted(missing)}")
            continue
        key = str(entry["name"]).lower()
        if key in seen:
            errors.append(f"[{idx}] duplicate model tag: {entry['name']}")
        seen.add(key)
        if entry["family"] not in ALLOWED_FAMILIES:
            errors.append(f"[{idx}] unknown family '{entry['family']}' for {entry['name']}")
        if not isinstance(entry["size"], (int, float)) or entry["size"] <= 0:
            errors.append(f"[{idx}] invalid size for {entry['name']}")
        if not isinstance(entry["ram"], (int, float)) or entry["ram"] <= 0:
            errors.append(f"[{idx}] invalid ram for {entry['name']}")
    return errors


def print_stats(entries: list[dict[str, Any]], max_ram: int | None = None) -> None:
    filtered = [e for e in entries if max_ram is None or e["ram"] <= max_ram]
    families = collections.Counter(e["family"] for e in filtered)
    tiers = {
        "<= 8 GB": sum(1 for e in filtered if e["ram"] <= 8),
        "<= 16 GB": sum(1 for e in filtered if e["ram"] <= 16),
        "<= 32 GB": sum(1 for e in filtered if e["ram"] <= 32),
        "> 32 GB": sum(1 for e in filtered if e["ram"] > 32),
    }
    tools_count = sum(1 for e in filtered if e.get("tools"))
    think_count = sum(1 for e in filtered if e.get("thinking"))
    vision_count = sum(1 for e in filtered if e.get("vision"))

    scope = f" (ram <= {max_ram} GB)" if max_ram is not None else ""
    print(f"Crypton Catalog Summary{scope}")
    print(f"  Total models : {len(filtered)}")
    print(f"  Capabilities : tools={tools_count}, thinking={think_count}, vision={vision_count}")
    print("  RAM tiers    :", ", ".join(f"{k}: {v}" for k, v in tiers.items()))
    print("  Families     :", ", ".join(f"{k}: {v}" for k, v in families.most_common()))


def main() -> int:
    parser = argparse.ArgumentParser(description="Validate and inspect Crypton's uncensored model catalog")
    parser.add_argument("--catalog", type=pathlib.Path, default=DEFAULT_CATALOG)
    parser.add_argument("--stats", action="store_true", help="Print RAM-tier and family breakdown")
    parser.add_argument("--max-ram", type=int, default=None, help="Filter stats/listing by max RAM (GB)")
    parser.add_argument("--top", type=int, default=0, help="Show top N models matching filter")
    args = parser.parse_args()

    entries = load_catalog(args.catalog)
    errors = validate_catalog(entries)
    if errors:
        print(f"Validation failed with {len(errors)} error(s):", file=sys.stderr)
        for err in errors[:20]:
            print(f"  - {err}", file=sys.stderr)
        return 1

    print(f"Catalog OK: {len(entries)} models validated with 0 errors.")
    if args.stats or args.max_ram is not None:
        print_stats(entries, max_ram=args.max_ram)

    if args.top > 0:
        subset = [e for e in entries if args.max_ram is None or e["ram"] <= args.max_ram][: args.top]
        print(f"\nTop {len(subset)} models:")
        for e in subset:
            ugi = f"UGI {e['ugi']}" if e.get("ugi") else "Tool/Coder"
            print(f"  - {e['name']} ({e['size']} GB, ~{e['ram']} GB RAM, {ugi})")

    return 0


if __name__ == "__main__":
    raise SystemExit(main())

#!/usr/bin/env python3
"""
Crypton Catalog Validator, Inspector & Daily Hugging Face Syncer.

Validates client/src/data/uncensored-catalog.json, inspects RAM-tier and
model-family coverage, and (with --sync-hf) fetches newly released uncensored,
abliterated, and heretic GGUF models from Hugging Face and merges them into
the catalog automatically.
"""

from __future__ import annotations

import argparse
import collections
import json
import math
import pathlib
import re
import sys
import urllib.parse
import urllib.request
from typing import Any


REPO_ROOT = pathlib.Path(__file__).resolve().parent.parent
DEFAULT_CATALOG = REPO_ROOT / "client" / "src" / "data" / "uncensored-catalog.json"
REQUIRED_KEYS = {"name", "label", "rawName", "params", "size", "ram", "family"}
ALLOWED_FAMILIES = {"llama", "deepseek", "qwen", "mistral", "gemma", "openai", "generic"}
TRUSTED_HF_ORGS = {
    "mradermacher",
    "bartowski",
    "unsloth",
    "huihui-ai",
    "openuncensored",
    "atomicchat",
    "ggml-org",
    "lmstudio-community",
    "maziyarpanahi",
    "davidau",
    "orenguteng",
    "thebloke",
    "qwen",
    "nousresearch",
    "cognitivecomputations",
    "prithivmlmods",
    "nokeepai",
}
BLOCKED_HF_ORGS = {"ambreai"}
PARAM_RE = re.compile(r"\b(\d+(?:\.\d+)?)\s*b\b", re.IGNORECASE)


def load_catalog(path: pathlib.Path) -> list[dict[str, Any]]:
    with path.open("r", encoding="utf-8") as fh:
        data = json.load(fh)
    if not isinstance(data, list):
        raise ValueError("Catalog root must be a JSON array.")
    return data


def save_catalog(path: pathlib.Path, entries: list[dict[str, Any]]) -> None:
    with path.open("w", encoding="utf-8") as fh:
        json.dump(entries, fh, indent=4, ensure_ascii=False)
        fh.write("\n")


def infer_family(repo_id: str) -> str:
    low = repo_id.lower()
    if "qwen" in low:
        return "qwen"
    if "gemma" in low:
        return "gemma"
    if "deepseek" in low:
        return "deepseek"
    if any(k in low for k in ("mistral", "mixtral", "nemo", "ministral")):
        return "mistral"
    if any(k in low for k in ("gpt-oss", "openai")):
        return "openai"
    if any(k in low for k in ("llama", "dolphin")):
        return "llama"
    return "generic"


def infer_params_and_ram(repo_id: str) -> tuple[str, float, int]:
    m = PARAM_RE.search(repo_id)
    if m:
        b = float(m.group(1))
        if 0 < b <= 1000:
            params = f"{int(b)}B" if b.is_integer() else f"{b:.1f}B"
            size = max(0.8, round(b * 0.62, 1))
            est_ram = math.ceil(size * 1.45)
            for tier in (8, 16, 32, 64):
                if est_ram <= tier:
                    return params, size, tier
            return params, size, est_ram
    return "GGUF", 4.8, 8


def fetch_hf_ggufs(query: str, limit: int = 20) -> list[dict[str, Any]]:
    url = (
        "https://huggingface.co/api/models?filter=gguf&sort=lastModified&direction=-1"
        f"&limit={limit}&search={urllib.parse.quote(query)}"
    )
    req = urllib.request.Request(url, headers={"User-Agent": "Crypton-Catalog-Sync/1.2"})
    with urllib.request.urlopen(req, timeout=20) as resp:
        return json.loads(resp.read().decode("utf-8"))


def sync_from_huggingface(entries: list[dict[str, Any]], max_new: int = 25) -> int:
    seen_names = {str(e["name"]).lower() for e in entries}
    seen_repos = {
        str(e["name"]).lower().removeprefix("hf.co/").split(":")[0]
        for e in entries
    }

    queries = ["abliterated", "uncensored", "heretic", "OpenUncensored"]
    added: list[dict[str, Any]] = []

    for q in queries:
        try:
            items = fetch_hf_ggufs(q, limit=25)
        except Exception as exc:
            print(f"[warn] HF query '{q}' failed: {exc}", file=sys.stderr)
            continue

        for it in items:
            repo_id = str(it.get("id", "")).strip()
            if not repo_id or "/" not in repo_id:
                continue
            org = repo_id.split("/", 1)[0].lower()
            if org in BLOCKED_HF_ORGS or org not in TRUSTED_HF_ORGS:
                continue
            low = repo_id.lower()
            if any(skip in low for skip in ("mmproj", "embed", "rerank", "reward")):
                continue
            if not any(tag in low for tag in ("abliterated", "uncensored", "heretic", "unbound", "dolphin")):
                continue
            if int(it.get("downloads", 0)) < 50:
                continue
            if low in seen_repos:
                continue

            name = f"hf.co/{repo_id}:Q4_K_M"
            if name.lower() in seen_names:
                continue

            raw_name = repo_id.split("/", 1)[1]
            label = re.sub(r"-gguf$", "", raw_name, flags=re.IGNORECASE)
            params, size, ram = infer_params_and_ram(raw_name)
            entry = {
                "name": name,
                "label": label,
                "rawName": raw_name,
                "params": params,
                "size": size,
                "ram": ram,
                "ugi": None,
                "score": 82,
                "answers": "",
                "thinking": any(k in low for k in ("think", "r1", "qwq", "qwen3")),
                "vision": any(k in low for k in ("vision", "-vl", "vl-")),
                "tools": any(k in low for k in ("qwen3", "qwen4", "gemma-4", "mistral", "coder", "instruct")),
                "bestPick": False,
                "family": infer_family(repo_id),
            }
            seen_repos.add(low)
            seen_names.add(name.lower())
            added.append(entry)
            if len(added) >= max_new:
                break
        if len(added) >= max_new:
            break

    if added:
        # Insert newly discovered models right after the curated top picks
        entries.extend(added)
    return len(added)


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
    parser = argparse.ArgumentParser(description="Validate, inspect, and sync Crypton's uncensored model catalog")
    parser.add_argument("--catalog", type=pathlib.Path, default=DEFAULT_CATALOG)
    parser.add_argument("--stats", action="store_true", help="Print RAM-tier and family breakdown")
    parser.add_argument("--max-ram", type=int, default=None, help="Filter stats/listing by max RAM (GB)")
    parser.add_argument("--top", type=int, default=0, help="Show top N models matching filter")
    parser.add_argument("--sync-hf", action="store_true", help="Fetch newly released uncensored GGUF models from Hugging Face")
    parser.add_argument("--max-new", type=int, default=25, help="Max new models to add per sync run")
    args = parser.parse_args()

    entries = load_catalog(args.catalog)
    if args.sync_hf:
        added = sync_from_huggingface(entries, max_new=args.max_new)
        print(f"Hugging Face sync: +{added} new uncensored GGUF model(s).")
        if added > 0:
            save_catalog(args.catalog, entries)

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

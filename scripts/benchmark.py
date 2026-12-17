#!/usr/bin/env python3
"""
Crypton CLI Inference Benchmarker.

Measures Time-To-First-Token (TTFT), total latency, token count, and throughput
(tok/s) against local Ollama instances or any OpenAI-compatible /v1 endpoint.
Zero external dependencies (Python 3.9+ stdlib only).
"""

from __future__ import annotations

import argparse
import json
import sys
import time
import urllib.error
import urllib.request
from dataclasses import asdict, dataclass
from typing import Iterable


DEFAULT_PROMPT = (
    "Explain the difference between TCP and UDP in 5 concise bullet points, "
    "then provide a minimal Python socket echo server."
)


@dataclass
class BenchmarkResult:
    model: str
    provider: str
    ttft_ms: float
    total_s: float
    tokens: int
    tok_per_s: float
    status: str
    error: str | None = None


def list_ollama_models(base_url: str) -> list[str]:
    url = f"{base_url.rstrip('/')}/api/tags"
    req = urllib.request.Request(url, method="GET")
    with urllib.request.urlopen(req, timeout=10) as resp:
        data = json.loads(resp.read().decode("utf-8"))
    return [m["name"] for m in data.get("models", []) if "name" in m]


def bench_ollama(
    base_url: str,
    model: str,
    prompt: str,
    num_ctx: int,
    timeout: int,
) -> BenchmarkResult:
    url = f"{base_url.rstrip('/')}/api/chat"
    payload = json.dumps(
        {
            "model": model,
            "stream": True,
            "options": {"num_ctx": num_ctx},
            "messages": [{"role": "user", "content": prompt}],
        }
    ).encode("utf-8")
    req = urllib.request.Request(
        url,
        data=payload,
        headers={"Content-Type": "application/json"},
        method="POST",
    )

    t0 = time.perf_counter()
    first_token_at: float | None = None
    eval_count = 0
    eval_duration_ns = 0
    chunks_seen = 0

    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            for raw_line in resp:
                line = raw_line.decode("utf-8", errors="ignore").strip()
                if not line:
                    continue
                obj = json.loads(line)
                msg = obj.get("message") or {}
                content = msg.get("content") or msg.get("thinking") or ""
                if content:
                    if first_token_at is None:
                        first_token_at = time.perf_counter()
                    chunks_seen += 1
                if obj.get("done"):
                    eval_count = int(obj.get("eval_count") or chunks_seen)
                    eval_duration_ns = int(obj.get("eval_duration") or 0)
                    break
    except (urllib.error.URLError, TimeoutError, json.JSONDecodeError) as exc:
        return BenchmarkResult(
            model=model,
            provider="ollama",
            ttft_ms=0.0,
            total_s=round(time.perf_counter() - t0, 2),
            tokens=0,
            tok_per_s=0.0,
            status="error",
            error=str(exc),
        )

    total_s = time.perf_counter() - t0
    ttft_ms = ((first_token_at - t0) * 1000.0) if first_token_at else (total_s * 1000.0)
    gen_s = (eval_duration_ns / 1e9) if eval_duration_ns > 0 else max(total_s - (ttft_ms / 1000.0), 1e-3)
    tok_per_s = eval_count / gen_s if eval_count > 0 else 0.0

    return BenchmarkResult(
        model=model,
        provider="ollama",
        ttft_ms=round(ttft_ms, 1),
        total_s=round(total_s, 2),
        tokens=eval_count,
        tok_per_s=round(tok_per_s, 2),
        status="ok",
    )


def bench_openai(
    base_url: str,
    api_key: str,
    model: str,
    prompt: str,
    timeout: int,
) -> BenchmarkResult:
    url = f"{base_url.rstrip('/')}/chat/completions"
    payload = json.dumps(
        {
            "model": model,
            "stream": True,
            "messages": [{"role": "user", "content": prompt}],
        }
    ).encode("utf-8")
    headers = {"Content-Type": "application/json"}
    if api_key:
        headers["Authorization"] = f"Bearer {api_key}"

    req = urllib.request.Request(url, data=payload, headers=headers, method="POST")
    t0 = time.perf_counter()
    first_token_at: float | None = None
    chunks = 0

    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            for raw_line in resp:
                line = raw_line.decode("utf-8", errors="ignore").strip()
                if not line.startswith("data:"):
                    continue
                data_str = line[5:].strip()
                if data_str == "[DONE]":
                    break
                obj = json.loads(data_str)
                choices = obj.get("choices") or []
                if choices:
                    delta = choices[0].get("delta") or {}
                    text = delta.get("content") or delta.get("reasoning_content") or ""
                    if text:
                        if first_token_at is None:
                            first_token_at = time.perf_counter()
                        chunks += 1
    except (urllib.error.URLError, TimeoutError, json.JSONDecodeError) as exc:
        return BenchmarkResult(
            model=model,
            provider="openai",
            ttft_ms=0.0,
            total_s=round(time.perf_counter() - t0, 2),
            tokens=0,
            tok_per_s=0.0,
            status="error",
            error=str(exc),
        )

    total_s = time.perf_counter() - t0
    ttft_ms = ((first_token_at - t0) * 1000.0) if first_token_at else (total_s * 1000.0)
    gen_s = max(total_s - (ttft_ms / 1000.0), 1e-3)
    tok_per_s = chunks / gen_s if chunks > 0 else 0.0

    return BenchmarkResult(
        model=model,
        provider="openai",
        ttft_ms=round(ttft_ms, 1),
        total_s=round(total_s, 2),
        tokens=chunks,
        tok_per_s=round(tok_per_s, 2),
        status="ok",
    )


def print_table(results: Iterable[BenchmarkResult]) -> None:
    rows = list(results)
    header = f"{'MODEL':<36} {'TTFT (ms)':>10} {'TOKENS':>8} {'TOK/S':>9} {'TOTAL (s)':>10} {'STATUS':>8}"
    print(header)
    print("-" * len(header))
    for r in rows:
        name = (r.model[:33] + "...") if len(r.model) > 36 else r.model
        print(
            f"{name:<36} {r.ttft_ms:>10.1f} {r.tokens:>8d} {r.tok_per_s:>9.2f} {r.total_s:>10.2f} {r.status:>8}"
        )
        if r.error:
            print(f"  error: {r.error}")


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Crypton local/BYOK LLM inference benchmarker")
    parser.add_argument("--provider", choices=("ollama", "openai"), default="ollama")
    parser.add_argument("--base-url", default="", help="Override base URL (default: http://127.0.0.1:11434 for Ollama)")
    parser.add_argument("--api-key", default="", help="Bearer token for OpenAI-compatible endpoints")
    parser.add_argument("--models", nargs="*", default=[], help="Model tags to benchmark (defaults to all installed Ollama models)")
    parser.add_argument("--prompt", default=DEFAULT_PROMPT, help="Prompt text")
    parser.add_argument("--num-ctx", type=int, default=8192, help="Ollama context window (num_ctx)")
    parser.add_argument("--timeout", type=int, default=180, help="HTTP timeout in seconds")
    parser.add_argument("--json", action="store_true", dest="as_json", help="Emit JSON output")
    return parser.parse_args()


def main() -> int:
    args = parse_args()
    base_url = args.base_url or ("http://127.0.0.1:11434" if args.provider == "ollama" else "http://127.0.0.1:1234/v1")
    models = list(args.models)

    if not models:
        if args.provider == "ollama":
            try:
                models = list_ollama_models(base_url)
            except Exception as exc:
                print(f"Failed to query Ollama at {base_url}: {exc}", file=sys.stderr)
                return 1
        else:
            print("Specify at least one model with --models when using --provider openai.", file=sys.stderr)
            return 1

    if not models:
        print("No models found to benchmark.", file=sys.stderr)
        return 1

    results: list[BenchmarkResult] = []
    for model in models:
        if args.provider == "ollama":
            res = bench_ollama(base_url, model, args.prompt, args.num_ctx, args.timeout)
        else:
            res = bench_openai(base_url, args.api_key, model, args.prompt, args.timeout)
        results.append(res)

    if args.as_json:
        print(json.dumps([asdict(r) for r in results], indent=2))
    else:
        print_table(results)

    return 0 if all(r.status == "ok" for r in results) else 1


if __name__ == "__main__":
    raise SystemExit(main())

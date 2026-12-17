<div align="center">
  <img src="client/public/logo.png" alt="Crypton Logo" width="84" />
  <h1>Crypton</h1>
  <p>
    <a href="https://github.com/maurozelenka/crypton/actions/workflows/ci.yml"><img src="https://github.com/maurozelenka/crypton/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://github.com/maurozelenka/crypton/releases/latest"><img src="https://img.shields.io/github/v/release/maurozelenka/crypton?color=dc2626" alt="Release" /></a>
  </p>
  <p><strong>Local-first LLM arena &amp; studio.</strong></p>
  <p>242 uncensored models · Agentic tool-calling · Live Web Search · Side-by-side Arena · Single-binary Desktop App</p>
  <br />
  <img src="assets/demo.gif" alt="Crypton Demo" width="100%" />
  <p><sub><a href="assets/demo.mp4">Watch full HD video (MP4)</a></sub></p>
</div>

---

## Overview

**Crypton** is a local-first inference workbench and multi-model evaluation arena bound strictly to `127.0.0.1:3005`. A zero-dependency native **Go** HTTP proxy (`cmd/crypton`, with a Node.js fallback in `server.js`) normalizes Ollama NDJSON streams and OpenAI-compatible Server-Sent Events (SSE) into a unified streaming pipeline, enabling parallel side-by-side inference, real-time `tok/s` and `TTFT` instrumentation, hardware-aware model management, and client-side state persistence with zero external telemetry.

## Key Features

- **242 Uncensored Models Built In:** Includes the UGI Leaderboard catalog, `huihui_ai` abliterated tool-calling builds, and community classics (`llama3-lexi`, `dolphin-llama3`, `dolphin-mistral`). Auto-detects your system RAM (`/api/hardware`), filters by RAM tier (`8 GB`, `16 GB`, `32 GB`, `All`), searches across all 242 models, displays UGI scores and `Best Pick` / `Tools` / `Think` / `Vision` badges, and supports one-click install (`/api/pull`) and uninstall (`DELETE /api/models`).
- **Built-in Agentic Tool Calling:** Enabled by default on tool-capable Ollama models. Runs an autonomous Go-powered multi-step loop (up to 5 steps) with built-in tools (`web_search`, `fetch_url`, exact `calculate`, `current_time`), live step-by-step trace cards, and silent fallback to standard chat for non-tool models.
- **Live Web Search & URL Reader:** Toggle `Web` to ground any model (including Arena comparisons) with real-time DuckDuckGo/Wikipedia results and direct `http(s)://` page extraction, zero API keys required.
- **Side-by-Side Arena Mode:** Toggle `Arena` in the prompt bar to stream the same prompt to two models in parallel (`Model A vs Model B`) and compare answers and speed side by side.
- **Live Inference Telemetry:** Real-time `tok/s`, time-to-first-token (`TTFT`), and token count under every response.
- **Multi-Backend (Local + BYOK):** Works out of the box with **Ollama** (`127.0.0.1:11434`), and switches in one click in *Settings* to **LM Studio** (`127.0.0.1:1234/v1`), **OpenRouter**, **Groq**, or any custom OpenAI-compatible `/v1` endpoint. API keys stay in your browser.
- **Context Window Control (`4K` to `32K`):** Override Ollama's default 4K context (`num_ctx`) directly from *Settings*.
- **Rich Output & Reasoning Traces:** Collapsible `Thinking` / `Thought` blocks, syntax-highlighted code blocks, read-only terminal cards, diff views, sandboxed HTML/SVG previews, and Mermaid diagrams.
- **Attachments & Voice Input:** Attach text, code, or image files from your browser, or dictate prompts using the Web Speech API.
- **Export & Backup:** Export any conversation to clean Markdown (`.md`) from the top bar, or export/import full local JSON backups from *Settings*.
- **Local-Only Security:** Bound strictly to `127.0.0.1:3005`. No remote shell, no arbitrary code execution, and no server-side file writes.

## Requirements

- [Go](https://go.dev/dl/) 1.22+ (native proxy) or [Node.js](https://nodejs.org/) v18+ (frontend build & JS fallback)
- [Ollama](https://ollama.com/download) running locally on port `11434` (or LM Studio / an OpenAI-compatible API key)

## Desktop App (Recommended)

Download **`crypton-windows-amd64.exe`** (~11 MB, single self-contained binary with embedded UI) from the [Releases](https://github.com/maurozelenka/crypton/releases/latest) page and double-click to launch Crypton in its own standalone desktop window. No Node.js, Go, or installation required.

## Build from Source

```bash
# 1. Clone the repository
git clone https://github.com/maurozelenka/crypton.git
cd crypton

# 2. Build the frontend bundle
cd client
npm install --legacy-peer-deps
npm run build
cd ..

# 3. Build the standalone desktop app (embeds client/dist into one binary)
# Windows (no console window):
go build -ldflags="-s -w -H=windowsgui" -o crypton.exe ./cmd/crypton
# Linux / macOS:
go build -ldflags="-s -w" -o crypton ./cmd/crypton
```

Open **http://127.0.0.1:3005** in your browser.

## CLI Tooling (Python 3.9+, stdlib only)

```bash
# Benchmark all installed Ollama models (TTFT, tokens, tok/s)
python scripts/benchmark.py

# Benchmark a specific model or OpenAI-compatible endpoint
python scripts/benchmark.py --models huihui_ai/qwen3.5-abliterated:9b --num-ctx 16384
python scripts/benchmark.py --provider openai --base-url http://127.0.0.1:1234/v1 --models local-model

# Validate catalog schema and inspect RAM-tier coverage
python scripts/sync_catalog.py --stats --max-ram 16 --top 10
```

## Architecture

| Layer | Details |
| :--- | :--- |
| **Native Proxy** | Go 1.22+ (`cmd/crypton`), zero external dependencies, NDJSON/SSE stream normalization, OS-native RAM telemetry |
| **JS Fallback** | Pure Node.js ESM (`server.js`), zero external npm dependencies |
| **Frontend** | React 19, TypeScript, Vite 6, Tailwind CSS v4, Phosphor Icons, `@lobehub/icons`, Mermaid |
| **CLI & Tooling** | Python 3 stdlib (`scripts/benchmark.py`, `scripts/sync_catalog.py`), Bash (`start.sh`), Batch (`start.bat`) |
| **Storage** | Browser `localStorage` only (conversations, pins, backend presets, API keys) |
| **Bind Address** | `127.0.0.1:3005` (loopback only) |

## License

MIT © [Mauro Zelenka](https://github.com/maurozelenka)

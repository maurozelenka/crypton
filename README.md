<div align="center">
  <img src="client/public/logo.png" alt="Crypton Logo" width="84" />
  <h1>Crypton</h1>
  <p>
    <a href="https://github.com/maurozelenka/crypton/actions/workflows/ci.yml"><img src="https://github.com/maurozelenka/crypton/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://github.com/maurozelenka/crypton/releases/latest"><img src="https://img.shields.io/github/v/release/maurozelenka/crypton?color=dc2626" alt="Release" /></a>
    <a href="SECURITY.md"><img src="https://img.shields.io/badge/Security-GGUF%20Scanner%20%2B%20127.0.0.1-10b981" alt="Security" /></a>
  </p>
  <p><strong>Standalone local-first LLM studio &amp; coding agent in a single 11 MB binary.</strong></p>
  <p>264 uncensored open-source models · Built-in llama.cpp (Vulkan/CPU) · Model Hub · Human-in-the-Loop Coding Agent · GGUF Security Scanner</p>
  <br />
  <img src="assets/demo.gif" alt="Crypton Demo" width="100%" />
  <p><sub><a href="assets/demo.mp4">Watch full HD video (MP4)</a></sub></p>
</div>

---

## Overview

**Crypton** is a self-contained, local-first AI desktop studio and coding agent packaged into a single native **Go** binary (~11 MB) with an embedded **React + TypeScript** frontend, bound strictly to `127.0.0.1:3005`.

It requires **zero Docker, zero Electron bloat, and zero external runtimes**. On first model install, Crypton automatically bootstraps the official `llama.cpp` (`llama-server` with Vulkan GPU / CPU support), downloads GGUF weights directly from Hugging Face, scans embedded `chat_template` metadata for supply-chain prompt/shell injections, and streams tokens in real time with Flash Attention, `q8_0` KV cache, and automatic GPU/RAM layer fitting (`-ngl auto`).

## Key Features

- **100% Standalone Local Inference (`Crypton Native`):** Managed `llama.cpp` (`llama-server` Vulkan/CPU) engine with automatic GPU/VRAM layer splitting (`-ngl auto`), Flash Attention (`-fa on`), `q8_0` KV cache, bounded reasoning budgets (`--reasoning-budget`), background VRAM warmup, and clean process teardown on exit.
- **264 Curated Uncensored Models + Live Hugging Face Hub:** Full-screen **Model Hub** with automatic GPU/VRAM and RAM detection (`GPU Fast`, `Fits PC`, `Needs X GB RAM`), filters (`For your PC`, `GPU Fast`, `Agent`, `Vision`, `All`, `New on Hugging Face`), sorting, direct Hugging Face links, one-click install/cancel/uninstall, and an automated daily GitHub Action catalog sync.
- **GGUF Supply-Chain Security Shield:** Before loading any local `.gguf`, Crypton scans `tokenizer.chat_template` for hidden shell-execution or remote-download payloads (`powershell`, `curl`, `wget`, `cmd.exe`, `Invoke-WebRequest`, etc.) and restricts live/synced Hugging Face discovery to vetted quantizers. See [SECURITY.md](SECURITY.md) for full details.
- **Human-in-the-Loop Coding Agent:** Open any local project folder or shallow-clone a public GitHub repository directly from the `+` menu, inspect files in a resizable **Split Code Viewer**, and let tool-capable models read/search files, search the web, or propose edits. Every `write_file` and `run_command` shows a colored line-by-line diff or exact command and requires an explicit Liquid Glass **Slide to Confirm** gesture (no auto-approve mode).
- **Multi-Backend Support (Local + Cloud BYOK):** Runs offline by default on **Crypton Native (`llama.cpp`)**, and switches in one click in *Settings* to **Ollama**, **LM Studio**, **OpenUncensored** (`api.openuncensored.com/v1`), **OpenRouter**, **Groq**, or any custom OpenAI-compatible `/v1` endpoint.
- **Side-by-Side Arena & Live Telemetry:** Toggle `Arena` to stream the same prompt to two models in parallel (`Model A vs Model B`) with real-time `tok/s`, time-to-first-token (`TTFT`), and token counts.
- **Multimodal Vision, Voice & Offline TTS:** Attach images, screenshots, or code files, dictate prompts via Web Speech API, and listen to responses offline with built-in speech synthesis.
- **Atomic Disk Persistence & Export:** Conversations, pins, workspaces, and settings persist atomically to local disk (`%APPDATA%\Crypton\state.json`), with one-click Markdown (`.md`) export and JSON backup/restore.

## Desktop App (Recommended)

Download **`crypton-windows-amd64.exe`** (or macOS / Linux builds) and verify its hash against **`SHA256SUMS.txt`** from the [Releases](https://github.com/maurozelenka/crypton/releases/latest) page. Double-click to launch Crypton in its own standalone desktop window. No Node.js, Go, Docker, or Ollama installation required.

## Build from Source

Requirements: [Go](https://go.dev/dl/) 1.23+ and [Node.js](https://nodejs.org/) v20+.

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

Open **http://127.0.0.1:3005** (or double-click `crypton.exe`).

## CLI Tooling (Python 3.9+, stdlib only)

```bash
# Benchmark installed models (TTFT, tokens, tok/s)
python scripts/benchmark.py

# Validate catalog schema and inspect RAM-tier coverage
python scripts/sync_catalog.py --stats --max-ram 16 --top 10

# Sync newly released uncensored GGUF models from vetted Hugging Face quantizers
python scripts/sync_catalog.py --sync-hf --stats
```

## Architecture

| Layer | Details |
| :--- | :--- |
| **Native Backend** | Go (`cmd/crypton`), zero external dependencies, managed `llama.cpp` lifecycle, GGUF header scanner, SSE streaming agent, OS-native RAM/GPU detection |
| **Frontend** | React 19, TypeScript, Vite 6, Tailwind CSS v4, Liquid Glass controls, Phosphor Icons, `@lobehub/icons`, Mermaid |
| **CLI & Automation** | Python 3 stdlib (`scripts/benchmark.py`, `scripts/sync_catalog.py`), daily GitHub Action (`sync-catalog.yml`), cross-platform release builds with `SHA256SUMS.txt` |
| **Storage** | Atomic local disk JSON (`%APPDATA%\Crypton\state.json`) + browser `localStorage` sync |
| **Security** | Strictly `127.0.0.1` loopback, no telemetry, GGUF `chat_template` scanner, Human-in-the-Loop `SlideToConfirm` gate ([SECURITY.md](SECURITY.md)) |

## License

MIT © [Mauro Zelenka](https://github.com/maurozelenka)

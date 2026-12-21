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

It requires **zero Docker, zero Electron bloat, and zero external runtimes**. On first model install, Crypton automatically bootstraps the official `llama.cpp` (`llama-server` with Vulkan GPU / CPU support), downloads GGUF weights directly from Hugging Face, scans embedded `chat_template` metadata for supply-chain prompt/shell injections, and streams tokens in real time with Flash Attention, `q8_0` KV cache, and adaptive GPU/RAM layer placement.

## Key Features

- **100% Standalone Local Inference (`Crypton Native`):** Managed `llama.cpp` (`llama-server` Vulkan/CPU) engine with adaptive layer placement, Flash Attention (`-fa on`), `q8_0` KV cache, bounded reasoning budgets (`--reasoning-budget`), background VRAM warmup, and clean process teardown on exit.
- **264 Curated Uncensored Models + Live Hugging Face Hub:** Full-screen **Model Hub** with automatic GPU/VRAM and RAM detection (`GPU Fast`, `Fits PC`, `Needs X GB RAM`), filters (`For your PC`, `GPU Fast`, `Agent`, `Vision`, `All`, `New on Hugging Face`), sorting, direct Hugging Face links, one-click install/cancel/uninstall, and an automated daily GitHub Action catalog sync.
- **GGUF Supply-Chain Security Shield:** Before loading any local `.gguf`, Crypton scans `tokenizer.chat_template` for hidden shell-execution or remote-download payloads (`powershell`, `curl`, `wget`, `cmd.exe`, `Invoke-WebRequest`, etc.) and restricts live/synced Hugging Face discovery to vetted quantizers. See [SECURITY.md](SECURITY.md) for full details.
- **Coding agent:** Inspect a project in Plan mode, review targeted edits in Agent mode, approve terminal commands and undo recent edits to existing files.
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
| **Native Backend** | Go (`cmd/crypton`), Windows process supervision through `x/sys`, managed `llama.cpp` lifecycle, GGUF header scanner, SSE streaming agent, OS-native RAM/GPU detection |
| **Frontend** | React 19, TypeScript, Vite 6, Tailwind CSS v4, Liquid Glass controls, Phosphor Icons, `@lobehub/icons`, Mermaid |
| **CLI & Automation** | Python 3 stdlib (`scripts/benchmark.py`, `scripts/sync_catalog.py`), daily GitHub Action (`sync-catalog.yml`), cross-platform release builds with `SHA256SUMS.txt` |
| **Storage** | Atomic local disk JSON (`%APPDATA%\Crypton\state.json`) and per-conversation IndexedDB records. Legacy `localStorage` history is removed only after a successful migration and remains the fallback when IndexedDB is unavailable. |
| **Security** | Strictly `127.0.0.1` loopback, no telemetry, GGUF `chat_template` scanner, Human-in-the-Loop `SlideToConfirm` gate ([SECURITY.md](SECURITY.md)) |

## Working on a project

Open a folder from the **+** menu. Choose a tool-capable native or Ollama model and turn off Arena to use project tools.

1. Choose **Plan** to inspect files, search for symbols and propose tests. The server blocks file changes and shell commands in this mode. Web tools can still access the network.
2. **Continue in Agent** prepares an editable follow-up. Send it when ready. The agent can read line ranges, replace a unique text span with `edit_file` or propose a whole file with `write_file`.
3. Check the folder and diff or command. Slide from the left handle to approve, or focus the slider and press Enter twice. Requests expire after five minutes. Commands run with your account permissions and can affect files outside the project. Check **Terminal output** for results.
4. In Agent mode, **Undo edit** can restore an existing file if its contents still match the approved result. The server retains up to 20 recent edits within 16 MiB of session memory. Restarting clears those copies. Newly created files and shell actions are excluded.

Project edits support regular UTF-8 files up to 4 MiB. If a preview exceeds 64 KiB or 1,000 lines, the agent must propose smaller changes.

### Project panel

Choose **Open project** in the top bar. The panel loads on demand and can be resized. Hide it to keep working in the chat without discarding the editor buffer.

| Tab | Workflow |
| --- | --- |
| Code | Find files or common declarations, jump to a line, edit and save with Ctrl+S. Ctrl+Space completes project symbols. AI suggestion uses the selected native or Ollama model at the cursor or on a selection. Accept a suggestion into the draft before saving. |
| Git | Open the repository root, review diffs, stage individual files, review the entire staged diff, then confirm a local commit. Create and switch local branches. Requires Git and a configured commit identity. |
| Terminal | Run a command from the project directory with live output and a stop button. Use the arrow keys for session history. Each command runs in a separate non-interactive shell with a five-minute timeout. |
| Memory | Save up to 1,500 characters of user-maintained notes per folder in this browser profile. These are sent with native and Ollama agent requests. Clear and save to forget the notes. |
| MCP | Connect a trusted Streamable HTTP endpoint using HTTPS or loopback HTTP. Choose up to 12 tools. Each proposed call shows the destination and arguments for approval. Supports JSON and SSE responses, text and structured results. Stdio, OAuth and persistent sessions are not supported. |
| Team | Select Developer, Reviewer or Tester. Each runs a separate read-only task on the selected local model, in sequence, before the main answer. Reports are visible in chat. Turn them off to reduce latency. |

The symbol index uses declaration patterns, with limits of 10,000 files, 20,000 symbols and 32 MiB scanned. Individual indexed source files must be at most 1 MiB. Use **Refresh** after external changes. Git output is capped at 512 KiB per command. Use the terminal for larger reviews.

### Project verification

Run `npm test` and `npm run build` in `client`, then `go test ./...` and `go vet ./...` at the repository root. Tests use disposable projects and a local MCP fixture. To opt into the real model smoke test, set `CRYPTON_TEST_RUNNING_NATIVE` to an already loaded model ID on port 11435 and run `go test ./cmd/crypton -run TestRunningNativeSpecialist -count=1`.

## Settings and native inference

Press **Ctrl + ,** to open Settings. Search by setting name or choose Inference, Generation, Appearance, Instructions, Data & backups, or About & shortcuts. The selected accent, text size, wallpaper and response preferences persist locally. Changing an API endpoint clears the previous key to avoid sending credentials to another provider.

**Automatic** is available for native chat and project edits. It chooses the largest installed GGUF within the estimated memory budget, falling back to the smallest installed model when none fits. A manual selection pins the model. Comparison mode always uses the two selected models. No model is downloaded by automatic selection.

On load, Crypton checks the available llama.cpp devices and prefers a discrete GPU. It estimates layer placement from free memory, file size and GGUF block count. Unknown layouts use llama.cpp’s automatic fit. The estimate can be imperfect, particularly on shared-memory devices. Tight budgets limit context to 4K or less and skip background preloading. Check **Settings → Inference** for the selected profile, live memory use and unloading.

The native engine retains system instructions and the latest turn, dropping older complete turns from the inference request as needed. This leaves saved conversations intact. A request that still cannot fit reports a context error. A failed GPU load can retry on CPU. A transport failure before streaming can trigger one restart. Tool execution is never automatically replayed by this recovery path.

## Native model memory

Crypton releases the native model after 10 idle minutes. In memory-saving mode, if less than 1 GiB of RAM is available at the end of a request, the default drops to 90 seconds. Explicit timeout settings take precedence. Chat requests and agent approval waits keep it loaded. The next request reloads it automatically. Set `CRYPTON_MODEL_IDLE_TIMEOUT` before launch to change this interval (for example `30m`) or use `0` to keep the model loaded until shutdown or a model switch.

## License

MIT © [Mauro Zelenka](https://github.com/maurozelenka)

<div align="center">
  <img src="client/public/logo.png" alt="Crypton Logo" width="84" />
  <h1>Crypton</h1>
  <p>
    <a href="https://github.com/maurozelenka/crypton/actions/workflows/ci.yml"><img src="https://github.com/maurozelenka/crypton/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
    <a href="https://github.com/maurozelenka/crypton/releases/latest"><img src="https://img.shields.io/github/v/release/maurozelenka/crypton?color=dc2626" alt="Release" /></a>
    <a href="SECURITY.md"><img src="https://img.shields.io/badge/Security-GGUF%20Scanner%20%2B%20127.0.0.1-10b981" alt="Security" /></a>
  </p>
  <p><strong>Local-first multi-model AI desktop studio &amp; coding agent in a single Go binary.</strong></p>
  <p>Local GGUF (llama.cpp) · Ollama · Cloud BYOK APIs · CLI Agents (Claude, Codex, Gemini, Antigravity, OpenCode) · Swarm Studio · Live AI Chromium Browser · Hybrid Code RAG &amp; LSP</p>
</div>

---

## Overview

**Crypton** is an all-in-one, local-first AI desktop workstation packaged into a single native **Go** binary (~25 MB) with an embedded **React + TypeScript** frontend, bound strictly to `127.0.0.1:3005`.

It requires **zero Docker, zero Electron bloat, and zero external runtimes**. You can mix local open-source GGUF models (managed automatically via `llama.cpp`), Ollama, OpenAI-compatible cloud APIs, and your existing CLI subscriptions (`Antigravity CLI`, `Claude Code`, `Codex CLI`, `Gemini CLI`, `OpenCode`) inside one fast native window.

## Key Features

- **Every Provider in One App:**
  - **Crypton Native (`llama.cpp`):** Managed Vulkan/CPU `llama-server` with adaptive GPU/RAM layer placement, Flash Attention (`-fa on`), `q8_0` KV cache, background VRAM warmup, and clean teardown on exit.
  - **286+ Curated Uncensored Models + Live Hugging Face Hub:** Full-screen **Model Hub** with automatic GPU/VRAM/RAM detection (`GPU Fast`, `Fits PC`, `Needs X GB RAM`), one-click install/cancel/uninstall, and daily GitHub Actions catalog sync.
  - **Cloud BYOK & Ollama:** One-click switching to **Ollama**, **LM Studio**, **OpenUncensored**, **OpenRouter**, **Groq**, or any custom OpenAI-compatible `/v1` endpoint.
  - **External CLI Agents:** Stream tool calls, full commands, outputs, and file diffs from **Antigravity CLI (`agy`)**, **Claude Code**, **Codex CLI**, **Gemini CLI**, and **OpenCode** directly inside Crypton.
- **Multi-Model Orchestrator & Swarm Studio:** Run multiple models together using real topologies: **Single**, **Orchestrator**, **Cross-Review**, **Race**, **Blind Council**, **Red/Blue**, **Spec Swarm**, **TDD** (Red-Green-Refactor), **MCTS Tree Search**, **Autopilot**, and **Chain** pipelines, with isolated **Git worktrees**, auto-verify loops, and adaptive routing.
- **Live Interactive Side Browser (`AI Chromium` + `Iframe`):** Dual-engine browser docked flush to the right edge. **AI Chromium** drives a real headless Edge/Chrome/Chromium session via Chrome DevTools Protocol (CDP), bypassing iframe restrictions with interactive click, scroll, keyboard typing, omnibox web search, live console logs, **Browser Handoff** for manual steps, and live sync whenever the AI calls `browser_action`. Switch to **Iframe** for instant `localhost` dev previews.
- **Slash Shortcuts (`/`) & Autonomous `/goal`:** Borderless keyboard-navigable `/` command palette featuring `/goal` (autonomous judge + auto-continue loop), `/plan`, `/mcts`, `/tdd`, `/swarm`, `/autopilot`, `/compact`, `/branch`, `/rag`, `/browser`, `/selftest`, `/new`, prompt templates, and your saved prompts, plus live mid-run **Steering**.
- **Code Intelligence & Guardrails:** Hybrid Code RAG (AST chunking + BM25 + offline dense embeddings + 1-hop caller expansion), PageRank Repo-Map, persistent **LSP** diagnostics pool (`gopls`, `typescript-language-server`, `pyright`), external-edit stale-file guard (cross-platform canonical paths), claim verifier, doom-loop hygiene, context compaction, and 1-click undo/checkpoints.
- **Full MCP Gateway:** Connect trusted Streamable HTTP, **stdio**, and **OAuth**-authenticated MCP servers with per-tool approval gates and inline tool results.
- **Security & Privacy First:** Strictly `127.0.0.1` loopback by default, zero telemetry, GGUF `tokenizer.chat_template` supply-chain injection scanner, OS-native encrypted secret storage (DPAPI on Windows / Keychain), and Human-in-the-Loop `SlideToConfirm` approvals ([SECURITY.md](SECURITY.md)).
- **Desktop Polish & Extras:** Side-by-side **Arena** compare, conversation branching, global `Ctrl+K` thread search, voice dictation + offline TTS, local image & video generation (ComfyUI), native OS notifications, custom accents/wallpapers, dismissible interactive snow effect (`x` button or Settings toggle), automatic replacement of stale background `crypton.exe` processes on launch, and an optional Cybersecurity Suite (hidden by default in Settings).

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

Double-click `crypton.exe` (or run `start.bat` on Windows), or open **http://127.0.0.1:3005**.

## Working on a Project

Open a folder from the **+** menu (or clone a public GitHub repository directly).

1. **Slash & Mode control:** Type `/plan` to inspect without editing, `/goal <objective>` to run autonomously with an evaluator judge, or choose any **Swarm** topology from the composer bar.
2. **Transparent Agent Activity:** Watch every command, full argument string, structured output (`stdout`/`stderr`/exit code), clickable file path, and `+N -M` diff counter inline, with 1-click **Diff / Output / Hide** toggles.
3. **Human-in-the-Loop Approvals:** Choose `Request Review`, `Auto`, or `Turbo` permissions. Restore individual edits or full turn checkpoints anytime.
4. **Live Project Panel:** Docked right-hand workspace with:

| Tab | Workflow |
| :--- | :--- |
| **Code** | File tree, symbol search, inline editor (`Ctrl+S`), `Ctrl+Space` completion, and jump-to-line from chat. |
| **Browser** | Dual-engine live side browser (**AI Chromium** over CDP + local **Iframe**), omnibox search, device viewport presets, annotations, screen recording, and console strip. |
| **Swarm** | Monitor parallel workers, diffs, verification checks, consensus, adaptive routing, model leaderboard, schedules, and workflows. |
| **Git** | Review hunks and diffs, stage files, commit, manage branches, worktrees, and PR helpers. |
| **Terminal** | Interactive workspace terminal with live streaming output and history. |
| **Memory** | Persistent per-folder notes injected into agent context. |
| **MCP** | Manage connected HTTP, stdio, and OAuth MCP servers and tool permissions. |
| **Team** | Specialist roles (Developer, Reviewer, Tester) collaborating before the main response. |

## Architecture

| Layer | Details |
| :--- | :--- |
| **Native Backend** | Go (`cmd/crypton`): managed `llama.cpp` lifecycle, SSE streaming agent, multi-model orchestrator, CDP browser manager, persistent LSP pool, Hybrid Code RAG, MCP Gateway, GGUF header scanner, OS-native RAM/GPU detection & secret store |
| **Frontend** | React 19, TypeScript, Vite 6, Tailwind CSS v4, Motion (`motion/react`), Lucide & Phosphor Icons, CodeMirror, Mermaid |
| **CLI & Automation** | Python 3 stdlib (`scripts/benchmark.py`, `scripts/sync_catalog.py`), daily GitHub Actions catalog sync (`sync-catalog.yml`), Linux (`-race`) & Windows CI (`ci.yml`), cross-platform release builds with `SHA256SUMS.txt` |
| **Storage** | Atomic local disk JSON (`%APPDATA%\Crypton\state.json`) and per-conversation IndexedDB records with automatic fallback |
| **Security** | Strictly `127.0.0.1` loopback by default, zero telemetry, GGUF `chat_template` scanner, DPAPI/Keychain secret vault, approval gates ([SECURITY.md](SECURITY.md)) |

## CLI Tooling (Python 3.9+, stdlib only)

```bash
# Benchmark installed models (TTFT, tokens, tok/s)
python scripts/benchmark.py

# Validate catalog schema and inspect RAM-tier coverage
python scripts/sync_catalog.py --stats --max-ram 16 --top 10

# Sync newly released uncensored GGUF models from vetted Hugging Face quantizers
python scripts/sync_catalog.py --sync-hf --stats
```

## Project Verification

```bash
# Frontend tests & production build
cd client
npm run build
cd ..
node --experimental-strip-types --test client/tests/security.test.mjs

# Go vet, tests & binary build
go vet ./...
go test -count=1 ./cmd/crypton
go build -ldflags="-s -w -H=windowsgui" -o crypton.exe ./cmd/crypton
```

## Settings & Native Memory

Press **Ctrl + ,** to open Settings. Configure providers, inference budgets, appearance (accent, font size, wallpaper, ambient motion, snow cap effect), voice/TTS, MCP Gateway, optional Cybersecurity Suite, data export/import, and updates.

On load, Crypton prefers a discrete GPU and estimates layer placement from free memory, GGUF size, and block count. Idle native models are released automatically after 10 minutes (or 90 seconds under low RAM); set `CRYPTON_MODEL_IDLE_TIMEOUT` before launch (`30m`, `0`, etc.) to override.

## License

MIT © [Mauro Zelenka](https://github.com/maurozelenka)

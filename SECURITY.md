# Security Policy

## Threat Model & Local-First Guarantees

Crypton is engineered for local inference, code auditing, and security research with strict isolation defaults:

1. **Loopback-Only Binding (`127.0.0.1`)**:
   - The embedded Go server binds strictly to `127.0.0.1:3005` and the managed `llama-server` engine binds strictly to `127.0.0.1:11435`.
   - Neither service exposes ports to the LAN or public internet.
   - Zero analytics, crash telemetry, or account sign-in are included.

2. **Human-in-the-Loop Coding Agent (No Auto-Approve Mode)**:
   - The agent checks project-relative paths and restricts Plan mode and specialists from requesting mutations. Project specialists can inspect local source files. The main agent also has web tools.
   - Agent requests for `edit_file`, `write_file`, `run_command` and MCP calls display the proposed operation and require approval via the slider or two Enter presses. MCP calls transmit their arguments to the selected endpoint. Use trusted tools and avoid sharing credentials or private project data.
   - The editor, Git panel and manual terminal act on the user's direct input. Shell commands run with the current account's permissions and can affect files outside the project. Git can execute configured hooks and filters. Only open trusted repositories.
   - The local HTTP service assumes a trusted computer. Same-origin checks help limit browser access, but local clients are not authenticated. Project notes, command output and chat history may persist locally.

3. **Supply-Chain Protection Against Poisoned GGUF Models**:
   - **GGUF `chat_template` Scanner**: Before `llama-server` loads any local `.gguf` file, Crypton inspects the GGUF metadata header (`tokenizer.chat_template`) and aborts loading if shell-execution or remote-download payloads (`powershell`, `Invoke-WebRequest`, `cmd.exe`, `curl http`, `wget http`, `certutil`, `mshta`, `/bin/sh -c`, `base64 -d`) are detected.
   - **Vetted Quantizer Allowlist**: Live Hugging Face discovery (`New` tab) and the daily catalog sync restrict results to established community quantizers (`mradermacher`, `bartowski`, `unsloth`, `huihui-ai`, `OpenUncensored`, `ggml-org`, `lmstudio-community`, `MaziyarPanahi`, `DavidAU`, `Orenguteng`, `TheBloke`, `Qwen`, `NousResearch`, `cognitivecomputations`) and blocklist known malicious accounts.

## Verifying Release Binaries & Windows SmartScreen

All official release binaries (`crypton-windows-amd64.exe`, macOS, Linux) are compiled reproducibly by GitHub Actions directly from this repository's source and published alongside `SHA256SUMS.txt`.

Because community open-source Windows binaries are not yet signed with a paid EV certificate, Windows SmartScreen may display an "Unknown publisher" prompt on first launch. To verify your download before running it:

```powershell
Get-FileHash .\crypton-windows-amd64.exe -Algorithm SHA256
```

Compare the output hash against the corresponding line in `SHA256SUMS.txt` on the [GitHub Releases](https://github.com/maurozelenka/crypton/releases) page, or build directly from source with `go build ./cmd/crypton`.

## Reporting a Vulnerability

If you discover a security issue in Crypton (path traversal, agent approval bypass, XSS in Markdown rendering, or a poisoned model in the catalog), please open a private security advisory on GitHub or report it via the repository's Security tab.

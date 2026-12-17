#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT_DIR"

if ! command -v node >/dev/null 2>&1; then
  echo "[crypton] Node.js v18+ is required." >&2
  exit 1
fi

if [ ! -f "client/dist/index.html" ]; then
  echo "[crypton] Building frontend bundle..."
  (cd client && npm install --legacy-peer-deps && npm run build)
fi

if curl -sf "http://127.0.0.1:11434/api/tags" >/dev/null 2>&1; then
  echo "[crypton] Local Ollama detected on 127.0.0.1:11434"
else
  echo "[crypton] Note: Ollama not reachable on 127.0.0.1:11434 (you can still use LM Studio or BYOK in Settings)"
fi

echo "[crypton] Starting proxy server on http://127.0.0.1:3005"
if [ -x "./crypton" ]; then
  exec ./crypton
elif command -v go >/dev/null 2>&1; then
  exec go run ./cmd/crypton
else
  exec node server.js
fi

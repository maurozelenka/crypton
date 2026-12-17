@echo off
cd /d "%~dp0"
if exist "crypton.exe" (
  echo [crypton] Starting native Go server on http://127.0.0.1:3005
  start "" http://127.0.0.1:3005
  crypton.exe
  goto :eof
)
where go >nul 2>nul
if %errorlevel%==0 (
  echo [crypton] Building native Go server...
  go build -ldflags="-s -w" -o crypton.exe ./cmd/crypton
  start "" http://127.0.0.1:3005
  crypton.exe
  goto :eof
)
echo [crypton] Starting Node.js fallback server on http://127.0.0.1:3005
start "" http://127.0.0.1:3005
node server.js

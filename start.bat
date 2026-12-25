@echo off
cd /d "%~dp0"
if exist "crypton.exe" (
  echo [crypton] Starting native Go app...
  start "" "%~dp0crypton.exe"
  goto :eof
)
where go >nul 2>nul
if %errorlevel%==0 (
  echo [crypton] Building native Go server...
  go build -ldflags="-s -w -H=windowsgui" -o crypton.exe ./cmd/crypton
  start "" "%~dp0crypton.exe"
  goto :eof
)
echo [crypton] Starting Node.js fallback server on http://127.0.0.1:3005
start "" http://127.0.0.1:3005
node server.js

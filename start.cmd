@echo off
rem agent-account-hub start script (keep ASCII only - Windows cmd encoding safety)
rem Usage: start.cmd [path\to\config.json]
setlocal
set CFG=%~1
if "%CFG%"=="" set CFG=%~dp0config.json
set EXE=%~dp0aah.exe
if not exist "%EXE%" (
  echo [start.cmd] aah.exe not found. Build first: go build -o aah.exe ./cmd/hub
  exit /b 1
)
echo [start.cmd] starting agent-account-hub with %CFG%
"%EXE%" -config "%CFG%"
endlocal

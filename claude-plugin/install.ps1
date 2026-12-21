# Builds sca-m into the plugin and installs sap-connect from this folder.
# Run from anywhere: powershell -ExecutionPolicy Bypass -File claude-plugin\install.ps1
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$repo = Split-Path -Parent $here
$bin = Join-Path $here 'sap-connect\bin'
New-Item -ItemType Directory -Force $bin | Out-Null
Push-Location $repo
try {
    $commit = (git rev-parse --short HEAD)
    go build -ldflags "-X main.Version=sap-connect -X main.Commit=$commit" -o (Join-Path $bin 'sca-m.exe') ./cmd/sca-m
    if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
} finally { Pop-Location }
claude plugin marketplace add $here
claude plugin marketplace update vsp-local
claude plugin install sap-connect@vsp-local
Write-Host 'Installed. Start a new Claude session (or /mcp, reconnect "sap"), then /sap manage.'

$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

# Limit build parallelism to reduce system load.
$env:GOMAXPROCS = '2'
$env:GOFLAGS = '-p=1'

Write-Host 'Generating Wails bindings (no Node.js)...'
wails3 generate bindings -b -d frontend/dist/bindings ./cmd/ytdlp
if ($LASTEXITCODE -ne 0) { throw 'Bindings generation failed' }
Write-Host 'Downloading Go modules...'
go mod tidy
if ($LASTEXITCODE -ne 0) { throw 'go mod tidy failed' }
Write-Host 'Building Windows EXE...'
New-Item -ItemType Directory -Force -Path release | Out-Null
go build -tags production -ldflags '-H windowsgui' -o release/YTDLP-Minimal.exe ./cmd/ytdlp
if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
Write-Host 'Done: release/YTDLP-Minimal.exe'

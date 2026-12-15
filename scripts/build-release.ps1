$ErrorActionPreference = 'Stop'

$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

Write-Host "[1/4] Building Rust WASM core..."
& powershell -ExecutionPolicy Bypass -File (Join-Path $Root 'scripts\build-wasm.ps1')

Write-Host "[2/4] Building pruned Vue SPA..."
Push-Location (Join-Path $Root 'web')
npm run build
Pop-Location

Write-Host "[3/4] Cross-compiling YoMovie linux/amd64 static binary..."
New-Item -ItemType Directory -Force -Path (Join-Path $Root 'dist') | Out-Null
New-Item -ItemType Directory -Force -Path (Join-Path $Root 'release') | Out-Null
$env:CGO_ENABLED = '0'
$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
go build -trimpath -ldflags="-s -w" -o (Join-Path $Root 'dist\yomovie-linux-amd64') ./cmd/yomovie

Write-Host "[4/4] Generating SHA256SUMS.txt..."
$artifacts = @(
    (Join-Path $Root 'dist\yomovie-linux-amd64'),
    (Join-Path $Root 'dist\mp_core_wasm.wasm')
)
$lines = foreach ($f in $artifacts) {
    $hash = (Get-FileHash -Algorithm SHA256 -Path $f).Hash.ToLowerInvariant()
    "$hash  $(Split-Path -Leaf $f)"
}
Set-Content -Path (Join-Path $Root 'release\SHA256SUMS.txt') -Value $lines -Encoding ASCII
Write-Host "Release artifacts ready in dist/ and release/SHA256SUMS.txt"

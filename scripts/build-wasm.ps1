$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$crateDir = Join-Path $repoRoot "rust\mp-core-wasm"
$distDir = Join-Path $repoRoot "dist"
New-Item -ItemType Directory -Force -Path $distDir | Out-Null

Push-Location $crateDir
try {
    cargo build --release --target wasm32-wasip1
    if ($LASTEXITCODE -ne 0) {
        throw "cargo build failed with exit code $LASTEXITCODE"
    }
    $srcWasm = Join-Path $crateDir "target\wasm32-wasip1\release\mp_core_wasm.wasm"
    $dstWasm = Join-Path $distDir "mp_core_wasm.wasm"
    Copy-Item -Force $srcWasm $dstWasm
    $info = Get-Item $dstWasm
    Write-Host ("Built {0} ({1:N2} MiB)" -f $dstWasm, ($info.Length / 1MB))
} finally {
    Pop-Location
}

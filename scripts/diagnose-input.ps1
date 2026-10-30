param([string]$ExecutableName = 'mirage.exe')

$ErrorActionPreference = 'Stop'
$workspace = Split-Path -Parent $PSScriptRoot
$executable = Join-Path (Join-Path $workspace 'bin') $ExecutableName
if (-not (Test-Path -LiteralPath $executable)) {
    throw "Build first: go build -o bin/$ExecutableName ./cmd/mirage"
}
$previousTrace = $env:MIRAGE_INPUT_TRACE
try {
    $env:MIRAGE_INPUT_TRACE = Join-Path $workspace ('bin/input-trace-{0}.log' -f (Get-Date -Format 'yyyyMMdd-HHmmss'))
    Write-Host "Pointer geometry log: $env:MIRAGE_INPUT_TRACE"
    & $executable
} finally {
    $env:MIRAGE_INPUT_TRACE = $previousTrace
}

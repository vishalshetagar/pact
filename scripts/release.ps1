[CmdletBinding()]
param([string]$OutputDirectory = 'bin/release')

$ErrorActionPreference = 'Stop'
Push-Location (Join-Path $PSScriptRoot '..')
try {
    go run ./scripts/package -out $OutputDirectory
    if ($LASTEXITCODE) { throw "Release packaging failed" }
} finally {
    Pop-Location
}

[CmdletBinding()]
param([string]$OutputDirectory = 'bin')

$ErrorActionPreference = 'Stop'
$old = @{}
foreach ($key in 'GOOS','GOARCH','CGO_ENABLED') {
    $old[$key] = [Environment]::GetEnvironmentVariable($key,'Process')
}
Push-Location (Join-Path $PSScriptRoot '..')
try {
    $output = New-Item -ItemType Directory -Force -Path $OutputDirectory
    $env:CGO_ENABLED = '0'
    $lines = foreach ($platform in 'windows/amd64','linux/amd64','linux/arm64','darwin/amd64','darwin/arm64') {
        $env:GOOS,$env:GOARCH = $platform.Split('/')
        $name = if ($env:GOOS -eq 'windows') { 'pact.exe' } else { "pact-$env:GOOS-$env:GOARCH" }
        $path = Join-Path $output.FullName $name
        Write-Host "Building $platform"
        go build -trimpath -ldflags '-s -w' -o $path ./cmd/pact
        if ($LASTEXITCODE) { throw "Build failed for $platform" }
        $checksum = (Get-FileHash -Algorithm SHA256 -LiteralPath $path).Hash.ToLowerInvariant()
        "$checksum  $name"
    }
    Set-Content -LiteralPath (Join-Path $output.FullName 'SHA256SUMS') -Value $lines -Encoding ascii
} finally {
    foreach ($key in $old.Keys) {
        [Environment]::SetEnvironmentVariable($key,$old[$key],'Process')
    }
    Pop-Location
}

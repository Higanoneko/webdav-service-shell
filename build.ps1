#requires -Version 5.1
<#
.SYNOPSIS
  Builds WebDAV-Service-Shell.exe and WebDAV-Service-Manager.exe.
.PARAMETER Version
  Version stamp injected into both binaries (default: "dev"). Set
  $env:WEBDAV_SERVICE_VERSION to supply it without a parameter.
#>
[CmdletBinding()]
param(
    [string]$Version = $env:WEBDAV_SERVICE_VERSION
)

$ErrorActionPreference = 'Stop'

if (-not $Version) {
    $Version = 'dev'
}

$module   = 'github.com/Higanoneko/webdav-service-shell'
$ldflags  = "-s -w -X $module/internal/version.Version=$Version"

Write-Host "Building WebDAV-Service-Shell.exe (version $Version)..."
go build -trimpath -ldflags $ldflags -o 'WebDAV-Service-Shell.exe' ./cmd/shell
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}

Write-Host "Building WebDAV-Service-Manager.exe (version $Version)..."
go build -trimpath -ldflags $ldflags -o 'WebDAV-Service-Manager.exe' ./cmd/manager
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}

Write-Host 'Build complete.'
Write-Host '  WebDAV-Service-Shell.exe'
Write-Host '  WebDAV-Service-Manager.exe'

<#
.SYNOPSIS
    Download a pinned tool binary and check its SHA-256.

.DESCRIPTION
    Windows counterpart of fetch-tool.sh, used by the Makefile on Windows.
    Compatible with Windows PowerShell 5.1.

.PARAMETER Url
    URL of the file to download.

.PARAMETER Sha256
    Expected SHA-256 of the file, in hex.

.PARAMETER Destination
    Path to write the verified file to.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$Url,

    [Parameter(Mandatory = $true)]
    [string]$Sha256,

    [Parameter(Mandatory = $true)]
    [string]$Destination
)

$ErrorActionPreference = 'Stop'

# Any error ends the script with a non-zero exit code, so make stops.
trap {
    Write-Error -ErrorRecord $_ -ErrorAction Continue
    exit 1
}

# Windows PowerShell 5.1 defaults to older TLS versions.
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

$directory = Split-Path -Parent $Destination
if ($directory -and -not (Test-Path -LiteralPath $directory)) {
    New-Item -ItemType Directory -Path $directory | Out-Null
}

$temp = "$Destination.download"
try {
    $progress = $ProgressPreference
    $ProgressPreference = 'SilentlyContinue'
    Invoke-WebRequest -Uri $Url -OutFile $temp -UseBasicParsing
    $ProgressPreference = $progress

    $actual = (Get-FileHash -LiteralPath $temp -Algorithm SHA256).Hash
    if ($actual -ne $Sha256) {
        throw "Checksum mismatch for ${Url}: expected $Sha256, got $actual"
    }

    Move-Item -LiteralPath $temp -Destination $Destination -Force
    Write-Output "Fetched $Destination"
}
finally {
    if (Test-Path -LiteralPath $temp) {
        Remove-Item -LiteralPath $temp -Force
    }
}

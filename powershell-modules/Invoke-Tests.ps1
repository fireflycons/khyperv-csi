<#
    .SYNOPSIS
        Lints and tests the khyperv-csi PowerShell module
    .DESCRIPTION
        Runs PSScriptAnalyzer over the module, build scripts and tests (failing on
        any Error or Warning, including Windows PowerShell 5.1 syntax
        incompatibilities), then runs the Pester tests.

        Works on Windows PowerShell 5.1 and PowerShell 7 on Windows or Linux.
        Hyper-V is not required: tests mock it.

        Exits with a non-zero code if analysis or any test fails.
    .PARAMETER InstallDependencies
        Install Pester and PSScriptAnalyzer for the current user if missing.
    .PARAMETER SkipAnalyzer
        Run only the Pester tests.
    .PARAMETER CodeCoverage
        Also write JaCoCo code coverage for the module to the output directory.
    .PARAMETER OutputPath
        Directory for test result files. Default: TestResults next to this script.
    .EXAMPLE
        pwsh -File powershell-modules/Invoke-Tests.ps1
#>
[CmdletBinding()]
param (
    [switch]$InstallDependencies,
    [switch]$SkipAnalyzer,
    [switch]$CodeCoverage,
    [string]$OutputPath
)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

# Set here, not as the parameter default: Windows PowerShell 5.1 leaves
# $PSScriptRoot empty in an advanced script's param block under -File, which
# is how make runs this script.
if (-not $OutputPath) {
    $OutputPath = Join-Path $PSScriptRoot 'TestResults'
}

$moduleDirectory = Join-Path $PSScriptRoot 'khyperv-csi'
$testsDirectory = Join-Path $PSScriptRoot 'tests'

function Import-RequiredModule {
    param (
        [string]$Name,
        [version]$MinimumVersion,
        [bool]$Install
    )

    $available = Get-Module -ListAvailable -Name $Name |
        Where-Object { $_.Version -ge $MinimumVersion } |
        Sort-Object Version -Descending |
        Select-Object -First 1

    if (-not $available) {
        if (-not $Install) {
            throw "$Name $MinimumVersion or later is required. Install it, or run again with -InstallDependencies."
        }

        Write-Host "Installing $Name $MinimumVersion or later"
        # Windows PowerShell 5.1 does not enable TLS 1.2 by default, which PSGallery requires.
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
        Install-Module -Name $Name -MinimumVersion $MinimumVersion -Scope CurrentUser -Force -SkipPublisherCheck -AllowClobber -Repository PSGallery
    }

    # Windows ships Pester 3.4 in-box; make sure the right version wins.
    Remove-Module -Name $Name -ErrorAction SilentlyContinue
    Import-Module -Name $Name -MinimumVersion $MinimumVersion -Force
    $loaded = Get-Module -Name $Name
    Write-Host "Using $Name $($loaded.Version)"
}

Write-Host "PowerShell $($PSVersionTable.PSVersion) ($($PSVersionTable.PSEdition))"

if (-not (Test-Path -Path $OutputPath)) {
    New-Item -ItemType Directory -Path $OutputPath | Out-Null
}

# --- Static analysis -----------------------------------------------------------

if (-not $SkipAnalyzer) {
    Import-RequiredModule -Name PSScriptAnalyzer -MinimumVersion '1.21.0' -Install $InstallDependencies.IsPresent

    $moduleSettings = Join-Path $PSScriptRoot 'PSScriptAnalyzerSettings.psd1'
    $testSettings = Join-Path $testsDirectory 'PSScriptAnalyzerSettings.psd1'

    $findings = @()
    $findings += Invoke-ScriptAnalyzer -Path $moduleDirectory -Recurse -Settings $moduleSettings
    $findings += Invoke-ScriptAnalyzer -Path (Join-Path $PSScriptRoot 'build-module.ps1') -Settings $moduleSettings
    $findings += Invoke-ScriptAnalyzer -Path $PSCommandPath -Settings $moduleSettings
    $findings += Invoke-ScriptAnalyzer -Path $testsDirectory -Recurse -Settings $testSettings

    $problems = @($findings | Where-Object { @('Error', 'Warning') -contains $_.Severity.ToString() })

    if ($problems.Count -gt 0) {
        $problems |
            Sort-Object ScriptPath, Line |
            Format-Table -AutoSize -Wrap Severity, RuleName, ScriptName, Line, Message |
            Out-String -Width 200 |
            Write-Host
        Write-Host "PSScriptAnalyzer found $($problems.Count) problem(s)"
        exit 1
    }

    Write-Host 'PSScriptAnalyzer: no problems found'
}

# --- Pester ----------------------------------------------------------------------

Import-RequiredModule -Name Pester -MinimumVersion '5.5.0' -Install $InstallDependencies.IsPresent

$config = New-PesterConfiguration
$config.Run.Path = $testsDirectory
$config.Run.PassThru = $true
$config.Output.Verbosity = 'Detailed'
$config.TestResult.Enabled = $true
$config.TestResult.OutputFormat = 'NUnitXml'
$config.TestResult.OutputPath = Join-Path $OutputPath 'pester.xml'

if ($CodeCoverage) {
    $config.CodeCoverage.Enabled = $true
    $config.CodeCoverage.Path = @(
        (Join-Path (Join-Path $moduleDirectory 'Public') '*.ps1'),
        (Join-Path (Join-Path $moduleDirectory 'Private') '*.ps1')
    )
    $config.CodeCoverage.OutputFormat = 'JaCoCo'
    $config.CodeCoverage.OutputPath = Join-Path $OutputPath 'coverage.xml'
}

$result = Invoke-Pester -Configuration $config

if ($result.Result -ne 'Passed') {
    Write-Host "Pester: $($result.FailedCount) test(s) failed"
    exit 1
}

exit 0

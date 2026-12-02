# PSScriptAnalyzer settings for the khyperv-csi module and build scripts.
# Used by Invoke-Tests.ps1. The tests folder has its own settings file.
@{
    # Default rules apply, plus the compatibility check below.
    ExcludeRules = @(
        # Function names (Get-Disks, Get-VirtualMachines, ...) are an API used by the Go service.
        'PSUseSingularNouns',
        # Functions are called non-interactively by the service; -WhatIf/-Confirm add nothing.
        'PSUseShouldProcessForStateChangingFunctions',
        # Build and test scripts report progress to the console.
        'PSAvoidUsingWriteHost',
        # Get-Disk deliberately shares a name with the Storage cmdlet: the manifest's
        # DefaultCommandPrefix makes it Get-PVDisk when imported. The rule only fires
        # on Windows, so excluding it also keeps results the same on every platform.
        'PSAvoidOverwritingBuiltInCmdlets'
    )

    Rules = @{
        # The Go service runs pwsh if installed, else Windows PowerShell 5.1.
        PSUseCompatibleSyntax = @{
            Enable         = $true
            TargetVersions = @('5.1', '7.0')
        }
    }
}

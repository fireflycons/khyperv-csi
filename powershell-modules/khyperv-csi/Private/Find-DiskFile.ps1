function Find-DiskFile {
    <#
        .SYNOPSIS
            Find disk files in the PV store by exact name or ID, or all of them

        .DESCRIPTION
            Disk files are named "<name>;<id>.vhd" or "<name>;<id>.vhdx".
            With neither name nor ID, returns every file named that way.
            Otherwise returns the files whose name or ID equals the one given, ignoring
            case as Windows file names do. The value is compared as text, never
            used as a wildcard, so characters such as '*', '?' and '[' only
            match themselves.

        .PARAMETER PVStore
            Directory where PersistentVolume VHDs are stored

        .PARAMETER Id
            Disk identifier to match

        .PARAMETER Name
            Volume name to match

        .OUTPUTS
            [System.IO.FileInfo] Zero or more matching files
    #>

    [CmdletBinding(DefaultParameterSetName = 'All')]
    param (
        [Parameter(Mandatory)]
        [string]$PVStore,

        [Parameter(Mandatory, ParameterSetName = 'ByID')]
        [string]$Id,

        [Parameter(Mandatory, ParameterSetName = 'ByName')]
        [string]$Name
    )

    $diskFileRx = '^(?<name>[^;]+);(?<id>[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\.vhdx?$'

    Get-ChildItem -LiteralPath $PVStore -File |
        Where-Object {
            if ($_.Name -notmatch $diskFileRx) {
                return $false
            }

            switch ($PSCmdlet.ParameterSetName) {
                'ByID' { $Matches['id'] -eq $Id }
                'ByName' { $Matches['name'] -eq $Name }
                default { $true }
            }
        }
}

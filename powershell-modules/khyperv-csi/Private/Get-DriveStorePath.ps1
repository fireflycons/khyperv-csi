function Get-DriveStorePath {
    <#
        .SYNOPSIS
            Gets the path of the PV store directory on the given drive
        .DESCRIPTION
            Returns the conventional location of the PV store directory
            at the root of the given drive letter. The directory may not exist.
        .PARAMETER DriveLetter
            Drive letter without colon, e.g. "C"
        .OUTPUTS
            [string] Full path to the PV store directory
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$DriveLetter
    )

    $DriveLetter + ":\" + $script:PVStoreName
}

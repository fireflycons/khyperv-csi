function Test-IsSystemDrive {
    <#
        .SYNOPSIS
            Tests whether the given path is on the C: drive
        .DESCRIPTION
            Used to decide whether extra free space must be preserved
            when creating disks, so as not to starve the operating system.
        .PARAMETER Path
            Any existing path
        .OUTPUTS
            [bool] True if the path is on drive C
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Path
    )

    (Get-Item -Path $Path).PSDrive.Name -eq 'C'
}

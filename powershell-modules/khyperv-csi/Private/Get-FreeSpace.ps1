function Get-FreeSpace {
    <#
        .SYNOPSIS
            Gets the free space on the drive containing the given path
        .PARAMETER Path
            Any existing path on the drive to query
        .OUTPUTS
            [long] Free bytes on the drive
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Path
    )

    Get-Item -Path $Path | Select-Object -ExpandProperty PSDrive | Select-Object -ExpandProperty Free
}

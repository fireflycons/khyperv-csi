function Initialize-DiskCopy {
    <#
        .SYNOPSIS
            Makes a copy of a disk into a volume of its own

        .DESCRIPTION
            Gives the copy a new DiskIdentifier, because a volume's ID is its
            DiskIdentifier and a copy starts with its source's. Then grows the
            copy to Size if it is smaller. The service calls this on a restored
            or cloned volume before giving it its final name.

        .PARAMETER Path
            The copy

        .PARAMETER Size
            Size the volume must have, in bytes

        .OUTPUTS
            [string] JSON of the copy, as Get-VHD returns it
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Path,

        [Parameter(Mandatory = $true)]
        [long]$Size
    )

    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
        throw "NOT_FOUND : Disk copy '$Path' not found"
    }

    try {
        Set-VHD -Path $Path -ResetDiskIdentifier -Force

        $vhd = Get-VHD -Path $Path

        if ($vhd.Size -lt $Size) {
            Resize-VHD -Path $Path -SizeBytes $Size
            $vhd = Get-VHD -Path $Path
        }
    }
    catch {
        throw "INTERNAL : " + $_.Exception.Message
    }

    $vhd | ConvertTo-Json -Compress
}

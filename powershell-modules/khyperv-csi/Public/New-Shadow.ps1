function New-Shadow {
    <#
        .SYNOPSIS
            Creates a shadow copy of the volume holding a file, for copying the file

        .DESCRIPTION
            Creates a VSS shadow copy of the file's volume, so that the file can
            be copied as it was at one moment while a VM goes on writing to it.
            Writes a marker file named after the shadow's ID into MarkerDir, so
            that Remove-OrphanShadows can find shadows this service created and
            never touches anyone else's.

            The volume is the drive the path is on, so the file must not be on a
            volume mounted into a folder.

        .PARAMETER Path
            File to be copied

        .PARAMETER MarkerDir
            Directory for marker files

        .OUTPUTS
            [string] JSON with the shadow's Id and the file's Path inside the shadow
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Path,

        [Parameter(Mandatory = $true)]
        [string]$MarkerDir
    )

    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
        throw "NOT_FOUND : File '$Path' not found"
    }

    $fullPath = (Get-Item -LiteralPath $Path).FullName
    $volume = [IO.Path]::GetPathRoot($fullPath)

    if (-not (Test-Path -LiteralPath $MarkerDir -PathType Container)) {
        New-Item -ItemType Directory -Path $MarkerDir | Out-Null
    }

    $shadow = New-VolumeShadow -Volume $volume

    try {
        New-Item -ItemType File -Path (Join-Path $MarkerDir $shadow.ID) | Out-Null
    }
    catch {
        Remove-VolumeShadow -Id $shadow.ID
        throw "INTERNAL : Cannot write the marker for shadow $($shadow.ID): " + $_.Exception.Message
    }

    [PSCustomObject]@{
        Id   = $shadow.ID
        Path = $shadow.DeviceObject + '\' + $fullPath.Substring($volume.Length)
    } | ConvertTo-Json -Compress
}

function Remove-Shadow {
    <#
        .SYNOPSIS
            Deletes a shadow copy made by New-Shadow, and its marker

        .DESCRIPTION
            It is not an error if the shadow or the marker is already gone.

        .PARAMETER Id
            Shadow copy ID, as New-Shadow returned it

        .PARAMETER MarkerDir
            Directory for marker files
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Id,

        [Parameter(Mandatory = $true)]
        [string]$MarkerDir
    )

    Remove-VolumeShadow -Id $Id

    $marker = Join-Path $MarkerDir $Id

    if (Test-Path -LiteralPath $marker -PathType Leaf) {
        Remove-Item -LiteralPath $marker
    }
}

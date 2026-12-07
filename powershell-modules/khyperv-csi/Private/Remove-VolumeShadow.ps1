function Remove-VolumeShadow {
    <#
        .SYNOPSIS
            Deletes a VSS shadow copy, if it exists

        .PARAMETER Id
            Shadow copy ID
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Id
    )

    $shadow = Get-VolumeShadow -Id $Id

    if ($shadow) {
        $shadow | Remove-CimInstance
    }
}

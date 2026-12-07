function New-VolumeShadow {
    <#
        .SYNOPSIS
            Creates a VSS shadow copy of a volume

        .DESCRIPTION
            The shadow uses the ClientAccessible context: no VSS writers take
            part, so nothing in a guest is frozen and a copy taken from the
            shadow is crash-consistent. The shadow is not released
            automatically, so it must be removed with Remove-VolumeShadow.

        .PARAMETER Volume
            Root of the volume, e.g. "D:\"

        .OUTPUTS
            [CimInstance] The Win32_ShadowCopy, with ID and DeviceObject
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Volume
    )

    $result = Invoke-CimMethod -ClassName Win32_ShadowCopy -MethodName Create -Arguments @{
        Volume  = $Volume
        Context = 'ClientAccessible'
    }

    if ($result.ReturnValue -ne 0) {
        throw "INTERNAL : Creating a shadow copy of $Volume failed with code $($result.ReturnValue)"
    }

    Get-VolumeShadow -Id $result.ShadowID
}

function Get-VolumeShadow {
    <#
        .SYNOPSIS
            Gets a VSS shadow copy by ID

        .PARAMETER Id
            Shadow copy ID, e.g. "{3F2504E0-4F89-11D3-9A0C-0305E82C3301}"

        .OUTPUTS
            [CimInstance] The Win32_ShadowCopy, or nothing if there is none with that ID
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Id
    )

    Get-CimInstance -ClassName Win32_ShadowCopy -Filter "ID='$Id'"
}

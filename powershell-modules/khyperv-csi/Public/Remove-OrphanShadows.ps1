function Remove-OrphanShadows {
    <#
        .SYNOPSIS
            Deletes the shadow copies left behind when the service stopped during a copy

        .DESCRIPTION
            Deletes every shadow that has a marker in MarkerDir, and the
            markers. Shadows without a marker are never touched: they may
            belong to backups or to other software. The service runs this at
            startup, before any copy can start.

        .PARAMETER MarkerDir
            Directory for marker files

        .OUTPUTS
            [string] JSON list of the shadow IDs whose markers were removed
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$MarkerDir
    )

    $removed = @()

    if (Test-Path -LiteralPath $MarkerDir -PathType Container) {
        foreach ($marker in Get-ChildItem -LiteralPath $MarkerDir -File) {
            Remove-Shadow -Id $marker.Name -MarkerDir $MarkerDir
            $removed += $marker.Name
        }
    }

    ConvertTo-Json -InputObject $removed -Compress
}

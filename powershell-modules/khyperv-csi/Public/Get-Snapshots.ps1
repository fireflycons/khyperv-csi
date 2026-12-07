function Get-Snapshots {
    <#
        .SYNOPSIS
            Lists finished snapshots

        .DESCRIPTION
            Snapshot files are named "<name>;<snapshot id>.vhdx", like disks. A
            snapshot is a copy of its source volume's VHDX, so its
            DiskIdentifier is the source volume's ID.

            Returns every snapshot, or those with the given ID or name. A
            missing store holds no snapshots.

        .PARAMETER SnapshotStore
            Directory holding the snapshot files

        .PARAMETER Id
            Snapshot ID to match

        .PARAMETER Name
            Snapshot name to match

        .OUTPUTS
            [string] JSON list of snapshots, with CreationTime in ISO 8601 UTC
    #>
    [CmdletBinding(DefaultParameterSetName = 'All')]
    param (
        [Parameter(Mandatory = $true)]
        [string]$SnapshotStore,

        [Parameter(Mandatory = $true, ParameterSetName = 'ByID')]
        [string]$Id,

        [Parameter(Mandatory = $true, ParameterSetName = 'ByName')]
        [string]$Name
    )

    if (-not (Test-Path -LiteralPath $SnapshotStore -PathType Container)) {
        return '[]'
    }

    $find = @{ PVStore = $SnapshotStore }

    switch ($PSCmdlet.ParameterSetName) {
        'ByID' { $find.Id = $Id }
        'ByName' { $find.Name = $Name }
    }

    $snapshots = foreach ($file in Find-DiskFile @find) {

        $snapshotName, $snapshotId = [IO.Path]::GetFileNameWithoutExtension($file.Name) -split ';', 2
        $vhd = Get-VHD -Path $file.FullName

        [PSCustomObject]@{
            SnapshotId     = $snapshotId
            Name           = $snapshotName
            SourceVolumeId = $vhd.DiskIdentifier
            Size           = $vhd.Size
            CreationTime   = $file.CreationTimeUtc.ToString('o')
        }
    }

    ConvertTo-Json -InputObject @($snapshots) -Compress
}

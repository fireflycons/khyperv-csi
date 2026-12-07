function Confirm-Capacity {
    <#
        .SYNOPSIS
            Checks that the PV store has room for a new file

        .DESCRIPTION
            Throws RESOURCE_EXHAUSTED unless Bytes fit in the store's capacity
            and still leave the headroom New-Disk keeps. The service calls this
            before copying a disk for a snapshot, restore or clone.

        .PARAMETER PVStore
            Directory where PersistentVolume VHDs are stored

        .PARAMETER Bytes
            Space the new file needs
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$PVStore,

        [Parameter(Mandatory = $true)]
        [long]$Bytes
    )

    $freeBytes = Get-CapacityImpl -PVStore $PVStore

    if ($freeBytes -lt $Bytes + (Get-RequiredHeadroom -PVStore $PVStore)) {
        throw "RESOURCE_EXHAUSTED : Insufficient storage"
    }
}

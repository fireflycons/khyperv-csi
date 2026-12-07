function Get-RequiredHeadroom {
    <#
        .SYNOPSIS
            Gets the free space that must remain in the PV store after a disk is created or grown
        .DESCRIPTION
            On the system drive, MinFreeSpace is kept free so as not to starve
            the operating system. Elsewhere only a small margin is kept, to allow
            for block sizing. New-Disk, Resize-Disk and Confirm-Capacity all
            use this, so a disk that could be created at a size can also be
            grown to it.
        .PARAMETER PVStore
            Directory where PersistentVolume VHDs are stored
        .OUTPUTS
            [long] Bytes that must remain free
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$PVStore
    )

    if (Test-IsSystemDrive -Path $PVStore) {
        [long]$script:MinFreeSpace
    }
    else {
        [long]1MB
    }
}

function Get-AttachedStoreDrive {
    <#
        .SYNOPSIS
            Lists SCSI drives attached to any VM whose disk resides in the PV store
        .DESCRIPTION
            Drives whose disks are outside the PV store belong to VMs
            not managed by the CSI and are excluded.
        .PARAMETER PVStore
            Fully resolved path of the PV store directory
        .OUTPUTS
            Hyper-V hard disk drive objects
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$PVStore
    )

    Get-VM |
    ForEach-Object {
        # By VM object, not name: VM names need not be unique
        Get-VMScsiController -VM $_ |
        ForEach-Object {
            $_.Drives |
                Where-Object {
                    $PVStore -eq (Split-Path -Path $_.Path -Parent)
                }
        }
    }
}

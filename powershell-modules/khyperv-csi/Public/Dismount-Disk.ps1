function Dismount-Disk {
    <#
        .SYNOPSIS
            Dismounts a VHD from a Virtual Machine

        .DESCRIPTION
            Dismounts the VHD identified by DiskPath from the given Virtual Machine.
            If the VM doesn't exist, or the disk isn't attached to it, the function
            is a NOOP: CSI requires ControllerUnpublishVolume to succeed when the
            node or volume is already gone.

        .PARAMETER VMName
            Name of a virtual machine

        .PARAMETER VMId
            ID of a virtual machine

        .PARAMETER DiskPath
            Path to a VHD disk file
    #>
    param (
        [Parameter(Mandatory, ParameterSetName = "ByName")]
        [string]$VMName,

        [Parameter(Mandatory, ParameterSetName = "ById")]
        [string]$VMId,

        [Parameter(Mandatory = $true)]
        [string]$DiskPath
    )

    $vm = switch ($PSCmdlet.ParameterSetName) {
        'ByID' {
            Get-VM -Id $VMId -ErrorAction SilentlyContinue
         }
        'ByName' {
            Get-VM -Name $VMName -ErrorAction SilentlyContinue
        }
    }

    if (-not $vm) {
        # A deleted VM has no attachments left to remove.
        return
    }

    $controllers = $vm | Get-VMScsiController

    foreach ($controller in $controllers) {
        $drive = $controller.Drives | Where-Object { $_.Path -eq $DiskPath }

        if ($drive) {
            # Remove the drive object itself. Removing by -VMName would act on
            # every VM with that name, and VM names need not be unique.
            $drive | Remove-VMHardDiskDrive
            return
        }
    }
}


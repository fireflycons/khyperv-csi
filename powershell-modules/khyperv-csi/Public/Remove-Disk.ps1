function Remove-Disk {

    [CmdletBinding(DefaultParameterSetName = 'ByID')]
    param (

        [Parameter(ParameterSetName = 'ByID')]
        [string]$Id,

        [Parameter(ParameterSetName = 'ByName')]
        [string]$Name,

        [Parameter(Mandatory, ParameterSetName = 'ByName')]
        [Parameter(Mandatory, ParameterSetName = 'ByID')]
        [string]$PVStore,

        [Parameter(ParameterSetName = 'ByPath')]
        [string]$Path
    )

    if ($PSCmdlet.ParameterSetName -ne "ByPath") {
        try {
            $PVStore = (Resolve-Path -Path $PVStore).Path
        }
        catch {
            throw "INVALID_ARGUMENT : " + $_.Exception.Message
        }

        if (-not (Test-Path -Path $PVStore -PathType Container)) {
            # Same as disk not found, due to idempotency
            return
        }
    }

    $fullPath = switch ($PSCmdlet.ParameterSetName) {

        'ByPath' { $Path }

        'ByID' {
            Find-DiskFile -PVStore $PVStore -Id $Id |
                Select-Object -ExpandProperty FullName
        }

        'ByName' {
            Find-DiskFile -PVStore $PVStore -Name $Name |
                Select-Object -ExpandProperty FullName
        }
    }

    if ($fullPath -is [array]) {
        throw "INTERNAL : Duplicate disks found"
    }

    # If the file doesn't exist, it's not an error due to idempotency
    if (-not $fullPath -or -not (Test-Path -PathType Leaf -Path $fullPath)) {
        return
    }

    $vhd = Get-VHD -Path $fullPath

    # Get-VHD only sets Attached=True if the VM that has the attachment is running.
    if ($vhd | Select-Object -ExpandProperty Attached) {
        throw "FAILED_PRECONDITION : Disk is attached"
    }

    # Long route: find attachments to VMs that are not running.
    # When removing by path, the store is the directory holding the disk.
    if ($PSCmdlet.ParameterSetName -eq 'ByPath') {
        $PVStore = Split-Path -Path $fullPath -Parent
    }

    $allDisks = Get-DisksImpl -PVStore $PVStore

    if ($allDisks.VHDs | Where-Object { $_.DiskIdentifier -eq $vhd.DiskIdentifier -and $null -ne $_.Host }) {
        throw "FAILED_PRECONDITION : Disk is attached"
    }

    Remove-Item -Path $fullPath | Out-Null
}
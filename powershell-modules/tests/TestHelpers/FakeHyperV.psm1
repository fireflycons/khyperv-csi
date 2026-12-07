<#
    An in-memory model of a Hyper-V host for unit testing khyperv-csi.

    Holds virtual disks, VMs, SCSI controllers, attached drives and storage
    volumes. The Pester mocks registered by Register-FakeHyperVMocks (see
    TestSetup.ps1) delegate to these functions, so tests can arrange state
    with the Add-Fake* functions and then call the module under test.

    Virtual disks are also created as real files so that the module's
    Get-ChildItem based lookups work against TestDrive. As with a real VHDX,
    the disk's identity lives in the file: each file contains its
    DiskIdentifier, so a disk is still found after the module renames it,
    and a file that is not a fake disk is rejected by Get-VHD.

    Objects mirror the properties of the real Hyper-V objects that the
    module reads.
#>

# VHDs keyed by DiskIdentifier, and by path for disks created with -NoFile
$script:Vhds = @{}
$script:FilelessVhds = @{}
$script:VMs = New-Object System.Collections.ArrayList
$script:Controllers = @{}
$script:Volumes = New-Object System.Collections.ArrayList

function Reset-FakeHyperV {
    <#
        .SYNOPSIS
            Clears all fake state
    #>
    $script:Vhds = @{}
    $script:FilelessVhds = @{}
    $script:VMs = New-Object System.Collections.ArrayList
    $script:Controllers = @{}
    $script:Volumes = New-Object System.Collections.ArrayList
}

function Get-PathKey {
    param ([string]$Path)
    $Path.ToLowerInvariant()
}

# --- Virtual hard disks -------------------------------------------------------

function Add-FakeVhd {
    <#
        .SYNOPSIS
            Adds a virtual disk to the fake, creating its file unless -NoFile
        .OUTPUTS
            The fake VHD object
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Path,
        [long]$Size = 1GB,
        [long]$FileSize = 4MB,
        [string]$DiskIdentifier = ([guid]::NewGuid().ToString().ToUpperInvariant()),
        [ValidateSet('Dynamic', 'Fixed')]
        [string]$VhdType = 'Dynamic',
        # Hyper-V's defaults for a dynamic VHDX
        [long]$BlockSize = 32MB,
        [long]$LogicalSectorSize = 512,
        [long]$PhysicalSectorSize = 4096,
        [switch]$NoFile
    )

    $vhd = [PSCustomObject]@{
        Path               = $Path
        Size               = $Size
        FileSize           = $FileSize
        DiskIdentifier     = $DiskIdentifier
        VhdType            = $VhdType
        BlockSize          = $BlockSize
        LogicalSectorSize  = $LogicalSectorSize
        PhysicalSectorSize = $PhysicalSectorSize
        Attached           = $false
    }

    if ($NoFile) {
        $script:FilelessVhds[(Get-PathKey $Path)] = $vhd
    } else {
        $directory = Split-Path -Parent $Path
        if (-not (Test-Path -LiteralPath $directory)) {
            New-Item -ItemType Directory -Path $directory -Force | Out-Null
        }
        Set-Content -LiteralPath $Path -Value $DiskIdentifier -NoNewline
        $script:Vhds[$DiskIdentifier] = $vhd
    }

    $vhd
}

function New-FakeVhd {
    <#
        .SYNOPSIS
            Implements New-VHD: creates a new dynamic disk with a fresh identifier
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Path,
        [long]$Size,
        [long]$BlockSizeBytes = 32MB,
        [long]$LogicalSectorSizeBytes = 512,
        [long]$PhysicalSectorSizeBytes = 4096
    )

    Add-FakeVhd -Path $Path -Size $Size -BlockSize $BlockSizeBytes -LogicalSectorSize $LogicalSectorSizeBytes -PhysicalSectorSize $PhysicalSectorSizeBytes
}

function Get-FakeVhd {
    <#
        .SYNOPSIS
            Implements Get-VHD: returns the disk at the given path, or nothing
        .DESCRIPTION
            Attached is computed as Hyper-V does: true only when the disk is
            attached to a running VM.
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Path
    )

    $vhd = $null
    if (Test-Path -LiteralPath $Path -PathType Leaf) {
        $id = Get-Content -LiteralPath $Path -Raw
        if ($id -and $script:Vhds.ContainsKey($id.Trim())) {
            $vhd = $script:Vhds[$id.Trim()]
            # The file may have been renamed since the disk was created
            $vhd.Path = (Resolve-Path -LiteralPath $Path).Path
        }
    } else {
        $key = Get-PathKey $Path
        if ($script:FilelessVhds.ContainsKey($key)) {
            $vhd = $script:FilelessVhds[$key]
        }
    }

    if (-not $vhd) {
        return
    }

    $vhd.Attached = [bool](
        Get-FakeAttachment -Path $Path |
        Where-Object {
            $vmId = $_.VMId
            $script:VMs | Where-Object { $_.Id -eq $vmId -and $_.State -eq 'Running' }
        }
    )
    $vhd
}

function Set-FakeVhdSize {
    <#
        .SYNOPSIS
            Implements Resize-VHD
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Path,
        [long]$Size
    )

    $vhd = Get-FakeVhd -Path $Path
    if (-not $vhd) {
        throw "Fake: VHD $Path not found"
    }
    $vhd.Size = $Size
}

function Reset-FakeVhdIdentifier {
    <#
        .SYNOPSIS
            Implements Set-VHD -ResetDiskIdentifier: gives the disk a new identifier
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Path
    )

    $vhd = Get-FakeVhd -Path $Path
    if (-not $vhd) {
        throw "Fake: VHD $Path not found"
    }

    $script:Vhds.Remove($vhd.DiskIdentifier)
    $vhd.DiskIdentifier = [guid]::NewGuid().ToString().ToUpperInvariant()
    $script:Vhds[$vhd.DiskIdentifier] = $vhd
    Set-Content -LiteralPath $Path -Value $vhd.DiskIdentifier -NoNewline
}

# --- Virtual machines ------------------------------------------------------------

function Add-FakeVM {
    <#
        .SYNOPSIS
            Adds a VM with the given number of (empty) SCSI controllers
        .OUTPUTS
            The fake VM object
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Name,
        [guid]$Id = [guid]::NewGuid(),
        [int]$ScsiControllerCount = 1,
        [int]$Generation = 2,
        [ValidateSet('Running', 'Off')]
        [string]$State = 'Running'
    )

    $vm = [PSCustomObject]@{
        Name       = $Name
        Id         = $Id
        Path       = "C:\ProgramData\Microsoft\Windows\Hyper-V\$Name"
        Generation = $Generation
        State      = $State
    }
    [void]$script:VMs.Add($vm)

    $controllers = New-Object System.Collections.ArrayList
    for ($i = 0; $i -lt $ScsiControllerCount; $i++) {
        [void]$controllers.Add([PSCustomObject]@{
            VMName           = $Name
            VMId             = $Id
            ControllerType   = 'SCSI'
            ControllerNumber = $i
            Drives           = (New-Object System.Collections.ArrayList)
        })
    }
    $script:Controllers[$Id.ToString()] = $controllers

    $vm
}

function Find-FakeVM {
    <#
        .SYNOPSIS
            Implements Get-VM: by name, by ID, or all VMs when neither is given
    #>
    param (
        [string[]]$Name,
        [object]$Id
    )

    if ($Id) {
        $guid = [guid]"$Id"
        return $script:VMs | Where-Object { $_.Id -eq $guid }
    }

    if ($Name) {
        return $script:VMs | Where-Object { $Name -contains $_.Name }
    }

    $script:VMs
}

# --- Controllers and drives --------------------------------------------------------

function Get-FakeController {
    <#
        .SYNOPSIS
            Implements Get-VMScsiController for a VM given by ID or name
        .DESCRIPTION
            Like the real cmdlet, a name matching several VMs returns the
            controllers of all of them.
    #>
    param (
        [object]$VMId,
        [string]$VMName
    )

    $ids = if ($VMName) {
        Find-FakeVM -Name $VMName | ForEach-Object { "$($_.Id)" }
    } else {
        "$VMId"
    }

    foreach ($key in $ids) {
        if ($script:Controllers.ContainsKey($key)) {
            $script:Controllers[$key]
        }
    }
}

function Add-FakeDrive {
    <#
        .SYNOPSIS
            Implements Add-VMHardDiskDrive: attaches a disk to a controller slot
        .OUTPUTS
            The fake drive object
    #>
    param (
        [Parameter(Mandatory = $true)]
        [object]$VMId,
        [int]$ControllerNumber = 0,
        [Parameter(Mandatory = $true)]
        [string]$Path,
        [int]$ControllerLocation = -1
    )

    $controller = Get-FakeController -VMId $VMId |
        Where-Object { $_.ControllerNumber -eq $ControllerNumber }

    if (-not $controller) {
        throw "Fake: VM $VMId has no SCSI controller $ControllerNumber"
    }

    if ($ControllerLocation -lt 0) {
        $used = @($controller.Drives | ForEach-Object { $_.ControllerLocation })
        $ControllerLocation = 0..63 | Where-Object { $used -notcontains $_ } | Select-Object -First 1
    }

    if ($controller.Drives | Where-Object { $_.ControllerLocation -eq $ControllerLocation }) {
        throw "Fake: controller location $ControllerLocation is in use"
    }

    $drive = [PSCustomObject]@{
        VMName             = $controller.VMName
        VMId               = $controller.VMId
        Path               = $Path
        # Real Hyper-V serialises the ControllerType enum as an integer; 1 = SCSI.
        ControllerType     = 1
        ControllerNumber   = $ControllerNumber
        ControllerLocation = $ControllerLocation
    }
    [void]$controller.Drives.Add($drive)
    $drive
}

function Add-FakeAttachment {
    <#
        .SYNOPSIS
            Test arrangement helper: attaches a disk to a VM by VM name, or by
            VM ID when several VMs share a name
    #>
    param (
        [string]$VMName,
        [object]$VMId,
        [Parameter(Mandatory = $true)]
        [string]$Path,
        [int]$ControllerNumber = 0,
        [int]$ControllerLocation = -1
    )

    $vm = if ($VMId) {
        Find-FakeVM -Id $VMId
    } else {
        Find-FakeVM -Name $VMName | Select-Object -First 1
    }
    if (-not $vm) {
        throw "Fake: VM $VMName$VMId not found"
    }

    Add-FakeDrive -VMId $vm.Id -ControllerNumber $ControllerNumber -Path $Path -ControllerLocation $ControllerLocation
}

function Remove-FakeDrive {
    <#
        .SYNOPSIS
            Implements Remove-VMHardDiskDrive
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$VMName,
        [int]$ControllerNumber,
        [int]$ControllerLocation
    )

    $controller = Get-FakeController -VMName $VMName |
        Where-Object { $_.ControllerNumber -eq $ControllerNumber }

    $drive = $controller.Drives | Where-Object { $_.ControllerLocation -eq $ControllerLocation }
    if (-not $drive) {
        throw "Fake: no drive at $VMName controller $ControllerNumber location $ControllerLocation"
    }
    $controller.Drives.Remove($drive)
}

function Get-FakeAttachment {
    <#
        .SYNOPSIS
            Returns all drives across all VMs, optionally only those for the given disk path
    #>
    param (
        [string]$Path
    )

    foreach ($controllers in $script:Controllers.Values) {
        foreach ($controller in $controllers) {
            foreach ($drive in $controller.Drives) {
                if (-not $Path -or (Get-PathKey $drive.Path) -eq (Get-PathKey $Path)) {
                    $drive
                }
            }
        }
    }
}

# --- Storage volumes ----------------------------------------------------------------

function Add-FakeVolume {
    <#
        .SYNOPSIS
            Adds a storage volume as returned by Get-Volume
    #>
    param (
        [AllowEmptyString()]
        [string]$DriveLetter,
        [long]$SizeRemaining = 100GB,
        [string]$DriveType = 'Fixed'
    )

    $volume = [PSCustomObject]@{
        DriveLetter   = $DriveLetter
        DriveType     = $DriveType
        SizeRemaining = $SizeRemaining
    }
    [void]$script:Volumes.Add($volume)
    $volume
}

function Get-FakeVolume {
    <#
        .SYNOPSIS
            Implements Get-Volume
    #>
    $script:Volumes
}

Export-ModuleMember -Function @(
    'Reset-FakeHyperV',
    'Add-FakeVhd', 'New-FakeVhd', 'Get-FakeVhd', 'Set-FakeVhdSize', 'Reset-FakeVhdIdentifier',
    'Add-FakeVM', 'Find-FakeVM',
    'Get-FakeController', 'Add-FakeDrive', 'Add-FakeAttachment', 'Remove-FakeDrive', 'Get-FakeAttachment',
    'Add-FakeVolume', 'Get-FakeVolume'
)

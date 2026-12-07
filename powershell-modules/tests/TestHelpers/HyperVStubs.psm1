<#
    Stand-ins for the Hyper-V and Storage module cmdlets used by khyperv-csi.

    Pester can only mock commands that exist. These stubs give the cmdlets
    an existence (with parameter names, types and pipeline bindings that
    mirror the real cmdlets) on machines without Hyper-V, such as Linux CI.
    Each stub throws if called, so any call that a test forgets to mock
    fails loudly instead of touching a real hypervisor.

    Functions take precedence over cmdlets, so these stubs shadow the real
    cmdlets even on a Windows machine with Hyper-V installed.
#>

# Resize-Disk catches [Microsoft.HyperV.PowerShell.VirtualizationException].
# Without the Hyper-V assembly that type does not exist, and PowerShell fails
# with "Unable to find type" when it evaluates the catch clause. Define a
# stand-in that tests can throw. Like the real type, it has no public
# constructor, so tests build both the same way (see Resize-Disk tests).
if (-not ('Microsoft.HyperV.PowerShell.VirtualizationException' -as [type])) {
    Add-Type -TypeDefinition @'
namespace Microsoft.HyperV.PowerShell
{
    public class VirtualizationException : System.Exception
    {
        private VirtualizationException()
        {
        }
    }
}
'@
}

function Write-StubError {
    param ([string]$Name)
    throw "Stub $Name was not mocked"
}

# --- Hyper-V: VMs ----------------------------------------------------------

function Get-VM {
    [CmdletBinding()]
    param (
        [Parameter(Position = 0)]
        [string[]]$Name,
        [Nullable[guid]]$Id
    )
    Write-StubError 'Get-VM'
}

function New-VM {
    [CmdletBinding()]
    param (
        [string]$Name,
        [string]$Path,
        [int16]$Generation,
        [long]$MemoryStartupBytes,
        [switch]$NoVHD
    )
    Write-StubError 'New-VM'
}

function Set-VMProcessor {
    [CmdletBinding()]
    param (
        [string[]]$VMName,
        [long]$Count
    )
    Write-StubError 'Set-VMProcessor'
}

# --- Hyper-V: virtual hard disks --------------------------------------------

function Get-VHD {
    [CmdletBinding()]
    param (
        [Parameter(Position = 0, ValueFromPipelineByPropertyName = $true)]
        [Alias('FullName')]
        [string[]]$Path
    )
    process {
        Write-StubError 'Get-VHD'
    }
}

function New-VHD {
    [CmdletBinding()]
    param (
        [Parameter(Position = 0)]
        [string[]]$Path,
        [uint64]$SizeBytes,
        [switch]$Dynamic,
        [uint32]$BlockSizeBytes,
        [uint32]$LogicalSectorSizeBytes,
        [uint32]$PhysicalSectorSizeBytes
    )
    Write-StubError 'New-VHD'
}

function Set-VHD {
    [CmdletBinding()]
    param (
        [Parameter(Position = 0)]
        [string]$Path,
        [switch]$ResetDiskIdentifier,
        [switch]$Force
    )
    Write-StubError 'Set-VHD'
}

function Resize-VHD {
    [CmdletBinding()]
    param (
        [Parameter(Position = 0)]
        [string[]]$Path,
        [uint64]$SizeBytes
    )
    Write-StubError 'Resize-VHD'
}

# --- Hyper-V: controllers and drives ----------------------------------------

function Get-VMScsiController {
    [CmdletBinding()]
    param (
        [Parameter(ValueFromPipeline = $true)]
        [object[]]$VM,
        [string[]]$VMName,
        [int]$ControllerNumber
    )
    process {
        Write-StubError 'Get-VMScsiController'
    }
}

function Add-VMScsiController {
    [CmdletBinding()]
    param (
        [string[]]$VMName
    )
    Write-StubError 'Add-VMScsiController'
}

function Add-VMHardDiskDrive {
    [CmdletBinding()]
    param (
        [Parameter(ValueFromPipeline = $true)]
        [object]$VMDriveController,
        [string[]]$VMName,
        [string]$Path,
        [string]$ControllerType,
        [int]$ControllerNumber,
        [int]$ControllerLocation,
        [switch]$Passthru
    )
    process {
        Write-StubError 'Add-VMHardDiskDrive'
    }
}

function Remove-VMHardDiskDrive {
    [CmdletBinding()]
    param (
        [Parameter(ValueFromPipeline = $true)]
        [object[]]$VMHardDiskDrive,
        [string[]]$VMName,
        [string]$ControllerType,
        [int]$ControllerNumber,
        [int]$ControllerLocation
    )
    process {
        Write-StubError 'Remove-VMHardDiskDrive'
    }
}

function Get-VMDvdDrive {
    [CmdletBinding()]
    param (
        [string[]]$VMName
    )
    Write-StubError 'Get-VMDvdDrive'
}

function Remove-VMDvdDrive {
    # SupportsShouldProcess gives the stub a -Confirm parameter, as the real cmdlet has.
    [Diagnostics.CodeAnalysis.SuppressMessageAttribute('PSShouldProcess', '', Justification = 'Stub only')]
    [CmdletBinding(SupportsShouldProcess = $true)]
    param (
        [string]$VMName,
        [int]$ControllerNumber,
        [int]$ControllerLocation
    )
    Write-StubError 'Remove-VMDvdDrive'
}

# --- Hyper-V: networking -----------------------------------------------------

function Get-VMSwitch {
    [CmdletBinding()]
    param (
        [Parameter(Position = 0)]
        [string[]]$Name
    )
    Write-StubError 'Get-VMSwitch'
}

function Add-VMNetworkAdapter {
    [CmdletBinding()]
    param (
        [string[]]$VMName,
        [string]$SwitchName,
        [string]$Name
    )
    Write-StubError 'Add-VMNetworkAdapter'
}

# --- Storage -----------------------------------------------------------------

function Get-Volume {
    [CmdletBinding()]
    param ()
    Write-StubError 'Get-Volume'
}

# --- CIM (used for VSS shadow copies) ----------------------------------------
# Exported only where the real cmdlets don't exist, i.e. off Windows. On
# Windows the real ones stay visible, because Windows PowerShell 5.1 reads a
# drive's free space (Get-FreeSpace) through Get-CimInstance; tests mock them.

function Invoke-CimMethod {
    [CmdletBinding()]
    param (
        [string]$ClassName,
        [string]$MethodName,
        [System.Collections.IDictionary]$Arguments
    )
    Write-StubError 'Invoke-CimMethod'
}

function Get-CimInstance {
    [CmdletBinding()]
    param (
        [string]$ClassName,
        [string]$Filter
    )
    Write-StubError 'Get-CimInstance'
}

function Remove-CimInstance {
    [CmdletBinding()]
    param (
        [Parameter(ValueFromPipeline = $true)]
        [object]$InputObject
    )
    process {
        Write-StubError 'Remove-CimInstance'
    }
}

$exports = @(
    'Get-VM', 'New-VM', 'Set-VMProcessor',
    'Get-VHD', 'New-VHD', 'Set-VHD', 'Resize-VHD',
    'Get-VMScsiController', 'Add-VMScsiController',
    'Add-VMHardDiskDrive', 'Remove-VMHardDiskDrive',
    'Get-VMDvdDrive', 'Remove-VMDvdDrive',
    'Get-VMSwitch', 'Add-VMNetworkAdapter',
    'Get-Volume'
)

foreach ($cim in 'Invoke-CimMethod', 'Get-CimInstance', 'Remove-CimInstance') {
    if (-not (Get-Command -Name $cim -CommandType Cmdlet -ErrorAction SilentlyContinue)) {
        $exports += $cim
    }
}

Export-ModuleMember -Function $exports

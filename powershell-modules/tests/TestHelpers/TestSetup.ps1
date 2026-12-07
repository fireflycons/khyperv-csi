<#
    Common setup for khyperv-csi Pester tests. Dot-source from BeforeAll:

        BeforeAll {
            . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
        }

    Imports, in order:
      1. HyperVStubs - so Hyper-V and Storage cmdlets exist and can be mocked
      2. FakeHyperV  - in-memory Hyper-V state used by the mocks
      3. khyperv-csi - the module under test, imported from its .psm1 because
         the manifest requires the real Hyper-V module. The PV prefix gives the
         same command names that the Go service calls (Get-PVDisk etc.).

    Must remain Windows PowerShell 5.1 compatible.
#>

$script:ModuleName = 'khyperv-csi'
$helpersDirectory = $PSScriptRoot
$moduleDirectory = Join-Path (Split-Path -Parent (Split-Path -Parent $helpersDirectory)) $script:ModuleName

Import-Module (Join-Path $helpersDirectory 'HyperVStubs.psm1') -Force -DisableNameChecking
Import-Module (Join-Path $helpersDirectory 'FakeHyperV.psm1') -Force -DisableNameChecking
Import-Module (Join-Path $moduleDirectory "$($script:ModuleName).psm1") -Prefix PV -Force -DisableNameChecking

function New-TestStore {
    <#
        .SYNOPSIS
            Creates an empty PV store directory under TestDrive and returns its full path
        .DESCRIPTION
            TestDrive persists across the tests in a Describe block while the fake
            is reset per test, so each store gets a unique directory to avoid
            seeing disk files left over from earlier tests.
    #>
    param (
        [string]$Name = ('store-' + [guid]::NewGuid().ToString('N'))
    )

    $path = Join-Path $TestDrive $Name
    New-Item -ItemType Directory -Path $path -Force | Out-Null
    (Resolve-Path -Path $path).Path
}

function New-TestDiskPath {
    <#
        .SYNOPSIS
            Builds a disk path in the "<name>;<id>.vhdx" form the module uses
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Store,
        [Parameter(Mandatory = $true)]
        [string]$Name,
        [Parameter(Mandatory = $true)]
        [string]$Id,
        [string]$Extension = '.vhdx'
    )

    Join-Path $Store ($Name + ';' + $Id + $Extension)
}

function Add-TestDisk {
    <#
        .SYNOPSIS
            Adds a named disk to the fake and the store directory, returning the fake VHD
    #>
    param (
        [Parameter(Mandatory = $true)]
        [string]$Store,
        [Parameter(Mandatory = $true)]
        [string]$Name,
        [long]$Size = 1GB,
        [long]$FileSize = 4MB,
        [string]$Id = ([guid]::NewGuid().ToString().ToUpperInvariant())
    )

    $path = New-TestDiskPath -Store $Store -Name $Name -Id $Id
    FakeHyperV\Add-FakeVhd -Path $path -Size $Size -FileSize $FileSize -DiskIdentifier $Id
}

function Register-FakeHyperVMocks {
    <#
        .SYNOPSIS
            Mocks every Hyper-V and Storage cmdlet used by the module, backed by FakeHyperV
        .DESCRIPTION
            Call from BeforeEach (after Reset-FakeHyperV) or BeforeAll.
            Behaviour on missing objects follows the real cmdlets under the
            module's $ErrorActionPreference = 'Stop':
              - Get-VM returns nothing, or throws when -ErrorAction Stop is passed
              - Get-VHD throws
    #>

    Mock -ModuleName khyperv-csi Get-VM {
        $vms = FakeHyperV\Find-FakeVM -Name $Name -Id $Id
        if (-not $vms -and ($Name -or $Id)) {
            if ($PesterBoundParameters['ErrorAction'] -eq 'Stop') {
                throw "Hyper-V was unable to find a virtual machine with name '$Name' or id '$Id'."
            }
            return
        }
        $vms
    }

    Mock -ModuleName khyperv-csi Get-VHD {
        foreach ($p in $Path) {
            $vhd = FakeHyperV\Get-FakeVhd -Path $p
            if (-not $vhd) {
                throw "Getting the virtual hard disk '$p' failed: The system cannot find the file specified."
            }
            $vhd
        }
    }

    Mock -ModuleName khyperv-csi New-VHD {
        $fakeParams = @{ Path = $Path[0]; Size = $SizeBytes }
        foreach ($name in 'BlockSizeBytes', 'LogicalSectorSizeBytes', 'PhysicalSectorSizeBytes') {
            if ($PesterBoundParameters.ContainsKey($name)) {
                $fakeParams[$name] = $PesterBoundParameters[$name]
            }
        }
        FakeHyperV\New-FakeVhd @fakeParams
    }

    Mock -ModuleName khyperv-csi Set-VHD {
        if ($PesterBoundParameters.ContainsKey('ResetDiskIdentifier')) {
            FakeHyperV\Reset-FakeVhdIdentifier -Path $Path
        }
    }

    Mock -ModuleName khyperv-csi Resize-VHD {
        FakeHyperV\Set-FakeVhdSize -Path $Path[0] -Size $SizeBytes
    }

    # Mock bodies test $PesterBoundParameters, not the parameter variable: an
    # unbound parameter is not defined in the mock body, so a name like $VM
    # would resolve to a variable of that name in the calling function.
    Mock -ModuleName khyperv-csi Get-VMScsiController {
        if ($PesterBoundParameters.ContainsKey('VM')) {
            foreach ($v in $VM) {
                FakeHyperV\Get-FakeController -VMId $v.Id
            }
        } else {
            foreach ($n in $VMName) {
                FakeHyperV\Get-FakeController -VMName $n
            }
        }
    }

    Mock -ModuleName khyperv-csi Add-VMHardDiskDrive {
        $drive = FakeHyperV\Add-FakeDrive -VMId $VMDriveController.VMId -ControllerNumber $VMDriveController.ControllerNumber -Path $Path -ControllerLocation $ControllerLocation
        if ($PesterBoundParameters.ContainsKey('Passthru')) {
            $drive
        }
    }

    Mock -ModuleName khyperv-csi Remove-VMHardDiskDrive {
        if ($PesterBoundParameters.ContainsKey('VMHardDiskDrive')) {
            foreach ($d in $VMHardDiskDrive) {
                FakeHyperV\Remove-FakeDrive -VMName $d.VMName -ControllerNumber $d.ControllerNumber -ControllerLocation $d.ControllerLocation
            }
        } else {
            FakeHyperV\Remove-FakeDrive -VMName $VMName[0] -ControllerNumber $ControllerNumber -ControllerLocation $ControllerLocation
        }
    }

    Mock -ModuleName khyperv-csi Get-Volume {
        FakeHyperV\Get-FakeVolume
    }
}

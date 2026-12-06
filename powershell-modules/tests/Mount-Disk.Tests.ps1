BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')

    function Add-FillerDrives {
        # Occupies controller slots with drives for disks outside the store
        param (
            [string]$VMName,
            [int]$ControllerNumber,
            [int[]]$Locations
        )
        foreach ($location in $Locations) {
            FakeHyperV\Add-FakeAttachment -VMName $VMName -ControllerNumber $ControllerNumber -ControllerLocation $location `
                -Path (Join-Path $TestDrive "filler-$ControllerNumber-$location.vhdx") | Out-Null
        }
    }
}

Describe 'Mount-PVDisk' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
        $store = New-TestStore
        $disk = Add-TestDisk -Store $store -Name 'pvc-1'
        $vm = FakeHyperV\Add-FakeVM -Name 'node-1'
    }

    It 'attaches the disk at location 0 of the first controller and returns the drive as JSON' {
        $result = Mount-PVDisk -VMId $vm.Id.ToString() -DiskPath $disk.Path | ConvertFrom-Json

        $result.Path | Should -Be $disk.Path
        $result.ControllerNumber | Should -Be 0
        $result.ControllerLocation | Should -Be 0
        $result.ControllerType | Should -Be 1
        $result.VMId | Should -Be $vm.Id.ToString()
        @(FakeHyperV\Get-FakeAttachment -Path $disk.Path).Count | Should -Be 1
    }

    It 'attaches by VM name' {
        Mount-PVDisk -VMName 'node-1' -DiskPath $disk.Path | Out-Null

        @(FakeHyperV\Get-FakeAttachment -Path $disk.Path).Count | Should -Be 1
    }

    It 'returns the existing drive without attaching again when already attached to the VM' {
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $disk.Path -ControllerLocation 5 | Out-Null

        $result = Mount-PVDisk -VMId $vm.Id.ToString() -DiskPath $disk.Path | ConvertFrom-Json

        $result.ControllerLocation | Should -Be 5
        Should -Invoke -ModuleName khyperv-csi Add-VMHardDiskDrive -Times 0 -Exactly
    }

    It 'uses the first free location on the controller' -TestCases @(
        @{ Used = @(0, 1); Expected = 2 }
        @{ Used = @(0, 2); Expected = 1 }
        @{ Used = @(1); Expected = 0 }
    ) {
        Add-FillerDrives -VMName 'node-1' -ControllerNumber 0 -Locations $Used

        $result = Mount-PVDisk -VMId $vm.Id.ToString() -DiskPath $disk.Path | ConvertFrom-Json

        $result.ControllerLocation | Should -Be $Expected
    }

    It 'moves to the next controller when the first is full' {
        FakeHyperV\Reset-FakeHyperV
        $disk = Add-TestDisk -Store $store -Name 'pvc-1'
        $vm = FakeHyperV\Add-FakeVM -Name 'node-1' -ScsiControllerCount 2
        Add-FillerDrives -VMName 'node-1' -ControllerNumber 0 -Locations (0..63)

        $result = Mount-PVDisk -VMId $vm.Id.ToString() -DiskPath $disk.Path | ConvertFrom-Json

        $result.ControllerNumber | Should -Be 1
        $result.ControllerLocation | Should -Be 0
    }

    It 'throws RESOURCE_EXHAUSTED when every controller is full' {
        Add-FillerDrives -VMName 'node-1' -ControllerNumber 0 -Locations (0..63)

        { Mount-PVDisk -VMId $vm.Id.ToString() -DiskPath $disk.Path } |
            Should -Throw -ExpectedMessage 'RESOURCE_EXHAUSTED :*'
    }

    It 'throws RESOURCE_EXHAUSTED when the VM has no SCSI controller' {
        $bare = FakeHyperV\Add-FakeVM -Name 'bare' -ScsiControllerCount 0

        { Mount-PVDisk -VMId $bare.Id.ToString() -DiskPath $disk.Path } |
            Should -Throw -ExpectedMessage 'RESOURCE_EXHAUSTED :*'
    }

    It 'throws NOT_FOUND for an unknown VM' {
        { Mount-PVDisk -VMId ([guid]::NewGuid().ToString()) -DiskPath $disk.Path } |
            Should -Throw -ExpectedMessage 'NOT_FOUND :*'
    }

    It 'throws FAILED_PRECONDITION when Hyper-V reports the disk is already connected' {
        Mock -ModuleName khyperv-csi Add-VMHardDiskDrive { throw 'The disk is already connected to the virtual machine.' }

        { Mount-PVDisk -VMId $vm.Id.ToString() -DiskPath $disk.Path } |
            Should -Throw -ExpectedMessage 'FAILED_PRECONDITION :*'
    }

    It 'throws INTERNAL for other attach failures' {
        Mock -ModuleName khyperv-csi Add-VMHardDiskDrive { throw 'something else' }

        { Mount-PVDisk -VMId $vm.Id.ToString() -DiskPath $disk.Path } |
            Should -Throw -ExpectedMessage 'INTERNAL : something else'
    }

    It 'throws FAILED_PRECONDITION when the disk is attached to another VM that is <State>' -TestCases @(
        @{ State = 'Running' }
        @{ State = 'Off' }
    ) {
        FakeHyperV\Add-FakeVM -Name 'node-2' -State $State | Out-Null
        FakeHyperV\Add-FakeAttachment -VMName 'node-2' -Path $disk.Path | Out-Null

        { Mount-PVDisk -VMId $vm.Id.ToString() -DiskPath $disk.Path } |
            Should -Throw -ExpectedMessage 'FAILED_PRECONDITION : Disk is attached to another VM (node-2)'
        Should -Invoke -ModuleName khyperv-csi Add-VMHardDiskDrive -Times 0 -Exactly
    }

    It 'attaches when another VM has a different disk from the store' {
        $other = Add-TestDisk -Store $store -Name 'pvc-2'
        FakeHyperV\Add-FakeVM -Name 'node-2' | Out-Null
        FakeHyperV\Add-FakeAttachment -VMName 'node-2' -Path $other.Path | Out-Null

        Mount-PVDisk -VMId $vm.Id.ToString() -DiskPath $disk.Path | Out-Null

        @(FakeHyperV\Get-FakeAttachment -Path $disk.Path).Count | Should -Be 1
    }
}

BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Dismount-PVDisk' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
        $store = New-TestStore
        $disk = Add-TestDisk -Store $store -Name 'pvc-1'
        $vm = FakeHyperV\Add-FakeVM -Name 'node-1' -ScsiControllerCount 2
    }

    It 'detaches the disk' {
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $disk.Path | Out-Null

        Dismount-PVDisk -VMId $vm.Id.ToString() -DiskPath $disk.Path

        @(FakeHyperV\Get-FakeAttachment -Path $disk.Path).Count | Should -Be 0
    }

    It 'detaches by VM name' {
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $disk.Path | Out-Null

        Dismount-PVDisk -VMName 'node-1' -DiskPath $disk.Path

        @(FakeHyperV\Get-FakeAttachment -Path $disk.Path).Count | Should -Be 0
    }

    It 'detaches from the controller and location the disk is on' {
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path (Join-Path $TestDrive 'other.vhdx') -ControllerNumber 1 -ControllerLocation 0 | Out-Null
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $disk.Path -ControllerNumber 1 -ControllerLocation 3 | Out-Null

        Dismount-PVDisk -VMId $vm.Id.ToString() -DiskPath $disk.Path

        Should -Invoke -ModuleName khyperv-csi Remove-VMHardDiskDrive -Times 1 -Exactly -ParameterFilter {
            $ControllerNumber -eq 1 -and $ControllerLocation -eq 3
        }
        @(FakeHyperV\Get-FakeAttachment).Count | Should -Be 1
    }

    It 'succeeds without change when the disk is not attached' {
        { Dismount-PVDisk -VMId $vm.Id.ToString() -DiskPath $disk.Path } | Should -Not -Throw

        Should -Invoke -ModuleName khyperv-csi Remove-VMHardDiskDrive -Times 0 -Exactly
    }

    # Known bug, fixed by plan step 10: CSI requires ControllerUnpublishVolume
    # to succeed when the node no longer exists.
    It 'succeeds when the VM does not exist' -Tag 'KnownBug' -Skip {
        { Dismount-PVDisk -VMId ([guid]::NewGuid().ToString()) -DiskPath $disk.Path } | Should -Not -Throw
    }
}

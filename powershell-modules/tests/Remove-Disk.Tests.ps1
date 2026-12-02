BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Remove-PVDisk' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
        $store = New-TestStore
        $disk = Add-TestDisk -Store $store -Name 'pvc-1'
    }

    It 'deletes the disk file by ID' {
        Remove-PVDisk -PVStore $store -Id $disk.DiskIdentifier

        Test-Path -LiteralPath $disk.Path | Should -BeFalse
    }

    It 'deletes the disk file by name' {
        Remove-PVDisk -PVStore $store -Name 'pvc-1'

        Test-Path -LiteralPath $disk.Path | Should -BeFalse
    }

    # Known bug, fixed by plan step 3: the ByPath parameter set passes an empty
    # PVStore to Get-DisksImpl, which fails parameter binding.
    It 'deletes the disk file by path' -Tag 'KnownBug' -Skip {
        Remove-PVDisk -Path $disk.Path

        Test-Path -LiteralPath $disk.Path | Should -BeFalse
    }

    It 'leaves other disks alone' {
        $other = Add-TestDisk -Store $store -Name 'pvc-2'

        Remove-PVDisk -PVStore $store -Id $disk.DiskIdentifier

        Test-Path -LiteralPath $other.Path | Should -BeTrue
    }

    It 'succeeds without error when the disk does not exist' {
        { Remove-PVDisk -PVStore $store -Id ([guid]::NewGuid().ToString()) } | Should -Not -Throw
    }

    It 'throws FAILED_PRECONDITION when attached to a running VM' {
        FakeHyperV\Add-FakeVM -Name 'node-1' -State Running | Out-Null
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $disk.Path | Out-Null

        { Remove-PVDisk -PVStore $store -Id $disk.DiskIdentifier } |
            Should -Throw -ExpectedMessage 'FAILED_PRECONDITION :*'
        Test-Path -LiteralPath $disk.Path | Should -BeTrue
    }

    It 'throws FAILED_PRECONDITION when attached to a VM that is off' {
        FakeHyperV\Add-FakeVM -Name 'node-1' -State Off | Out-Null
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $disk.Path | Out-Null

        { Remove-PVDisk -PVStore $store -Id $disk.DiskIdentifier } |
            Should -Throw -ExpectedMessage 'FAILED_PRECONDITION :*'
        Test-Path -LiteralPath $disk.Path | Should -BeTrue
    }

    It 'throws INTERNAL when two disks match the name' {
        Add-TestDisk -Store $store -Name 'pvc-1' | Out-Null

        { Remove-PVDisk -PVStore $store -Name 'pvc-1' } |
            Should -Throw -ExpectedMessage 'INTERNAL :*'
    }

    # Known bug, fixed by plan step 3: the ID is used in a -ilike wildcard match,
    # so '*' matches every disk and deletes it when it is the only one.
    It 'does not treat the ID as a wildcard' -Tag 'KnownBug' -Skip {
        { Remove-PVDisk -PVStore $store -Id '*' } | Should -Not -Throw

        Test-Path -LiteralPath $disk.Path | Should -BeTrue
    }

    # Known bug, fixed by plan step 3: the attached check for VMs that are off
    # compares against $Id, which is empty when removing by name or path.
    It 'throws FAILED_PRECONDITION by name when attached to a VM that is off' -Tag 'KnownBug' -Skip {
        FakeHyperV\Add-FakeVM -Name 'node-1' -State Off | Out-Null
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $disk.Path | Out-Null

        { Remove-PVDisk -PVStore $store -Name 'pvc-1' } |
            Should -Throw -ExpectedMessage 'FAILED_PRECONDITION :*'
    }
}

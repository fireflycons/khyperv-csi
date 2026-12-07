BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'New-PVDisk' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
        Mock -ModuleName khyperv-csi Get-FreeSpace { 100GB }
        Mock -ModuleName khyperv-csi Test-IsSystemDrive { $false }
        $store = New-TestStore
    }

    It 'creates a disk file named "name;id" and returns the disk as JSON' {
        $result = New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.vhdx' | ConvertFrom-Json

        $result.Size | Should -Be 1GB
        $result.DiskIdentifier | Should -Not -BeNullOrEmpty
        $expectedPath = New-TestDiskPath -Store $store -Name 'pvc-1' -Id $result.DiskIdentifier
        $result.Path | Should -Be $expectedPath
        Test-Path -LiteralPath $expectedPath | Should -BeTrue
    }

    It 'leaves no temporary file behind' {
        New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.vhdx' | Out-Null

        @(Get-ChildItem -Path $store).Count | Should -Be 1
    }

    It 'creates a dynamic disk' {
        New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.vhdx' | Out-Null

        Should -Invoke -ModuleName khyperv-csi New-VHD -Times 1 -Exactly -ParameterFilter { $Dynamic }
    }

    It 'passes the given options to New-VHD' {
        $result = New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.vhdx' `
            -BlockSizeBytes 1MB -LogicalSectorSizeBytes 4096 -PhysicalSectorSizeBytes 4096 | ConvertFrom-Json

        Should -Invoke -ModuleName khyperv-csi New-VHD -Times 1 -Exactly -ParameterFilter {
            $Dynamic -and $BlockSizeBytes -eq 1MB -and $LogicalSectorSizeBytes -eq 4096 -and $PhysicalSectorSizeBytes -eq 4096
        }
        $result.BlockSize | Should -Be 1MB
        $result.LogicalSectorSize | Should -Be 4096
        $result.PhysicalSectorSize | Should -Be 4096
    }

    It 'leaves options that are not given to Hyper-V' {
        New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.vhdx' -LogicalSectorSizeBytes 4096 | Out-Null

        Should -Invoke -ModuleName khyperv-csi New-VHD -Times 1 -Exactly -ParameterFilter {
            $LogicalSectorSizeBytes -eq 4096 -and
            -not $PesterBoundParameters.ContainsKey('BlockSizeBytes') -and
            -not $PesterBoundParameters.ContainsKey('PhysicalSectorSizeBytes')
        }
    }

    It 'rejects an unsupported sector size' {
        { New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.vhdx' -LogicalSectorSizeBytes 1024 } |
            Should -Throw
    }

    It 'returns the existing disk when called again with the same options' {
        $id = [guid]::NewGuid().ToString().ToUpperInvariant()
        FakeHyperV\Add-FakeVhd -Path (New-TestDiskPath -Store $store -Name 'pvc-1' -Id $id) -Size 1GB -DiskIdentifier $id -LogicalSectorSize 4096 | Out-Null

        $result = New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.vhdx' -LogicalSectorSizeBytes 4096 | ConvertFrom-Json

        $result.DiskIdentifier | Should -Be $id
        Should -Invoke -ModuleName khyperv-csi New-VHD -Times 0 -Exactly
    }

    It 'throws ALREADY_EXISTS when a disk with the same name has different options' {
        Add-TestDisk -Store $store -Name 'pvc-1' -Size 1GB | Out-Null

        { New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.vhdx' -LogicalSectorSizeBytes 4096 } |
            Should -Throw -ExpectedMessage 'ALREADY_EXISTS :*'
    }

    It 'raises a size below the minimum to the minimum' {
        $result = New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1MB -VHDType '.vhdx' | ConvertFrom-Json

        $result.Size | Should -Be 5MB
    }

    It 'returns the existing disk when called again with the same size' {
        $existing = Add-TestDisk -Store $store -Name 'pvc-1' -Size 1GB

        $result = New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.vhdx' | ConvertFrom-Json

        $result.DiskIdentifier | Should -Be $existing.DiskIdentifier
        Should -Invoke -ModuleName khyperv-csi New-VHD -Times 0 -Exactly
    }

    It 'throws ALREADY_EXISTS when a disk with the same name has a different size' {
        Add-TestDisk -Store $store -Name 'pvc-1' -Size 1GB | Out-Null

        { New-PVDisk -Name 'pvc-1' -PVStore $store -Size 2GB -VHDType '.vhdx' } |
            Should -Throw -ExpectedMessage 'ALREADY_EXISTS :*'
    }

    It 'throws RESOURCE_EXHAUSTED when there is not enough free space' {
        Mock -ModuleName khyperv-csi Get-FreeSpace { 1GB }

        { New-PVDisk -Name 'pvc-1' -PVStore $store -Size 2GB -VHDType '.vhdx' } |
            Should -Throw -ExpectedMessage 'RESOURCE_EXHAUSTED :*'
    }

    It 'counts space not yet claimed by existing dynamic disks as used' {
        Mock -ModuleName khyperv-csi Get-FreeSpace { 10GB }
        Add-TestDisk -Store $store -Name 'big' -Size 9GB -FileSize 1GB | Out-Null

        { New-PVDisk -Name 'pvc-1' -PVStore $store -Size 3GB -VHDType '.vhdx' } |
            Should -Throw -ExpectedMessage 'RESOURCE_EXHAUSTED :*'
    }

    Context 'Free space headroom' {

        BeforeEach {
            Mock -ModuleName khyperv-csi Get-FreeSpace { 2GB }
        }

        It 'keeps 5GB free on the system drive' {
            Mock -ModuleName khyperv-csi Test-IsSystemDrive { $true }

            { New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.vhdx' } |
                Should -Throw -ExpectedMessage 'RESOURCE_EXHAUSTED :*'
        }

        It 'only needs a small margin on other drives' {
            $result = New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.vhdx' | ConvertFrom-Json

            $result.Size | Should -Be 1GB
        }
    }

    It 'throws INTERNAL when New-VHD fails' {
        Mock -ModuleName khyperv-csi New-VHD { throw 'disk creation failed' }

        { New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.vhdx' } |
            Should -Throw -ExpectedMessage 'INTERNAL : disk creation failed'
    }

    It 'throws INVALID_ARGUMENT when the store does not exist' {
        { New-PVDisk -Name 'pvc-1' -PVStore (Join-Path $TestDrive 'no-such-store') -Size 1GB -VHDType '.vhdx' } |
            Should -Throw -ExpectedMessage 'INVALID_ARGUMENT :*'
    }

    It 'rejects an unsupported disk type' {
        { New-PVDisk -Name 'pvc-1' -PVStore $store -Size 1GB -VHDType '.iso' } |
            Should -Throw
    }
}

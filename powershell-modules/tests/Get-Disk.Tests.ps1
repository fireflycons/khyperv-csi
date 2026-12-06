BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Get-PVDisk' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
        $store = New-TestStore
        $disk = Add-TestDisk -Store $store -Name 'pvc-1' -Size 2GB
    }

    Context 'By ID' {

        It 'returns the disk as JSON with the fields the Go models read' {
            $json = Get-PVDisk -PVStore $store -Id $disk.DiskIdentifier -AsJson

            $result = $json | ConvertFrom-Json
            $result.DiskIdentifier | Should -Be $disk.DiskIdentifier
            $result.Path | Should -Be $disk.Path
            $result.Size | Should -Be 2GB
        }

        It 'returns the object when -AsJson is not given' {
            $result = Get-PVDisk -PVStore $store -Id $disk.DiskIdentifier

            $result | Should -Not -BeOfType [string]
            $result.DiskIdentifier | Should -Be $disk.DiskIdentifier
        }

        It 'throws NOT_FOUND for an unknown ID' {
            { Get-PVDisk -PVStore $store -Id ([guid]::NewGuid().ToString()) -AsJson } |
                Should -Throw -ExpectedMessage 'NOT_FOUND :*'
        }

        It 'throws NOT_FOUND for a wildcard ID' {
            { Get-PVDisk -PVStore $store -Id '*' -AsJson } |
                Should -Throw -ExpectedMessage 'NOT_FOUND :*'
        }
    }

    Context 'By name' {

        It 'returns the disk' {
            $result = Get-PVDisk -PVStore $store -Name 'pvc-1' -AsJson | ConvertFrom-Json

            $result.DiskIdentifier | Should -Be $disk.DiskIdentifier
        }

        It 'throws NOT_FOUND for an unknown name' {
            { Get-PVDisk -PVStore $store -Name 'missing' -AsJson } |
                Should -Throw -ExpectedMessage 'NOT_FOUND :*'
        }

        It 'throws INTERNAL when two disks have the same name' {
            Add-TestDisk -Store $store -Name 'pvc-1' | Out-Null

            { Get-PVDisk -PVStore $store -Name 'pvc-1' -AsJson } |
                Should -Throw -ExpectedMessage 'INTERNAL :*'
        }

        It 'does not match a disk whose name merely starts with the requested name' {
            { Get-PVDisk -PVStore $store -Name 'pvc' -AsJson } |
                Should -Throw -ExpectedMessage 'NOT_FOUND :*'
        }

        It 'throws NOT_FOUND for a wildcard name' {
            { Get-PVDisk -PVStore $store -Name 'pvc-*' -AsJson } |
                Should -Throw -ExpectedMessage 'NOT_FOUND :*'
        }
    }

    Context 'By path' {

        It 'returns the disk' {
            $result = Get-PVDisk -Path $disk.Path -AsJson | ConvertFrom-Json

            $result.DiskIdentifier | Should -Be $disk.DiskIdentifier
        }

        It 'throws NOT_FOUND for a path that does not exist' {
            { Get-PVDisk -Path (Join-Path $store 'nothing.vhdx') -AsJson } |
                Should -Throw -ExpectedMessage 'NOT_FOUND :*'
        }

        It 'throws NOT_FOUND when the file is not a valid disk' {
            $bogus = Join-Path $store 'bogus.vhdx'
            New-Item -ItemType File -Path $bogus | Out-Null

            { Get-PVDisk -Path $bogus -AsJson } |
                Should -Throw -ExpectedMessage 'NOT_FOUND :*'
        }
    }

    It 'throws INVALID_ARGUMENT when the store does not exist' {
        { Get-PVDisk -PVStore (Join-Path $TestDrive 'no-such-store') -Id $disk.DiskIdentifier } |
            Should -Throw -ExpectedMessage 'INVALID_ARGUMENT :*'
    }
}

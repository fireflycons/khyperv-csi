BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Get-PVCapacity' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
        Mock -ModuleName khyperv-csi Get-FreeSpace { 100GB }
        $store = New-TestStore
    }

    It 'returns the drive free space as JSON field Free for an empty store' {
        $result = Get-PVCapacity -PVStore $store | ConvertFrom-Json

        $result.Free | Should -Be 100GB
    }

    It 'deducts space that dynamic disks have not yet claimed' {
        Add-TestDisk -Store $store -Name 'a' -Size 10GB -FileSize 1GB | Out-Null
        Add-TestDisk -Store $store -Name 'b' -Size 5GB -FileSize 5GB | Out-Null

        $result = Get-PVCapacity -PVStore $store | ConvertFrom-Json

        $result.Free | Should -Be (100GB - 9GB)
    }

    It 'does not deduct anything for fixed disks' {
        $path = New-TestDiskPath -Store $store -Name 'fixed' -Id ([guid]::NewGuid().ToString().ToUpperInvariant())
        FakeHyperV\Add-FakeVhd -Path $path -Size 10GB -FileSize 10GB -VhdType Fixed | Out-Null

        $result = Get-PVCapacity -PVStore $store | ConvertFrom-Json

        $result.Free | Should -Be 100GB
    }

    It 'throws INVALID_ARGUMENT when the store does not exist' {
        { Get-PVCapacity -PVStore (Join-Path $TestDrive 'no-such-store') } |
            Should -Throw -ExpectedMessage 'INVALID_ARGUMENT :*'
    }
}

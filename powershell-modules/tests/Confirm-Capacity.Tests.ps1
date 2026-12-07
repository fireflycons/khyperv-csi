BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Confirm-PVCapacity' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
        Mock -ModuleName khyperv-csi Get-FreeSpace { 10GB }
        Mock -ModuleName khyperv-csi Test-IsSystemDrive { $false }
        $store = New-TestStore
    }

    It 'passes when the bytes fit with the headroom' {
        { Confirm-PVCapacity -PVStore $store -Bytes (10GB - 1MB) } | Should -Not -Throw
    }

    It 'throws RESOURCE_EXHAUSTED when the headroom would be used' {
        { Confirm-PVCapacity -PVStore $store -Bytes (10GB - 1MB + 1) } |
            Should -Throw -ExpectedMessage 'RESOURCE_EXHAUSTED :*'
    }

    It 'counts space that dynamic disks have not yet claimed as used' {
        Add-TestDisk -Store $store -Name 'a' -Size 6GB -FileSize 1GB | Out-Null

        { Confirm-PVCapacity -PVStore $store -Bytes 6GB } |
            Should -Throw -ExpectedMessage 'RESOURCE_EXHAUSTED :*'
    }

    It 'keeps MinFreeSpace on the system drive' {
        Mock -ModuleName khyperv-csi Test-IsSystemDrive { $true }

        { Confirm-PVCapacity -PVStore $store -Bytes 6GB } |
            Should -Throw -ExpectedMessage 'RESOURCE_EXHAUSTED :*'
    }
}

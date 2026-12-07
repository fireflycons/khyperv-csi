BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Initialize-PVDiskCopy' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
        $store = New-TestStore
        $copy = Add-TestDisk -Store $store -Name 'pvc-1' -Size 1GB
        $sourceId = $copy.DiskIdentifier
    }

    It 'gives the copy a new disk identifier' {
        $result = Initialize-PVDiskCopy -Path $copy.Path -Size 1GB | ConvertFrom-Json

        $result.DiskIdentifier | Should -Not -BeNullOrEmpty
        $result.DiskIdentifier | Should -Not -Be $sourceId
        (FakeHyperV\Get-FakeVhd -Path $copy.Path).DiskIdentifier | Should -Be $result.DiskIdentifier
    }

    It 'grows the copy to a larger size' {
        $result = Initialize-PVDiskCopy -Path $copy.Path -Size 2GB | ConvertFrom-Json

        $result.Size | Should -Be 2GB
    }

    It 'does not shrink the copy' {
        $result = Initialize-PVDiskCopy -Path $copy.Path -Size 512MB | ConvertFrom-Json

        $result.Size | Should -Be 1GB
        Should -Invoke -ModuleName khyperv-csi Resize-VHD -Times 0 -Exactly
    }

    It 'throws NOT_FOUND for a missing copy' {
        { Initialize-PVDiskCopy -Path (Join-Path $store 'missing.vhdx') -Size 1GB } |
            Should -Throw -ExpectedMessage 'NOT_FOUND :*'
    }

    It 'throws INTERNAL when Hyper-V fails' {
        Mock -ModuleName khyperv-csi Set-VHD { throw 'The disk is in use' }

        { Initialize-PVDiskCopy -Path $copy.Path -Size 1GB } |
            Should -Throw -ExpectedMessage 'INTERNAL :*in use*'
    }
}

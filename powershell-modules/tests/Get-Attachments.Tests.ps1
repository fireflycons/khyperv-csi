BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Get-PVAttachments' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
        $store = New-TestStore
        $vm = FakeHyperV\Add-FakeVM -Name 'node-1'
    }

    It 'returns an empty VHDs array when nothing is attached' {
        $json = Get-PVAttachments -VMId $vm.Id.ToString()

        $json | Should -BeLike '*"VHDs":`[`]*'
    }

    It 'serialises a single attachment as a one-element array' {
        $disk = Add-TestDisk -Store $store -Name 'pvc-1'
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $disk.Path | Out-Null

        $json = Get-PVAttachments -VMId $vm.Id.ToString()

        $json | Should -BeLike '*"VHDs":`[{*'
    }

    It 'lists attached disks with the VM as host' {
        $one = Add-TestDisk -Store $store -Name 'pvc-1' -Size 2GB
        $two = Add-TestDisk -Store $store -Name 'pvc-2'
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $one.Path | Out-Null
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $two.Path | Out-Null

        $result = Get-PVAttachments -VMId $vm.Id.ToString() | ConvertFrom-Json

        @($result.VHDs).Count | Should -Be 2
        $first = $result.VHDs | Where-Object { $_.Name -eq 'pvc-1' }
        $first.DiskIdentifier | Should -Be $one.DiskIdentifier
        $first.Size | Should -Be 2GB
        $first.Path | Should -Be $one.Path
        $first.Host | Should -Be $vm.Id.ToString()
        $result.NextToken | Should -Be ''
    }

    It 'finds the VM by name' {
        $disk = Add-TestDisk -Store $store -Name 'pvc-1'
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $disk.Path | Out-Null

        $result = Get-PVAttachments -VMName 'node-1' | ConvertFrom-Json

        $result.VHDs[0].Host | Should -Be $vm.Id.ToString()
    }

    It 'throws NOT_FOUND for an unknown VM' -TestCases @(
        @{ Parameters = @{ VMId = '00000000-0000-0000-0000-000000000001' } }
        @{ Parameters = @{ VMName = 'nope' } }
    ) {
        { Get-PVAttachments @Parameters } | Should -Throw -ExpectedMessage 'NOT_FOUND :*'
    }
}

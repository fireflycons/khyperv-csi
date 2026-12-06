BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Get-PVDisks' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
        $store = New-TestStore
    }

    It 'returns an empty VHDs array for an empty store' {
        $json = Get-PVDisks -PVStore $store

        $json | Should -BeLike '*"VHDs":`[`]*'
        ($json | ConvertFrom-Json).NextToken | Should -Be ''
    }

    It 'serialises a single disk as a one-element array, as the Go model requires' {
        Add-TestDisk -Store $store -Name 'pvc-1' | Out-Null

        $json = Get-PVDisks -PVStore $store

        $json | Should -BeLike '*"VHDs":`[{*'
    }

    It 'lists unattached disks with name and no host' {
        $disk = Add-TestDisk -Store $store -Name 'pvc-1' -Size 3GB

        $result = Get-PVDisks -PVStore $store | ConvertFrom-Json

        @($result.VHDs).Count | Should -Be 1
        $result.VHDs[0].Name | Should -Be 'pvc-1'
        $result.VHDs[0].DiskIdentifier | Should -Be $disk.DiskIdentifier
        $result.VHDs[0].Size | Should -Be 3GB
        $result.VHDs[0].Path | Should -Be $disk.Path
        $result.VHDs[0].Host | Should -BeNullOrEmpty
    }

    It 'reports the VM ID as the host of an attached disk' {
        $vm = FakeHyperV\Add-FakeVM -Name 'node-1'
        $attached = Add-TestDisk -Store $store -Name 'pvc-attached'
        Add-TestDisk -Store $store -Name 'pvc-free' | Out-Null
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $attached.Path | Out-Null

        $result = Get-PVDisks -PVStore $store | ConvertFrom-Json

        @($result.VHDs).Count | Should -Be 2
        $a = $result.VHDs | Where-Object { $_.Name -eq 'pvc-attached' }
        $f = $result.VHDs | Where-Object { $_.Name -eq 'pvc-free' }
        $a.Host | Should -Be $vm.Id.ToString()
        $f.Host | Should -BeNullOrEmpty
    }

    It 'ignores drives attached from outside the store' {
        FakeHyperV\Add-FakeVM -Name 'node-1' | Out-Null
        $osDisk = FakeHyperV\Add-FakeVhd -Path (Join-Path (New-TestStore -Name 'vm-disks') 'os.vhdx')
        FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $osDisk.Path | Out-Null
        Add-TestDisk -Store $store -Name 'pvc-1' | Out-Null

        $result = Get-PVDisks -PVStore $store | ConvertFrom-Json

        @($result.VHDs).Count | Should -Be 1
        $result.VHDs[0].Name | Should -Be 'pvc-1'
    }

    Context 'Paging' {

        BeforeEach {
            1..3 | ForEach-Object { Add-TestDisk -Store $store -Name "pvc-$_" | Out-Null }
        }

        It 'returns the first page and a next token' {
            $result = Get-PVDisks -PVStore $store -MaxEntries 2 | ConvertFrom-Json

            @($result.VHDs).Count | Should -Be 2
            $result.NextToken | Should -Be '2'
        }

        It 'returns the last page with an empty next token' {
            $result = Get-PVDisks -PVStore $store -MaxEntries 2 -NextToken '2' | ConvertFrom-Json

            @($result.VHDs).Count | Should -Be 1
            $result.NextToken | Should -Be ''
        }

        It 'returns every disk exactly once across pages' {
            $first = Get-PVDisks -PVStore $store -MaxEntries 2 | ConvertFrom-Json
            $second = Get-PVDisks -PVStore $store -MaxEntries 2 -NextToken $first.NextToken | ConvertFrom-Json

            $names = @($first.VHDs) + @($second.VHDs) | ForEach-Object { $_.Name } | Sort-Object
            $names | Should -Be @('pvc-1', 'pvc-2', 'pvc-3')
        }

        It 'throws ABORTED for a non-numeric token' {
            { Get-PVDisks -PVStore $store -MaxEntries 2 -NextToken 'abc' } |
                Should -Throw -ExpectedMessage 'ABORTED :*'
        }

        It 'throws ABORTED for a token past the end' {
            { Get-PVDisks -PVStore $store -MaxEntries 2 -NextToken '4' } |
                Should -Throw -ExpectedMessage 'ABORTED :*'
        }

        It 'lists attached and unattached disks in DiskIdentifier order' {
            FakeHyperV\Add-FakeVM -Name 'node-1' | Out-Null
            $attached = Add-TestDisk -Store $store -Name 'pvc-attached' -Id '00000000-0000-0000-0000-000000000001'
            FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path $attached.Path | Out-Null

            $result = Get-PVDisks -PVStore $store | ConvertFrom-Json

            $ids = @($result.VHDs | ForEach-Object { $_.DiskIdentifier })
            $ids.Count | Should -Be 4
            $ids[0] | Should -Be $attached.DiskIdentifier
            $ids | Should -Be @($ids | Sort-Object)
        }
    }

    It 'throws INVALID_ARGUMENT when the store does not exist' {
        { Get-PVDisks -PVStore (Join-Path $TestDrive 'no-such-store') } |
            Should -Throw -ExpectedMessage 'INVALID_ARGUMENT :*'
    }
}

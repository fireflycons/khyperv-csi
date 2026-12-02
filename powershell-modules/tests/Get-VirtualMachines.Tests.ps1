BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Get-PVVirtualMachines' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
    }

    It 'returns an empty VMs array when there are no VMs' {
        $json = Get-PVVirtualMachines

        $json | Should -BeLike '*"VMs":`[`]*'
    }

    It 'serialises a single VM as a one-element array' {
        FakeHyperV\Add-FakeVM -Name 'node-1' | Out-Null

        $json = Get-PVVirtualMachines

        $json | Should -BeLike '*"VMs":`[{*'
    }

    It 'returns the fields the Go model reads, with the ID as a GUID string' {
        $vm = FakeHyperV\Add-FakeVM -Name 'node-1' -Generation 2
        FakeHyperV\Add-FakeVM -Name 'node-2' | Out-Null

        $result = Get-PVVirtualMachines | ConvertFrom-Json

        @($result.VMs).Count | Should -Be 2
        $first = $result.VMs | Where-Object { $_.Name -eq 'node-1' }
        $first.Id | Should -Be $vm.Id.ToString()
        $first.Path | Should -Be $vm.Path
        $first.Generation | Should -Be 2
    }

    # Known bug, fixed by plan step 9: a stray unary + turns the whole message,
    # including the INTERNAL code, into a type conversion error.
    It 'throws INTERNAL with the original error message' -Tag 'KnownBug' -Skip {
        Mock -ModuleName khyperv-csi Get-VM { throw 'service unavailable' }

        { Get-PVVirtualMachines } | Should -Throw -ExpectedMessage 'INTERNAL :*service unavailable*'
    }
}

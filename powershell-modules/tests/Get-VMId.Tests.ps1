BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Get-PVVMId' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
    }

    It 'returns the VM ID as JSON field VMId' {
        $vm = FakeHyperV\Add-FakeVM -Name 'node-1'

        $result = Get-PVVMId -VMName 'node-1' | ConvertFrom-Json

        $result.VMId | Should -Be $vm.Id.ToString()
    }

    It 'throws for an unknown VM' {
        { Get-PVVMId -VMName 'nope' } | Should -Throw
    }
}

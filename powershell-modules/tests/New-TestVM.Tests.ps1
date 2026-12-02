BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'New-PVTestVM' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks

        Mock -ModuleName khyperv-csi New-VM {
            FakeHyperV\Add-FakeVM -Name $Name -Generation $Generation -ScsiControllerCount 0 -State Off
        }
        Mock -ModuleName khyperv-csi Set-VMProcessor { }
        Mock -ModuleName khyperv-csi Get-VMDvdDrive { }
        Mock -ModuleName khyperv-csi Remove-VMDvdDrive { }
        Mock -ModuleName khyperv-csi Add-VMScsiController { }
        Mock -ModuleName khyperv-csi Get-VMSwitch {
            if (-not $Name) {
                [PSCustomObject]@{ Name = 'External' }
            }
        }
        Mock -ModuleName khyperv-csi Add-VMNetworkAdapter { }
    }

    It 'creates the VM and returns it as JSON' {
        $result = New-PVTestVM -Name 'test-vm' -Path $TestDrive -Generation 2 | ConvertFrom-Json

        $result.Name | Should -Be 'test-vm'
        $result.Generation | Should -Be 2
        Should -Invoke -ModuleName khyperv-csi New-VM -Times 1 -Exactly -ParameterFilter { $NoVHD -and $Generation -eq 2 }
    }

    It 'adds a SCSI controller when the VM has none' {
        New-PVTestVM -Name 'test-vm' -Path $TestDrive -Generation 1 | Out-Null

        Should -Invoke -ModuleName khyperv-csi Add-VMScsiController -Times 1 -Exactly
    }

    It 'removes DVD drives' {
        Mock -ModuleName khyperv-csi Get-VMDvdDrive {
            [PSCustomObject]@{ ControllerNumber = 1; ControllerLocation = 0 }
        }

        New-PVTestVM -Name 'test-vm' -Path $TestDrive -Generation 2 | Out-Null

        Should -Invoke -ModuleName khyperv-csi Remove-VMDvdDrive -Times 1 -Exactly -ParameterFilter {
            $ControllerNumber -eq 1 -and $ControllerLocation -eq 0
        }
    }

    It 'connects to the Default Switch when it exists' {
        Mock -ModuleName khyperv-csi Get-VMSwitch {
            if ($Name -contains 'Default Switch') {
                [PSCustomObject]@{ Name = 'Default Switch' }
            }
        }

        New-PVTestVM -Name 'test-vm' -Path $TestDrive -Generation 2 | Out-Null

        Should -Invoke -ModuleName khyperv-csi Add-VMNetworkAdapter -Times 1 -Exactly -ParameterFilter { $SwitchName -eq 'Default Switch' }
    }

    It 'falls back to the first switch when there is no Default Switch' {
        New-PVTestVM -Name 'test-vm' -Path $TestDrive -Generation 2 | Out-Null

        Should -Invoke -ModuleName khyperv-csi Add-VMNetworkAdapter -Times 1 -Exactly -ParameterFilter { $SwitchName -eq 'External' }
    }

    It 'throws INTERNAL when a VM with the name already exists' {
        FakeHyperV\Add-FakeVM -Name 'test-vm' | Out-Null

        { New-PVTestVM -Name 'test-vm' -Path $TestDrive -Generation 2 } |
            Should -Throw -ExpectedMessage 'INTERNAL :*already exists*'
        Should -Invoke -ModuleName khyperv-csi New-VM -Times 0 -Exactly
    }
}

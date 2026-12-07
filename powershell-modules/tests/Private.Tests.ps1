BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Private functions' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
    }

    Context 'Get-DiskName' {

        It 'returns the part of the file name before the semicolon' -TestCases @(
            @{ Path = 'pvc-1;0F8FAD5B-D9CB-469F-A165-70867728950E.vhdx'; Expected = 'pvc-1' }
            @{ Path = 'pvc.a_b-c;0F8FAD5B-D9CB-469F-A165-70867728950E.vhd'; Expected = 'pvc.a_b-c' }
            @{ Path = (Join-Path 'dir' 'pvc-2;0F8FAD5B-D9CB-469F-A165-70867728950E.vhdx'); Expected = 'pvc-2' }
        ) {
            InModuleScope khyperv-csi -Parameters @{ Path = $Path } {
                param ($Path)
                Get-DiskName -Path $Path
            } | Should -Be $Expected
        }
    }

    Context 'Find-DiskFile' {

        BeforeEach {
            $store = New-TestStore
            $disk1 = Add-TestDisk -Store $store -Name 'pvc-1'
            $disk10 = Add-TestDisk -Store $store -Name 'pvc-10'

            # Files that are not disks in the store's naming format
            $id = [guid]::NewGuid().ToString()
            foreach ($stray in @("pvc-1;$id.vhdx.tmp", 'pvc-1;not-a-guid.vhdx', "$id.vhdx")) {
                New-Item -ItemType File -Path (Join-Path $store $stray) | Out-Null
            }

            function Invoke-FindDiskFile {
                param ([hashtable]$Arguments)
                InModuleScope khyperv-csi -Parameters @{ Arguments = $Arguments } {
                    param ($Arguments)
                    Find-DiskFile @Arguments
                }
            }
        }

        It 'finds a disk by ID' {
            $found = @(Invoke-FindDiskFile @{ PVStore = $store; Id = $disk1.DiskIdentifier })

            $found.Count | Should -Be 1
            $found[0].FullName | Should -Be $disk1.Path
        }

        It 'finds every disk, and only disks, with neither name nor ID' {
            $found = @(Invoke-FindDiskFile @{ PVStore = $store })

            $found.FullName | Sort-Object | Should -Be (@($disk1.Path, $disk10.Path) | Sort-Object)
        }

        It 'ignores case when matching the ID' {
            $found = @(Invoke-FindDiskFile @{ PVStore = $store; Id = $disk1.DiskIdentifier.ToLowerInvariant() })

            $found.Count | Should -Be 1
        }

        It 'finds a disk by exact name, not by prefix' {
            $found = @(Invoke-FindDiskFile @{ PVStore = $store; Name = 'pvc-1' })

            $found.Count | Should -Be 1
            $found[0].FullName | Should -Be $disk1.Path
        }

        It 'does not match part of an ID' {
            $found = @(Invoke-FindDiskFile @{ PVStore = $store; Id = $disk10.DiskIdentifier.Substring(9) })

            $found.Count | Should -Be 0
        }

        It 'does not treat <Value> as a wildcard' -TestCases @(
            @{ Value = '*' }
            @{ Value = 'pvc-?' }
            @{ Value = '[p]vc-1' }
            @{ Value = 'pvc-1*' }
        ) {
            @(Invoke-FindDiskFile @{ PVStore = $store; Name = $Value }).Count | Should -Be 0
            @(Invoke-FindDiskFile @{ PVStore = $store; Id = $Value }).Count | Should -Be 0
        }
    }

    Context 'Get-DriveStorePath' {

        It 'returns the store directory at the root of the drive' {
            InModuleScope khyperv-csi {
                Get-DriveStorePath -DriveLetter 'D'
            } | Should -Be 'D:\Kubernetes Persistent Volumes'
        }
    }

    Context 'Get-FreeSpace' {

        It 'returns the free space of the drive holding the path' {
            $free = InModuleScope khyperv-csi -Parameters @{ Path = $TestDrive } {
                param ($Path)
                Get-FreeSpace -Path $Path
            }

            $free | Should -BeGreaterThan 0
        }
    }

    Context 'Test-IsSystemDrive' {

        It 'is <Expected> for a path on drive <Drive>' -TestCases @(
            @{ Drive = 'C'; Expected = $true }
            @{ Drive = 'D'; Expected = $false }
        ) {
            InModuleScope khyperv-csi -Parameters @{ Drive = $Drive } {
                param ($Drive)
                Mock Get-Item { [PSCustomObject]@{ PSDrive = [PSCustomObject]@{ Name = $Drive } } }.GetNewClosure()
                Test-IsSystemDrive -Path 'anything'
            } | Should -Be $Expected
        }
    }

    Context 'Get-AttachedStoreDrive' {

        It 'returns only drives whose disks are in the store' {
            $store = New-TestStore
            $other = New-TestStore
            FakeHyperV\Add-FakeVM -Name 'node-1' | Out-Null
            FakeHyperV\Add-FakeVM -Name 'node-2' | Out-Null
            FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path (Join-Path $store 'a.vhdx') | Out-Null
            FakeHyperV\Add-FakeAttachment -VMName 'node-1' -Path (Join-Path $other 'os.vhdx') | Out-Null
            FakeHyperV\Add-FakeAttachment -VMName 'node-2' -Path (Join-Path $store 'b.vhdx') | Out-Null

            $drives = InModuleScope khyperv-csi -Parameters @{ Store = $store } {
                param ($Store)
                Get-AttachedStoreDrive -PVStore $Store
            }

            @($drives).Count | Should -Be 2
            $drives | ForEach-Object { Split-Path -Parent $_.Path } | Should -Be @($store, $store)
        }

        It 'returns each drive once when VMs share a name' {
            $store = New-TestStore
            $vm1 = FakeHyperV\Add-FakeVM -Name 'node'
            $vm2 = FakeHyperV\Add-FakeVM -Name 'node'
            FakeHyperV\Add-FakeAttachment -VMId $vm1.Id -Path (Join-Path $store 'a.vhdx') | Out-Null
            FakeHyperV\Add-FakeAttachment -VMId $vm2.Id -Path (Join-Path $store 'b.vhdx') | Out-Null

            $drives = InModuleScope khyperv-csi -Parameters @{ Store = $store } {
                param ($Store)
                Get-AttachedStoreDrive -PVStore $Store
            }

            @($drives).Count | Should -Be 2
            @($drives | ForEach-Object { "$($_.VMId)" } | Sort-Object) |
                Should -Be @(@("$($vm1.Id)", "$($vm2.Id)") | Sort-Object)
        }
    }

    Context 'Get-RequiredHeadroom' {

        It 'keeps MinFreeSpace free on the system drive' {
            Mock -ModuleName khyperv-csi Test-IsSystemDrive { $true }

            InModuleScope khyperv-csi { Get-RequiredHeadroom -PVStore 'anything' } | Should -Be 5GB
        }

        It 'keeps 1MB free on other drives' {
            Mock -ModuleName khyperv-csi Test-IsSystemDrive { $false }

            InModuleScope khyperv-csi { Get-RequiredHeadroom -PVStore 'anything' } | Should -Be 1MB
        }
    }

    Context 'Select-Page' {

        BeforeAll {
            function Invoke-SelectPage {
                param (
                    [object[]]$Items,
                    [int]$MaxEntries = 0,
                    [string]$NextToken = ''
                )
                InModuleScope khyperv-csi -Parameters @{ Items = $Items; MaxEntries = $MaxEntries; NextToken = $NextToken } {
                    param ($Items, $MaxEntries, $NextToken)
                    Select-Page -Items $Items -MaxEntries $MaxEntries -NextToken $NextToken
                }
            }
        }

        It 'returns everything when not paging' {
            $result = Invoke-SelectPage -Items @(1, 2, 3)

            $result.VHDs | Should -Be @(1, 2, 3)
            $result.NextToken | Should -Be ''
        }

        It 'returns a one-element array for a single item' {
            $result = Invoke-SelectPage -Items @(7)

            , $result.VHDs | Should -BeOfType [array]
            $result.VHDs.Count | Should -Be 1
        }

        It 'returns an empty array for no items' -TestCases @(
            @{ MaxEntries = 0 }
            @{ MaxEntries = 5 }
        ) {
            $result = Invoke-SelectPage -Items @() -MaxEntries $MaxEntries

            @($result.VHDs).Count | Should -Be 0
            $result.NextToken | Should -Be ''
        }

        It 'returns page <NextToken> of size <MaxEntries>' -TestCases @(
            @{ MaxEntries = 2; NextToken = ''; Expected = @(1, 2); ExpectedToken = '2' }
            @{ MaxEntries = 2; NextToken = '2'; Expected = @(3, 4); ExpectedToken = '4' }
            @{ MaxEntries = 2; NextToken = '4'; Expected = @(5); ExpectedToken = '' }
            @{ MaxEntries = 0; NextToken = '3'; Expected = @(4, 5); ExpectedToken = '' }
            @{ MaxEntries = 10; NextToken = ''; Expected = @(1, 2, 3, 4, 5); ExpectedToken = '' }
        ) {
            $result = Invoke-SelectPage -Items @(1, 2, 3, 4, 5) -MaxEntries $MaxEntries -NextToken $NextToken

            $result.VHDs | Should -Be $Expected
            $result.NextToken | Should -Be $ExpectedToken
        }

        It 'throws ABORTED for a non-numeric token' {
            { Invoke-SelectPage -Items @(1, 2) -MaxEntries 1 -NextToken 'x' } |
                Should -Throw -ExpectedMessage 'ABORTED :*'
        }

        It 'throws ABORTED for a token past the end' -TestCases @(
            @{ Items = @(1, 2, 3); NextToken = '10' }
            @{ Items = @(1, 2, 3); NextToken = '4' }
            @{ Items = @(); NextToken = '1' }
        ) {
            { Invoke-SelectPage -Items $Items -MaxEntries 1 -NextToken $NextToken } |
                Should -Throw -ExpectedMessage 'ABORTED :*'
        }

        It 'returns an empty last page for a token at the end' -TestCases @(
            @{ MaxEntries = 1 }
            @{ MaxEntries = 0 }
        ) {
            $result = Invoke-SelectPage -Items @(1, 2, 3) -MaxEntries $MaxEntries -NextToken '3'

            @($result.VHDs).Count | Should -Be 0
            $result.NextToken | Should -Be ''
        }
    }

    Context 'New-PVStore' {

        It 'creates the store on the fixed volume with the most free space' {
            $root = New-TestStore
            FakeHyperV\Add-FakeVolume -DriveLetter 'C' -SizeRemaining 10GB | Out-Null
            FakeHyperV\Add-FakeVolume -DriveLetter 'D' -SizeRemaining 20GB | Out-Null

            $script:DriveRoot = $root
            Mock -ModuleName khyperv-csi Get-DriveStorePath { Join-Path $script:DriveRoot "$DriveLetter-store" }

            $store = InModuleScope khyperv-csi { New-PVStore }

            $store | Should -Be (Join-Path $root 'D-store')
            Test-Path -LiteralPath $store -PathType Container | Should -BeTrue
        }
    }
}

BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Get-PVStore' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks

        # Map each drive letter to its own directory under TestDrive
        $root = New-TestStore -Name ('drives-' + [guid]::NewGuid().ToString('N'))
        $script:DriveRoot = $root
        Mock -ModuleName khyperv-csi Get-DriveStorePath {
            Join-Path $script:DriveRoot "$DriveLetter-store"
        }

        FakeHyperV\Add-FakeVolume -DriveLetter 'C' -SizeRemaining 50GB | Out-Null
        FakeHyperV\Add-FakeVolume -DriveLetter 'D' -SizeRemaining 200GB | Out-Null
        FakeHyperV\Add-FakeVolume -DriveLetter 'E' -SizeRemaining 100GB | Out-Null
    }

    It 'returns an existing store as JSON field PVStore' {
        $existing = Join-Path $root 'E-store'
        New-Item -ItemType Directory -Path $existing | Out-Null

        $result = Get-PVStore | ConvertFrom-Json

        $result.PVStore | Should -Be $existing
    }

    It 'creates the store on the fixed volume with the most free space when none exists' {
        $result = Get-PVStore | ConvertFrom-Json

        $result.PVStore | Should -Be (Join-Path $root 'D-store')
        Test-Path -LiteralPath $result.PVStore -PathType Container | Should -BeTrue
    }

    It 'ignores removable volumes and volumes without a drive letter' {
        FakeHyperV\Add-FakeVolume -DriveLetter 'F' -SizeRemaining 900GB -DriveType 'Removable' | Out-Null
        FakeHyperV\Add-FakeVolume -DriveLetter '' -SizeRemaining 900GB | Out-Null

        $result = Get-PVStore | ConvertFrom-Json

        $result.PVStore | Should -Be (Join-Path $root 'D-store')
    }

    It 'throws INTERNAL when volumes cannot be listed' {
        Mock -ModuleName khyperv-csi Get-Volume { throw 'access denied' }

        { Get-PVStore } | Should -Throw -ExpectedMessage 'INTERNAL : access denied'
    }
}

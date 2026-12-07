BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')

    $script:DeviceObject = '\\?\GLOBALROOT\Device\HarddiskVolumeShadowCopy7'

    function New-TestShadowId {
        '{' + [guid]::NewGuid().ToString().ToUpperInvariant() + '}'
    }
}

Describe 'New-PVShadow' {

    BeforeEach {
        $store = New-TestStore
        $markerDir = Join-Path $store 'markers'
        $file = Join-Path $store 'pvc-1.vhdx'
        Set-Content -Path $file -Value 'disk'

        $shadowId = New-TestShadowId
        Mock -ModuleName khyperv-csi New-VolumeShadow {
            [PSCustomObject]@{ ID = $shadowId; DeviceObject = $script:DeviceObject }
        }
        Mock -ModuleName khyperv-csi Remove-VolumeShadow {}
    }

    It 'shadows the volume holding the file' {
        New-PVShadow -Path $file -MarkerDir $markerDir | Out-Null

        $root = [IO.Path]::GetPathRoot($file)
        Should -Invoke -ModuleName khyperv-csi New-VolumeShadow -Times 1 -Exactly -ParameterFilter { $Volume -eq $root }
    }

    It "returns the shadow's ID and the file's path inside the shadow" {
        $result = New-PVShadow -Path $file -MarkerDir $markerDir | ConvertFrom-Json

        $root = [IO.Path]::GetPathRoot($file)
        $result.Id | Should -Be $shadowId
        $result.Path | Should -Be ($script:DeviceObject + '\' + $file.Substring($root.Length))
    }

    It 'writes a marker named after the shadow, creating the marker directory' {
        New-PVShadow -Path $file -MarkerDir $markerDir | Out-Null

        Join-Path $markerDir $shadowId | Should -Exist
    }

    It 'throws NOT_FOUND for a missing file, without making a shadow' {
        { New-PVShadow -Path (Join-Path $store 'missing.vhdx') -MarkerDir $markerDir } |
            Should -Throw -ExpectedMessage 'NOT_FOUND :*'

        Should -Invoke -ModuleName khyperv-csi New-VolumeShadow -Times 0 -Exactly
    }

    It 'removes the shadow when the marker cannot be written' {
        # A directory where the marker file should be
        New-Item -ItemType Directory -Path (Join-Path $markerDir $shadowId) | Out-Null

        { New-PVShadow -Path $file -MarkerDir $markerDir } |
            Should -Throw -ExpectedMessage 'INTERNAL :*'

        Should -Invoke -ModuleName khyperv-csi Remove-VolumeShadow -Times 1 -Exactly -ParameterFilter { $Id -eq $shadowId }
    }
}

Describe 'Remove-PVShadow' {

    BeforeEach {
        $markerDir = New-TestStore
        $shadowId = New-TestShadowId
        Mock -ModuleName khyperv-csi Remove-VolumeShadow {}
    }

    It 'removes the shadow and its marker' {
        New-Item -ItemType File -Path (Join-Path $markerDir $shadowId) | Out-Null

        Remove-PVShadow -Id $shadowId -MarkerDir $markerDir

        Should -Invoke -ModuleName khyperv-csi Remove-VolumeShadow -Times 1 -Exactly -ParameterFilter { $Id -eq $shadowId }
        Join-Path $markerDir $shadowId | Should -Not -Exist
    }

    It 'does not fail when the marker is already gone' {
        { Remove-PVShadow -Id $shadowId -MarkerDir $markerDir } | Should -Not -Throw
    }
}

Describe 'Remove-PVOrphanShadows' {

    BeforeEach {
        $markerDir = New-TestStore
        Mock -ModuleName khyperv-csi Remove-VolumeShadow {}
    }

    It 'removes every shadow with a marker, and the markers' {
        $ids = @(New-TestShadowId; New-TestShadowId)
        foreach ($id in $ids) {
            New-Item -ItemType File -Path (Join-Path $markerDir $id) | Out-Null
        }

        $removed = Remove-PVOrphanShadows -MarkerDir $markerDir | ConvertFrom-Json

        $removed | Sort-Object | Should -Be ($ids | Sort-Object)
        Should -Invoke -ModuleName khyperv-csi Remove-VolumeShadow -Times 2 -Exactly
        @(Get-ChildItem -LiteralPath $markerDir).Count | Should -Be 0
    }

    It 'returns an empty JSON list when the marker directory does not exist' {
        Remove-PVOrphanShadows -MarkerDir (Join-Path $markerDir 'missing') | Should -Be '[]'

        Should -Invoke -ModuleName khyperv-csi Remove-VolumeShadow -Times 0 -Exactly
    }
}

Describe 'Shadow copy CIM calls' {

    BeforeEach {
        $shadowId = New-TestShadowId
        $shadow = [PSCustomObject]@{ ID = $shadowId; DeviceObject = $script:DeviceObject }
        Mock -ModuleName khyperv-csi Get-CimInstance { $shadow } -ParameterFilter { $Filter -eq "ID='$shadowId'" }
        Mock -ModuleName khyperv-csi Get-CimInstance {}
        # The real cmdlet only binds a CimInstance
        Mock -ModuleName khyperv-csi Remove-CimInstance {} -RemoveParameterType InputObject
    }

    Context 'New-VolumeShadow' {

        It 'creates a ClientAccessible shadow of the volume and returns it' {
            Mock -ModuleName khyperv-csi Invoke-CimMethod {
                [PSCustomObject]@{ ReturnValue = 0; ShadowID = $shadowId }
            }

            $result = InModuleScope khyperv-csi { New-VolumeShadow -Volume 'D:\' }

            $result.ID | Should -Be $shadowId
            Should -Invoke -ModuleName khyperv-csi Invoke-CimMethod -Times 1 -Exactly -ParameterFilter {
                $ClassName -eq 'Win32_ShadowCopy' -and $MethodName -eq 'Create' -and
                $Arguments.Volume -eq 'D:\' -and $Arguments.Context -eq 'ClientAccessible'
            }
        }

        It 'throws INTERNAL when VSS fails' {
            Mock -ModuleName khyperv-csi Invoke-CimMethod {
                [PSCustomObject]@{ ReturnValue = 5; ShadowID = $null }
            }

            { InModuleScope khyperv-csi { New-VolumeShadow -Volume 'D:\' } } |
                Should -Throw -ExpectedMessage 'INTERNAL :*code 5*'
        }
    }

    Context 'Remove-VolumeShadow' {

        It 'deletes the shadow' {
            InModuleScope khyperv-csi -Parameters @{ Id = $shadowId } {
                param ($Id)
                Remove-VolumeShadow -Id $Id
            }

            Should -Invoke -ModuleName khyperv-csi Remove-CimInstance -Times 1 -Exactly
        }

        It 'does nothing when the shadow is gone' {
            InModuleScope khyperv-csi { Remove-VolumeShadow -Id '{00000000-0000-0000-0000-000000000000}' }

            Should -Invoke -ModuleName khyperv-csi Remove-CimInstance -Times 0 -Exactly
        }
    }
}

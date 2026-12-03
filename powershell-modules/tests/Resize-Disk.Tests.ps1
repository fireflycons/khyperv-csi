BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')

    function New-VirtualizationException {
        param ([int]$HResult)
        # On a Windows runner the real Hyper-V type is loaded instead of the
        # stand-in from HyperVStubs, and it has no public constructor. Create it
        # without running a constructor and set the protected HResult setter
        # through reflection. Resize-Disk reads only HResult and Message.
        # RuntimeHelpers.GetUninitializedObject needs .NET 5+; FormatterServices
        # covers .NET Framework (Windows PowerShell 5.1).
        $type = [Microsoft.HyperV.PowerShell.VirtualizationException]
        if ([System.Runtime.CompilerServices.RuntimeHelpers].GetMethod('GetUninitializedObject')) {
            $exception = [System.Runtime.CompilerServices.RuntimeHelpers]::GetUninitializedObject($type)
        }
        else {
            $exception = [System.Runtime.Serialization.FormatterServices]::GetUninitializedObject($type)
        }
        [Exception].GetProperty('HResult').GetSetMethod($true).Invoke($exception, @($HResult)) | Out-Null
        $exception
    }
}

BeforeDiscovery {
    # Used in -TestCases, which Pester evaluates during discovery (before BeforeAll).
    # HRESULTs as signed 32-bit values.
    $hresultCases = @(
        @{ Name = 'ERROR_DISK_FULL'; HResult = -2147024784; Code = 'OUT_OF_RANGE' }         # 0x80070070
        @{ Name = 'E_INVALIDARG'; HResult = -2147024809; Code = 'INVALID_ARGUMENT' }        # 0x80070057
        @{ Name = 'ERROR_FILE_TOO_LARGE'; HResult = -2147024673; Code = 'OUT_OF_RANGE' }    # 0x800700DF
        @{ Name = 'other (E_ACCESSDENIED)'; HResult = -2147024891; Code = 'INVALID_ARGUMENT' } # 0x80070005
    )
}

Describe 'Resize-PVDisk' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
        Mock -ModuleName khyperv-csi Get-FreeSpace { 100GB }
        Mock -ModuleName khyperv-csi Test-IsSystemDrive { $true }
        $store = New-TestStore
        $disk = Add-TestDisk -Store $store -Name 'pvc-1' -Size 1GB -FileSize 1GB
    }

    It 'grows the disk and returns the new size as JSON' {
        $result = Resize-PVDisk -PVStore $store -Id $disk.DiskIdentifier -Size 2GB | ConvertFrom-Json

        $result.Size | Should -Be 2GB
        $result.DiskIdentifier | Should -Be $disk.DiskIdentifier
        Should -Invoke -ModuleName khyperv-csi Resize-VHD -Times 1 -Exactly -ParameterFilter { $SizeBytes -eq 2GB }
    }

    It 'resizes by name' {
        $result = Resize-PVDisk -PVStore $store -Name 'pvc-1' -Size 2GB | ConvertFrom-Json

        $result.Size | Should -Be 2GB
    }

    It 'returns the disk unchanged when it is already at least the requested size' -TestCases @(
        @{ Size = 1GB }
        @{ Size = 512MB }
    ) {
        $result = Resize-PVDisk -PVStore $store -Id $disk.DiskIdentifier -Size $Size | ConvertFrom-Json

        $result.Size | Should -Be 1GB
        Should -Invoke -ModuleName khyperv-csi Resize-VHD -Times 0 -Exactly
    }

    It 'throws NOT_FOUND for an unknown disk' {
        { Resize-PVDisk -PVStore $store -Id ([guid]::NewGuid().ToString()) -Size 2GB } |
            Should -Throw -ExpectedMessage 'NOT_FOUND :*'
    }

    It 'resizes by path, using the disk directory as the store' {
        $result = Resize-PVDisk -Path $disk.Path -Size 2GB | ConvertFrom-Json

        $result.Size | Should -Be 2GB
    }

    It 'throws OUT_OF_RANGE when growth would eat into the minimum free space' {
        Mock -ModuleName khyperv-csi Get-FreeSpace { 6GB }

        { Resize-PVDisk -PVStore $store -Id $disk.DiskIdentifier -Size 3GB } |
            Should -Throw -ExpectedMessage 'OUT_OF_RANGE :*'
    }

    It 'allows growth up to exactly the minimum free space on the system drive' {
        Mock -ModuleName khyperv-csi Get-FreeSpace { 6GB }

        $result = Resize-PVDisk -PVStore $store -Id $disk.DiskIdentifier -Size 2GB | ConvertFrom-Json

        $result.Size | Should -Be 2GB
    }

    Context 'Resize-VHD failures' {

        It 'maps HRESULT <Name> to <Code>' -TestCases $hresultCases {
            $exception = New-VirtualizationException -HResult $HResult
            Mock -ModuleName khyperv-csi Resize-VHD { throw $exception }

            { Resize-PVDisk -PVStore $store -Id $disk.DiskIdentifier -Size 2GB } |
                Should -Throw -ExpectedMessage "$Code :*"
        }

        It 'throws INTERNAL for any other exception' {
            Mock -ModuleName khyperv-csi Resize-VHD { throw 'unexpected' }

            { Resize-PVDisk -PVStore $store -Id $disk.DiskIdentifier -Size 2GB } |
                Should -Throw -ExpectedMessage 'INTERNAL :*unexpected*'
        }
    }

    It 'only needs a small margin on drives other than the system drive' {
        Mock -ModuleName khyperv-csi Get-FreeSpace { 3GB }
        Mock -ModuleName khyperv-csi Test-IsSystemDrive { $false }

        $result = Resize-PVDisk -PVStore $store -Id $disk.DiskIdentifier -Size 2GB | ConvertFrom-Json

        $result.Size | Should -Be 2GB
    }

    It 'still throws OUT_OF_RANGE on other drives when growth exceeds free space' {
        Mock -ModuleName khyperv-csi Get-FreeSpace { 1GB }
        Mock -ModuleName khyperv-csi Test-IsSystemDrive { $false }

        { Resize-PVDisk -PVStore $store -Id $disk.DiskIdentifier -Size 2GB } |
            Should -Throw -ExpectedMessage 'OUT_OF_RANGE :*'
    }
}

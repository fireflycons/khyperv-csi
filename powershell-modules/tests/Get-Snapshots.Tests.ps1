BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Get-PVSnapshots' {

    BeforeEach {
        FakeHyperV\Reset-FakeHyperV
        Register-FakeHyperVMocks
        $store = New-TestStore

        # A snapshot is a copy of its source, so it has the source's disk ID,
        # and its file name carries the snapshot's own ID.
        $sourceId = [guid]::NewGuid().ToString().ToUpperInvariant()
        $snapshotId = [guid]::NewGuid().ToString()
        $path = New-TestDiskPath -Store $store -Name 'snap-1' -Id $snapshotId
        FakeHyperV\Add-FakeVhd -Path $path -Size 2GB -FileSize 4MB -DiskIdentifier $sourceId | Out-Null

        # A snapshot of another volume: the fake keys disks by ID, so it can't
        # hold two copies of one volume.
        $otherId = [guid]::NewGuid().ToString()
        $otherPath = New-TestDiskPath -Store $store -Name 'snap-2' -Id $otherId
        FakeHyperV\Add-FakeVhd -Path $otherPath -Size 1GB -FileSize 4MB | Out-Null
    }

    It 'lists every snapshot, with the fields the Go models read' {
        $result = Get-PVSnapshots -SnapshotStore $store | ConvertFrom-Json

        @($result).Count | Should -Be 2
        $snap = $result | Where-Object Name -eq 'snap-1'
        $snap.SnapshotId | Should -Be $snapshotId
        $snap.SourceVolumeId | Should -Be $sourceId
        $snap.Size | Should -Be 2GB
    }

    It 'gives the creation time in ISO 8601 UTC' {
        # Checked in the JSON text: ConvertFrom-Json in PowerShell 7 turns
        # ISO dates into DateTime, and 5.1 leaves them as strings.
        $expected = (Get-Item -LiteralPath $path).CreationTimeUtc.ToString('o')

        $expected | Should -Match '^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d+Z$'
        Get-PVSnapshots -SnapshotStore $store -Id $snapshotId |
            Should -Match ('"CreationTime":"' + [regex]::Escape($expected) + '"')
    }

    It 'finds a snapshot by ID' {
        $result = @(Get-PVSnapshots -SnapshotStore $store -Id $otherId | ConvertFrom-Json)

        $result.Count | Should -Be 1
        $result[0].Name | Should -Be 'snap-2'
    }

    It 'finds a snapshot by name' {
        $result = @(Get-PVSnapshots -SnapshotStore $store -Name 'snap-1' | ConvertFrom-Json)

        $result.Count | Should -Be 1
        $result[0].SnapshotId | Should -Be $snapshotId
    }

    It 'returns a JSON list even for one snapshot' {
        Get-PVSnapshots -SnapshotStore $store -Id $snapshotId | Should -Match '^\[.*\]$'
    }

    It 'returns an empty JSON list when nothing matches' {
        Get-PVSnapshots -SnapshotStore $store -Name 'missing' | Should -Be '[]'
    }

    It 'returns an empty JSON list when the store does not exist' {
        Get-PVSnapshots -SnapshotStore (Join-Path $store 'missing') | Should -Be '[]'
    }

    It 'ignores files that are not named as snapshots' {
        New-Item -ItemType File -Path (Join-Path $store 'stray.vhdx') | Out-Null

        $result = Get-PVSnapshots -SnapshotStore $store | ConvertFrom-Json

        @($result).Count | Should -Be 2
    }
}

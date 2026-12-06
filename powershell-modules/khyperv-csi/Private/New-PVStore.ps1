function New-PVStore {

    # select volume with most space
    $volume = Get-Volume |
        Where-Object { $_.DriveLetter  -and $_.DriveType -eq 'Fixed'} |
        Sort-Object -Descending SizeRemaining |
        Select-Object -First 1

    $pvstore = Get-DriveStorePath -DriveLetter $volume.DriveLetter

    if (-not (Test-Path -PathType Container -Path $pvstore)) {
        try {
            New-Item -ItemType Directory -Path $pvstore | Out-Null
        } catch {
            throw "INTERNAL : " + $_.Exception.Message
        }
    }

    $pvstore
}
function Get-Store {

    try {
        $storeVol = Get-Volume |
            Where-Object {
                $_.DriveLetter  -and $_.DriveType -eq 'Fixed' -and (Test-Path -PathType Container -Path (Get-DriveStorePath -DriveLetter $_.DriveLetter))
            }

        $store = Invoke-Command -ScriptBlock {
            if ($storeVol) {
                Get-DriveStorePath -DriveLetter $storeVol.DriveLetter
            } else {
                New-PVStore
            }
        }
        @{PVStore = $store} | ConvertTo-Json -Compress
    }
    catch {
        throw "INTERNAL : " + $_.Exception.Message
    }
}
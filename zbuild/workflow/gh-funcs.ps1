function Write-Log {
    param (
        [string]$Message
    )

    Write-Host ([Datetime]::Now.ToString("yyyy/MM/dd HH:mm:ss")) "-" $Message
}

function Get-Version {

    if ($env:RELEASE_TAG -match 'v\d+\.\d+\.\d+') {
        $env:RELEASE_TAG -replace '^[a-zA-Z]+', ''
    } else {
        Get-Content '.\VERSION.txt' | Select-Object -First 1
    }
}
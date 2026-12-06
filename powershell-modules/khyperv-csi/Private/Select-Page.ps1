function Select-Page {
    <#
        .SYNOPSIS
            Selects one page of volumes for ListVolumes pagination
        .DESCRIPTION
            NextToken is the zero-based offset of the first item to return,
            as a decimal string. An empty token means start from the beginning.
            MaxEntries of zero means no limit. A token past the end of the
            items is invalid (ABORTED); a token equal to the item count, which
            can happen when items are removed between pages, returns an empty page.
            Items must be in a stable order for offsets to be meaningful.
        .PARAMETER Items
            All volumes
        .PARAMETER MaxEntries
            Maximum number of items to return, or 0 for all
        .PARAMETER NextToken
            Token returned by a previous call, or empty
        .OUTPUTS
            [PSCustomObject] with properties VHDs and NextToken
    #>
    param (
        [AllowNull()]
        [AllowEmptyCollection()]
        [object[]]$Items,
        [int]$MaxEntries = 0,
        [string]$NextToken = ""
    )

    $allVolumes = $Items
    $allVolumesCount = ($allVolumes | Measure-Object).Count

    if ($allVolumesCount -eq 1) {
        $allVolumes = @(,$allVolumes[0])
    } elseif ($allVolumesCount -eq 0) {
        $allVolumes = @()
    }

    if ($MaxEntries -eq 0 -and $NextToken -eq "") {
        # Fast return
        return [PSCustomObject]@{
            VHDs = $allVolumes
            NextToken = ""
        }
    }

    $offset = 0
    if ($NextToken -match '^\d+$') {
        $offset = [int]$NextToken
    } elseif ($NextToken -ne "") {
        throw "ABORTED : Invalid starting token"
    }

    if ($offset -gt $allVolumesCount) {
        throw "ABORTED : Starting token $NextToken is past the end of the $allVolumesCount volumes"
    }

    $max = if ($MaxEntries -gt 0) {
        $MaxEntries
    } else {
        $allVolumesCount
    }

    $end = [Math]::Min($offset + $max, $allVolumesCount)

    if (-not $allVolumes -or $offset -ge $end) {
        return [PSCustomObject]@{
            VHDs = @();
            NextToken = ""
        }
    }

    $pagedVolumes = $allVolumes[$offset..($end-1)]
    $newNextToken = if ($end -lt $allVolumesCount) { $end.ToString() } else { "" }

    [PSCustomObject]@{
        VHDs = $pagedVolumes
        NextToken = $newNextToken
    }
}

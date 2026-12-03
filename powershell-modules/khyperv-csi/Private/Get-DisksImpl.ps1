function Get-DisksImpl{
    <#
        .SYNOPSIS
            List all defined PV volumes

        .DESCRIPTION
            Returns a JSON list of all volumes defined in the given PVStore directory

        .PARAMETER PVStore
            Directory where new PersistentVolume VHDs are stored

        .OUTPUTS
            [string] JSON list containing volume information
    #>

	param (
        [Parameter(Mandatory = $true)]
		[string]$PVStore,
        [int]$MaxEntries = 0,
        [string]$NextToken = ""
	)

    try {
        # Sometimes we get a windows short path here with a tilde (~) in the name.
        # Resolve it to the full path to avoid issues later on.
        $PVStore = (Get-Item -Path $PVStore).FullName
    	$storeDisks = Get-ChildItem -Path $PVStore -Filter "*.vhd*" | Get-VHD
    }
    catch {
        throw "INVALID_ARGUMENT : " + $_.Exception.Message
    }

    # Attached disks that don't reside in the PVStore are excluded.
    # These will be disks for VMs that are not managed by the CSI.
    $attachedDisks = Get-AttachedStoreDrive -PVStore $PVStore

    $unattachedDisks = if ($storeDisks -and -not $attachedDisks) {
        $storeDisks
    } elseif ($attachedDisks -and $storeDisks ) {
        Compare-Object -ReferenceObject $storeDisks -DifferenceObject $attachedDisks -Property Path -PassThru
    } else {
        @()
    }

    $allVolumes = Invoke-Command -ScriptBlock {

        $unattachedDisks |
        ForEach-Object {
            [PSCustomObject]@{
                DiskIdentifier = $_.DiskIdentifier
                Name = (Get-DiskName -Path $_.Path)
                Size = $_.Size
                Path = $_.Path
                Host = $null
            }
        }

        $attachedDisks |
        ForEach-Object {
            $attachedDisk = $_
            $vhd = Get-VHD -Path $attachedDisk.Path
            #$disk = $storeDisks | Where-Object { $_.Path -eq $attachedDisk.Path }
            $hostId = $attachedDisk.VMId
            [PSCustomObject]@{
                DiskIdentifier = $vhd.DiskIdentifier
                Name = (Get-DiskName -Path $_.Path)
                Size = $vhd.Size
                Path = $vhd.Path
                Host = $hostId
            }
        }
    }

    # Sort so that page offsets refer to the same order on every call
    $allVolumes = @($allVolumes | Sort-Object -Property DiskIdentifier)

    Select-Page -Items $allVolumes -MaxEntries $MaxEntries -NextToken $NextToken
}
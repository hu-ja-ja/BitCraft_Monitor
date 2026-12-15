function Test-TagListed {
    param(
        [string[]] $Tags,
        [Parameter(Mandatory)] [string] $Tag
    )
    $pattern = "^$([regex]::Escape($Tag))(?::|\s|$)"
    foreach ($line in $Tags) {
        if ($line -match $pattern) {
            return $true
        }
    }
    return $false
}

function Get-ReleaseNotes {
    param(
        [Parameter(Mandatory)] [string] $Changelog,
        [Parameter(Mandatory)] [string] $Version
    )
    $lines = $Changelog -split '\r?\n'
    $start = -1
    for ($i = 0; $i -lt $lines.Count; $i++) {
        if ($lines[$i] -match "^##\s+\[?$([regex]::Escape($Version))\]?(?:\([^)]*\))?(?:\s|$)") {
            $start = $i + 1
            break
        }
    }
    if ($start -lt 0) {
        throw "CHANGELOG.md has no '## $Version' section"
    }
    $end = $start
    while ($end -lt $lines.Count -and $lines[$end] -notmatch '^## ') {
        $end++
    }
    $notes = if ($start -lt $end) { $lines[$start..($end - 1)] -join "`n" } else { '' }
    if (-not $notes.Trim()) {
        throw "CHANGELOG.md section '## $Version' is empty"
    }
    return $notes
}

function Set-MygoVersion {
    param(
        [Parameter(Mandatory)] [string] $Config,
        [Parameter(Mandatory)] [string] $Version
    )
    $updated = $Config -replace '("version"\s*:\s*")\d+\.\d+\.\d+(")', "`${1}$Version`${2}"
    if (($updated | ConvertFrom-Json).version -ne $Version) {
        throw 'could not update the version in mygo.json'
    }
    return $updated
}

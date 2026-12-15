#Requires -Version 7.0
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'

. (Join-Path $PSScriptRoot 'release-lib.ps1')

function Invoke-Native {
    param(
        [Parameter(Mandatory)] [string] $Program,
        [Parameter(Mandatory)] [string[]] $Arguments
    )
    & $Program @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "$Program $($Arguments -join ' ') failed with exit code $LASTEXITCODE"
    }
}

$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    Invoke-Native jj @('git', 'fetch')

    # The release commits onto @- and moves main there, so refuse to run from a
    # feature branch: the tag would land outside main.
    $parentBookmarks = (Invoke-Native jj @('log', '-r', '@-', '--no-graph', '-T', 'bookmarks')).Trim()
    if ($parentBookmarks -notmatch '(^|\s)main(\s|$)') {
        throw "the working-copy parent is not on main (bookmarks: '$parentBookmarks'); check out main before releasing"
    }

    $empty = (Invoke-Native jj @('log', '-r', '@', '--no-graph', '-T', 'empty')).Trim()
    if ($empty -ne 'true') {
        throw 'the working copy is not clean; commit or discard your changes first'
    }

    $Version = (Read-Host 'Tag version (e.g. 0.2.0)').Trim().TrimStart('v')
    if ($Version -notmatch '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$') {
        throw "version must be x.y.z (got '$Version')"
    }
    $tag = "v$Version"

    if (Test-TagListed (Invoke-Native jj @('tag', 'list')) $tag) {
        throw "tag $tag already exists"
    }

    # mygo build -upload fails without the section, after the tag is already pushed.
    $null = Get-ReleaseNotes (Get-Content (Join-Path $root 'CHANGELOG.md') -Raw) $Version

    $configPath = Join-Path $root 'mygo.json'
    $config = Get-Content $configPath -Raw
    $updated = Set-MygoVersion $config $Version
    if ($updated -ne $config) {
        Set-Content $configPath $updated -NoNewline
    }

    Invoke-Native jj @('diff', '--stat')

    $empty = (Invoke-Native jj @('log', '-r', '@', '--no-graph', '-T', 'empty')).Trim()
    if ($empty -ne 'true') {
        Invoke-Native jj @('commit', '-m', "release $tag")
    }

    Invoke-Native jj @('bookmark', 'set', 'main', '-r', '@-')
    Invoke-Native jj @('tag', 'set', $tag, '-r', '@-')
    Invoke-Native jj @('git', 'push', '-b', 'main')
    Invoke-Native jj @('git', 'push', '-t', $tag)

    Write-Host ''
    Write-Host "Pushed $tag. The Release workflow builds and uploads to the draft release; publish it when it finishes."
} finally {
    Pop-Location
}

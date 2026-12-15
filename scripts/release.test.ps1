#Requires -Version 7.0
$ErrorActionPreference = 'Stop'

. (Join-Path $PSScriptRoot 'release-lib.ps1')

function Assert-Equal {
    param($Actual, $Expected, [string] $Name)
    if ($Actual -ne $Expected) {
        throw "${Name}: expected '$Expected', got '$Actual'"
    }
}

function Assert-Throws {
    param([scriptblock] $Action, [string] $Name)
    try {
        & $Action
    } catch {
        return
    }
    throw "${Name}: expected an error"
}

$tags = @(
    'v0.1.0: ywrxllmr 8b9a180b release v0.1.0',
    'v0.1.1: mmklsqup f59fce42 fix'
)
Assert-Equal (Test-TagListed $tags 'v0.1.0') $true 'existing tag'
Assert-Equal (Test-TagListed $tags 'v0.1.1') $true 'latest existing tag'
Assert-Equal (Test-TagListed $tags 'v0.1') $false 'tag prefix'
Assert-Equal (Test-TagListed @() 'v0.1.0') $false 'no tags'

$changelog = @'
# Changelog

## 0.2.0

- Added a thing.

## 0.1.0

- Old thing.
'@
Assert-Equal (Get-ReleaseNotes $changelog '0.2.0').Trim() '- Added a thing.' 'changelog section'
Assert-Equal (Get-ReleaseNotes "## [0.3.0](https://example.com) - 2026-01-01`n- Linked" '0.3.0').Trim() '- Linked' 'linked heading'
Assert-Throws { Get-ReleaseNotes $changelog '0.9.0' } 'missing section'
Assert-Throws { Get-ReleaseNotes "## 0.2.0`n`n## 0.1.0`n- Old" '0.2.0' } 'empty section'

$config = @'
{
  "name": "x",
  "version": "0.1.0"
}
'@
$updated = Set-MygoVersion $config '0.2.0'
Assert-Equal ($updated | ConvertFrom-Json).version '0.2.0' 'version update'
Assert-Equal ($updated | ConvertFrom-Json).name 'x' 'other fields'
Assert-Throws { Set-MygoVersion '{"version": "0.1.0-beta.1"}' '0.2.0' } 'unsupported version'

Write-Host 'release script checks passed'

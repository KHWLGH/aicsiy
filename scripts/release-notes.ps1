param(
    [Parameter(Mandatory = $true)][string]$Version,
    [string]$Repository = $env:GITHUB_REPOSITORY,
    [string]$OutPath = 'build/release-notes.md'
)

$ErrorActionPreference = 'Stop'
if ($Version.StartsWith('v')) { $Version = $Version.Substring(1) }
if ($Version -notmatch '^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$') {
    throw "Invalid release version: $Version"
}
if (!$Repository) { $Repository = 'KHWLGH/aicsiy' }
if ($Repository -notmatch '^[\w.-]+/[\w.-]+$') {
    throw "Invalid GitHub repository: $Repository"
}

$repoRoot = Split-Path -Parent $PSScriptRoot
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
$baseUrl = "https://github.com/$Repository/blob/v$Version/"

function Read-ChangelogBody([string]$Language) {
    $relPath = "changelog/$Version/$Language.md"
    $fullPath = Join-Path $repoRoot $relPath
    if (!(Test-Path -LiteralPath $fullPath -PathType Leaf)) {
        throw "Missing release changelog: $relPath"
    }
    $raw = ([System.IO.File]::ReadAllText($fullPath, $utf8NoBom) -replace "`r`n", "`n").Trim()
    # Strip optional top bilingual switcher line and version H1 heading.
    $lines = $raw -split "`n"
    $idx = 0
    if ($idx -lt $lines.Count -and $lines[$idx] -match '^\*\*.*\*\*.*\|.*\[.*\]\(.*\.md\)|^\[.*\]\(.*\.md\).*\|.*\*\*.*\*\*') {
        $idx++
        while ($idx -lt $lines.Count -and [string]::IsNullOrWhiteSpace($lines[$idx])) { $idx++ }
    }
    if ($idx -lt $lines.Count -and $lines[$idx] -match '^#\s+') {
        $idx++
        while ($idx -lt $lines.Count -and [string]::IsNullOrWhiteSpace($lines[$idx])) { $idx++ }
    }
    $body = (($lines[$idx..($lines.Count - 1)]) -join "`n").Trim()
    $substantive = [regex]::Replace($body, '(?m)^#{1,6}\s.*$', '').Trim()
    if (!$substantive) {
        throw "Release changelog body is empty: $relPath"
    }

    $sourceUri = [System.Uri]::new("$baseUrl$relPath")
    return [regex]::Replace($body, '\]\(([^\s)]+)([^)]*)\)', {
        param($m)
        $target = $m.Groups[1].Value
        $suffix = $m.Groups[2].Value
        if ($target -match '^(?:[a-zA-Z][a-zA-Z0-9+.-]*:|/)') {
            return $m.Value
        }
        $resolved = [System.Uri]::UnescapeDataString([System.Uri]::new($sourceUri, $target).AbsoluteUri)
        return "]($resolved$suffix)"
    })
}

$enBody = Read-ChangelogBody 'en-US'
$zhBody = Read-ChangelogBody 'zh-CN'

$midDot = [string][char]0x00B7
$zhLabel = [string]::new([char[]]@(0x7B80, 0x4F53, 0x4E2D, 0x6587))
$zhSummary = [string]::new([char[]]@(0x7B80, 0x4F53, 0x4E2D, 0x6587, 0x66F4, 0x65B0, 0x65E5, 0x5FD7))
$zhHistory = [string]::new([char[]]@(0x7248, 0x672C, 0x5386, 0x53F2))
$zhNotesLabel = [string]::new([char[]]@(0x5B8C, 0x6574, 0x8BF4, 0x660E, 0xFF1A))

$output = (@"
$enBody

Full notes: [English](${baseUrl}changelog/$Version/en-US.md) $midDot [$zhLabel](${baseUrl}changelog/$Version/zh-CN.md) $midDot [Changelog](${baseUrl}CHANGELOG.md)

<details>
<summary>$zhSummary ($Version)</summary>

$zhBody

${zhNotesLabel}[$zhLabel](${baseUrl}changelog/$Version/zh-CN.md) $midDot [$zhHistory](${baseUrl}CHANGELOG.md)

</details>
"@ -replace "`r`n", "`n").TrimEnd("`n") + "`n"

$resolvedOut = if ([System.IO.Path]::IsPathRooted($OutPath)) { $OutPath } else { Join-Path $repoRoot $OutPath }
$outDir = Split-Path -Parent $resolvedOut
if ($outDir) { New-Item -ItemType Directory -Force -Path $outDir | Out-Null }
[System.IO.File]::WriteAllText($resolvedOut, $output, $utf8NoBom)
Write-Host "Generated release notes: $resolvedOut"

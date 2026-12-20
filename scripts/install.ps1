#Requires -Version 5.1
<#
.SYNOPSIS
  One-command verified installer for Swarm Bridge on Windows (automatically configures Windows + all WSL 2 distros).
.EXAMPLE
  irm https://raw.githubusercontent.com/Mostro-Complexity/swarm-bridge/main/scripts/install.ps1 | iex
.EXAMPLE
  .\install.ps1 -DryRun
.EXAMPLE
  .\install.ps1 -Version v0.3.0
.EXAMPLE
  .\install.ps1 -NoPath   # do not add swarm-bridge to the user PATH (or set SWARM_BRIDGE_NO_PATH=1)
#>
param(
  [string]$Version = "",
  [switch]$Prerelease,
  [switch]$DryRun,
  [switch]$NoWSL,
  [switch]$NoPath,
  [string]$Agents = ""
)

$ErrorActionPreference = "Stop"
$Repo = if ($env:SWARM_BRIDGE_REPO) { $env:SWARM_BRIDGE_REPO } else { "Mostro-Complexity/swarm-bridge" }
$Api  = if ($env:SWARM_BRIDGE_RELEASE_API) { $env:SWARM_BRIDGE_RELEASE_API.TrimEnd("/") } else { "https://api.github.com/repos/$Repo" }

if ($env:PROCESSOR_ARCHITECTURE -ne "AMD64" -and [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture -ne "X64") {
  throw "Prebuilt binaries currently support x86-64 (amd64) only."
}

$Headers = @{ "User-Agent" = "swarm-bridge-installer"; "Accept" = "application/vnd.github+json" }
if (-not $Version) {
  if ($Prerelease) {
    $rels = Invoke-RestMethod -Uri "$Api/releases?per_page=10" -Headers $Headers
    $rel = $rels | Where-Object { -not $_.draft } | Select-Object -First 1
  } else {
    $rel = Invoke-RestMethod -Uri "$Api/releases/latest" -Headers $Headers
  }
  $Version = $rel.tag_name
}
$Version = "v" + $Version.TrimStart("v")
if ($Version -notmatch '^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$') {
  throw "Invalid release tag: $Version"
}

$Asset = "swarm-bridge-windows-amd64.exe"
$BaseUrl = "https://github.com/$Repo/releases/download/$Version"
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("swarm-bridge-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $TmpDir | Out-Null

try {
  $ExePath = Join-Path $TmpDir $Asset
  $SumPath = Join-Path $TmpDir "SHA256SUMS.txt"

  Write-Host "Downloading Swarm Bridge $Version ($Asset)..."
  Invoke-WebRequest -Uri "$BaseUrl/$Asset" -OutFile $ExePath -Headers $Headers
  Invoke-WebRequest -Uri "$BaseUrl/SHA256SUMS.txt" -OutFile $SumPath -Headers $Headers

  Write-Host "Verifying SHA-256 checksum..."
  $expected = $null
  foreach ($line in (Get-Content $SumPath)) {
    if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(.+?)\s*$') {
      if ($Matches[2] -eq $Asset) {
        $expected = $Matches[1].ToLowerInvariant()
        break
      }
    }
  }
  if (-not $expected) {
    throw "Could not find $Asset in SHA256SUMS.txt"
  }
  $actual = (Get-FileHash -Path $ExePath -Algorithm SHA256).Hash.ToLowerInvariant()
  if ($actual -ne $expected) {
    throw "SHA-256 mismatch for ${Asset}: expected $expected, got $actual"
  }
  Write-Host "SHA-256 verified ($($actual.Substring(0, 12)))."

  $ArgsList = @("install")
  if ($DryRun) { $ArgsList += "--dry-run" }
  if ($NoWSL)  { $ArgsList += "--no-wsl" }
  if ($NoPath) { $ArgsList += "--no-path" }
  if ($Agents) { $ArgsList += @("--agents", $Agents) }

  Write-Host "Running $Asset $($ArgsList -join ' ')..."
  & $ExePath @ArgsList
  if ($LASTEXITCODE -ne 0) {
    throw "Installer exited with code $LASTEXITCODE"
  }

  if (-not $DryRun) {
    $StateDir = if ($env:SWARM_BRIDGE_HOME) { $env:SWARM_BRIDGE_HOME } else { Join-Path $env:USERPROFILE ".swarm-bridge" }
    $BinDir = Join-Path $StateDir "bin"
    $SkipPath = $NoPath -or ($env:SWARM_BRIDGE_NO_PATH -and @("0", "false", "no") -notcontains $env:SWARM_BRIDGE_NO_PATH)
    Write-Host ""
    if ($SkipPath) {
      Write-Host "Done. Run it with the full path: $(Join-Path $BinDir 'swarm-bridge.exe') panel"
    } else {
      # The installer updated the user PATH for new terminals; make it work in this window too.
      $entries = @($env:Path -split ';' | ForEach-Object { $_.Trim().TrimEnd('\') })
      if ($entries -notcontains $BinDir.TrimEnd('\')) {
        $env:Path = "$BinDir;$env:Path"
      }
      Write-Host "Done. ``swarm-bridge`` is ready in this PowerShell window (and in new terminals) - try: swarm-bridge panel"
    }
  }
} finally {
  Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $TmpDir
}

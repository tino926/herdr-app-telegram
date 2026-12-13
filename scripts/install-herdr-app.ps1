# One-line installer for herdr-app-telegram on Windows.
# Usage:
#   irm https://raw.githubusercontent.com/tino926/herdr-app-telegram/main/scripts/install-herdr-app.ps1 | iex

$ErrorActionPreference = "Stop"
$Repo = "tino926/herdr-app-telegram"
$BinDir = Join-Path $env:LOCALAPPDATA "Programs\herdr-app-tg"
$ExePath = Join-Path $BinDir "herdr-app-tg.exe"
$ModDir = Join-Path $env:USERPROFILE ".config\herdr-app\mods\herdr-telegram"

New-Item -ItemType Directory -Force -Path $BinDir, $ModDir | Out-Null

Write-Host "Fetching latest release of $Repo..."
$release = Invoke-RestMethod "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ "User-Agent" = "herdr-app-telegram-installer" }
$asset = $release.assets | Where-Object { $_.name -eq "herdr-app-tg_windows_amd64.exe" } | Select-Object -First 1
if (-not $asset) {
    throw "Could not find herdr-app-tg_windows_amd64.exe in release $($release.tag_name)"
}

Write-Host "Downloading $($asset.name) ($($release.tag_name))..."
Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $ExePath

$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($userPath -notlike "*$BinDir*") {
    [Environment]::SetEnvironmentVariable("Path", ($userPath.TrimEnd(";") + ";" + $BinDir), "User")
    $env:Path = $env:Path.TrimEnd(";") + ";" + $BinDir
    Write-Host "Added $BinDir to User PATH."
}

Write-Host "Installing Herdr App mod to $ModDir..."
$rawBase = "https://raw.githubusercontent.com/$Repo/$($release.tag_name)/mod/herdr-telegram"
Invoke-WebRequest -Uri "$rawBase/mod.json" -OutFile (Join-Path $ModDir "mod.json")
Invoke-WebRequest -Uri "$rawBase/main.js" -OutFile (Join-Path $ModDir "main.js")

Write-Host ""
Write-Host "Installed herdr-app-tg ($($release.tag_name)) to $ExePath"
Write-Host "Next step: run 'herdr-app-tg setup' to pair your Telegram bot and forum group."

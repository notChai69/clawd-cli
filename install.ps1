# Установка clawd на Windows:  irm https://raw.githubusercontent.com/notChai69/clawd-cli/main/install.ps1 | iex
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$repo = 'notChai69/clawd-cli'
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$dir = Join-Path $env:LOCALAPPDATA 'Clawd\bin'
New-Item -ItemType Directory -Force $dir | Out-Null
$exe = Join-Path $dir 'clawd.exe'
$tmp = "$exe.new"
Write-Host ''
Write-Host '  Ставлю clawd…' -ForegroundColor Magenta
Invoke-WebRequest "https://github.com/$repo/releases/latest/download/clawd-windows-$arch.exe" -OutFile $tmp -UseBasicParsing
Get-ChildItem "$exe.old*" -ErrorAction SilentlyContinue | Remove-Item -ErrorAction SilentlyContinue
if (Test-Path $exe) { Rename-Item $exe ("clawd.exe.old" + (Get-Random)) }
Move-Item $tmp $exe -Force
$p = [Environment]::GetEnvironmentVariable('Path', 'User')
if (-not (($p -split ';') -contains $dir)) {
	[Environment]::SetEnvironmentVariable('Path', (($p.TrimEnd(';') + ';' + $dir).TrimStart(';')), 'User')
}
if (-not (($env:Path -split ';') -contains $dir)) { $env:Path += ";$dir" }
$v = & $exe version
Write-Host "  ✓ $v установлен в $dir" -ForegroundColor Green
Write-Host ''
Write-Host '  Дальше:  clawd login   — вход через Telegram' -ForegroundColor Gray
Write-Host '           clawd         — чат' -ForegroundColor Gray
Write-Host '  (в новых окнах терминала команда clawd работает сразу)' -ForegroundColor DarkGray
Write-Host ''

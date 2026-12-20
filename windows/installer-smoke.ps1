# Run on the disposable hosted Windows runner, never on a user's PC.
param([switch]$CIHost)
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') { throw 'This smoke requires a disposable GitHub-hosted Windows runner' }
$root = Split-Path $PSScriptRoot -Parent
$installerDir = if ($CIHost) { 'build/windows-ci-installer' } else { 'build/windows-installer' }
$installer = Join-Path $root "$installerDir/WatchMyMedia-development-x64-setup-unsigned.exe"
# In Program Files: the installer refuses a folder under one the PC's users
# could rename, as the runner's own folders are to it.
$install = Join-Path $env:ProgramFiles 'WatchMyMedia Installer Smoke'
$data = Join-Path $env:LOCALAPPDATA 'WatchMyMedia'
if (Test-Path $data) { throw 'Expected a fresh hosted user profile' }
New-Item -ItemType Directory -Force $data | Out-Null
Set-Content (Join-Path $data 'keep-data.txt') 'fictional library data'
function Install-App {
  $p = Start-Process $installer -ArgumentList @('/S', ('/D=' + $install)) -Wait -PassThru
  if ($p.ExitCode -ne 0) { throw "Installer exit $($p.ExitCode)" }
  if (!(Test-Path (Join-Path $install 'uninstall.exe'))) { throw 'Uninstaller missing' }
}
# A folder the installer refuses, with a program in WatchMyMedia's name in
# it, as one of the PC's users could have put there: the installer runs
# nothing from it, neither before it checks the folder nor after refusing
# it. The program leaves a mark if it runs.
$planted = Join-Path $env:SystemDrive 'WatchMyMedia Planted Smoke'
$mark = Join-Path $env:TEMP "planted-ran-$([guid]::NewGuid().ToString('N')).txt"
$source = Join-Path $env:TEMP 'planted-source'
New-Item -ItemType Directory -Force $planted, $source | Out-Null
@'
package main

import "os"

func main() { _ = os.WriteFile(os.Getenv("WMM_PLANTED_MARK"), []byte(os.Args[0]), 0o600) }
'@ | Set-Content -Encoding utf8NoBOM (Join-Path $source 'main.go')
Push-Location $source
try {
  go build -o (Join-Path $planted 'WatchMyMedia.exe') main.go
  if ($LASTEXITCODE) { throw 'The planted program did not build' }
} finally { Pop-Location }
Set-Content (Join-Path $planted 'notes.txt') 'not WatchMyMedia''s'
$env:WMM_PLANTED_MARK = $mark
try {
  $p = Start-Process $installer -ArgumentList @('/S', ('/D=' + $planted)) -Wait -PassThru
} finally { Remove-Item Env:WMM_PLANTED_MARK }
if ($p.ExitCode -ne 1) { throw "The installer took a folder with another program's file in it: exit $($p.ExitCode)" }
if (Test-Path $mark) { throw "The installer ran the program planted in the folder it refused: $(Get-Content $mark)" }
Remove-Item $planted, $source -Recurse -Force
# A drive Windows 11 formats lets every signed-in user modify its top, and
# so delete it, which no one can: a new folder there is taken, as the
# installer's refusals advise, and so is the update task it adds to run
# from it as SYSTEM. The runner's Windows formats a drive's top otherwise,
# so it is given Windows 11's permissions after it is logged.
$letter = 'WVUTSRQPONMLKJIH'.ToCharArray() | Where-Object { !(Test-Path "$($_):\") } | Select-Object -First 1
if (!$letter) { throw 'No drive letter is free for the formatted drive' }
$vhd = Join-Path $env:RUNNER_TEMP 'WatchMyMedia smoke drive.vhdx'
$steps = Join-Path $env:RUNNER_TEMP 'WatchMyMedia smoke drive.txt'
@"
create vdisk file="$vhd" maximum=64 type=expandable
select vdisk file="$vhd"
attach vdisk
create partition primary
format fs=ntfs quick label=WMMSmoke
assign letter=$letter
"@ | Set-Content -Encoding ascii $steps
& diskpart.exe /s $steps | Out-Host
if ($LASTEXITCODE) { throw "diskpart exit $LASTEXITCODE" }
$top = "$($letter):\"
Write-Output "The formatted drive's top, owned by $((Get-Acl $top).Owner):"
& icacls.exe $top | Out-Host
$acl = Get-Acl $top
$acl.SetSecurityDescriptorSddlForm('D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1301bf;;;AU)(A;OICI;0x1200a9;;;BU)', 'Access')
Set-Acl $top $acl
& icacls.exe $top | Out-Host
$onDrive = Join-Path $top 'WatchMyMedia'
$p = Start-Process $installer -ArgumentList @('/S', ('/D=' + $onDrive)) -Wait -PassThru
if ($p.ExitCode -ne 0) { throw "The installer refused a new folder at the top of a formatted drive: exit $($p.ExitCode)" }
$task = Get-ScheduledTask -TaskPath '\WatchMyMedia\' -TaskName 'Worker update' -ErrorAction SilentlyContinue
if (!$task -or $task.Actions[0].Execute -ne (Join-Path $onDrive 'WatchMyMedia.exe')) { throw "The update task wasn't added to run from $onDrive" }
$p = Start-Process (Join-Path $onDrive 'uninstall.exe') -ArgumentList @('/S', ('_?=' + $onDrive)) -Wait -PassThru
if ($p.ExitCode -ne 0) { throw "Uninstall from the formatted drive exit $($p.ExitCode)" }
"select vdisk file=`"$vhd`"`ndetach vdisk" | Set-Content -Encoding ascii $steps
& diskpart.exe /s $steps | Out-Host
Remove-Item $vhd, $steps -Force
Install-App
try {
  $rule = Get-NetFirewallRule -DisplayName 'WatchMyMedia server'
  if (!$rule -or [int]$rule.Profile -ne 3) { throw 'Expected private/domain firewall rule' }
  $program = ($rule | Get-NetFirewallApplicationFilter).Program
  if ($program -ne (Join-Path $install 'watchmymedia-server.exe')) { throw 'Firewall rule targets the wrong program' }
  $listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback,0)
  $listener.Start(); $port=$listener.LocalEndpoint.Port; $listener.Stop()
  $env:WATCHMYMEDIA_DISCOVERY='false'
  $env:WATCHMYMEDIA_HOST='127.0.0.1'
  $env:WATCHMYMEDIA_UPDATES_ENABLED='false'
  $env:WATCHMYMEDIA_TRANSCODE_HWACCEL='software'
  $app = Join-Path $install 'WatchMyMedia.exe'
  $tray = Start-Process $app -ArgumentList @('-no-browser','-data-dir',('"'+$data+'"'),'-port',$port) -PassThru
  $ready=$false
  $deadline=(Get-Date).AddSeconds(60)
  while ((Get-Date) -lt $deadline) {
    try { $s=Invoke-RestMethod "http://127.0.0.1:$port/api/playback/local" -TimeoutSec 2; $ready=$s.setupRequired; if($ready){break} } catch {}
    Start-Sleep -Milliseconds 200
  }
  if (!$ready) { throw 'Installed server did not answer with fresh setup' }
  $setup=Invoke-WebRequest "http://127.0.0.1:$port/setup" -TimeoutSec 5
  if ($setup.StatusCode -ne 200 -or !$setup.Content.Contains('<div id="root">')) { throw 'Installed web setup app is missing' }
  # Where the approval page sends the browser: the app, which brings its
  # window forward as a second launch does, and nothing else any page sends.
  $scheme = 'HKLM:\SOFTWARE\Classes\watchmymedia-worker'
  $command = (Get-ItemProperty "$scheme\shell\open\command").'(default)'
  if ($null -eq (Get-ItemProperty $scheme).'URL Protocol' -or $command -ne ('"' + $app + '" -link "%1"')) { throw "The worker's approval address isn't registered: $command" }
  $link = Start-Process $app -ArgumentList @('-link', 'watchmymedia-worker://approved') -PassThru
  if (!$link.WaitForExit(10000) -or $link.ExitCode -ne 0 -or $tray.HasExited) { throw 'The approval address did not hand off to the running tray' }
  foreach ($bad in @(@('-link', 'watchmymedia-worker://elsewhere'), @('-link', 'watchmymedia-worker://approved', '-quit'),
      @('-link', 'watchmymedia-worker://approved?request=0123456789abcdef&grant=short'),
      @('-link', '"watchmymedia-worker://approved?request=0123456789abcdef&grant=AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_AbCd\" -quit"'))) {
    $p = Start-Process $app -ArgumentList $bad -Wait -PassThru
    if ($p.ExitCode -ne 2 -or $tray.HasExited) { throw "WatchMyMedia took $($bad -join ' '): exit $($p.ExitCode)" }
  }
  # Upgrade must stop the running tray before replacing its executable.
  Install-App
  if (!$tray.WaitForExit(15000)) { throw 'Upgrade left the old tray running' }
  if (!(Test-Path (Join-Path $data 'keep-data.txt'))) { throw 'Upgrade lost data' }
  $uninstaller=Join-Path $install 'uninstall.exe'
  # NSIS copies its uninstaller to TEMP; _?= keeps it in place for a waited smoke.
  $p=Start-Process $uninstaller -ArgumentList @('/S',('_?='+$install)) -Wait -PassThru
  if($p.ExitCode -ne 0) { throw "Uninstall exit $($p.ExitCode)" }
  if (Test-Path $app) { throw 'Uninstall left the tray executable' }
  if (Get-NetFirewallRule -DisplayName 'WatchMyMedia server' -ErrorAction SilentlyContinue) { throw 'Uninstall left its firewall rule' }
  if (Test-Path 'HKLM:\SOFTWARE\Classes\watchmymedia-worker') { throw "Uninstall left the worker's approval address" }
  if (!(Test-Path (Join-Path $data 'keep-data.txt'))) { throw 'Uninstall lost data' }
  Write-Output 'Installer smoke passed: a refused folder whose program never ran, a new folder at the top of a formatted drive, install, program-scoped firewall, launch, the approval address, running upgrade, uninstall, data retained'
} finally {
  if ($tray -and !$tray.HasExited) { Stop-Process -Id $tray.Id -Force }
  $logs=Join-Path $root 'build/windows-smoke/installed/Logs'
  New-Item -ItemType Directory -Force $logs | Out-Null
  Copy-Item (Join-Path $data 'Logs/*.log*') $logs -ErrorAction SilentlyContinue
}

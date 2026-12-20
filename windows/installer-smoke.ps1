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
  Write-Output 'Installer smoke passed: install, program-scoped firewall, launch, the approval address, running upgrade, uninstall, data retained'
} finally {
  if ($tray -and !$tray.HasExited) { Stop-Process -Id $tray.Id -Force }
  $logs=Join-Path $root 'build/windows-smoke/installed/Logs'
  New-Item -ItemType Directory -Force $logs | Out-Null
  Copy-Item (Join-Path $data 'Logs/*.log*') $logs -ErrorAction SilentlyContinue
}

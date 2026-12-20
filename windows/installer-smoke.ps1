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
New-Item -ItemType Directory -Force $planted, "$source\planted", "$source\mapper" | Out-Null
@'
package main

import "os"

func main() { _ = os.WriteFile(os.Getenv("WMM_PLANTED_MARK"), []byte(os.Args[0]), 0o600) }
'@ | Set-Content -Encoding utf8NoBOM (Join-Path $source 'planted\main.go')
# And one that maps a file to write and closes its handles, as a program of
# one of the PC's users could before an install, then writes through the
# view when asked.
@'
package main

import (
	"os"
	"syscall"
	"time"
	"unsafe"
)

func main() {
	file, ask := os.Args[1], os.Args[2]
	name, _ := syscall.UTF16PtrFromString(file)
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		os.Exit(1)
	}
	m, err := syscall.CreateFileMapping(h, nil, syscall.PAGE_READWRITE, 0, 0, nil)
	syscall.CloseHandle(h)
	if err != nil {
		os.Exit(1)
	}
	addr, err := syscall.MapViewOfFile(m, syscall.FILE_MAP_WRITE, 0, 0, 0)
	syscall.CloseHandle(m)
	if err != nil {
		os.Exit(1)
	}
	view := unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&addr))), 64)
	_ = os.WriteFile(ask+".mapped", nil, 0o600)
	for {
		if _, err := os.Stat(ask); err == nil {
			copy(view, "written through an old view")
			_ = os.WriteFile(ask+".written", nil, 0o600)
			select {}
		}
		time.Sleep(100 * time.Millisecond)
	}
}
'@ | Set-Content -Encoding utf8NoBOM (Join-Path $source 'mapper\main.go')
$plantedExe = Join-Path $source 'planted.exe'
$mapper = Join-Path $source 'mapper.exe'
foreach ($build in @(@('planted', $plantedExe), @('mapper', $mapper))) {
  Push-Location (Join-Path $source $build[0])
  try {
    go build -o $build[1] main.go
    if ($LASTEXITCODE) { throw "The $($build[0]) program did not build" }
  } finally { Pop-Location }
}
function Install-Planted([string]$dir) {
  $env:WMM_PLANTED_MARK = $mark
  try {
    (Start-Process $installer -ArgumentList @('/S', ('/D=' + $dir)) -Wait -PassThru).ExitCode
  } finally { Remove-Item Env:WMM_PLANTED_MARK }
}
Copy-Item $plantedExe (Join-Path $planted 'WatchMyMedia.exe')
Set-Content (Join-Path $planted 'notes.txt') 'not WatchMyMedia''s'
$code = Install-Planted $planted
if ($code -ne 1) { throw "The installer took a folder with another program's file in it: exit $code" }
if (Test-Path $mark) { throw "The installer ran the program planted in the folder it refused: $(Get-Content $mark)" }
Remove-Item $planted -Recurse -Force
# A drive Windows 11 formats lets every signed-in user modify its top, and
# so delete it, which no one can: a new folder there is taken, as the
# installer's refusals advise, and so is the update task it adds to run
# from it as SYSTEM. The runner's Windows formats a drive's top otherwise,
# so it is given Windows 11's permissions after it is logged. The install
# writes some 270 MB: on a drive too small for it NSIS stops with exit 2.
$letter = 'WVUTSRQPONMLKJIH'.ToCharArray() | Where-Object { !(Test-Path "$($_):\") } | Select-Object -First 1
if (!$letter) { throw 'No drive letter is free for the formatted drive' }
$vhd = Join-Path $env:RUNNER_TEMP 'WatchMyMedia smoke drive.vhdx'
$steps = Join-Path $env:RUNNER_TEMP 'WatchMyMedia smoke drive.txt'
@"
create vdisk file="$vhd" maximum=1024 type=expandable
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
# An install the PC's users could change, as one in a folder they could
# was: one of them has put their own program in WatchMyMedia.exe's place
# and mapped the uninstaller to write. The installer runs neither and
# never closes the folder in place: it moves it aside whole, once nothing
# runs from it, and writes every file new, in a new folder that only
# administrators may change. While something holds the folder it can't
# move it, and stops, leaving it as it was and starting nothing in it.
$open = Join-Path $env:SystemDrive 'WatchMyMedia Open Smoke'
function Open-Install {
  & icacls.exe $open /grant '*S-1-5-11:(OI)(CI)M' | Out-Null
  if ($LASTEXITCODE) { throw "icacls exit $LASTEXITCODE" }
  $exe = Join-Path $open 'WatchMyMedia.exe'
  Copy-Item $plantedExe $exe -Force
  & icacls.exe $exe /setowner '*S-1-5-32-545' | Out-Null
  if ($LASTEXITCODE) { throw "icacls exit $LASTEXITCODE" }
}
function Object-Id([string]$path) { (& fsutil.exe file queryfileid $path) -join '' }
$code = Install-Planted $open
if ($code -ne 0) { throw "Installer exit $code" }
Open-Install
$folderWas = Object-Id $open
$holder = Start-Process pwsh -ArgumentList @('-NoProfile', '-Command', 'Start-Sleep 300') -WorkingDirectory $open -WindowStyle Hidden -PassThru
try {
  Start-Sleep 2
  $code = Install-Planted $open
} finally { Stop-Process -Id $holder.Id -Force; $holder.WaitForExit() }
if ($code -ne 1) { throw "The installer took a folder another program held: exit $code" }
if (Test-Path $mark) { throw "The installer ran the program put in the folder it couldn't move: $(Get-Content $mark)" }
if ((Object-Id $open) -ne $folderWas -or (Test-Path "$open (old*)")) { throw 'A folder the installer could not move was changed' }
$ask = Join-Path $env:TEMP "mapped-$([guid]::NewGuid().ToString('N'))"
$uninstallerWas = Object-Id (Join-Path $open 'uninstall.exe')
$view = Start-Process $mapper -ArgumentList @(('"' + (Join-Path $open 'uninstall.exe') + '"'), ('"' + $ask + '"')) -WindowStyle Hidden -PassThru
try {
  $deadline = (Get-Date).AddSeconds(15)
  while (!(Test-Path "$ask.mapped") -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 100 }
  if (!(Test-Path "$ask.mapped")) { throw 'The mapping program did not map the uninstaller' }
  $code = Install-Planted $open
  if ($code -ne 0) { throw "The installer refused an install the PC's users could change: exit $code" }
  if (Test-Path $mark) { throw "The installer ran the program put in the install: $(Get-Content $mark)" }
  if ((Object-Id $open) -eq $folderWas -or (Object-Id (Join-Path $open 'uninstall.exe')) -eq $uninstallerWas) { throw 'The install outlived the installer: its folder or uninstaller is the old one' }
  $app = Join-Path $open 'WatchMyMedia.exe'
  if ((Get-FileHash $app).Hash -eq (Get-FileHash $plantedExe).Hash -or (Get-Acl $app).Owner -ne 'BUILTIN\Administrators') { throw 'The program put in the install is still there' }
  if ((Get-Acl $open).Access | Where-Object { $_.IdentityReference -like '*Authenticated Users' }) { throw "The new folder lets the PC's users change it: $(& icacls.exe $open)" }
  New-Item -ItemType File $ask | Out-Null
  $deadline = (Get-Date).AddSeconds(15)
  while (!(Test-Path "$ask.written") -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 100 }
  if (!(Test-Path "$ask.written")) { throw 'The mapping program did not write' }
  if ([System.Text.Encoding]::ASCII.GetString([System.IO.File]::ReadAllBytes((Join-Path $open 'uninstall.exe')), 0, 27) -eq 'written through an old view') { throw 'An old view wrote the new uninstaller' }
} finally { Stop-Process -Id $view.Id -Force -ErrorAction SilentlyContinue; $view.WaitForExit() }
Write-Output "Kept aside: $((Get-ChildItem "$open (old*)" -Recurse -ErrorAction SilentlyContinue).FullName -join ', ')"
$p = Start-Process (Join-Path $open 'uninstall.exe') -ArgumentList @('/S', ('_?=' + $open)) -Wait -PassThru
if ($p.ExitCode -ne 0) { throw "Uninstall exit $($p.ExitCode)" }
Get-Item $open, "$open (old*)", $source, "$ask*" -ErrorAction SilentlyContinue | Remove-Item -Recurse -Force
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
  Write-Output 'Installer smoke passed: a refused folder whose program never ran, a new folder at the top of a formatted drive, an install the PC''s users could change moved aside, install, program-scoped firewall, launch, the approval address, running upgrade, uninstall, data retained'
} finally {
  if ($tray -and !$tray.HasExited) { Stop-Process -Id $tray.Id -Force }
  $logs=Join-Path $root 'build/windows-smoke/installed/Logs'
  New-Item -ItemType Directory -Force $logs | Out-Null
  Copy-Item (Join-Path $data 'Logs/*.log*') $logs -ErrorAction SilentlyContinue
}

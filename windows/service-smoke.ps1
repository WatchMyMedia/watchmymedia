# The server as a Windows service, on disposable hosted Windows only. First
# what its virtual account sees of the machine and its GPUs, beside the
# runner's user. Then the feature as people get it: a per-user server with a
# local library folder, one on a drive letter mapped to a share the
# service's account may read, and one on a share only a NAS user may read;
# the installer's /SERVICE moving it into the service; the folder it can't
# read and the access the tray gives; the NAS sign-in; Windows restarting a
# crashed server; another port; switching back and again as the tray does;
# an upgrade; the worker's service, set up and removed over the tray's pipe,
# with its privileges, Keep awake applied as it changes and its key handed
# back first; and uninstalling, which keeps the data and takes the update
# task.
# Evidence: build/windows-service-smoke (an artifact) and the step summary.
param([switch]$CIHost)
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'service-process-lib.ps1')
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') { throw 'This smoke requires disposable hosted Windows CI' }
$root = Split-Path $PSScriptRoot -Parent
$appDir = Join-Path $root $(if ($CIHost) { 'build/windows-ci-app' } else { 'build/windows-app' })
$evidence = Join-Path $root 'build/windows-service-smoke'
$install = Join-Path $env:ProgramFiles 'WatchMyMedia Service Smoke'
$installer = Join-Path $root "$(if ($CIHost) { 'build/windows-ci-installer' } else { 'build/windows-installer' })/WatchMyMedia-development-x64-setup-unsigned.exe"
$perUser = Join-Path $env:LOCALAPPDATA 'WatchMyMedia'
$drive = 'W:\'
$data = Join-Path $env:ProgramData 'WatchMyMedia'
$work = 'C:\WMMServiceSmoke' # no spaces: it goes through cmd.exe and sc.exe
$name = 'WatchMyMedia'
$account = "NT SERVICE\$name"
$shareName = 'WMMServiceSmoke'
# A share only a named local user may read, as on a NAS: the service reaches
# it only by connecting with that user's name and password.
$credShare = 'WMMCredentialed'
$nasUser = 'wmmnas'
$nasPassword = 'T' + [guid]::NewGuid().ToString('N') + '!a'
$tray = Join-Path $install 'WatchMyMedia.exe'
$server = Join-Path $install 'watchmymedia-server.exe'
$findings = [System.Collections.Generic.List[string]]::new()
function Note([string]$line) { $findings.Add($line); Write-Output $line }

if (Get-Service $name -ErrorAction SilentlyContinue) { throw "A $name service already exists" }
if (Test-Path $data) { throw "$data already exists" }
New-Item -ItemType Directory -Force $evidence, $work | Out-Null

function Free-Port {
  $l = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, 0)
  $l.Start(); $p = $l.LocalEndpoint.Port; $l.Stop(); return $p
}
# The tray app is a GUI program: run it to completion with its output in files.
function Tray([string[]]$arguments) {
  $out = Join-Path $evidence 'tray.out'; $err = Join-Path $evidence 'tray.err'
  $p = Start-Process $tray -ArgumentList (@('-no-browser') + $arguments) -Wait -PassThru -NoNewWindow -RedirectStandardOutput $out -RedirectStandardError $err
  $text = (Get-Content -Raw $out -ErrorAction SilentlyContinue) + (Get-Content -Raw $err -ErrorAction SilentlyContinue)
  if ($p.ExitCode -ne 0) { throw "WatchMyMedia.exe $($arguments -join ' ') exited $($p.ExitCode): $text" }
  return $text
}
# Step runs a -service step as the tray does: over a pipe made for it, with
# $Ask (one JSON message) first, answering a key it hands back with $Kept.
# It returns every line the step sent, raw, and throws if the step didn't
# exit $Expect, or took longer than any step may.
function Step([string[]]$arguments, [string]$Ask, [bool]$Kept = $true, [int]$Expect = 0) {
  $pipeName = 'WatchMyMedia-' + [guid]::NewGuid().ToString('N')
  # The tray's pipe holds 64 KiB each way (service.Listen), so neither end's
  # write waits for the other to read. With none, as .NET makes one by
  # default, a step that says where it is before reading $Ask waited for
  # this to read while this waited for it to take $Ask.
  $pipe = [System.IO.Pipes.NamedPipeServerStream]::new($pipeName, [System.IO.Pipes.PipeDirection]::InOut, 1,
    [System.IO.Pipes.PipeTransmissionMode]::Byte, [System.IO.Pipes.PipeOptions]::Asynchronous, 65536, 65536)
  $what = "WatchMyMedia.exe $($arguments -join ' ')"
  $deadline = (Get-Date).AddMinutes(3)
  function Before([System.Threading.Tasks.Task]$task, [string]$doing) {
    while (!$task.Wait(200)) {
      if ((Get-Date) -gt $deadline) { throw "$what was still $doing after 3 minutes: $($lines -join ' ')" }
    }
  }
  try {
    $p = Start-Process $tray -ArgumentList (@('-no-browser') + $arguments + @('-pipe', "\\.\pipe\$pipeName")) -PassThru -NoNewWindow
    $lines = @()
    $connected = $pipe.WaitForConnectionAsync()
    while (!$connected.Wait(200)) {
      if ($p.HasExited) { throw "$what ended without connecting: exit $($p.ExitCode)" }
      if ((Get-Date) -gt $deadline) { throw "$what didn't connect within 3 minutes" }
    }
    $writer = [System.IO.StreamWriter]::new($pipe); $writer.AutoFlush = $true
    $reader = [System.IO.StreamReader]::new($pipe)
    if ($Ask) { Before $writer.WriteLineAsync($Ask) 'taking what to do' }
    while ($true) {
      $next = $reader.ReadLineAsync()
      Before $next 'running'
      if ($null -eq ($line = $next.Result)) { break }
      $lines += $line
      if (($line | ConvertFrom-Json).worker) { Before $writer.WriteLineAsync($(if ($Kept) { '{"kept":true}' } else { '{}' })) 'handing the key back' }
    }
    if (!$p.WaitForExit([math]::Max(0, ($deadline - (Get-Date)).TotalMilliseconds))) { throw "$what was still running after 3 minutes: $($lines -join ' ')" }
    if ($p.ExitCode -ne $Expect) { throw "$what exited $($p.ExitCode), not $Expect`: $($lines -join ' ')" }
    return $lines
  } finally { $pipe.Dispose() }
}
function Wait-Server([int]$port, [int]$seconds) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) {
    try { return Invoke-RestMethod "http://127.0.0.1:$port/api/server" -TimeoutSec 2 } catch { Start-Sleep -Milliseconds 250 }
  }
  throw "No server answered /api/server on port $port within $seconds s"
}
function Service-PID { return [int](Get-CimInstance Win32_Service -Filter "Name='$name'").ProcessId }
function Log { return Get-Content -Raw (Join-Path $data 'Logs\server.log') -ErrorAction SilentlyContinue }
# The service's SID, which Windows computes from its name: icacls shows a
# grant by it once the service, and with it the account's name, is gone.
$sid = [regex]::Match((& sc.exe showsid $name | Out-String), 'S-1-5-80(-\d+)+').Value
if (!$sid) { throw "sc showsid gave no SID for $name" }
# Whether a folder's own list grants the service's account, by name or SID.
# icacls prints a line an entry: join them, since -match on a list filters it.
function Has-Grant([string]$path) {
  $acl = (& icacls $path) -join "`n"
  return $acl -match [regex]::Escape($account) -or $acl -match [regex]::Escape($sid)
}

try {
  Note "Runner: $(whoami), session $([System.Diagnostics.Process]::GetCurrentProcess().SessionId), $((Get-CimInstance Win32_OperatingSystem).Caption) $([Environment]::OSVersion.Version)"
  Note "Display adapters: $((Get-CimInstance Win32_VideoController | ForEach-Object { $_.Name }) -join '; ')"
  New-Item -ItemType Directory -Force $install | Out-Null
  # Only what the installer puts there: it closes a folder that already has
  # files only when they are all its own, and refuses this one otherwise.
  Copy-Item (Join-Path $appDir '*') $install -Exclude 'CI-ONLY.txt'

  # Folders only SYSTEM, Administrators and this user can read, like a
  # profile's Videos folder: the service reads what it is granted and no more.
  $granted = "$work\Granted"; $denied = "$work\Denied"; $shared = "$work\Shared"; $credentialed = "$work\Credentialed"; $probe = "$work\probe"
  New-Item -ItemType Directory -Force $granted, $denied, $shared, $credentialed, $probe | Out-Null
  & icacls $work /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' "$(whoami):(OI)(CI)F" | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'icacls could not protect the test folders' }
  $ffmpeg = Join-Path $install 'ffmpeg.exe'
  function Make-Video([string]$path) {
    New-Item -ItemType Directory -Force (Split-Path $path) | Out-Null
    & $ffmpeg -hide_banner -loglevel error -f lavfi -i testsrc2=size=320x180:rate=24 -f lavfi -i sine=frequency=440 -t 2 -c:v libx264 -pix_fmt yuv420p -c:a aac -shortest $path
    if ($LASTEXITCODE -ne 0) { throw "ffmpeg could not write $path" }
    (Get-Item $path).LastWriteTime = (Get-Date).AddHours(-1)
  }
  Make-Video "$granted\Fictional Film (2001)\Fictional Film (2001).mkv"
  Make-Video "$denied\Other Fictional Film (2002)\Other Fictional Film (2002).mkv"
  Make-Video "$shared\Fictional Show\Season 01\Fictional Show - S01E01.mkv"
  Make-Video "$credentialed\Third Fictional Film (2003)\Third Fictional Film (2003).mkv"
  New-LocalUser -Name $nasUser -Password (ConvertTo-SecureString $nasPassword -AsPlainText -Force) -AccountNeverExpires -Description 'WatchMyMedia service smoke: share user' | Out-Null
  & icacls $credentialed /grant "${nasUser}:(OI)(CI)RX" | Out-Null
  New-SmbShare -Name $credShare -Path $credentialed -ReadAccess $nasUser, (whoami) | Out-Null

  # 1. What the virtual account is: run a script as the service before the
  # server. A script never reports to the manager, so the start "fails" after
  # 30 s; it has written its files by then. The same script then runs as the
  # runner's user. Removing the service and installing it again keeps the
  # account's SID, and with it the grants below.
  # A service has no standard output: the service's command line sends
  # the script's to a file (cmd.exe applies the redirection), and each line
  # puts its redirection first, since "exit=0>>" would redirect handle 0.
  $lines = @('@echo off', 'set OUT=%~1', 'mkdir "%OUT%" 2>nul', '>"%OUT%\started.txt" echo %DATE% %TIME%',
    'whoami /all > "%OUT%\whoami.txt" 2>&1', 'set > "%OUT%\environment.txt"',
    ('powershell.exe -NoProfile -NonInteractive -Command "$i = [Security.Principal.WindowsIdentity]::GetCurrent(); ''user '' + $i.Name; ''session '' + [Diagnostics.Process]::GetCurrentProcess().SessionId; $i.Groups | ForEach-Object { ''group '' + $_.Translate([Security.Principal.NTAccount]).Value }" > "%OUT%\groups.txt" 2>&1'))
  $checks = [ordered]@{
    'granted'  = "dir /b /s `"$granted`""
    'denied'   = "dir /b /s `"$denied`""
    'share'    = "dir /b /s `"\\localhost\$shareName`""
    'credshare-before' = "dir /b /s `"\\127.0.0.1\$credShare`""
    'credshare-connect' = "net use `"\\127.0.0.1\$credShare`" /user:%COMPUTERNAME%\$nasUser $nasPassword"
    'credshare-after' = "dir /b /s `"\\127.0.0.1\$credShare`""
    'credshare-disconnect' = "net use `"\\127.0.0.1\$credShare`" /delete /y"
    'd3d11va'  = "`"$ffmpeg`" -hide_banner -init_hw_device d3d11va=gpu -f lavfi -i nullsrc=s=64x64 -frames:v 1 -f null -"
    'opencl'   = "`"$ffmpeg`" -hide_banner -init_hw_device opencl=gpu -f lavfi -i nullsrc=s=64x64 -frames:v 1 -f null -"
    'nvenc'    = "`"$ffmpeg`" -hide_banner -f lavfi -i testsrc2=s=256x144 -frames:v 1 -c:v h264_nvenc -f null -"
    'qsv'      = "`"$ffmpeg`" -hide_banner -init_hw_device qsv=hw:hw_any,child_device_type=d3d11va -f lavfi -i testsrc2=s=256x144 -frames:v 1 -vf format=nv12 -c:v h264_qsv -f null -"
    'amf'      = "`"$ffmpeg`" -hide_banner -f lavfi -i testsrc2=s=256x144 -frames:v 1 -c:v h264_amf -f null -"
    'adapters' = "`"$server`" gpu-adapters"
  }
  foreach ($k in $checks.Keys) {
    $lines += "$($checks[$k]) > `"%OUT%\$k.txt`" 2>&1"
    $lines += ">>`"%OUT%\$k.txt`" echo exit=%ERRORLEVEL%"
  }
  $lines += '>"%OUT%\done.txt" echo %DATE% %TIME%'
  Set-Content -Encoding ascii "$probe\probe.cmd" $lines

  & sc.exe create $name binPath= "C:\Windows\System32\cmd.exe /c $probe\probe.cmd $probe\service > $probe\service-output.txt 2>&1" obj= $account start= demand | Out-Null
  if ($LASTEXITCODE -ne 0) { throw "sc create exited $LASTEXITCODE" }
  # The account exists now. Grant the library folders through the tray app's
  # own code; the probe folder by hand.
  Tray @('-service', 'grant', '-path', $granted) | Out-Null
  Tray @('-service', 'grant', '-path', $shared) | Out-Null
  & icacls $probe /grant "${account}:(OI)(CI)M" | Out-Null
  New-SmbShare -Name $shareName -Path $shared -ReadAccess $account, (whoami) | Out-Null
  & icacls $granted | Out-File (Join-Path $evidence 'granted-acl.txt')
  & sc.exe start $name | Out-Null
  $deadline = (Get-Date).AddSeconds(90)
  while ((Get-Date) -lt $deadline -and !(Test-Path "$probe\service\done.txt")) { Start-Sleep -Milliseconds 500 }
  $probeFinished = Test-Path "$probe\service\done.txt"
  while ((Get-Date) -lt $deadline -and (Get-Service $name).Status -ne 'Stopped') { Start-Sleep -Milliseconds 500 }
  & sc.exe query $name | Out-File (Join-Path $evidence 'probe-service-query.txt')
  # The switch gives the library's local folder to the service itself; take
  # the probe's grant away while the account's name still resolves.
  & icacls $granted /remove:g $account | Out-Null
  if (Has-Grant $granted) { throw 'The probe grant was not removed' }
  & sc.exe delete $name | Out-Null
  $deadline = (Get-Date).AddSeconds(30)
  while ((Get-Date) -lt $deadline -and (Get-Service $name -ErrorAction SilentlyContinue)) { Start-Sleep -Milliseconds 250 }
  if (Get-Service $name -ErrorAction SilentlyContinue) { throw 'The probe service was not removed' }
  & cmd.exe /c "$probe\probe.cmd" "$probe\user"
  Remove-Item "$probe\probe.cmd" -Force
  Copy-Item "$probe\service", "$probe\user" $evidence -Recurse -Force -ErrorAction SilentlyContinue
  Note "Probe as the service finished: $probeFinished"
  foreach ($k in $checks.Keys) {
    $s = Get-Content -Raw "$probe\service\$k.txt" -ErrorAction SilentlyContinue
    $u = Get-Content -Raw "$probe\user\$k.txt" -ErrorAction SilentlyContinue
    $code = { param($t) if ($t -match 'exit=(\d+)') { $Matches[1] } else { 'none' } }
    Note "  $k : service exit $(& $code $s), user exit $(& $code $u)"
  }
  Copy-Item "$probe\service-output.txt" $evidence -ErrorAction SilentlyContinue
  $who = Get-Content "$probe\service\groups.txt" -ErrorAction SilentlyContinue
  Note "  service identity: $(($who | Where-Object { $_ -match '^(user|session) ' }) -join ', ')"
  Note "  service groups: $(($who | Where-Object { $_ -match '^group ' } | ForEach-Object { $_.Substring(6) }) -join ', ')"
  $integrity = Get-Content -Raw "$probe\service\whoami.txt" -ErrorAction SilentlyContinue
  if ($integrity -match 'Mandatory Label\\(\w+) Mandatory Level') { Note "  service integrity: $($Matches[1])" }
  $profileLine = (Get-Content "$probe\service\environment.txt" -ErrorAction SilentlyContinue | Where-Object { $_ -match '^(USERPROFILE|TEMP|LOCALAPPDATA)=' }) -join '; '
  Note "  service environment: $profileLine"

  # 2. A per-user server, as the tray runs it, with three libraries: a
  # local folder closed to other accounts, a drive letter mapped to the
  # share the service's account may read, and a share only the NAS user
  # (and this account) may read.
  # The installer's smoke, just before, leaves its fictional data here, as
  # an uninstall does: set it aside on this disposable runner.
  if (Test-Path $perUser) {
    Move-Item $perUser "$perUser.installer-smoke"
    Note "Set aside the installer smoke's per-user data as $perUser.installer-smoke"
  }
  New-Item -ItemType Directory -Force $perUser | Out-Null
  & net.exe use $drive.TrimEnd('\') "\\localhost\$shareName" /persistent:no | Out-Null
  if ($LASTEXITCODE -ne 0) { throw "net use $drive exited $LASTEXITCODE" }
  $port1 = Free-Port
  Set-Content (Join-Path $perUser 'tray-port') "$port1"
  $serverEnv = @{ WATCHMYMEDIA_HOST = '127.0.0.1'; WATCHMYMEDIA_DISCOVERY = 'false'; WATCHMYMEDIA_UPDATES_ENABLED = 'false'; WATCHMYMEDIA_TRANSCODE_HWACCEL = 'software'
    WATCHMYMEDIA_FFMPEG_PATH = (Join-Path $install 'ffmpeg.exe'); WATCHMYMEDIA_FFPROBE_PATH = (Join-Path $install 'ffprobe.exe') }
  $psi = [System.Diagnostics.ProcessStartInfo]::new($server)
  $psi.UseShellExecute = $false
  $psi.RedirectStandardInput = $true
  foreach ($kv in ($serverEnv + @{ WATCHMYMEDIA_DATA_DIR = $perUser; WATCHMYMEDIA_PORT = "$port1"; WATCHMYMEDIA_EXIT_ON_STDIN_EOF = '1' }).GetEnumerator()) { $psi.Environment[$kv.Key] = $kv.Value }
  $perUserProc = [System.Diagnostics.Process]::Start($psi)
  $null = Wait-Server $port1 60
  $adminPassword = 'S' + [guid]::NewGuid().ToString('N')
  $base = "http://127.0.0.1:$port1"
  Invoke-RestMethod "$base/api/setup" -Method Post -ContentType 'application/json' -Body (@{ name = 'admin'; password = $adminPassword } | ConvertTo-Json) -SessionVariable web | Out-Null
  function Api([string]$method, [string]$path, $body) {
    $a = @{ Uri = "$base$path"; Method = $method; WebSession = $web; TimeoutSec = 30 }
    if ($null -ne $body) { $a.ContentType = 'application/json'; $a.Body = ($body | ConvertTo-Json -Depth 5) }
    return Invoke-RestMethod @a
  }
  $libMovies = Api Post '/api/libraries' @{ type = 'movie'; name = 'Films'; path = $granted }
  $libTV = Api Post '/api/libraries' @{ type = 'tv'; name = 'Shows'; path = $drive }
  $libNAS = Api Post '/api/libraries' @{ type = 'movie'; name = 'NAS films'; path = "\\127.0.0.1\$credShare" }
  $before = Wait-Server $port1 10
  $perUserProc.StandardInput.Close()
  if (!$perUserProc.WaitForExit(20000)) { throw 'The per-user server did not stop on stdin EOF' }
  Note "Per-user server id $($before.id) with libraries on $granted, $drive (\\localhost\$shareName) and \\127.0.0.1\$credShare, stopped"

  # 3. The installer's /SERVICE: the service, its account and the move.
  $t = Get-Date
  $p = Start-Process $installer -ArgumentList @('/S', '/SERVICE', ('/D=' + $install)) -Wait -PassThru
  # A silent install says nothing of why it stopped; a folder it won't close
  # is the likeliest, so say what is in it.
  if ($p.ExitCode -ne 0) { throw "Installer /SERVICE exit $($p.ExitCode), with $install holding $((Get-ChildItem -Force $install).Name -join ', ')" }
  $port = $port1
  $base = "http://127.0.0.1:$port"
  $info = Wait-Server $port 120
  Note "Installed with /SERVICE: the service answered after $([int]((Get-Date) - $t).TotalSeconds) s on port $port"
  if ($info.id -ne $before.id) { throw "The service is a different server ($($info.id)) from the per-user one ($($before.id))" }
  if (Test-Path (Join-Path $perUser 'watchmymedia.db')) { throw 'The per-user copy was left behind' }
  if (!(Test-Path (Join-Path $data 'watchmymedia.db'))) { throw "No data in $data" }
  if (Test-Path (Join-Path $data 'drive-map.json')) { throw 'The drive map was not applied' }
  Note 'The service kept the per-user server id; the per-user copy is gone'
  $proc = Get-CimInstance Win32_Process -Filter "ProcessId=$(Service-PID)"
  $owner = Invoke-CimMethod -InputObject $proc -MethodName GetOwner
  Note "Server process: $($proc.Name) as $($owner.Domain)\$($owner.User), session $($proc.SessionId)"
  if ("$($owner.Domain)\$($owner.User)" -ne $account) { throw "The server runs as $($owner.Domain)\$($owner.User)" }
  & sc.exe qc $name | Out-File (Join-Path $evidence 'sc-qc.txt')
  & sc.exe qfailure $name | Out-File (Join-Path $evidence 'sc-qfailure.txt')
  & sc.exe sdshow $name | Out-File (Join-Path $evidence 'sc-sdshow.txt')
  & icacls $data | Out-File (Join-Path $evidence 'data-acl.txt')
  & icacls (Join-Path $data 'Logs') | Out-File (Join-Path $evidence 'logs-acl.txt')
  $qc = Get-Content -Raw (Join-Path $evidence 'sc-qc.txt')
  if ($qc -notmatch 'AUTO_START\s+\(DELAYED\)') { throw 'The service does not start a little after Windows' }
  $qf = Get-Content -Raw (Join-Path $evidence 'sc-qfailure.txt')
  if (([regex]::Matches($qf, 'RESTART -- Delay = 60000')).Count -ne 2) { throw "Recovery is not two restarts a minute apart: $qf" }
  $sd = (Get-Content (Join-Path $evidence 'sc-sdshow.txt') | Where-Object { $_ }) -join ''
  if ($sd -notmatch '\(A;;[A-Z]*RPWP[A-Z]*;;;IU\)') { throw "Signed-in users can't start and stop the service: $sd" }
  Note "Delayed automatic start, two restarts a minute apart, users may start and stop it: $sd"
  if (!(Has-Grant $granted)) { throw 'The local library folder was not given to the service' }
  Note "The switch gave $account access to $granted"
  # The service has its own session now; sign in again.
  Invoke-RestMethod "$base/api/auth/login" -Method Post -ContentType 'application/json' -Body (@{ name = 'admin'; password = $adminPassword } | ConvertTo-Json) -SessionVariable web | Out-Null
  # A folder's file count comes only with the list's folderCounts, as the
  # web's folders page asks for it; a single library's reply leaves it out.
  function Library($lib) {
    $l = @((Api Get '/api/libraries?folderCounts=true' $null).items | Where-Object { $_.id -eq $lib.id })
    if ($l.Count -ne 1) { throw "Library $($lib.id) is not in the list" }
    return $l[0]
  }
  function Folder($lib) { return (Library $lib).folders[0] }
  # Scanned at or after $since, by the service, with nothing to say.
  function Read-Since($f, [datetime]$since) {
    return $f.fileCount -ge 1 -and !$f.lastScanError -and !$f.share.problem -and $f.lastScannedAt -and ([datetime]$f.lastScannedAt).ToUniversalTime() -ge $since.ToUniversalTime()
  }
  function Wait-Folder($lib, [scriptblock]$ok, [int]$seconds, [string]$what) {
    $deadline = (Get-Date).AddSeconds($seconds)
    while ((Get-Date) -lt $deadline) { $f = Folder $lib; if (& $ok $f) { return $f }; Start-Sleep -Seconds 1 }
    throw "$what within $seconds s: $((Library $lib) | ConvertTo-Json -Compress -Depth 6)"
  }
  $f = Wait-Folder $libMovies { param($f) Read-Since $f $t } 90 'The service did not scan the local folder it was given'
  Note "Local folder given to the service: $($f.fileCount) file(s)"
  $f = Wait-Folder $libTV { param($f) $f.path -like '\\localhost\*' -and (Read-Since $f $t) } 90 'The mapped drive did not become its share, read by the service'
  Note "Mapped $drive became $($f.path), read by the service: $($f.fileCount) file(s)"
  $f = Wait-Folder $libNAS { param($f) $f.lastScanError } 90 'The NAS-only share did not report that it needs a sign-in'
  Note "Share only the NAS user may read: '$($f.lastScanError)' (share: $($f.share | ConvertTo-Json -Compress))"
  if ($f.share.problem -ne 'sign-in') { throw "Expected a sign-in problem, got $($f.share.problem)" }

  # 4. The sign-in for the NAS: a wrong password, then the right one.
  $wrong = Api Put '/api/settings/share-sign-ins' @{ path = "\\127.0.0.1\$credShare"; user = "$env:COMPUTERNAME\$nasUser"; password = 'not-the-password' }
  if ($wrong.ok -or $wrong.problem -ne 'refused') { throw "A wrong password: $($wrong | ConvertTo-Json -Compress)" }
  Note "Wrong password: '$($wrong.message)'"
  $t2 = Get-Date
  $right = Api Put '/api/settings/share-sign-ins' @{ path = "\\127.0.0.1\$credShare"; user = "$env:COMPUTERNAME\$nasUser"; password = $nasPassword }
  if (!$right.ok) { throw "The right password: $($right | ConvertTo-Json -Compress)" }
  $f = Wait-Folder $libNAS { param($f) Read-Since $f $t2 } 90 'The service did not read the NAS share after signing in'
  Note "Signed in to 127.0.0.1 as $nasUser; the share read: $($f.fileCount) file(s)"
  $signIns = Api Get '/api/settings/share-sign-ins' $null
  if (!$signIns.service -or $signIns.account -ne $account -or $signIns.signIns.Count -ne 1) { throw "Sign-ins: $($signIns | ConvertTo-Json -Compress -Depth 5)" }
  if ((Log) -match [regex]::Escape($nasPassword) -or (Log) -match 'not-the-password') { throw 'A password reached the log' }
  Note 'The list names the service account and one sign-in; no password in the log'

  # 5. Adding a folder the service can't read: the check names the account
  # and the notification area offers it; the tray's grant opens it; then it
  # is added and read.
  $check = Api Post '/api/settings/check-path' @{ path = $denied }
  if (!$check.exists -or $check.readable -or $check.account -ne $account) { throw "Check of a closed folder: $($check | ConvertTo-Json -Compress)" }
  $deadline = (Get-Date).AddSeconds(90); $listed = $false
  while ((Get-Date) -lt $deadline -and !$listed) {
    $local = Invoke-RestMethod "$base/api/playback/local" -TimeoutSec 5
    $listed = @($local.unreadableFolders | Where-Object { $_.path -eq $denied }).Count -eq 1
    if (!$listed) { Start-Sleep -Seconds 2 }
  }
  if (!$listed) { throw 'The local status did not list the folder the service cannot read' }
  if ((Log) -notmatch 'folder: not readable by the service account') { throw 'The log does not name the unreadable folder' }
  Note "Closed folder: the check names $account, and the tray's status lists $denied"
  Tray @('-service', 'grant', '-path', $denied) | Out-Null
  $check = Api Post '/api/settings/check-path' @{ path = $denied }
  if (!$check.readable -or $check.videoFiles -lt 1) { throw "Check after the grant: $($check | ConvertTo-Json -Compress)" }
  $t3 = Get-Date
  $libDenied = Api Post '/api/libraries' @{ type = 'movie'; name = 'Closed'; path = $denied }
  $f = Wait-Folder $libDenied { param($f) Read-Since $f $t3 } 120 'The folder was not read after the grant'
  $deadline = (Get-Date).AddSeconds(60)
  do { $local = Invoke-RestMethod "$base/api/playback/local" -TimeoutSec 5; $gone = !@($local.unreadableFolders | Where-Object { $_.path -eq $denied }).Count; if (!$gone) { Start-Sleep -Seconds 2 } } while (!$gone -and (Get-Date) -lt $deadline)
  if (!$gone) { throw 'The tray still offers access to a folder the service reads' }
  Note "Given access from the tray's grant, added and read: $($f.fileCount) file(s)"

  # 6. A crash: Windows starts the server again, a minute later.
  $killed = Service-Process $name
  & taskkill.exe /F /PID (Service-PID) | Out-Null
  $t = Get-Date
  $deadline = (Get-Date).AddSeconds(150)
  $now = $null
  while ((Get-Date) -lt $deadline) {
    $now = try { Service-Process $name } catch { $null } # none until Windows starts it again
    if ($now -and $now -ne $killed) { try { $null = Invoke-RestMethod "$base/api/server" -TimeoutSec 2; break } catch {} }
    Start-Sleep -Milliseconds 500
  }
  if (!$now -or $now -eq $killed) { throw 'Windows did not restart the server after it was killed' }
  Note "Killed the server: Windows restarted it and it answered after $([int]((Get-Date) - $t).TotalSeconds) s"

  # 7. Another app on its port: the service waits, then moves when asked.
  Tray @('-service', 'stop') | Out-Null
  # On both address families: the service listens on [::], which takes the
  # IPv4 port too.
  $blocker = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Any, $port)
  $blocker6 = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::IPv6Any, $port)
  $blocker.Start(); $blocker6.Start()
  try {
    Tray @('-service', 'start') | Out-Null
    # The server waits for its port rather than listening beside the other
    # program: its log says so, and the status shows the conflict. Asked for
    # another port before it waits, it once kept this one and the request
    # went unheard.
    $deadline = (Get-Date).AddSeconds(30); $st = $null; $waiting = $false
    while ((Get-Date) -lt $deadline) {
      $waiting = (Log) -match 'port in use by another app; waiting for it'
      $st = (Tray @('-service', 'status')) | ConvertFrom-Json
      if ($waiting -and $st.conflict) { break }
      Start-Sleep -Milliseconds 500
    }
    if (!$waiting -or !$st.conflict) { throw "The service did not wait for its port in use (waiting in its log: $waiting): $($st | ConvertTo-Json -Compress)" }
    Tray @('-service', 'other-port') | Out-Null
    $deadline = (Get-Date).AddSeconds(30)
    while ((Get-Date) -lt $deadline) { $st = (Tray @('-service', 'status')) | ConvertFrom-Json; if ($st.listening -and $st.port -ne $port) { break }; Start-Sleep -Milliseconds 500 }
    if (!$st.listening -or $st.port -eq $port) { throw "The service did not move to another port: $($st | ConvertTo-Json -Compress)" }
  } finally { $blocker.Stop(); $blocker6.Stop() }
  $port = $st.port; $base = "http://127.0.0.1:$port"
  $null = Wait-Server $port 30
  Note "Port in use by another app: the service waited, then moved to $port when asked"

  # 8. Back to the per-user server and to the service again, as the tray
  # switches: switch-back, then prep as this account and switch.
  # The step moves the data into this account's own folder, $perUser, which
  # it reads from the account at the pipe's other end: no -to.
  Step @('-service', 'switch-back') | Set-Content (Join-Path $evidence 'switch-back.json')
  if (Get-Service $name -ErrorAction SilentlyContinue) { throw 'Switching back left the service' }
  if (!(Test-Path (Join-Path $perUser 'watchmymedia.db'))) { throw 'Switching back did not bring the data' }
  if (Test-Path (Join-Path $perUser 'share-sign-ins')) { throw 'Switching back copied the service-only sign-ins' }
  if (Test-Path (Join-Path $data 'watchmymedia.db')) { throw 'Switching back left the service data' }
  if ((Has-Grant $granted) -or (Has-Grant $denied)) { throw 'Switching back left the access given to the folders' }
  $port1 = [int](Get-Content (Join-Path $perUser 'tray-port'))
  $psi = [System.Diagnostics.ProcessStartInfo]::new($server)
  $psi.UseShellExecute = $false
  $psi.RedirectStandardInput = $true
  foreach ($kv in ($serverEnv + @{ WATCHMYMEDIA_DATA_DIR = $perUser; WATCHMYMEDIA_PORT = "$port1"; WATCHMYMEDIA_EXIT_ON_STDIN_EOF = '1' }).GetEnumerator()) { $psi.Environment[$kv.Key] = $kv.Value }
  $perUserProc = [System.Diagnostics.Process]::Start($psi)
  $back = Wait-Server $port1 60
  $perUserProc.StandardInput.Close()
  if (!$perUserProc.WaitForExit(20000)) { throw 'The per-user server did not stop on stdin EOF' }
  if ($back.id -ne $before.id) { throw 'Switching back changed the server' }
  Note "Switched back: the per-user server on port $port1 is the same server; service, its data and its folder access are gone"
  $prep = Step @('-service', 'prep') | Where-Object { $_ -like '{"prep":*' } | Select-Object -First 1
  if (!$prep) { throw '-service prep sent nothing to switch' }
  Step @('-service', 'switch') $prep | Set-Content (Join-Path $evidence 'switch.json')
  Tray @('-service', 'cleanup', '-data-dir', ('"' + $perUser + '"')) | Out-Null
  $info = Wait-Server $port1 60
  if ($info.id -ne $before.id) { throw 'Switching again changed the server' }
  Note "Switched again as the tray does: the service answers on port $port1"

  # 9. An update: the service stops, the files change, it starts again.
  $ran = Service-Process $name
  $p = Start-Process $installer -ArgumentList @('/S', ('/D=' + $install)) -Wait -PassThru
  if ($p.ExitCode -ne 0) { throw "Upgrade exit $($p.ExitCode)" }
  $info = Wait-Server $port1 120
  if ($info.id -ne $before.id) { throw 'The upgrade changed the server' }
  if ((Service-Process $name) -eq $ran) { throw 'The upgrade did not restart the service' }
  if ((& sc.exe qc $name | Out-String) -notmatch 'AUTO_START\s+\(DELAYED\)') { throw 'The upgrade changed how the service starts' }
  Note 'Upgraded: the service stopped, was updated and answered again on its port'

  # 10. The worker's service, as the tray sets it up over its pipe. The
  # installer added the task that updates a worker, as SYSTEM, when a worker
  # asks and once a day; the service and its task keep only the privileges
  # they need.
  $updateTask = '\WatchMyMedia\Worker update'
  $xml = & schtasks.exe /Query /TN $updateTask /XML | Out-String
  if ($LASTEXITCODE -ne 0) { throw 'The installer added no update task' }
  $task = ([xml]$xml).Task
  if ($task.Principals.Principal.UserId -ne 'S-1-5-18' -or $task.Actions.Exec.Command -ne $tray -or
      $task.Actions.Exec.Arguments -ne '-no-browser -service worker-update' -or !$task.Triggers.CalendarTrigger -or
      $task.Triggers.EventTrigger.Subscription -notmatch "WatchMyMedia worker") {
    throw "The update task isn't as written: $xml"
  }
  Step @('-service', 'worker-install') '{"worker":{"keepAwake":true}}' | Set-Content (Join-Path $evidence 'worker-install.json')
  foreach ($svc in $name, 'WatchMyMediaWorker') {
    $privs = & sc.exe qprivs $svc | Out-String
    if ($privs -notmatch 'SeChangeNotifyPrivilege' -or $privs -notmatch 'SeCreateGlobalPrivilege' -or $privs -match 'SeImpersonatePrivilege|SeDebugPrivilege') {
      throw "The $svc service doesn't keep to the privileges it needs: $privs"
    }
  }
  # Keep awake for the service applies as an administrator changes it, not
  # at the program's next change: the PC holds off sleep while it may be
  # sent plays (a hosted runner has no battery, so it is on mains power).
  # powercfg names the service, or its program and the request's reason.
  function Awake { return (& powercfg.exe /requests | Out-String) -match 'WatchMyMedia' }
  function Wait-Awake([bool]$want) {
    $deadline = (Get-Date).AddSeconds(30)
    while ((Get-Date) -lt $deadline) { if ((Awake) -eq $want) { return }; Start-Sleep -Milliseconds 500 }
    throw "Keep awake didn't turn $(if ($want) { 'on' } else { 'off' }) within 30 s: $(& powercfg.exe /requests | Out-String)"
  }
  Wait-Awake $true
  $t = Get-Date
  Step @('-service', 'worker-keep-awake', '-do', 'off') | Out-Null
  Wait-Awake $false
  Step @('-service', 'worker-keep-awake', '-do', 'on') | Out-Null
  Wait-Awake $true
  Note "Keep awake for the worker service applied within $([int]((Get-Date) - $t).TotalSeconds) s of each change"
  # The worker program refuses a folder the PC's users may write in, and
  # ProgramData lets them: its folder has permissions of its own.
  $workerAcl = Get-Acl (Join-Path $env:ProgramData 'WatchMyMedia Worker')
  if (!$workerAcl.AreAccessRulesProtected) { throw "The worker's folder takes ProgramData's permissions: $($workerAcl.Sddl)" }
  # Add files or folders, delete, change permissions or the owner, or GENERIC_WRITE/ALL.
  $writes = 0x500D0046
  foreach ($rule in $workerAcl.Access) {
    $who = try { $rule.IdentityReference.Translate([Security.Principal.SecurityIdentifier]).Value } catch { $rule.IdentityReference.Value }
    # Users, Everyone, Authenticated Users, INTERACTIVE.
    if ($who -in @('S-1-5-32-545', 'S-1-1-0', 'S-1-5-11', 'S-1-5-4') -and $rule.AccessControlType -eq 'Allow' -and ([int64]$rule.FileSystemRights -band $writes)) {
      throw "The PC's users may change the worker's folder: $($workerAcl.Sddl)"
    }
  }
  # Removing it hands its key back to the tray over the pipe; nothing of it
  # goes until the tray says it kept it.
  $workerFolder = Join-Path $env:ProgramData 'WatchMyMedia Worker'
  $said = Step @('-service', 'worker-remove') -Kept $false -Expect 1
  if (!(Test-Path $workerFolder)) { throw 'The worker folder went before the tray kept its key' }
  if (($said -join ' ') -notmatch 'stays in') { throw "The step didn't say where the key stays: $said" }
  Step @('-service', 'worker-remove') | Out-Null
  if (Get-Service 'WatchMyMediaWorker' -ErrorAction SilentlyContinue) { throw 'The worker service is still there' }
  if (Test-Path (Join-Path $workerFolder 'Key')) { throw 'Removing the worker service left its key' }
  & schtasks.exe /Query /TN $updateTask 2>$null | Out-Null
  if ($LASTEXITCODE -ne 0) { throw "Removing the worker service took the update task, which a signed-in worker uses too" }
  Note "The worker service: privileges kept to two, its folder closed to the PC's users, its key handed back before its folder went, and the update task kept for the app"

  # 11. Uninstall: the service goes, its data stays.
  $p = Start-Process (Join-Path $install 'uninstall.exe') -ArgumentList @('/S', ('_?=' + $install)) -Wait -PassThru
  if ($p.ExitCode -ne 0) { throw "Uninstall exit $($p.ExitCode)" }
  if (Get-Service $name -ErrorAction SilentlyContinue) { throw 'Uninstall left the service' }
  & schtasks.exe /Query /TN $updateTask 2>$null | Out-Null
  if ($LASTEXITCODE -eq 0) { throw 'Uninstall left the update task' }
  if (!(Test-Path (Join-Path $data 'watchmymedia.db'))) { throw 'Uninstall lost the service data' }
  $left = @(Get-CimInstance Win32_Process -Filter "Name='ffmpeg.exe' or Name='ffprobe.exe' or Name='watchmymedia-server.exe'")
  if ($left.Count) { throw "Processes left after uninstalling: $(($left | ForEach-Object Name) -join ', ')" }
  Note 'Uninstalled: the service is gone, its data is kept'
  Write-Output 'Service smoke passed'
} finally {
  # The worker service's log goes with its folder as it is removed.
  Copy-Item (Join-Path $env:ProgramData 'WatchMyMedia Worker\Logs') (Join-Path $evidence 'worker-logs') -Recurse -Force -ErrorAction SilentlyContinue
  if (Get-Service 'WatchMyMediaWorker' -ErrorAction SilentlyContinue) {
    try { Tray @('-service', 'worker-remove', '-remove-data') | Out-Null } catch { & sc.exe delete WatchMyMediaWorker | Out-Null }
  }
  & schtasks.exe /Delete /TN '\WatchMyMedia\Worker update' /F 2>$null | Out-Null
  if (Get-Service $name -ErrorAction SilentlyContinue) {
    try { Tray @('-service', 'remove') | Out-Null } catch { & sc.exe stop $name | Out-Null; & sc.exe delete $name | Out-Null }
  }
  & net.exe use $drive.TrimEnd('\') /delete /y 2>$null | Out-Null
  Remove-SmbShare -Name $shareName -Force -ErrorAction SilentlyContinue
  Remove-SmbShare -Name $credShare -Force -ErrorAction SilentlyContinue
  Remove-LocalUser -Name $nasUser -ErrorAction SilentlyContinue
  Remove-Item "$work\probe\probe.cmd" -Force -ErrorAction SilentlyContinue
  Copy-Item (Join-Path $data 'Logs') $evidence -Recurse -Force -ErrorAction SilentlyContinue
  if (Test-Path (Join-Path $perUser 'Logs')) { Copy-Item (Join-Path $perUser 'Logs') (Join-Path $evidence 'desktop-logs') -Recurse -Force -ErrorAction SilentlyContinue }
  $findings | Set-Content (Join-Path $evidence 'findings.txt')
  if ($env:GITHUB_STEP_SUMMARY) {
    @('### The server as a Windows service', '', '```') + $findings + @('```') | Add-Content $env:GITHUB_STEP_SUMMARY
  }
}

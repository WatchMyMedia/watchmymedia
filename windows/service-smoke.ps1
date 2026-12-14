# The server as a Windows service, on disposable hosted Windows only: a
# virtual account of its own, a library folder it was granted and one on a
# share by UNC path, data moved in from a per-user server, the manager's
# restart after a crash, stop and removal. Also records what that account
# sees of the machine and its GPUs, for comparison with the runner's user.
# Evidence: build/windows-service-smoke (an artifact) and the step summary.
param([switch]$CIHost)
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') { throw 'This smoke requires disposable hosted Windows CI' }
$root = Split-Path $PSScriptRoot -Parent
$appDir = Join-Path $root $(if ($CIHost) { 'build/windows-ci-app' } else { 'build/windows-app' })
$evidence = Join-Path $root 'build/windows-service-smoke'
$install = Join-Path $env:ProgramFiles 'WatchMyMedia Service Smoke'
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
function Wait-Server([int]$port, [int]$seconds) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) {
    try { return Invoke-RestMethod "http://127.0.0.1:$port/api/server" -TimeoutSec 2 } catch { Start-Sleep -Milliseconds 250 }
  }
  throw "No server answered /api/server on port $port within $seconds s"
}
function Service-PID { return [int](Get-CimInstance Win32_Service -Filter "Name='$name'").ProcessId }
function Log { return Get-Content -Raw (Join-Path $data 'Logs\server.log') -ErrorAction SilentlyContinue }

try {
  Note "Runner: $(whoami), session $([System.Diagnostics.Process]::GetCurrentProcess().SessionId), $((Get-CimInstance Win32_OperatingSystem).Caption) $([Environment]::OSVersion.Version)"
  Note "Display adapters: $((Get-CimInstance Win32_VideoController | ForEach-Object { $_.Name }) -join '; ')"
  New-Item -ItemType Directory -Force $install | Out-Null
  Copy-Item (Join-Path $appDir '*') $install -Recurse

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
  New-SmbShare -Name $credShare -Path $credentialed -ReadAccess $nasUser | Out-Null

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
  New-SmbShare -Name $shareName -Path $shared -ReadAccess $account | Out-Null
  & icacls $granted | Out-File (Join-Path $evidence 'granted-acl.txt')
  & sc.exe start $name | Out-Null
  $deadline = (Get-Date).AddSeconds(90)
  while ((Get-Date) -lt $deadline -and !(Test-Path "$probe\service\done.txt")) { Start-Sleep -Milliseconds 500 }
  $probeFinished = Test-Path "$probe\service\done.txt"
  while ((Get-Date) -lt $deadline -and (Get-Service $name).Status -ne 'Stopped') { Start-Sleep -Milliseconds 500 }
  & sc.exe query $name | Out-File (Join-Path $evidence 'probe-service-query.txt')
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

  # 2. A per-user server's data, then the service on it.
  $perUser = Join-Path $evidence 'per-user'
  $port1 = Free-Port
  $psi = [System.Diagnostics.ProcessStartInfo]::new($server)
  $psi.UseShellExecute = $false
  $psi.RedirectStandardInput = $true
  foreach ($kv in @{ WATCHMYMEDIA_DATA_DIR = $perUser; WATCHMYMEDIA_PORT = "$port1"; WATCHMYMEDIA_HOST = '127.0.0.1'; WATCHMYMEDIA_DISCOVERY = 'false'; WATCHMYMEDIA_UPDATES_ENABLED = 'false'; WATCHMYMEDIA_TRANSCODE_HWACCEL = 'software'; WATCHMYMEDIA_LOG_LEVEL = 'warn'; WATCHMYMEDIA_EXIT_ON_STDIN_EOF = '1' }.GetEnumerator()) { $psi.Environment[$kv.Key] = $kv.Value }
  $perUserProc = [System.Diagnostics.Process]::Start($psi)
  $before = Wait-Server $port1 60
  $perUserProc.StandardInput.Close()
  if (!$perUserProc.WaitForExit(20000)) { throw 'The per-user server did not stop on stdin EOF' }
  Note "Per-user server id $($before.id), stopped"

  $port = Free-Port
  Write-Output (Tray @('-service', 'install', '-data-dir', ('"' + $data + '"'), '-port', $port, '-migrate-from', ('"' + $perUser + '"')))
  & icacls $data | Out-File (Join-Path $evidence 'data-acl.txt')
  @(
    'host: 127.0.0.1',
    'libraries:',
    "  movies: '$granted'",
    "  tv: '\\localhost\$shareName'",
    'scan:',
    '  stable_for: 0s',
    'network:',
    '  discovery: false',
    'updates:',
    '  enabled: false'
  ) | Set-Content -Encoding utf8 (Join-Path $data 'config.yaml')
  & sc.exe qc $name | Out-File (Join-Path $evidence 'sc-qc.txt')
  & sc.exe qfailure $name | Out-File (Join-Path $evidence 'sc-qfailure.txt')
  & sc.exe qfailureflag $name | Out-File -Append (Join-Path $evidence 'sc-qfailure.txt')
  & sc.exe sdshow $name | Out-File (Join-Path $evidence 'sc-sdshow.txt')
  Note "Service security descriptor: $((Get-Content (Join-Path $evidence 'sc-sdshow.txt') | Where-Object { $_ }) -join '')"

  $t = Get-Date
  Tray @('-service', 'start') | Out-Null
  $info = Wait-Server $port 60
  Note "Service answered /api/server after $([int]((Get-Date) - $t).TotalSeconds) s: platform=$($info.platform) install=$($info.install) setupRequired=$($info.setupRequired)"
  if ($info.id -ne $before.id) { throw "The service is a different server ($($info.id)) from the per-user one ($($before.id))" }
  if ($info.platform -ne 'windows' -or $info.install -ne 'windows-app') { throw 'Unexpected /api/server reply' }
  Note 'The service kept the per-user server id: apps keep the server they know'
  $proc = Get-CimInstance Win32_Process -Filter "ProcessId=$(Service-PID)"
  $owner = Invoke-CimMethod -InputObject $proc -MethodName GetOwner
  Note "Server process: $($proc.Name) as $($owner.Domain)\$($owner.User), session $($proc.SessionId)"
  if ("$($owner.Domain)\$($owner.User)" -ne $account) { throw "The server runs as $($owner.Domain)\$($owner.User)" }
  Tray @('-service', 'status') | Out-File (Join-Path $evidence 'status.json')
  # Which of the service's processes have a console host: a service has no
  # console, and a console program it starts without CREATE_NO_WINDOW gets
  # one of its own.
  $pairs = @{}
  $deadline = (Get-Date).AddSeconds(20)
  while ((Get-Date) -lt $deadline) {
    $all = @(Get-CimInstance Win32_Process)
    $byId = @{}; foreach ($p in $all) { $byId[[int]$p.ProcessId] = $p }
    $tree = @{ [int](Service-PID) = $true }
    for ($changed = $true; $changed) {
      $changed = $false
      foreach ($p in $all) { if (!$tree[[int]$p.ProcessId] -and $tree[[int]$p.ParentProcessId]) { $tree[[int]$p.ProcessId] = $true; $changed = $true } }
    }
    foreach ($id in $tree.Keys) { $p = $byId[$id]; if ($p -and $byId[[int]$p.ParentProcessId]) { $pairs["$($byId[[int]$p.ParentProcessId].Name) > $($p.Name)"] = $true } }
    Start-Sleep -Milliseconds 300
  }
  Note "Service process tree seen: $(($pairs.Keys | Sort-Object) -join ', ')"

  # 3. What it read: the granted folder, and the share by UNC path.
  $deadline = (Get-Date).AddSeconds(90)
  $movies = $false; $tv = $false
  while ((Get-Date) -lt $deadline -and !($movies -and $tv)) {
    $log = Log
    $movies = [bool]($log -match '(?m)^.*scan finished.*Granted.*added=[1-9]')
    $tv = [bool]($log -match '(?m)^.*scan finished.*localhost.*added=[1-9]')
    if ($log -match '(?m)^.*library folder from config not added.*localhost.*$') { Note "Share library refused: $($Matches[0])"; break }
    Start-Sleep -Seconds 1
  }
  Note "Granted local folder scanned by the service: $movies"
  Note "Share by UNC path (\\localhost\$shareName) scanned by the service: $tv"
  if (!$movies) { throw 'The service did not scan the folder it was granted' }

  # 4. Hardware encoders as the service saw them.
  $deadline = (Get-Date).AddSeconds(150)
  while ((Get-Date) -lt $deadline -and !(Test-Path (Join-Path $data 'transcoder.json'))) { Start-Sleep -Seconds 1 }
  if (Test-Path (Join-Path $data 'transcoder.json')) {
    Copy-Item (Join-Path $data 'transcoder.json') $evidence
    Note "Encoder detection as the service: $((Get-Content -Raw (Join-Path $data 'transcoder.json')).Length) bytes in transcoder.json (artifact)"
  } else { Note 'Encoder detection as the service: no transcoder.json within 150 s' }

  # 5. A crash: the manager starts the server again (first action after 5 s).
  $old = Service-PID
  & taskkill.exe /F /PID $old | Out-Null
  $t = Get-Date
  $deadline = (Get-Date).AddSeconds(90)
  $new = 0
  while ((Get-Date) -lt $deadline) {
    $new = Service-PID
    if ($new -and $new -ne $old) { try { $null = Invoke-RestMethod "http://127.0.0.1:$port/api/server" -TimeoutSec 2; break } catch {} }
    Start-Sleep -Milliseconds 250
  }
  if (!$new -or $new -eq $old) { throw 'The manager did not restart the server after it was killed' }
  Note "Killed the server: the manager restarted it and it answered after $([int]((Get-Date) - $t).TotalSeconds) s"

  # 6. Stop, then remove; the data stays.
  $pidBefore = Service-PID
  $t = Get-Date
  Tray @('-service', 'stop') | Out-Null
  Note "Stop took $([math]::Round(((Get-Date) - $t).TotalSeconds, 1)) s; service exit code $((Get-CimInstance Win32_Service -Filter "Name='$name'").ExitCode)"
  if (Get-Process -Id $pidBefore -ErrorAction SilentlyContinue) { throw 'The server outlived the service stop' }
  $log = Log
  if ($log -notmatch 'service stop requested' -or $log -notmatch 'shutting down') { throw 'The log does not show a graceful stop' }
  $left = @(Get-CimInstance Win32_Process -Filter "Name='ffmpeg.exe' or Name='ffprobe.exe' or Name='watchmymedia-server.exe'")
  if ($left.Count) { throw "Processes left after the stop: $(($left | ForEach-Object Name) -join ', ')" }
  Tray @('-service', 'remove') | Out-Null
  if (Get-Service $name -ErrorAction SilentlyContinue) { throw 'The service is still installed' }
  if (!(Test-Path (Join-Path $data 'watchmymedia.db'))) { throw 'Removing the service lost its data' }
  Note 'Stopped gracefully, removed, data kept'
  Write-Output 'Service smoke passed'
} finally {
  if (Get-Service $name -ErrorAction SilentlyContinue) {
    try { Tray @('-service', 'remove') | Out-Null } catch { & sc.exe stop $name | Out-Null; & sc.exe delete $name | Out-Null }
  }
  Remove-SmbShare -Name $shareName -Force -ErrorAction SilentlyContinue
  Remove-SmbShare -Name $credShare -Force -ErrorAction SilentlyContinue
  Remove-LocalUser -Name $nasUser -ErrorAction SilentlyContinue
  Remove-Item "$work\probe\probe.cmd" -Force -ErrorAction SilentlyContinue
  Copy-Item (Join-Path $data 'Logs') $evidence -Recurse -Force -ErrorAction SilentlyContinue
  $findings | Set-Content (Join-Path $evidence 'findings.txt')
  if ($env:GITHUB_STEP_SUMMARY) {
    @('### The server as a Windows service', '', '```') + $findings + @('```') | Add-Content $env:GITHUB_STEP_SUMMARY
  }
}

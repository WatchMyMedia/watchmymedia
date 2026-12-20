# A worker's update, end to end, on disposable hosted Windows only: the
# scheduled task, as SYSTEM, installs the version the worker asks for from a
# release list, as it would from watchmy.media.
#
# -Prepare makes what the run's builds compile in: an Ed25519 key and a TLS
# certificate for a release list on 127.0.0.1 (cmd/updatefeed), and a code
# signing certificate made for the run, which CI-only builds take in place
# of WatchMyMedia's own (release.ciSigner). Both are trusted machine-wide,
# for this runner only. It writes the builds' environment to GITHUB_ENV.
#
# Then, with 3.3.0 and 3.3.1 built and packaged as CI-only installers:
#  1. 3.3.0 with the server's service and the worker's service, and a tray
#     open in the runner's session.
#  2. An install that fails (a file held open): nothing changes, both
#     services and the tray come back, and the task's record says why.
#  3. The task installs 3.3.1: the files, both services and the tray.
#  4. A custom folder the PC's users could write in is closed by the
#     installer, and the update runs from it.
#  5. A standard user's tray in service mode, against a stand-in worker
#     converting a play (cmd/workerstandin): the status and Pause, and Leave
#     only through an administrator.
#  6. Restarting the worker service while it converts: it waits for the play
#     to be handed back, then starts again.
# Evidence: build/windows-update-smoke (an artifact) and the step summary.
param([switch]$Prepare)
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') { throw 'This smoke requires disposable hosted Windows CI' }
$root = Split-Path $PSScriptRoot -Parent
$evidence = Join-Path $root 'build/windows-update-smoke'
$feedDir = Join-Path $evidence 'feed'
$installers = Join-Path $evidence 'installers'
$helper = Join-Path $evidence 'updatefeed.exe'
$publisher = 'WatchMyMedia Update Test'
# An OID of the run's own, as Microsoft's identity validation adds one to
# its certificates: under 2.25, which anyone may use without registering.
# Not 2.999: Windows' certificate enrollment refuses an OID whose first two
# arcs encode in more than one byte (2.999 is 1079), as New-SelfSignedCertificate
# said on the hosted runner. Each part fits in an int, as Go reads them.
$eku = '2.25.' + (Get-Random -Minimum 1 -Maximum 2147483647)
$A = '3.3.0'; $B = '3.3.1'
$updateTask = '\WatchMyMedia\Worker update'
$uninstallKey = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\WatchMyMedia'
$recordKey = 'HKLM:\SOFTWARE\WatchMyMedia\Worker update'
$workerDir = Join-Path $env:ProgramData 'WatchMyMedia Worker'
$updateDir = Join-Path $env:ProgramData 'WatchMyMedia Worker Update'
$defaultInstall = Join-Path $env:ProgramFiles 'WatchMyMedia'
$custom = 'C:\WatchMyMedia Update Smoke'
$tests = 'C:\WatchMyMedia Update Smoke Tests'
$stdUser = 'wmmstandard'
$findings = [System.Collections.Generic.List[string]]::new()
function Note([string]$line) { $findings.Add($line); Write-Output $line }
New-Item -ItemType Directory -Force $evidence | Out-Null
$began = Get-Date

if ($Prepare) {
  New-Item -ItemType Directory -Force $feedDir, $installers | Out-Null
  Push-Location (Join-Path $root 'windows')
  try { go build -o $helper ./cmd/updatefeed; if ($LASTEXITCODE) { throw 'updatefeed did not build' } } finally { Pop-Location }
  $feed = & $helper init $feedDir | ConvertFrom-Json
  if ($LASTEXITCODE -or !$feed.publicKey) { throw 'updatefeed init failed' }
  Import-Certificate -FilePath (Join-Path $feedDir 'tls.cer') -CertStoreLocation Cert:\LocalMachine\Root | Out-Null
  $cert = New-SelfSignedCertificate -Type Custom -Subject "CN=$publisher, O=$publisher" -KeyUsage DigitalSignature `
    -KeyAlgorithm RSA -KeyLength 3072 -HashAlgorithm SHA256 -CertStoreLocation Cert:\CurrentUser\My -NotAfter (Get-Date).AddDays(2) `
    -TextExtension @("2.5.29.37={text}1.3.6.1.5.5.7.3.3,$eku")
  $cer = Join-Path $evidence 'signer.cer'
  Export-Certificate -Cert $cert -FilePath $cer | Out-Null
  foreach ($store in 'Root', 'TrustedPublisher') { Import-Certificate -FilePath $cer -CertStoreLocation "Cert:\LocalMachine\$store" | Out-Null }
  $identity = @{ publisher = $publisher; identityEku = $eku; rootThumbprint = $cert.Thumbprint; untimestamped = $true } | ConvertTo-Json -Compress
  Set-Content (Join-Path $evidence 'signer.json') $identity
  # The CI-only installer checks that it runs in hosted CI. The task SYSTEM
  # runs, and the trays it reopens, see the machine's environment, not this
  # job's.
  foreach ($k in 'GITHUB_ACTIONS', 'RUNNER_ENVIRONMENT', 'RUNNER_OS') {
    [Environment]::SetEnvironmentVariable($k, [Environment]::GetEnvironmentVariable($k), 'Machine')
  }
  @(
    'WINDOWS_UPDATE_TEST=true'
    "WINDOWS_CI_SIGNER=$([Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($identity)))"
    "SPARKLE_PUBLIC_KEY=$($feed.publicKey)"
    "WINDOWS_UPDATE_FEED_URL=$($feed.feedURL)"
  ) | Add-Content $env:GITHUB_ENV
  Write-Output "Prepared the release list at $($feed.feedURL) and the run's own signer $($cert.Thumbprint)"
  return
}

function Run([string]$exe, [string[]]$arguments, [int]$expect = 0) {
  $p = Start-Process $exe -ArgumentList $arguments -Wait -PassThru -NoNewWindow `
    -RedirectStandardOutput (Join-Path $evidence 'run.out') -RedirectStandardError (Join-Path $evidence 'run.err')
  $text = (Get-Content -Raw (Join-Path $evidence 'run.out') -ErrorAction SilentlyContinue) + (Get-Content -Raw (Join-Path $evidence 'run.err') -ErrorAction SilentlyContinue)
  if ($p.ExitCode -ne $expect) { throw "$exe $($arguments -join ' ') exited $($p.ExitCode), not $expect`: $text" }
  return $text
}
function Install([string]$v, [string[]]$more) {
  $p = Start-Process (Join-Path $installers "WatchMyMedia-$v-x64-setup.exe") -ArgumentList (@('/S') + $more) -Wait -PassThru
  if ($p.ExitCode -ne 0) { throw "Installing $v exited $($p.ExitCode)" }
}
function Installed { return (Get-ItemProperty $uninstallKey -ErrorAction SilentlyContinue).DisplayVersion }
function Install-Dir { return (Get-ItemProperty $uninstallKey).InstallLocation }
# None until the task records a try: Get-ItemPropertyValue would throw for
# the missing value whatever -ErrorAction says, so the key is read whole.
function Record {
  $s = (Get-ItemProperty $recordKey -ErrorAction SilentlyContinue).Last
  if ($s) { return $s | ConvertFrom-Json }
}
function Service-PID([string]$name) { return [int](Get-CimInstance Win32_Service -Filter "Name='$name'").ProcessId }
function Wait-Running([string]$name, [int]$seconds = 60) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) { if ((Get-Service $name -ErrorAction SilentlyContinue).Status -eq 'Running') { return }; Start-Sleep -Milliseconds 500 }
  throw "The $name service isn't running: $((Get-Service $name -ErrorAction SilentlyContinue).Status)"
}
# The worker's service, made and started as the installer does on an
# update: -service worker-install starts it only for the tray, which hands
# it the key and the server over its pipe.
function Install-Worker([string]$app) {
  Run $app @('-no-browser', '-service', 'worker-install') | Out-Null
  Run $app @('-no-browser', '-service', 'worker-start') | Out-Null
  Wait-Running 'WatchMyMediaWorker'
}
# Trays in signed-in sessions, from the app in dir.
function Trays([string]$dir) {
  return @(Get-CimInstance Win32_Process -Filter "Name='WatchMyMedia.exe'" | Where-Object {
      $_.SessionId -ne 0 -and $_.ExecutablePath -eq (Join-Path $dir 'WatchMyMedia.exe') -and $_.CommandLine -notmatch '-service|-desktop-action|-quit' })
}
# A tray an install can ask to quit: it makes its quit event once Windows
# has added its icon. One stuck on an error as it starts never does, and the next install
# stops for it (run 50581192955). Checked in this smoke's own session.
function Reachable($tray) {
  if ($tray.SessionId -ne [System.Diagnostics.Process]::GetCurrentProcess().SessionId) { return $true }
  $name = "Local\WatchMyMedia-$([Security.Principal.WindowsIdentity]::GetCurrent().User.Value)-quit"
  try {
    $h = $null
    if (![System.Threading.EventWaitHandle]::TryOpenExisting($name, [ref]$h)) { return $false }
    $h.Dispose()
  } catch [System.UnauthorizedAccessException] {}
  return $true
}
# The worker program's status, asked as a tray asks it: with control.json's
# token, which the PC's users read, or another file's. It waits for the
# program to write the file and answer, as after a start.
function Worker-Status([string]$file = 'control.json', [int]$seconds = 30) {
  $deadline = (Get-Date).AddSeconds($seconds)
  do {
    try {
      $ctl = Get-Content -Raw (Join-Path $workerDir $file) -ErrorAction Stop | ConvertFrom-Json
      return Invoke-RestMethod "$($ctl.address)/api/control/status" -Headers @{ Authorization = "Bearer $($ctl.token)" } -TimeoutSec 5
    } catch { $last = $_; Start-Sleep -Milliseconds 250 }
  } while ((Get-Date) -lt $deadline)
  throw "The worker didn't answer for its status in $seconds s ($file): $last"
}
# What a tray's windows say, such as the error it stopped on.
function Tray-Says([int]$id) {
  try {
    Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
    $ae = [System.Windows.Automation.AutomationElement]
    $its = New-Object System.Windows.Automation.PropertyCondition($ae::ProcessIdProperty, $id)
    $names = foreach ($w in $ae::RootElement.FindAll([System.Windows.Automation.TreeScope]::Children, $its)) {
      foreach ($e in $w.FindAll([System.Windows.Automation.TreeScope]::Subtree, [System.Windows.Automation.Condition]::TrueCondition)) { $e.Current.Name }
    }
    return (@($names | Where-Object { $_ }) -join ' | ')
  } catch { return "(its windows couldn't be read: $_)" }
}
function Wait-Tray([string]$dir, [int]$seconds = 60) {
  $deadline = (Get-Date).AddSeconds($seconds)
  while ((Get-Date) -lt $deadline) { $t = Trays $dir; if ($t.Count -and (Reachable $t[0])) { return }; Start-Sleep -Milliseconds 500 }
  $t = Trays $dir
  if ($t.Count) { throw "A tray came back in session $($t[0].SessionId), but an install can't ask it to quit: it has no quit event. Its windows say: $(Tray-Says $t[0].ProcessId). The update task's log ends: $((Get-Content (Join-Path $updateDir 'update.log') -Tail 6 -ErrorAction SilentlyContinue) -join ' | ')" }
  throw "No tray came back in a signed-in session: $(Get-CimInstance Win32_Process -Filter "Name='WatchMyMedia.exe'" | ForEach-Object { "$($_.SessionId) $($_.CommandLine)" }). The update task's log ends: $((Get-Content (Join-Path $updateDir 'update.log') -Tail 6 -ErrorAction SilentlyContinue) -join ' | ')"
}
# Run the task as Windows runs it, and wait for its record to say it ended.
function Run-Task([string]$v) {
  $start = [DateTime]::UtcNow
  & schtasks.exe /Run /TN $updateTask | Out-Null
  if ($LASTEXITCODE) { throw 'The update task did not start' }
  $deadline = (Get-Date).AddMinutes(10)
  while ((Get-Date) -lt $deadline) {
    $r = Record
    if ($r -and $r.version -eq $v -and !$r.running -and ([DateTime]$r.at).ToUniversalTime() -ge $start.AddSeconds(-1)) {
      # The task's own process ends after it records.
      Start-Sleep -Seconds 2
      return $r
    }
    Start-Sleep -Seconds 1
  }
  throw "The update task didn't finish installing $v`: $((Get-ItemProperty $recordKey -ErrorAction SilentlyContinue).Last)"
}
# Which of WatchMyMedia's processes started, with what token, and how each
# ended: Windows records it only when its audit policy asks.
foreach ($subcategory in '{0CCE922B-69AE-11D9-BED3-505054503030}', '{0CCE922C-69AE-11D9-BED3-505054503030}') {
  & auditpol.exe /set /subcategory:$subcategory /success:enable | Out-Null
}
Set-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System\Audit' 'ProcessCreationIncludeCmdLine_Enabled' 1 -Type DWord -Force -ErrorAction SilentlyContinue
# Run the task when it should try nothing: wait for it to end instead.
function Run-Task-Idle {
  $start = Get-Date
  & schtasks.exe /Run /TN $updateTask | Out-Null
  if ($LASTEXITCODE) { throw 'The update task did not start' }
  $deadline = (Get-Date).AddMinutes(2)
  while ((Get-Date) -lt $deadline) {
    Start-Sleep -Seconds 1
    $info = Get-ScheduledTaskInfo -TaskPath '\WatchMyMedia\' -TaskName 'Worker update'
    if ($info.LastRunTime -ge $start.AddSeconds(-1) -and (Get-ScheduledTask -TaskPath '\WatchMyMedia\' -TaskName 'Worker update').State -eq 'Ready') { return $info.LastTaskResult }
  }
  throw 'The update task did not end'
}
function Ask-For([string]$v) {
  # What the worker's program writes when its server runs another version.
  Set-Content (Join-Path $workerDir 'update.json') (@{ version = $v } | ConvertTo-Json -Compress) -NoNewline
}
function Users-May-Write([string]$path) {
  $acl = Get-Acl $path
  $writes = 0x500D0046 # add files or folders, delete, change permissions or owner, GENERIC_WRITE/ALL
  foreach ($rule in $acl.Access) {
    $who = try { $rule.IdentityReference.Translate([Security.Principal.SecurityIdentifier]).Value } catch { $rule.IdentityReference.Value }
    if ($who -in @('S-1-5-32-545', 'S-1-1-0', 'S-1-5-11', 'S-1-5-4') -and $rule.AccessControlType -eq 'Allow' -and ([int64]$rule.FileSystemRights -band $writes)) { return $true }
  }
  return $false
}

$feed = Get-Content -Raw (Join-Path $feedDir 'feed.json') | ConvertFrom-Json
$signer = Get-Content -Raw (Join-Path $evidence 'signer.json') | ConvertFrom-Json
$cert = Get-Item "Cert:\CurrentUser\My\$($signer.rootThumbprint)"
$serve = $null
$lock = $null
try {
  foreach ($v in $A, $B) {
    $file = Join-Path $installers "WatchMyMedia-$v-x64-setup.exe"
    Copy-Item (Join-Path $root "build/windows-ci-installer/WatchMyMedia-$v-x64-setup-unsigned.exe") $file
    $s = Set-AuthenticodeSignature -FilePath $file -Certificate $cert -HashAlgorithm SHA256
    if ($s.Status -ne 'Valid') { throw "Signing $v`: $($s.Status) $($s.StatusMessage)" }
    if ((Get-Item $file).VersionInfo.ProductVersion -ne $v) { throw "The $v installer says it is $((Get-Item $file).VersionInfo.ProductVersion)" }
  }
  $serve = Start-Process $helper -ArgumentList @('serve', ('"' + $feedDir + '"'), ('"' + $installers + '"')) -PassThru -NoNewWindow `
    -RedirectStandardOutput (Join-Path $evidence 'feed.out') -RedirectStandardError (Join-Path $evidence 'feed.log')
  $list = $null
  for ($i = 0; $i -lt 40 -and !$list; $i++) { try { $list = Invoke-RestMethod "https://127.0.0.1:$($feed.port)/releases.json" -TimeoutSec 2 } catch { Start-Sleep -Milliseconds 250 } }
  if (@($list.releases).Count -ne 2) { throw "The release list isn't served: $($list | ConvertTo-Json -Depth 5 -Compress)" }
  Note "Signed 3.3.0 and 3.3.1 with the run's own certificate and listed them at https://127.0.0.1:$($feed.port)"

  # The CI-only installer the task runs checks that it runs in hosted CI:
  # a task SYSTEM runs must see the variables -Prepare gave the machine.
  $probe = Join-Path $evidence 'system-environment.txt'
  $probeTask = 'WatchMyMedia update smoke probe'
  Register-ScheduledTask -TaskName $probeTask -User 'SYSTEM' -RunLevel Highest -Force `
    -Action (New-ScheduledTaskAction -Execute "$env:SystemRoot\System32\cmd.exe" -Argument "/c set > `"$probe`"") | Out-Null
  Start-ScheduledTask -TaskName $probeTask
  for ($i = 0; $i -lt 40 -and !(Test-Path $probe); $i++) { Start-Sleep -Milliseconds 250 }
  Start-Sleep -Milliseconds 500
  Unregister-ScheduledTask -TaskName $probeTask -Confirm:$false
  $seen = Get-Content $probe -ErrorAction SilentlyContinue
  foreach ($k in 'GITHUB_ACTIONS', 'RUNNER_ENVIRONMENT', 'RUNNER_OS') {
    if (!($seen -match "^$k=")) { throw "A task SYSTEM runs doesn't see $k, which -Prepare set for the machine; the CI-only installer would refuse to run. It saw: $($seen -join '; ')" }
  }
  Remove-Item $probe

  # 1. 3.3.0, both services, a tray.
  Install $A @('/SERVICE')
  $install = Install-Dir
  $tray = Join-Path $install 'WatchMyMedia.exe'
  if ((Installed) -ne $A) { throw "Installed $(Installed), not $A" }
  Wait-Running 'WatchMyMedia'
  $xml = & schtasks.exe /Query /TN $updateTask /XML | Out-String
  if ($LASTEXITCODE) { throw 'The installer added no update task' }
  $task = ([xml]$xml).Task
  if ($task.Principals.Principal.UserId -ne 'S-1-5-18' -or $task.Actions.Exec.Command -ne $tray -or
    $task.Actions.Exec.Arguments -ne '-no-browser -service worker-update' -or !$task.Triggers.CalendarTrigger -or
    $task.Triggers.EventTrigger.Subscription -notmatch 'WatchMyMedia worker') { throw "The update task isn't as written: $xml" }
  Install-Worker $tray
  foreach ($svc in 'WatchMyMedia', 'WatchMyMediaWorker') {
    $privs = & sc.exe qprivs $svc | Out-String
    if ($privs -notmatch 'SeChangeNotifyPrivilege' -or $privs -notmatch 'SeCreateGlobalPrivilege' -or $privs -match 'SeDebugPrivilege|SeImpersonatePrivilege') {
      throw "The $svc service doesn't keep only the privileges it needs: $privs"
    }
  }
  Start-Process $tray -ArgumentList @('-no-browser') | Out-Null
  Wait-Tray $install
  $session = (Trays $install)[0].SessionId
  Note "Installed $A in $install with both services; the task runs as SYSTEM on its event and daily; a tray runs in session $session"

  # 2. An install that fails: a file another program holds open.
  Ask-For $B
  $servicePids = @{ WatchMyMedia = (Service-PID 'WatchMyMedia'); WatchMyMediaWorker = (Service-PID 'WatchMyMediaWorker') }
  $lock = [System.IO.File]::Open((Join-Path $install 'ffprobe.exe'), 'Open', 'Read', 'Read')
  $r = Run-Task $B
  $lock.Dispose(); $lock = $null
  if (!$r.problem -or $r.code -ne 1 -or $r.service.failures -ne 1 -or $r.worker) { throw "The failed install wasn't recorded: $($r | ConvertTo-Json -Compress)" }
  if ((Installed) -ne $A -or (Get-Item $tray).VersionInfo.ProductVersion -ne $A) { throw "A failed install changed the version: $(Installed)" }
  if (@(Get-ChildItem $install -Filter '*.old').Count) { throw "A failed install left files aside: $(Get-ChildItem $install -Filter '*.old')" }
  Wait-Running 'WatchMyMedia'; Wait-Running 'WatchMyMediaWorker'
  Wait-Tray $install
  $st = Worker-Status
  if (!$st.state) { throw "The worker the tray shows answered without a state: $($st | ConvertTo-Json -Compress)" }
  $result = Run-Task-Idle # within the wait after a failure: nothing runs
  $again = Record
  if ($again.service.failures -ne 1 -or $again.at -ne $r.at -or $result -ne 0) { throw "A failed version was tried again at once (task result $result): $($again | ConvertTo-Json -Compress)" }
  Note "A failed install (ffprobe.exe held open) changed nothing: $A stays, both services and the tray came back (its icon added, the worker answering it: $($st.state)), and the task said why ($($r.problem)) and waits before trying again"

  # 3. The task installs 3.3.1. A person would wait an hour or install it
  # from the menu; the test forgets the failure.
  Remove-ItemProperty $recordKey 'Last'
  $r = Run-Task $B
  if ($r.problem -or $r.code) { throw "The update failed: $($r | ConvertTo-Json -Compress)" }
  if ((Installed) -ne $B -or (Get-Item $tray).VersionInfo.ProductVersion -ne $B -or (Get-Item (Join-Path $install 'watchmymedia-server.exe')).VersionInfo.ProductVersion -ne $B) {
    throw "The update didn't install $B`: $(Installed)"
  }
  Wait-Running 'WatchMyMedia'; Wait-Running 'WatchMyMediaWorker'
  foreach ($svc in $servicePids.Keys) { if ((Service-PID $svc) -eq $servicePids[$svc]) { throw "The $svc service wasn't restarted on the new files" } }
  Wait-Tray $install
  $st = Worker-Status
  if (!$st.state) { throw "The worker the tray shows answered without a state: $($st | ConvertTo-Json -Compress)" }
  if (@(Get-ChildItem $updateDir -Filter '*.exe').Count) { throw 'The installed installer was left behind' }
  if (Users-May-Write $updateDir) { throw "The PC's users may change the folder updates run from" }
  if (!(Test-Path (Join-Path $updateDir 'update.log'))) { throw 'The task kept no log' }
  Copy-Item (Join-Path $updateDir 'update.log') $evidence
  Note "The task installed $B as SYSTEM: the files, both services restarted on them, and the tray reopened in session $session with its icon, the worker answering it ($($st.state))"

  # 4. A custom folder that the PC's users could write in.
  Run (Join-Path $install 'uninstall.exe') @('/S', ('_?=' + $install)) | Out-Null
  if (Get-Service 'WatchMyMediaWorker', 'WatchMyMedia' -ErrorAction SilentlyContinue) { throw 'Uninstalling left a service' }
  & schtasks.exe /Query /TN $updateTask 2>$null | Out-Null
  if (!$LASTEXITCODE) { throw 'Uninstalling left the update task' }
  New-Item -ItemType Directory -Force $custom | Out-Null
  if (!(Users-May-Write $custom)) { throw "Expected $custom to take C:\'s permissions, which let the PC's users write" }
  Install $A @(('/D=' + $custom))
  if ((Install-Dir) -ne $custom) { throw "Installed in $(Install-Dir), not $custom" }
  if (Users-May-Write $custom) { throw "The installer left $custom open to the PC's users: $((Get-Acl $custom).Sddl)" }
  if ((Get-Acl $custom).Owner -notmatch 'Administrators') { throw "$custom isn't the administrators': $((Get-Acl $custom).Owner)" }
  $tray = Join-Path $custom 'WatchMyMedia.exe'
  Note "Installed $A in $custom, which the PC's users could write in: the installer closed it to them"

  # 5. A stand-in worker converting a play, under the worker service.
  $standin = Join-Path $evidence 'workerstandin.exe'
  Push-Location (Join-Path $root 'windows')
  try {
    go build -o $standin ./cmd/workerstandin; if ($LASTEXITCODE) { throw 'The stand-in did not build' }
    New-Item -ItemType Directory -Force $tests | Out-Null
    go test -c -o (Join-Path $tests 'worker.test.exe') ./internal/worker; if ($LASTEXITCODE) { throw 'The worker tests did not build' }
  } finally { Pop-Location }
  Copy-Item $standin (Join-Path $custom 'watchmymedia-server.exe') -Force
  Install-Worker (Join-Path $custom 'WatchMyMedia.exe')
  $st = Worker-Status 'control-admin.json'
  if ($st.plays -ne 1) { throw "The stand-in isn't converting: $($st | ConvertTo-Json -Compress)" }

  # A standard user of the PC, as the tray runs for them.
  $password = 'S' + [guid]::NewGuid().ToString('N') + '!a'
  New-LocalUser -Name $stdUser -Password (ConvertTo-SecureString $password -AsPlainText -Force) -AccountNeverExpires -PasswordNeverExpires | Out-Null
  $credential = [pscredential]::new("$env:COMPUTERNAME\$stdUser", (ConvertTo-SecureString $password -AsPlainText -Force))
  $out = Join-Path $evidence 'standard-user.out'
  $p = Start-Process (Join-Path $tests 'worker.test.exe') -Credential $credential -WorkingDirectory $tests -Wait -PassThru `
    -ArgumentList @('-test.run', '^TestAStandardUserWatchesTheService$', '-test.v', '--', ('"' + $workerDir + '"')) `
    -RedirectStandardOutput $out -RedirectStandardError (Join-Path $evidence 'standard-user.err')
  $text = Get-Content -Raw $out
  if ($p.ExitCode -ne 0 -or $text -notmatch '--- PASS: TestAStandardUserWatchesTheService') { throw "As a standard user (exit $($p.ExitCode)): $text $(Get-Content -Raw (Join-Path $evidence 'standard-user.err'))" }
  Note "A standard user's tray in service mode read the status and paused the worker, couldn't read the token for more, and asked for an administrator to leave"

  # 6. Restarting while it converts: the play is handed back first.
  Remove-Item (Join-Path $workerDir 'handed-back.json') -ErrorAction SilentlyContinue
  $pid1 = Service-PID 'WatchMyMediaWorker'
  $t = [DateTime]::UtcNow
  Restart-Service 'WatchMyMediaWorker'
  Wait-Running 'WatchMyMediaWorker'
  $back = Get-Content -Raw (Join-Path $workerDir 'handed-back.json') | ConvertFrom-Json
  $took = ([DateTime]$back.handedBack - [DateTime]$back.asked).TotalSeconds
  if (([DateTime]$back.asked).ToUniversalTime() -lt $t.AddSeconds(-1) -or $took -lt 2.9) { throw "The service didn't wait for the play to be handed back: $($back | ConvertTo-Json -Compress)" }
  if ((Service-PID 'WatchMyMediaWorker') -eq $pid1) { throw "The worker service didn't start again" }
  Worker-Status 'control-admin.json' | Out-Null
  Note "Restarted while converting: the service waited $([math]::Round($took, 1)) s for the play to be handed back, then started the worker again"

  # The update runs from the custom folder too.
  Ask-For $B
  $r = Run-Task $B
  if ($r.problem -or (Installed) -ne $B -or (Install-Dir) -ne $custom -or (Get-Item $tray).VersionInfo.ProductVersion -ne $B) { throw "The update from $custom failed: $($r | ConvertTo-Json -Compress)" }
  Wait-Running 'WatchMyMediaWorker'
  Note "The task updated the install in $custom to $B"
  Write-Output 'Update smoke passed'
} finally {
  if ($lock) { $lock.Dispose() }
  # What the services said, before uninstalling takes their folders.
  foreach ($log in (Join-Path $workerDir 'Logs'), (Join-Path $updateDir 'update.log'), (Join-Path $env:ProgramData 'WatchMyMedia\Logs')) {
    $to = Join-Path $evidence ('kept-' + ((Split-Path (Split-Path $log) -Leaf) -replace ' ', '-') + '-' + (Split-Path $log -Leaf))
    Copy-Item $log $to -Recurse -Force -ErrorAction SilentlyContinue
  }
  foreach ($svc in 'WatchMyMedia', 'WatchMyMediaWorker') { & sc.exe queryex $svc *>> (Join-Path $evidence 'services.txt'); & sc.exe qc $svc *>> (Join-Path $evidence 'services.txt') }
  Get-WinEvent -FilterHashtable @{ LogName = 'System'; ProviderName = 'Service Control Manager'; StartTime = $began } -ErrorAction SilentlyContinue |
    Where-Object { $_.Message -match 'WatchMyMedia' } | Format-List TimeCreated, Id, Message | Out-File (Join-Path $evidence 'service-events.txt')
  Get-WinEvent -FilterHashtable @{ LogName = 'Application'; StartTime = $began } -ErrorAction SilentlyContinue |
    Where-Object { $_.ProviderName -match 'WatchMyMedia|Application Error|Windows Error Reporting' } | Format-List TimeCreated, ProviderName, Id, Message | Out-File (Join-Path $evidence 'application-events.txt')
  Get-WinEvent -FilterHashtable @{ LogName = 'Security'; Id = 4688, 4689; StartTime = $began } -ErrorAction SilentlyContinue |
    Where-Object { $_.Message -match 'WatchMyMedia' } | Format-List TimeCreated, Id, Message | Out-File (Join-Path $evidence 'processes.txt')
  if ($serve -and !$serve.HasExited) { Stop-Process -Id $serve.Id -Force -ErrorAction SilentlyContinue }
  foreach ($dir in $custom, $defaultInstall) {
    if (Test-Path (Join-Path $dir 'uninstall.exe')) { Start-Process (Join-Path $dir 'uninstall.exe') -ArgumentList @('/S', ('_?=' + $dir)) -Wait -ErrorAction SilentlyContinue | Out-Null }
  }
  Remove-LocalUser -Name $stdUser -ErrorAction SilentlyContinue
  foreach ($store in 'Root', 'TrustedPublisher') {
    Get-ChildItem "Cert:\LocalMachine\$store" | Where-Object { $_.Subject -match [regex]::Escape($publisher) -or $_.Subject -eq 'CN=WatchMyMedia update test' } | Remove-Item -ErrorAction SilentlyContinue
  }
  if ($env:GITHUB_STEP_SUMMARY) {
    @('### Worker update on hosted Windows', '') + ($findings | ForEach-Object { "- $_" }) | Add-Content $env:GITHUB_STEP_SUMMARY
  }
}

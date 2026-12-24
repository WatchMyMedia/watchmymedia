# Dependency-free tests of service-process-lib.ps1; run with PowerShell 7 on
# macOS or Windows. Get-CimInstance is stood in for, so no service is needed.
#Requires -Version 7.0
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'service-process-lib.ps1')
function Assert($Condition, [string]$Message) { if (!$Condition) { throw $Message } }
function Assert-Throws([scriptblock]$Action, [string]$Pattern) {
  try { & $Action } catch { Assert ($_.Exception.Message -like $Pattern) "Unexpected failure: $_"; return }
  throw "Expected failure: $Pattern"
}

# What Windows would answer: the service's process id, and that process's
# start, or nothing when it has gone.
$script:id = 0; $script:started = $null
function Get-CimInstance([string]$Class, [string]$Filter) {
  if ($Class -eq 'Win32_Service') {
    Assert ($Filter -eq "Name='WatchMyMediaWorker'") "Asked for another service: $Filter"
    return [pscustomobject]@{ ProcessId = $script:id }
  }
  Assert ($Class -eq 'Win32_Process' -and $Filter -eq "ProcessId=$($script:id)") "Asked for another process: $Class $Filter"
  if ($script:started) { return [pscustomobject]@{ CreationDate = $script:started } }
}

# The failure this is for: a service stopped and started twice, and its third
# process was given the first one's id.
$script:id = 4820; $script:started = [datetime]'2026-01-02T03:04:05.1234567Z'
$first = Service-Process 'WatchMyMediaWorker'
Assert ($first -eq (Service-Process 'WatchMyMediaWorker')) 'One process read twice is two processes'
$script:started = [datetime]'2026-01-02T03:04:33.7654321Z'
Assert ($first -ne (Service-Process 'WatchMyMediaWorker')) 'A new process with an earlier one''s id passes for it'

# Two processes started in the same second are still two.
$script:started = [datetime]'2026-01-02T03:04:33.7654322Z'
$later = Service-Process 'WatchMyMediaWorker'
$script:started = [datetime]'2026-01-02T03:04:33.7654321Z'
Assert ($later -ne (Service-Process 'WatchMyMediaWorker')) 'Two starts in one second pass for one'

# The same moment read in another time zone is the same process.
$script:started = ([datetime]'2026-01-02T03:04:33.7654321Z').ToLocalTime()
$local = Service-Process 'WatchMyMediaWorker'
$script:started = ([datetime]'2026-01-02T03:04:33.7654321Z').ToUniversalTime()
Assert ($local -eq (Service-Process 'WatchMyMediaWorker')) 'One start read in two time zones is two processes'

# Another id is another process, whenever it started.
$script:id = 4824
Assert ($local -ne (Service-Process 'WatchMyMediaWorker')) 'Another id passes for the same process'

# A stopped service has process id 0, and a process can go between the two
# questions: neither is a process to compare with.
$script:id = 0
Assert-Throws { Service-Process 'WatchMyMediaWorker' } '*WatchMyMediaWorker service has no process'
$script:id = 4820; $script:started = $null
Assert-Throws { Service-Process 'WatchMyMediaWorker' } '*WatchMyMediaWorker service has no process'

Write-Output 'Service process helper tests passed'
exit 0

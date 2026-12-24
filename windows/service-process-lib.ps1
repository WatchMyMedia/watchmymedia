# Which process runs a Windows service, for service-smoke.ps1 and
# update-smoke.ps1, which check that a service was started again.
# The process's id alone can't say that: Windows gives a new process an id an
# earlier one had. A run of the update's test failed with the worker service's
# third process carrying its first one's id, though the service had stopped and
# started twice in between.

# The id of the process a service runs in and when that process started,
# which no other process shares. It throws when the service has no process.
function Service-Process([string]$name) {
  $id = [int](Get-CimInstance Win32_Service -Filter "Name='$name'").ProcessId
  $p = if ($id) { Get-CimInstance Win32_Process -Filter "ProcessId=$id" }
  if (!$p) { throw "The $name service has no process" }
  return "$id started $($p.CreationDate.ToUniversalTime().ToString('o'))"
}

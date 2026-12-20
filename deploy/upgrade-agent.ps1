<#
.SYNOPSIS
  Upgrade a Windows node's agent to a published release, and prove the task runs it.

.DESCRIPTION
  deploy/upgrade-agent.sh finds the running process and the unit that owns it. Neither
  works here: the Windows agent runs as a Scheduled Task, there is no /proc to compare an
  inode against, and the authority on "which binary is running" is the task's own action.
  That is what this script reads -- and what it leaves untouched: the agent's flags are
  carried over verbatim, so an upgrade never re-registers the node, never mints a token and
  never drops an opt-out such as --disable-web-ssh.

  The order mirrors the POSIX script, because every step exists for a failure that has
  already happened once:
    1. the binary comes from the task, not from a guessed directory
    2. --version decides idempotence -- already at the target means no download at all
    3. stage, verify SHA-256 against the release's SHA256SUMS.txt, and run the new binary
       once *before* anything is replaced: a wrong architecture then costs a failed run,
       not a node in a restart loop holding a binary that cannot start
    4. stop the task, wait for the process to really exit, back up, replace, start again
    5. prove it: the installed file reports the target version and, if a process is found,
       its image path is that file
    6. keep the newest backup only

  On Windows a running executable cannot be overwritten (sharing violation), so "stop
  first" is not cosmetic. Anything failing after the task was stopped starts it again
  before exiting: a failed upgrade must not leave the node offline.

  The task name is a parameter because the two reference nodes only agree on it. AONE
  installs under %ProgramData%, Windows-WAN under C:\Program Files\Nekomari-Agent-v1.8.7
  -- a directory that still says v1.8.7 after two in-place upgrades.

.PARAMETER Version
  Target release tag (vX.Y.Z). Defaults to the newest release, or to what a staged binary
  reports.

.PARAMETER TaskName
  Scheduled task that runs the agent. Default nekomari-agent.

.PARAMETER BaseUrl
  Where the assets are; default https://github.com/<Repo>/releases/download/<Version>.
  Also accepts a local directory as file:///D:/staging/v1.8.24, so a node that cannot
  reach GitHub is upgraded from a share with the same SHA-256 check.

.PARAMETER StagedBinary
  Upgrade from an already-downloaded .exe instead of downloading one. Still verified by
  running it: --version must report the target. Add -StagedSha256 to check the hash too.

.PARAMETER Ghproxy
  Prefix for the download, for hosts that cannot reach GitHub directly.

.PARAMETER KeepBackups
  How many rollback binaries to keep in total, this run's included. Default 1, which keeps
  this run's backup and deletes older copies -- the same accounting as KEEP_BACKUPS.

.PARAMETER DryRun
  Print the plan -- task, binary, backup name, restart -- and touch nothing.

.NOTES
  Exit codes match deploy/upgrade-agent.sh: 0 upgraded or already at the target, 1 failed.
  Flags are redacted before logging, because a node installed before the credential file
  existed carries '-t <token>' in the task itself; see docs/SECRETS.md.
#>
[CmdletBinding()]
param(
  [string]$Version = "",
  [string]$TaskName = "nekomari-agent",
  [string]$Repo = "Aone2233/Nekomari",
  [string]$BaseUrl = "",
  [string]$StagedBinary = "",
  [string]$StagedSha256 = "",
  [string]$Ghproxy = "",
  [ValidateRange(1, 20)][int]$KeepBackups = 1,
  [switch]$DryRun
)

$ErrorActionPreference = 'Stop'
$NL = [Environment]::NewLine

function Log  { param([string]$m) Write-Host "  $m" }
function Warn { param([string]$m) Write-Host "  !! $m" -ForegroundColor Yellow }
function Die  { param([string]$m) Write-Host "  !! $m" -ForegroundColor Red; exit 1 }

function Redact-AgentArguments {
  param([string]$Text)
  if (-not $Text) { return '' }
  # Both spellings the panel and the old manual installs produced.
  return ($Text -replace '(?i)(--token=|\s-t\s+=?)(?:"[^"]*"|\S+)', '$1<redacted>')
}

$OnWindows = ([System.Environment]::OSVersion.Platform -eq [System.PlatformID]::Win32NT)

# --- which task backend ------------------------------------------------------
#
# Get-ScheduledTask is preferred: its action objects are structured, while 'schtasks
# /query /v' prints labels that are translated (Task To Run is not the label on a Chinese
# install, and the reference nodes are exactly that). The fallback stays, both for a
# stripped-down host without the module and for the offline test, which hands in its own
# schtasks through NEKOMARI_SCHTASKS -- the same shape as NEKOMARI_INIT in the shell script.
$SchTasksBinary = $env:NEKOMARI_SCHTASKS
if ($SchTasksBinary) {
  Log "task backend: $SchTasksBinary (NEKOMARI_SCHTASKS)"
} elseif ($OnWindows -and (Get-Command Get-ScheduledTask -ErrorAction SilentlyContinue)) {
  Log 'task backend: ScheduledTasks module'
} elseif ($OnWindows) {
  $SchTasksBinary = 'schtasks.exe'
  Log 'task backend: schtasks.exe (no ScheduledTasks module)'
} else {
  Die 'this script upgrades Windows nodes; on Linux and macOS use deploy/upgrade-agent.sh'
}

function Invoke-SchTasks {
  param([string[]]$SchTasksArgs)
  $lines = @(& $SchTasksBinary @SchTasksArgs 2>&1 | ForEach-Object { "$_" })
  return [pscustomobject]@{ ExitCode = $LASTEXITCODE; Output = $lines }
}

# The action is read, never rewritten. Returns $null when the task has nothing to run.
function Get-TaskAction {
  if ($SchTasksBinary) {
    $r = Invoke-SchTasks @('/query', '/tn', $TaskName, '/fo', 'LIST', '/v')
    if ($r.ExitCode -ne 0) { return $null }
    # Locale-proof: the executable is on whichever line has one, whatever its label says.
    $toRun = ''
    foreach ($line in $r.Output) {
      if ($line -notmatch '^\s*[^:]+:\s*(?<value>.+)$') { continue }
      $value = $matches['value'].Trim()
      if ($value -match '\.exe(\s|$)') { $toRun = $value; break }
    }
    if (-not $toRun) { return $null }
    # Lazy up to the first .exe, because the path itself may contain spaces (Program Files)
    # and schtasks prints it unquoted -- splitting on whitespace truncates it instead.
    if ($toRun -notmatch '^(?<exe>.*?\.exe)(\s+(?<rest>.*))?$') { return $null }
    return [pscustomobject]@{ Execute = $matches['exe'].Trim(); Arguments = "$($matches['rest'])".Trim() }
  }

  $task = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
  if (-not $task) { return $null }
  $action = @($task.Actions) | Select-Object -First 1
  if (-not $action) { return $null }
  if ($action.Execute -match '(?i)powershell(\.exe)?$') {
    Die "task '$TaskName' runs PowerShell, not the agent; point -TaskName at the agent's own task"
  }
  return [pscustomobject]@{ Execute = $action.Execute; Arguments = "$($action.Arguments)".Trim() }
}

function Stop-AgentTask {
  if ($SchTasksBinary) {
    $r = Invoke-SchTasks @('/end', '/tn', $TaskName)
    # A task that was not running makes /end non-zero on some builds; the process check
    # below is the real gate, so this is information, not a decision.
    if ($r.ExitCode -ne 0) { Warn "schtasks /end returned $($r.ExitCode): $($r.Output -join ' ')" }
  } else {
    try { Stop-ScheduledTask -TaskName $TaskName } catch { Warn "Stop-ScheduledTask: $($_.Exception.Message)" }
  }
}

function Start-AgentTask {
  if ($SchTasksBinary) {
    $r = Invoke-SchTasks @('/run', '/tn', $TaskName)
    if ($r.ExitCode -ne 0) { throw "schtasks /run failed ($($r.ExitCode)): $($r.Output -join ' ')" }
  } else {
    Start-ScheduledTask -TaskName $TaskName
  }
}

function Get-TaskState {
  if ($SchTasksBinary) { return '' }
  try { return (Get-ScheduledTask -TaskName $TaskName).State } catch { return '' }
}

# Every process whose image is exactly this file. On Windows this is what replaces the
# inode comparison: there is no /proc/<pid>/exe to resolve, and a stale process after a
# "successful" restart is the failure this exists to catch.
function Get-AgentProcess {
  param([string]$Path)
  $want = $Path
  try { $want = [IO.Path]::GetFullPath($Path) } catch { }
  $found = @()
  foreach ($p in @(Get-Process -ErrorAction SilentlyContinue)) {
    try {
      $image = $p.Path
      if (-not $image) { continue }
      if ([IO.Path]::GetFullPath($image) -eq $want) { $found += $p }
    } catch { }
  }
  return $found
}

function Get-BinaryVersion {
  param([string]$Path)
  if (-not (Test-Path -LiteralPath $Path)) { return '' }
  $out = $null
  try { $out = & $Path --version 2>$null } catch { return '' }
  if ($LASTEXITCODE -ne 0) { return '' }
  $text = (@($out) -join $NL).Trim()
  if (-not $text) { return '' }
  if ($text -match '(?i)unknown flag') { return '' }
  return (($text -split $NL)[0]).Trim()
}

function Get-RemoteAsset {
  param([string]$Uri, [string]$OutFile)
  if ($Uri -match '^file:') {
    $local = ([Uri]$Uri).LocalPath
    if (-not (Test-Path -LiteralPath $local)) { Die "not found: $local" }
    Copy-Item -LiteralPath $local -Destination $OutFile -Force
    return
  }
  Invoke-WebRequest $Uri -OutFile $OutFile -UseBasicParsing
}

function Get-Sha256 {
  param([string]$Path)
  return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLower()
}

# --- 1. which binary the task runs -------------------------------------------
$action = Get-TaskAction
if (-not $action) { Die "no scheduled task '$TaskName' with an executable action; pass -TaskName" }
$Bin = [Environment]::ExpandEnvironmentVariables($action.Execute)
$AgentArguments = $action.Arguments

Log "task: $TaskName"
Log "binary: $Bin"
Log "flags: $(Redact-AgentArguments $AgentArguments)"
if (-not (Test-Path -LiteralPath $Bin)) { Die "$Bin does not exist; the task's path and the disk disagree" }

$CurrentVersion = Get-BinaryVersion $Bin
if ($CurrentVersion) {
  Log "current version: $CurrentVersion (--version)"
} else {
  Log 'current version: unknown (this build has no --version; falling back to the published hash)'
}

# --- 2. target and idempotence -----------------------------------------------
$assetArch = $null
try {
  $assetArch = switch ("$([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture)") {
    'X64'   { 'amd64' }
    'Arm64' { 'arm64' }
    default { $null }
  }
} catch { }
if (-not $assetArch) {
  $assetArch = switch ($env:PROCESSOR_ARCHITECTURE) {
    'AMD64' { 'amd64' }
    'ARM64' { 'arm64' }
    default { $null }
  }
}
if (-not $assetArch) { Die "unsupported architecture: $env:PROCESSOR_ARCHITECTURE" }
$Asset = "komari-agent-windows-$assetArch.exe"
Log "platform: windows/$assetArch"

if (-not $Version -and $StagedBinary) {
  $Version = Get-BinaryVersion $StagedBinary
  if (-not $Version) { Die "cannot read a version from $StagedBinary; pass -Version vX.Y.Z" }
}
if (-not $Version) {
  try {
    $Version = (Invoke-RestMethod "https://api.github.com/repos/$Repo/releases/latest" -UseBasicParsing).tag_name
  } catch {
    Die 'could not determine the newest release; pass -Version vX.Y.Z'
  }
}
if (-not $Version) { Die 'could not determine the newest release; pass -Version vX.Y.Z' }
Log "target version: $Version"

if ($CurrentVersion -and $CurrentVersion -eq $Version) {
  Log "already $Version, nothing to do"
  exit 0
}

# --- 3. where the asset comes from -------------------------------------------
$base = $BaseUrl
if (-not $base) { $base = "https://github.com/$Repo/releases/download/$Version" }
if ($Ghproxy) { $base = "$($Ghproxy.TrimEnd('/'))/$($base -replace '^https://', '')" }

$stamp = (Get-Date).ToUniversalTime().ToString('yyyyMMddTHHmmSSZ')
$BackupName = "$Bin.pre-$Version-$stamp"

if ($DryRun) {
  Log 'dry run: plan'
  Log "  source: $(if ($StagedBinary) { $StagedBinary } else { "$base/$Asset" })"
  Log "  backup: $BackupName"
  Log "  replace: $Bin"
  Log "  restart: task $TaskName (stop, replace, start)"
  Log "  keep backups: $KeepBackups in total, pruning $(Split-Path -Leaf $Bin).pre-v* and $(Split-Path -Leaf $Bin).bak-*"
  Log 'nothing downloaded, nothing replaced, task untouched'
  exit 0
}

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("nekomari-upgrade-" + [Guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory -Path $tmp -Force | Out-Null
$StagedSource = Join-Path $tmp 'staged.exe'
$Want = ''

try {
  if ($StagedBinary) {
    if (-not (Test-Path -LiteralPath $StagedBinary)) { Die "staged binary not found: $StagedBinary" }
    Copy-Item -LiteralPath $StagedBinary -Destination $StagedSource -Force
    if ($StagedSha256) {
      $Want = $StagedSha256.ToLower()
      $got = Get-Sha256 $StagedSource
      if ($got -ne $Want) { Die "checksum mismatch for the staged binary: want $Want, got $got" }
      Log 'checksum verified against -StagedSha256'
    } else {
      Log 'staged binary: hash not checked here (it was verified where it was fetched); --version is checked below'
    }
  } else {
    $sumsPath = Join-Path $tmp 'SHA256SUMS.txt'
    Log "download $Asset"
    Get-RemoteAsset "$base/$Asset" $StagedSource
    Get-RemoteAsset "$base/SHA256SUMS.txt" $sumsPath

    $line = @(Select-String -LiteralPath $sumsPath -Pattern (' ' + [regex]::Escape($Asset) + '\s*$') |
              Select-Object -First 1)
    if (-not $line) { Die "$Asset is not listed in SHA256SUMS.txt" }
    $Want = ($line.Line -split '\s+')[0].ToLower()
    $got = Get-Sha256 $StagedSource
    if ($got -ne $Want) { Die "checksum mismatch for $($Asset): want $Want, got $got" }
    Log 'checksum verified'

    if (-not $CurrentVersion) {
      $installed = Get-Sha256 $Bin
      if ($installed -eq $Want) { Log "the installed binary already is $Version by hash, nothing to do"; exit 0 }
    }
  }

  # Replace only after the new binary proves it runs here. An architecture or runtime
  # mismatch that lands on disk turns into a restart loop over a binary that cannot start.
  $stagedVersion = Get-BinaryVersion $StagedSource
  if (-not $stagedVersion) { Die 'the new binary does not run here (wrong architecture or runtime); the old binary is untouched' }
  if ($stagedVersion -ne $Version) {
    Die "the new binary reports $stagedVersion, not $Version; the old binary is untouched"
  }
  Log "the new binary runs and reports $stagedVersion"

  # --- 4. stop, replace, start ----------------------------------------------
  $stopped = $false
  $restarted = $false
  try {
    Log "stop task $TaskName"
    Stop-AgentTask
    $stopped = $true

    # A still-running image cannot be replaced (sharing violation). Give the agent the
    # moment it needs to close its WebSocket, then refuse rather than fight it.
    $deadline = (Get-Date).AddSeconds(30)
    while (@(Get-AgentProcess $Bin).Count -gt 0 -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 300 }
    $still = @(Get-AgentProcess $Bin)
    if ($still.Count -gt 0) { throw "task stopped but pid $($still[0].Id) still runs $Bin; refusing to replace a file in use" }

    Copy-Item -LiteralPath $Bin -Destination $BackupName -Force
    Log "backup: $BackupName"

    Copy-Item -LiteralPath $StagedSource -Destination $Bin -Force
    if ($Want) {
      $installed = Get-Sha256 $Bin
      if ($installed -ne $Want) { throw "the installed file does not match the release: want $Want, got $installed (rollback copy: $BackupName)" }
    }
    Log 'replaced'

    Log "start task $TaskName"
    Start-AgentTask
    $restarted = $true
  } catch {
    $message = $_.Exception.Message
    if ($stopped -and -not $restarted) {
      Warn 'the upgrade did not finish; starting the task again so the node does not stay offline'
      try { Start-AgentTask; $restarted = $true } catch { Warn "could not start the task again: $($_.Exception.Message); start '$TaskName' by hand" }
    }
    Die $message
  }

  # --- 5. evidence -----------------------------------------------------------
  # Ten seconds, not thirty: the agent connects within a second of a normal start, and a
  # process that has not appeared by then is a failure worth reporting rather than waiting on.
  $deadline = (Get-Date).AddSeconds(10)
  while (@(Get-AgentProcess $Bin).Count -eq 0 -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 300 }
  $running = @(Get-AgentProcess $Bin)
  $state = Get-TaskState
  if ($state) { Log "task state: $state" }
  if ($running.Count -eq 0) {
    Warn "no process is running $Bin; the task may have failed to start"
    if ($state -and $state -ne 'Running') { Die "task $TaskName is $state after the restart; check Task Scheduler history" }
  } else {
    Log "process $($running[0].Id) runs the replaced file"
  }

  $installedVersion = Get-BinaryVersion $Bin
  if ($installedVersion -ne $Version) {
    Die "after the upgrade $Bin reports '$installedVersion', not $Version (rollback copy: $BackupName)"
  }
  Log "installed binary reports $installedVersion"

  # --- 6. keep the newest backups -------------------------------------------
  # This run's backup is kept by name, not by timestamp: Copy-Item preserves the replaced
  # binary's timestamps, so newest-by-LastWriteTime can point at an older backup and delete
  # the only copy of the run that just happened.
  $dir = Split-Path -Parent $Bin
  $leaf = Split-Path -Leaf $Bin
  $others = @()
  foreach ($candidate in @(Get-ChildItem -LiteralPath $dir -Filter ($leaf + '.pre-v*') -ErrorAction SilentlyContinue) +
                          @(Get-ChildItem -LiteralPath $dir -Filter ($leaf + '.bak-*') -ErrorAction SilentlyContinue)) {
    if ($candidate.PSIsContainer) { continue }
    if ([IO.Path]::GetFullPath($candidate.FullName) -eq [IO.Path]::GetFullPath($BackupName)) { continue }
    $others += $candidate
  }
  Log "keep: $(Split-Path -Leaf $BackupName)"
  $kept = 0
  foreach ($old in @($others | Sort-Object LastWriteTime -Descending)) {
    $kept++
    if ($kept -lt $KeepBackups) { Log "keep: $($old.Name)"; continue }
    try { Remove-Item -LiteralPath $old.FullName -Force; Log "removed: $($old.Name)" }
    catch { Warn "could not remove $($old.Name): $($_.Exception.Message)" }
  }

  Log "done: $Version (task $TaskName)"
  exit 0
} finally {
  Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
}

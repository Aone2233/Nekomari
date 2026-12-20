#!/usr/bin/env pwsh
# Offline tests for deploy/upgrade-agent.ps1.
#
# Why these exist: this script is what turns a published release into the binary a Windows
# node's scheduled task actually runs, and every failure mode it has is quiet. A replaced
# binary whose task never restarts is a node that reports nothing until someone notices; a
# task rewritten from its query output loses --disable-web-ssh or the month rotation; a
# checksum that is checked after the swap is a bricked node; a stale rollback copy per
# upgrade fills a small disk.
#
# The real script runs as a subprocess against a fake schtasks that prints a task whose
# executable path contains a space (the shape of C:\Program Files\Nekomari-Agent-v1.8.7)
# and logs every call, so the assertions are about what was asked of Windows rather than
# about text. The agent itself is a stub that only answers --version: on Windows it is
# compiled with the same csc the canary rehearsal uses, elsewhere a shell script. Nothing
# here touches a real task, a real agent or the network.
$ErrorActionPreference = 'Stop'

$OnWindows = ([System.Environment]::OSVersion.Platform -eq [System.PlatformID]::Win32NT)
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$Upgrader = Join-Path $here 'upgrade-agent.ps1'
if (-not (Test-Path -LiteralPath $Upgrader)) {
  Write-Host "FAIL cannot find $Upgrader"
  exit 2
}

if ($PSVersionTable.PSEdition -eq 'Core') {
  $HostExe = Join-Path $PSHOME $(if ($OnWindows) { 'pwsh.exe' } else { 'pwsh' })
} else {
  $HostExe = Join-Path $PSHOME 'powershell.exe'
}
if (-not (Test-Path -LiteralPath $HostExe)) {
  $cmd = Get-Command pwsh -ErrorAction SilentlyContinue
  if (-not $cmd) { Write-Host 'SKIP no PowerShell host to run the script with'; exit 0 }
  $HostExe = $cmd.Source
}

$script:Pass = 0
$script:Fail = 0
function Ok   { param([string]$m) $script:Pass++; Write-Host "ok   $m" }
function Bad  { param([string]$m, [string]$why) $script:Fail++; Write-Host "FAIL $m : $why" }
function Skip { param([string]$m, [string]$why) Write-Host "skip $m ($why)" }
function Check {
  param([string]$Name, [string]$Haystack, [string]$Needle)
  if ($Haystack -like "*$Needle*") { Ok $Name } else { Bad $Name "expected to find [$Needle]" }
}
function CheckAbsent {
  param([string]$Name, [string]$Haystack, [string]$Needle)
  if ($Haystack -like "*$Needle*") { Bad $Name "did not expect [$Needle]" } else { Ok $Name }
}
function Expect {
  param([string]$Name, [string]$Actual, [string]$Wanted)
  if ($Actual -eq $Wanted) { Ok $Name } else { Bad $Name "got [$Actual], want [$Wanted]" }
}

# --- parse check ------------------------------------------------------------
# A syntax error here is not a failed upgrade, it is a script that cannot start, and the
# node keeps its old binary by accident rather than by design.
$parseErrors = $null
$null = [System.Management.Automation.Language.Parser]::ParseFile($Upgrader, [ref]$null, [ref]$parseErrors)
if (-not $parseErrors -or $parseErrors.Count -eq 0) {
  Ok 'the script parses'
} else {
  $messages = @($parseErrors | ForEach-Object { $_.Message }) -join '; '
  Bad 'parse' $messages
}

$Tmp = Join-Path ([IO.Path]::GetTempPath()) ('nekomari-upgrade-test-' + [Guid]::NewGuid().ToString('N').Substring(0, 8))
$null = New-Item -ItemType Directory -Path $Tmp -Force

function New-FakeAgent {
  param([string]$Path, [string]$Reported)
  $dir = Split-Path -Parent $Path
  $null = New-Item -ItemType Directory -Path $dir -Force
  if ($OnWindows) {
    $src = Join-Path $Tmp ('fake-' + [Guid]::NewGuid().ToString('N') + '.cs')
    $source = @'
class Program {
  static int Main(string[] args) {
    if (args.Length > 0 && args[0] == "--version") { System.Console.WriteLine("__REPORTED__"); return 0; }
    System.Console.Error.WriteLine("fake agent: only --version is implemented");
    return 2;
  }
}
'@
    Set-Content -Path $src -Value $source.Replace('__REPORTED__', $Reported) -Encoding ascii
    $csc = Join-Path $env:SystemRoot 'Microsoft.NET\Framework64\v4.0.30319\csc.exe'
    if (-not (Test-Path -LiteralPath $csc)) { $csc = Join-Path $env:SystemRoot 'Microsoft.NET\Framework\v4.0.30319\csc.exe' }
    & $csc /nologo /target:exe "/out:$Path" $src | Out-Null
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $Path)) { throw "could not compile the fake agent with $csc" }
  } else {
    $source = @'
#!/bin/sh
if [ "$1" = "--version" ]; then
  echo __REPORTED__
  exit 0
fi
echo 'fake agent: only --version is implemented' >&2
exit 2
'@
    Set-Content -Path $Path -Value $source.Replace('__REPORTED__', $Reported) -Encoding utf8 -NoNewline
    & chmod 755 $Path
  }
}

function New-SchTasksStub {
  param([string]$Path, [string]$TaskToRun, [int]$QueryExit = 0)
  if ($OnWindows) {
    $source = @"
@echo off
>>"%SCHTASKS_LOG%" echo %*
if /i "%1"=="/query" (
  echo TaskName:         nekomari-agent
  echo Task To Run:      __TORUN__
  echo Status:           Ready
  echo Run As User:      SYSTEM
  exit /b __QEXIT__
)
exit /b 0
"@
    Set-Content -Path $Path -Value ($source.Replace('__TORUN__', $TaskToRun).Replace('__QEXIT__', "$QueryExit")) -Encoding ascii
  } else {
    $source = @'
#!/bin/sh
echo "$*" >> "$SCHTASKS_LOG"
case "$1" in
  /query)
    echo "TaskName:         nekomari-agent"
    echo "Task To Run:      __TORUN__"
    echo "Status:           Ready"
    echo "Run As User:      SYSTEM"
    exit __QEXIT__
    ;;
esac
exit 0
'@
    Set-Content -Path $Path -Value ($source.Replace('__TORUN__', $TaskToRun).Replace('__QEXIT__', "$QueryExit")) -Encoding utf8 -NoNewline
    & chmod 755 $Path
  }
}

$StubPath = if ($OnWindows) { Join-Path $Tmp 'schtasks.cmd' } else { Join-Path $Tmp 'schtasks.exe' }
$CallsLog = Join-Path $Tmp 'calls.log'

function Invoke-Upgrade {
  param([string[]]$Arguments)
  Set-Content -Path $CallsLog -Value '' -Encoding ascii
  $env:SCHTASKS_LOG = $CallsLog
  $env:NEKOMARI_SCHTASKS = $StubPath
  $output = (& $HostExe -NoProfile -File $Upgrader @Arguments 2>&1 | Out-String)
  $code = $LASTEXITCODE
  $calls = ''
  if (Test-Path -LiteralPath $CallsLog) { $calls = [IO.File]::ReadAllText($CallsLog) }
  return [pscustomobject]@{ ExitCode = $code; Output = $output; Calls = $calls }
}

function Get-Sha256 { param([string]$Path) return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLower() }

$FlagArguments = '-e https://panel.example --token-file "C:\ProgramData\nekomari-agent\.agent-credentials" --disable-web-ssh'
$InstallDir = Join-Path (Join-Path $Tmp 'Program Files') 'Nekomari-Agent-v1.8.7'
$Bin = Join-Path $InstallDir 'komari-agent-windows-amd64.exe'
$StageDir = Join-Path $Tmp 'release'
$Asset = 'komari-agent-windows-amd64.exe'

function Reset-Node {
  param([string]$Reported)
  if (Test-Path -LiteralPath $InstallDir) { Remove-Item -LiteralPath $InstallDir -Recurse -Force }
  New-FakeAgent -Path $Bin -Reported $Reported
  # Unquoted, which is how 'schtasks /query /v' prints a task whose path contains a space.
  New-SchTasksStub -Path $StubPath -TaskToRun ($Bin + ' ' + $FlagArguments)
}

# ([Uri]$path).AbsoluteUri is not portable: on Linux a bare /tmp path is a relative URI
# and the property comes back empty, which then binds an empty -BaseUrl.
function ConvertTo-FileUrl {
  param([string]$Path)
  $full = ([IO.Path]::GetFullPath($Path)) -replace '\\', '/'
  if (-not $full.StartsWith('/')) { $full = '/' + $full }
  return 'file://' + $full
}

function New-Stage {
  param([string]$Reported, [string]$ListedHash)
  if (Test-Path -LiteralPath $StageDir) { Remove-Item -LiteralPath $StageDir -Recurse -Force }
  $null = New-Item -ItemType Directory -Path $StageDir -Force
  $assetPath = Join-Path $StageDir $Asset
  New-FakeAgent -Path $assetPath -Reported $Reported
  $hash = Get-Sha256 $assetPath
  if ($ListedHash) { $hash = $ListedHash }
  Set-Content -Path (Join-Path $StageDir 'SHA256SUMS.txt') -Value "$hash  $Asset" -Encoding ascii
  return (ConvertTo-FileUrl $StageDir)
}

# --- 1. already at the target ------------------------------------------------
Reset-Node -Reported 'v1.8.24'
$r = Invoke-Upgrade @('-Version', 'v1.8.24')
Expect 'already at the target exits 0' "$($r.ExitCode)" '0'
Check 'already at the target says so' $r.Output 'already v1.8.24'
CheckAbsent 'already at the target never stops the task' $r.Calls '/end'
CheckAbsent 'already at the target never downloads' $r.Output 'download'

# --- 2. dry run --------------------------------------------------------------
Reset-Node -Reported 'v1.8.22'
$before = Get-Sha256 $Bin
$stage = New-Stage -Reported 'v1.8.24'
$r = Invoke-Upgrade @('-Version', 'v1.8.24', '-DryRun', '-BaseUrl', $stage)
Expect 'the dry run exits 0' "$($r.ExitCode)" '0'
Check 'the dry run names the backup' $r.Output '.pre-v1.8.24-'
CheckAbsent 'the dry run stops nothing' $r.Calls '/end'
CheckAbsent 'the dry run starts nothing' $r.Calls '/run'
Expect 'the dry run leaves the binary alone' (Get-Sha256 $Bin) $before

# --- 3. the full upgrade -----------------------------------------------------
Reset-Node -Reported 'v1.8.22'
$before = Get-Sha256 $Bin
$stage = New-Stage -Reported 'v1.8.24'
$r = Invoke-Upgrade @('-Version', 'v1.8.24', '-BaseUrl', $stage)
Expect 'the upgrade exits 0' "$($r.ExitCode)" '0'
Check 'the upgrade reads the path with its space intact' $r.Output $Bin
Check 'the upgrade runs the new binary before replacing it' $r.Output 'the new binary runs and reports v1.8.24'
Check 'the upgrade stops the task' $r.Calls '/end'
Check 'the upgrade starts the task again' $r.Calls '/run'
CheckAbsent 'the upgrade never rewrites the task' $r.Calls '/change'
CheckAbsent 'the upgrade never recreates the task' $r.Calls '/create'
CheckAbsent 'the upgrade never deletes the task' $r.Calls '/delete'
$installed = Join-Path $InstallDir $Asset
Check 'the installed file reports the target' $r.Output 'installed binary reports v1.8.24'
if (((& $installed --version) | Out-String).Trim() -eq 'v1.8.24') { Ok 'the installed binary answers v1.8.24' } else { Bad 'installed binary' 'it does not report v1.8.24' }
$backups = @(Get-ChildItem -LiteralPath $InstallDir -Filter "$Asset.pre-v1.8.24-*")
Expect 'exactly one rollback copy is kept' "$($backups.Count)" '1'
if ($backups.Count -eq 1) {
  Expect 'the rollback copy is the binary that was replaced' (Get-Sha256 $backups[0].FullName) $before
}
$stopAt = $r.Calls.IndexOf('/end')
$startAt = $r.Calls.IndexOf('/run')
if ($stopAt -ge 0 -and $startAt -gt $stopAt) { Ok 'the task is stopped before it is started' } else { Bad 'stop then start' "order in: $($r.Calls)" }

# --- 4. the task's flags are never printed in full --------------------------
# A node installed before the credential file existed carries '-t <token>' in the task.
Reset-Node -Reported 'v1.8.22'
New-SchTasksStub -Path $StubPath -TaskToRun ($Bin + ' -e https://panel.example -t 0123456789abcdef0123456789abcdef')
$r = Invoke-Upgrade @('-Version', 'v1.8.24', '-DryRun', '-BaseUrl', $stage)
Check 'the log carries the flags through' $r.Output 'flags: -e https://panel.example'
Check 'a token in the task is redacted' $r.Output '<redacted>'
CheckAbsent 'a token in the task is not printed' $r.Output '0123456789abcdef0123456789abcdef'

# --- 5. a checksum mismatch is refused before the task is touched -----------
Reset-Node -Reported 'v1.8.22'
$before = Get-Sha256 $Bin
$stage = New-Stage -Reported 'v1.8.24' -ListedHash ('0' * 64)
$r = Invoke-Upgrade @('-Version', 'v1.8.24', '-BaseUrl', $stage)
Expect 'a bad checksum exits 1' "$($r.ExitCode)" '1'
Check 'a bad checksum says what happened' $r.Output 'checksum mismatch'
CheckAbsent 'a bad checksum never stops the task' $r.Calls '/end'
Expect 'a bad checksum leaves the binary alone' (Get-Sha256 $Bin) $before

# --- 6. a staged binary that reports the wrong version ----------------------
Reset-Node -Reported 'v1.8.22'
$before = Get-Sha256 $Bin
$stage = New-Stage -Reported 'v1.8.22'
$r = Invoke-Upgrade @('-Version', 'v1.8.24', '-StagedBinary', (Join-Path $StageDir $Asset))
Expect 'a staged binary of the wrong version exits 1' "$($r.ExitCode)" '1'
Check 'a staged binary of the wrong version says so' $r.Output 'not v1.8.24'
CheckAbsent 'a staged binary of the wrong version never stops the task' $r.Calls '/end'
Expect 'a staged binary of the wrong version leaves the binary alone' (Get-Sha256 $Bin) $before

# --- 7. a staged file that cannot run at all --------------------------------
Reset-Node -Reported 'v1.8.22'
$before = Get-Sha256 $Bin
$junk = Join-Path $Tmp 'not-a-binary.exe'
Set-Content -Path $junk -Value 'this is not an executable' -Encoding ascii
$r = Invoke-Upgrade @('-Version', 'v1.8.24', '-StagedBinary', $junk)
Expect 'an unrunnable staged file exits 1' "$($r.ExitCode)" '1'
Check 'an unrunnable staged file says so' $r.Output 'does not run here'
CheckAbsent 'an unrunnable staged file never stops the task' $r.Calls '/end'
Expect 'an unrunnable staged file leaves the binary alone' (Get-Sha256 $Bin) $before

# --- 8. a missing task ------------------------------------------------------
Reset-Node -Reported 'v1.8.22'
New-SchTasksStub -Path $StubPath -TaskToRun 'C:\x\agent.exe' -QueryExit 1
$r = Invoke-Upgrade @('-Version', 'v1.8.24', '-DryRun')
Expect 'a missing task exits 1' "$($r.ExitCode)" '1'
Check 'a missing task says which name it looked for' $r.Output 'nekomari-agent'

# --- 9. the task is started again when the replacement fails ---------------
# The failure this pins down: the task was stopped, the swap threw, and the node stayed
# offline while the operator read the error.
Reset-Node -Reported 'v1.8.22'
$stage = New-Stage -Reported 'v1.8.24'
# chmod 555 is not enough: the harness runs as root on some hosts, and root writes into a
# read-only directory. The immutable attribute holds for root too.
$immutable = $false
if (-not $OnWindows -and (Get-Command chattr -ErrorAction SilentlyContinue)) {
  & chattr +i $InstallDir 2>$null
  $immutable = ($LASTEXITCODE -eq 0)
}
if (-not $immutable) {
  Skip 'the task is started again when the replacement fails' 'this host cannot make an elevated copy fail'
} else {
  try {
    $r = Invoke-Upgrade @('-Version', 'v1.8.24', '-BaseUrl', $stage)
  } finally {
    & chattr -i $InstallDir 2>$null
  }
  Expect 'a failed replacement exits 1' "$($r.ExitCode)" '1'
  Check 'a failed replacement stops the task' $r.Calls '/end'
  Check 'a failed replacement starts the task again' $r.Calls '/run'
  Check 'a failed replacement says it restarted the task' $r.Output 'starting the task again'
  if (((& $Bin --version) | Out-String).Trim() -eq 'v1.8.22') { Ok 'a failed replacement leaves the old binary in place' } else { Bad 'old binary after a failed replacement' 'it no longer reports v1.8.22' }
}

# --- 10. older rollback copies are pruned ----------------------------------
Reset-Node -Reported 'v1.8.22'
foreach ($old in @('v1.8.1', 'v1.8.10', 'v1.8.20')) {
  Set-Content -Path (Join-Path $InstallDir "$Asset.pre-$old-20250101T000000Z") -Value $old -Encoding ascii
}
$stage = New-Stage -Reported 'v1.8.24'
$r = Invoke-Upgrade @('-Version', 'v1.8.24', '-BaseUrl', $stage, '-KeepBackups', '1')
Expect 'the upgrade with old backups exits 0' "$($r.ExitCode)" '0'
$left = @(Get-ChildItem -LiteralPath $InstallDir | Where-Object { $_.Name -like "$Asset.pre-v*" -or $_.Name -like "$Asset.bak-*" })
Expect 'only the newest rollback copy survives' "$($left.Count)" '1'
if ($left.Count -eq 1) { Check 'the survivor is this run' $left[0].Name '.pre-v1.8.24-' }

Remove-Item -LiteralPath $Tmp -Recurse -Force -ErrorAction SilentlyContinue
Write-Host ''
Write-Host "$($script:Pass) passed, $($script:Fail) failed"
if ($script:Fail -gt 0) { exit 1 }
exit 0

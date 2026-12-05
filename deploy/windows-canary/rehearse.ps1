$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'This destructive fixture is only for a disposable GitHub-hosted Windows runner.'
}
$base = Join-Path $env:ProgramFiles 'Nekomari-Agent-v1.8.7'
$agentTask = 'nekomari-agent'
if ((Test-Path $base) -or (Get-ScheduledTask -TaskName $agentTask -ErrorAction SilentlyContinue)) { throw 'Fixture already exists' }
$agentName = 'komari-agent-windows-amd64.exe'
$live = Join-Path $base $agentName
$assets = Join-Path $env:RUNNER_TEMP ('nekomari-fixture-' + [Guid]::NewGuid().ToString('N'))
$null = New-Item $assets -ItemType Directory
$build = Join-Path $env:RUNNER_TEMP 'nekomari-canary.exe'
& "$env:SystemRoot\Microsoft.NET\Framework64\v4.0.30319\csc.exe" /nologo /optimize+ /platform:x64 /target:exe /r:Microsoft.CSharp.dll "/out:$build" "$PSScriptRoot\Canary.cs"
if ($LASTEXITCODE -ne 0) { throw 'Guard compile failed' }
$versions = [ordered]@{
    'v1.8.7' = 'abfae90895150d0472d733a9c6f244659a5641f581b04c19112d3ba3a6ee0a2a'
    'v1.8.12' = '7ee558dac9b5bd24785e385823105439e64ba891a5cb5e61f1bac36f6fa8e9b1'
}
foreach ($version in $versions.Keys) {
    $file = Join-Path $assets "$version.exe"
    Invoke-WebRequest "https://github.com/Aone2233/Nekomari/releases/download/$version/$agentName" -OutFile $file
    if ((Get-FileHash $file).Hash -ne $versions[$version] -or (& $file --version) -ne $version) { throw "Wrong $version asset" }
}
function Wait-Until([scriptblock]$test, [string]$label) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    while (!(& $test)) { if ($timer.Elapsed.TotalSeconds -gt 60) { throw "Deadline: $label" }; Start-Sleep -Milliseconds 300 }
}
function AgentPid {
    $processes = @(Get-Process -Name ([IO.Path]::GetFileNameWithoutExtension($agentName)) -ErrorAction SilentlyContinue)
    if ($processes.Count -ne 1 -or $processes[0].Path -ne $live) { return 0 }; return $processes[0].Id
}
$principal = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit (New-TimeSpan -Minutes 5) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
function Guard([string]$mode, [int]$oldPid, [int]$seconds) {
    $action = New-ScheduledTaskAction -Execute "$job\guard.exe" -Argument "$mode $oldPid $seconds" -WorkingDirectory $job
    $null = Register-ScheduledTask -TaskName $guardTask -Action $action -Principal $principal -Settings $settings -Force
    Start-ScheduledTask -TaskName $guardTask
}
$guardTask = 'nekomari-fixture-guard-' + [Guid]::NewGuid().ToString('N')
$null = New-Item $base -ItemType Directory
try {
    & icacls.exe $base /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Fixture ACL failed' }
    & icacls.exe $base /setowner '*S-1-5-32-544' | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Fixture owner failed' }
    Copy-Item "$assets\v1.8.7.exe" $live
    [IO.File]::WriteAllText("$base\fixture-key", 'offline-fixture')
    $action = New-ScheduledTaskAction -Execute $live -WorkingDirectory $base -Argument '--endpoint http://127.0.0.1:1 --token-file fixture-key --disable-auto-update --disable-web-ssh'
    $null = Register-ScheduledTask -TaskName $agentTask -Action $action -Principal $principal -Settings $settings
    $config = Export-ScheduledTask -TaskName $agentTask
    Start-ScheduledTask -TaskName $agentTask
    Wait-Until { (AgentPid) -gt 0 } 'initial Agent'
    foreach ($scenario in 'timeout','timeout','timeout','accept') {
        $job = Join-Path $base ('.canary-v1812-' + [Guid]::NewGuid().ToString('N').Substring(0,16))
        $null = New-Item $job -ItemType Directory
        Copy-Item $build "$job\guard.exe"
        Copy-Item "$assets\v1.8.12.exe" "$job\candidate.exe"
        & icacls.exe $base /setowner '*S-1-5-32-544' /T | Out-Null
        if ($LASTEXITCODE -ne 0) { throw 'Fixture file ownership failed' }
        $before = AgentPid
        Guard 'probe' $before 8
        Wait-Until { (Get-ScheduledTask -TaskName $guardTask).State -eq 'Ready' -and (Test-Path "$job\preflight") } 'SYSTEM preflight'
        if ((Get-ScheduledTaskInfo $guardTask).LastTaskResult -ne 0 -or (AgentPid) -ne $before) { throw 'Unexpected preflight result' }
        $limit = if ($scenario -eq 'timeout') { 8 } else { 90 }
        Guard 'run' $before $limit
        Wait-Until { Test-Path "$job\swapped" } 'new running binary'
        $next = [int][IO.File]::ReadAllText("$job\swapped")
        if ((AgentPid) -ne $next -or $before -eq $next -or (Get-FileHash $live).Hash -ne $versions['v1.8.12'] -or (Get-FileHash "$job\previous.exe").Hash -ne $versions['v1.8.7']) { throw 'Swap verification failed' }
        if ($scenario -eq 'accept') {
            [IO.File]::WriteAllText("$job\accept.tmp", [string]$next); [IO.File]::Move("$job\accept.tmp", "$job\accept")
        }
        Wait-Until { (Get-ScheduledTask $guardTask).State -eq 'Ready' } 'guard completion'
        $code = (Get-ScheduledTaskInfo $guardTask).LastTaskResult
        if ($scenario -eq 'timeout') {
            if ($code -ne 2 -or !(Test-Path "$job\rolled-back") -or (AgentPid) -ne [int][IO.File]::ReadAllText("$job\rolled-back") -or (AgentPid) -eq $next -or (Get-FileHash $live).Hash -ne $versions['v1.8.7']) { throw 'Autonomous rollback failed' }
        } elseif ($code -ne 0 -or (AgentPid) -ne $next -or [IO.File]::ReadAllText("$job\accepted") -ne [string]$next -or (Get-FileHash $live).Hash -ne $versions['v1.8.12']) { throw 'Acknowledgement failed' }
        if ((Export-ScheduledTask -TaskName $agentTask) -cne $config -or (Get-ScheduledTask $agentTask).State -ne 'Running' -or (Get-FileHash "$job\previous.exe").Hash -ne $versions['v1.8.7']) { throw 'Final task or rollback copy changed' }
        Write-Output "PASS: $scenario (SYSTEM task, running release, verified previous executable)"
    }
    Write-Output "Rehearsed guard SHA-256: $((Get-FileHash $build).Hash)"
} catch {
    if ($job -and (Test-Path "$job\diagnostic.txt")) { Get-Content "$job\diagnostic.txt" | Write-Output }
    if ($job) {
        Write-Output "Fixture markers: $((Get-ChildItem -LiteralPath $job -File).Name -join ', '); guard result: $((Get-ScheduledTaskInfo -TaskName $guardTask -ErrorAction SilentlyContinue).LastTaskResult)"
    }
    throw
} finally {
    foreach ($name in $guardTask,$agentTask) {
        if (Get-ScheduledTask -TaskName $name -ErrorAction SilentlyContinue) { Stop-ScheduledTask -TaskName $name; Unregister-ScheduledTask -TaskName $name -Confirm:$false }
    }
    Wait-Until { (AgentPid) -eq 0 } 'fixture shutdown'
    Remove-Item -LiteralPath $base,$assets -Recurse -Force
}

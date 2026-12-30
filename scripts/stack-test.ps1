$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$asx = Join-Path $root 'bin/asx.exe'
$work = Join-Path ([IO.Path]::GetTempPath()) ('asx-stack-test-' + [Guid]::NewGuid().ToString('N'))
$watcher = $null
$previousHome = $env:ASX_AGENT_HOME
$previousData = $env:ASX_DATA_DIR

function Invoke-Asx {
    $output = & $asx @args
    if ($LASTEXITCODE -ne 0) { throw "asx failed: $args" }
    return $output
}

function Assert-Search($query, $expected) {
    if ((Invoke-Asx search $query | Out-String) -notmatch [regex]::Escape($expected)) {
        throw "stack-test: search failed for $query"
    }
}

try {
    $env:ASX_AGENT_HOME = Join-Path $work 'home'
    $env:ASX_DATA_DIR = Join-Path $work 'data'
    $day = Join-Path $env:ASX_AGENT_HOME '.codex/sessions/2026/01/01'
    $project = Join-Path $env:ASX_AGENT_HOME '.claude/projects/example'
    $pisessions = Join-Path $env:ASX_AGENT_HOME '.pi/agent/sessions/--Users-me-team-project--'
    $cwd = Join-Path $work 'project'
    New-Item -ItemType Directory -Path $day, (Join-Path $project 'session-main/subagents'), $pisessions, $cwd -Force | Out-Null
    $codex = Join-Path $root 'internal/provider/codex/testdata'
    $claude = Join-Path $root 'internal/provider/claudecode/testdata'
    $pi = Join-Path $root 'internal/provider/pi/testdata'
    $portableCwd = $cwd.Replace('\', '/')
    foreach ($name in 'recent', 'old', 'subagent', 'header', 'diverge') {
        $file = Join-Path $codex "$name.jsonl"
        $data = [IO.File]::ReadAllText($file).Replace('/workspace/demo', $portableCwd)
        [IO.File]::WriteAllText((Join-Path $day "rollout-$name.jsonl"), $data)
    }
    Copy-Item -LiteralPath (Join-Path $codex 'session_index.jsonl') -Destination (Join-Path $env:ASX_AGENT_HOME '.codex/session_index.jsonl')
    Copy-Item -LiteralPath (Join-Path $claude 'main.jsonl') -Destination (Join-Path $project 'session-main.jsonl')
    Copy-Item -LiteralPath (Join-Path $claude 'child.jsonl') -Destination (Join-Path $project 'session-main/subagents/agent-worker.jsonl')
    Copy-Item -LiteralPath (Join-Path $claude 'queued.jsonl') -Destination (Join-Path $project 'session-queued.jsonl')
    Copy-Item -LiteralPath (Join-Path $pi 'main.jsonl') -Destination (Join-Path $pisessions '2026-01-01T00-00-00-000Z_session-main.jsonl')
    Copy-Item -LiteralPath (Join-Path $pi 'fork.jsonl') -Destination (Join-Path $pisessions '2026-01-01T01-00-00-000Z_session-fork.jsonl')
    if ((Invoke-Asx --version | Out-String) -notmatch '^asx [0-9]') { throw 'stack-test: the build carries no version' }
    Invoke-Asx projects add '/' $cwd
    Invoke-Asx capture
    $status = Invoke-Asx status | Out-String
    Write-Output $status
    if ($status -notmatch 'with_errors=0' -or $status -match 'sessions=0 ') { throw 'stack-test: capture failed' }
    Assert-Search 'Explain' 'user_input'
    Assert-Search 'Final name' 'title'
    Assert-Search 'Claude final name' 'claudecode/session-main'
    Assert-Search 'Inspect the helper' 'claudecode/session-main/agent-worker'
    Assert-Search 'First queued prompt' 'claudecode/session-queued'
    Assert-Search 'Pi final name' 'pi/session-main'
    Assert-Search 'Follow up on the fork' 'pi/session-fork'
    Push-Location -LiteralPath $cwd
    try {
        if ((Invoke-Asx list --here | Out-String) -notmatch 'codex') { throw 'stack-test: Windows project filter failed' }
    } finally { Pop-Location }

    $watchOut = Join-Path $work 'watch.stdout'
    $watchErr = Join-Path $work 'watch.stderr'
    $watcher = Start-Process -FilePath $asx -ArgumentList 'capture', '--watch' -WindowStyle Hidden -PassThru -RedirectStandardOutput $watchOut -RedirectStandardError $watchErr
    $deadline = [DateTime]::UtcNow.AddSeconds(30)
    while ((Get-Content -LiteralPath $watchOut -Raw) -notmatch 'captured; watching') {
        if ($watcher.HasExited) { throw "stack-test: watcher exited: $(Get-Content -LiteralPath $watchErr -Raw)" }
        if ([DateTime]::UtcNow -ge $deadline) { throw 'stack-test: watcher did not become ready' }
        Start-Sleep -Milliseconds 50
    }
    $secondErr = Join-Path $work 'second.stderr'
    $second = Start-Process -FilePath $asx -ArgumentList 'capture' -WindowStyle Hidden -PassThru -Wait -RedirectStandardOutput (Join-Path $work 'second.stdout') -RedirectStandardError $secondErr
    $output = Get-Content -LiteralPath $secondErr -Raw
    if ($second.ExitCode -eq 0 -or $output -notmatch 'in use by another asx process') { throw "stack-test: second writer exit $($second.ExitCode): $output" }
    Stop-Process -Id $watcher.Id
    $watcher.WaitForExit()
    $watcher = $null
    Invoke-Asx capture
    Write-Output 'stack-test: ok'
} finally {
    if ($watcher -and !$watcher.HasExited) { Stop-Process -Id $watcher.Id; $watcher.WaitForExit() }
    $env:ASX_AGENT_HOME = $previousHome
    $env:ASX_DATA_DIR = $previousData
    if (Test-Path -LiteralPath $work) {
        $target = (Resolve-Path -LiteralPath $work).Path
        $parent = (Resolve-Path -LiteralPath ([IO.Path]::GetTempPath())).Path.TrimEnd('\')
        if ((Split-Path -Parent $target) -ne $parent -or (Split-Path -Leaf $target) -notlike 'asx-stack-test-*') { throw 'stack-test: unexpected temporary directory' }
        Remove-Item -LiteralPath $target -Recurse -Force
    }
}

# Runs ci/paritygate four times side by side on this machine's $AGHUB_CI_PART. The
# Rust build asks the Known Folder API for the home, so what runs at once needs a
# real profile each: every gate gets a new administrator, with the rights of the
# runner's own user. Disposable runners only. The arguments go to the gates.
$env:PARITYGATE_FLAGS = $args -join ' '
$ErrorActionPreference = 'Stop'
$users = 4
if ($env:AGHUB_CI_PART -notmatch '^(rest )?(\d+)/(\d+)$') { throw "AGHUB_CI_PART=$env:AGHUB_CI_PART is not like 1/3 or rest 1/2" }
$rest, $part, $of = $Matches[1], [int]$Matches[2], [int]$Matches[3]
Set-Location (Split-Path $PSScriptRoot)
$root = Join-Path $env:RUNNER_TEMP 'profiles'
New-Item -ItemType Directory $root | Out-Null

$env:GOCACHE, $env:GOMODCACHE, $env:GOPATH = go env GOCACHE GOMODCACHE GOPATH
$env:GOFLAGS = '-buildvcs=false' # the checkout belongs to another user
if (-not $rest) { $env:AGHUB_PARITY_BINARY = Join-Path $root 'parity.test.exe' }
# Beside the setup of the users, which wait for it. Four gates that compile the same
# packages at once would each do all of it, so the rest is compiled here too.
$build = Start-ThreadJob -ArgumentList (Get-Location).Path, $root {
    param($go, $root)
    # As text: what go says on stderr, a download too, would be an error of the job.
    go build -C $go -o "$root\paritygate.exe" ./ci/paritygate 2>&1 | ForEach-Object { "$_" }
    if ($LASTEXITCODE -eq 0) {
        if ($env:AGHUB_PARITY_BINARY) { go test -C $go -c -o $env:AGHUB_PARITY_BINARY ./internal/parity 2>&1 | ForEach-Object { "$_" } }
        else { go build -C $go ./... 2>&1 | ForEach-Object { "$_" } }
    }
    if ($LASTEXITCODE -ne 0) { throw 'the build failed' }
}

# A task and not Start-Process -Credential, whose processes lack the administrator's
# rights. It gets a new environment: hand it this one, but for the profile.
Get-ChildItem env: | Where-Object { $_.Name -notmatch '^(USER|HOME|APPDATA|LOCALAPPDATA|TEMP$|TMP$)' } |
    Select-Object Name, Value | Export-Clixml (Join-Path $root 'env.xml')
$wrapper = Join-Path $root 'run.ps1'
Set-Content -Encoding utf8BOM $wrapper @'
param([string]$Part)
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new()
Import-Clixml "$PSScriptRoot\env.xml" | ForEach-Object { Set-Item "env:$($_.Name)" $_.Value }
$own = [Environment]::GetFolderPath('UserProfile')
New-Item -ItemType Directory -Force "$own\AppData\Local\Temp" | Out-Null
# The short form, as the runner's own user has it.
$env:TEMP = $env:TMP = (New-Object -ComObject Scripting.FileSystemObject).GetFolder("$own\AppData\Local\Temp").ShortPath
$me = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
if (-not $me.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'not an administrator' }
git config --global core.autocrlf false
git config --global core.eol lf
git config --global core.longpaths true
git config --global safe.directory '*'
$env:AGHUB_CI_PART = $Part
"part $Part as $env:USERNAME in $own"
Set-Location "$env:GITHUB_WORKSPACE\go"
while (-not (Test-Path "$PSScriptRoot\built")) { Start-Sleep 1 }
$flags = @($env:PARITYGATE_FLAGS -split ' ' | Where-Object { $_ })
& "$PSScriptRoot\paritygate.exe" @flags
exit $LASTEXITCODE
'@

# The password guards nothing: the machine is thrown away after the job.
$password = 'Aa1!' + [guid]::NewGuid().ToString('N')
# The default priority of a task is below normal.
$settings = New-ScheduledTaskSettingsSet -Priority 4 -ExecutionTimeLimit 0
$pwsh = (Get-Process -Id $PID).Path
$runs = foreach ($n in 1..$users) {
    $name = "runnerparity$n"
    New-LocalUser -Name $name -Password (ConvertTo-SecureString $password -AsPlainText -Force) -PasswordNeverExpires | Out-Null
    Add-LocalGroupMember -SID 'S-1-5-32-544' -Member $name # Administrators
    # The first parts have the slowest tests: one of them to each machine.
    $mine = "$rest$($part + ($n - 1) * $of)/$($of * $users)"
    $log = Join-Path $root "$n.log"
    New-Item $log | Out-Null
    $action = New-ScheduledTaskAction -Execute "$env:SystemRoot\System32\cmd.exe" `
        -Argument "/d /s /c `"`"$pwsh`" -NoProfile -NonInteractive -ExecutionPolicy Bypass -File `"$wrapper`" `"$mine`" > `"$log`" 2>&1`""
    Register-ScheduledTask -TaskName $name -Action $action -Settings $settings -RunLevel Highest -User "$env:COMPUTERNAME\$name" -Password $password | Out-Null
    Start-ScheduledTask -TaskName $name
    [pscustomobject]@{ Part = $mine; Task = $name; Log = $log; Seen = 0 }
}

"users ready after $([int]([DateTime]::Now - (Get-Process -Id $PID).StartTime).TotalSeconds) s"
Receive-Job $build -Wait
New-Item (Join-Path $root 'built') | Out-Null
"built after $([int]([DateTime]::Now - (Get-Process -Id $PID).StartTime).TotalSeconds) s"

# Whole lines while they come, so that a hang says where it is.
[Console]::OutputEncoding = [Text.UTF8Encoding]::new()
do {
    Start-Sleep 5
    $ended = -not ($runs | Where-Object { (Get-ScheduledTask -TaskName $_.Task).State -in 'Running', 'Queued' })
    foreach ($run in $runs) {
        $stream = [IO.File]::Open($run.Log, 'Open', 'Read', 'ReadWrite')
        $stream.Position = $run.Seen
        $bytes = [byte[]]::new($stream.Length - $run.Seen)
        $count = $stream.Read($bytes, 0, $bytes.Length)
        $stream.Close()
        if (-not $ended) { $count = [Array]::LastIndexOf($bytes, [byte]10) + 1 }
        $run.Seen += $count
        [Console]::Out.Write([Text.Encoding]::UTF8.GetString($bytes, 0, $count))
    }
} until ($ended)
$failed = 0
foreach ($run in $runs) {
    $code = (Get-ScheduledTaskInfo -TaskName $run.Task).LastTaskResult
    "part $($run.Part): exit $code"
    if ($code -ne 0) { $failed = 1 }
}
exit $failed

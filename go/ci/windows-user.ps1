# Runs a PowerShell command in go/ as a new STANDARD user, who has no right to
# make symlinks and whose name and profile hold Chinese characters and a space.
# Several commands run at once, each as a user of its own: the tests write into
# the real profile. With -Users, that many share this machine's $AGHUB_CI_PART of one
# command. Disposable runners only.
param([Parameter(Mandatory)][string[]]$Command, [int]$Users = 1)
$ErrorActionPreference = 'Stop'
if ($Users -gt 1) {
    if ($Command.Count -ne 1) { throw '-Users takes one command' }
    if ($env:AGHUB_CI_PART -notmatch '^(rest )?(\d+)/(\d+)$') { throw "AGHUB_CI_PART=$env:AGHUB_CI_PART is not like 1/3 or rest 1/2" }
    $rest, $part, $of, $one = $Matches[1], [int]$Matches[2], [int]$Matches[3], $Command[0]
    # As in windows-profiles.ps1: the slowest tests are in the first parts.
    $Command = 0..($Users - 1) | ForEach-Object { "`$env:AGHUB_CI_PART = '$rest$($part + $_ * $of)/$($of * $Users)'; $one" }
}
$root = 'C:\aghub-ci'
if (-not (Test-Path $root)) {
    New-Item -ItemType Directory $root | Out-Null
    # Before anything is in it, or icacls visits every file of every module.
    icacls $root /grant '*S-1-5-32-545:(OI)(CI)F' /Q | Out-Null # Users
    if ($LASTEXITCODE -ne 0) { throw 'icacls failed' }
    New-Item -ItemType Directory "$root\tmp", "$root\gocache", "$root\gomod" | Out-Null
    robocopy $env:GITHUB_WORKSPACE "$root\repo" /E /XD .git node_modules target /NFL /NDL /NJH /NJS /NP | Out-Null
    if ($LASTEXITCODE -ge 8) { throw "robocopy failed: $LASTEXITCODE" }
    Copy-Item (Split-Path $env:AGHUB_ORACLE) "$root\oracle" -Recurse
    $env:GOMODCACHE = "$root\gomod"
    go -C "$root\repo\go" mod download
    if ($LASTEXITCODE -ne 0) { throw 'go mod download failed' }
}
# Developer Mode would let everyone make symlinks.
reg add 'HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\AppModelUnlock' /v AllowDevelopmentWithoutDevLicense /t REG_DWORD /d 0 /f | Out-Null

function Quote([string]$text) { "'" + $text.Replace("'", "''") + "'" }
$vars = [ordered]@{
    PATH           = "$(go env GOROOT)\bin;$([Environment]::GetEnvironmentVariable('PATH', 'Machine'))"
    RUNNER_TEMP    = "$root\tmp"
    AGHUB_ORACLE   = "$root\oracle\$(Split-Path -Leaf $env:AGHUB_ORACLE)"
    GOCACHE        = "$root\gocache"
    GOMODCACHE     = "$root\gomod"
    GOTOOLCHAIN    = 'local'
    GOFLAGS        = '-buildvcs=false' # the checkout belongs to another user
    CGO_ENABLED    = '0'
    CI             = 'true'
    AGHUB_CI_SKIPS = (@($env:AGHUB_CI_SKIPS, 'windows-nosymlink') | Where-Object { $_ }) -join ','
}
foreach ($item in Get-ChildItem env:AGHUB_PARITY_*, env:AGHUB_CI_PART*) { $vars[$item.Name] = $item.Value }

# A process started with another user's credentials inherits the administrator's
# environment: point it at its own profile and drop what only the runner has.
$before = @(@'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new()
$own = [Environment]::GetFolderPath('UserProfile')
foreach ($item in Get-ChildItem env:) {
    if ($item.Name -match '^(GITHUB|RUNNER)_') { Remove-Item "env:$($item.Name)"; continue }
    if ($item.Value -notmatch 'runneradmin|RUNNER~1') { continue }
    $kept = ($item.Value -split ';' | Where-Object { $_ -notmatch 'runneradmin|RUNNER~1' }) -join ';'
    if ($kept) { Set-Item "env:$($item.Name)" $kept } else { Remove-Item "env:$($item.Name)" }
}
$env:USERPROFILE = $own
$env:HOMEDRIVE = Split-Path -Qualifier $own
$env:HOMEPATH = Split-Path -NoQualifier $own
$env:APPDATA = "$own\AppData\Roaming"
$env:LOCALAPPDATA = "$own\AppData\Local"
$env:TEMP = $env:TMP = "$own\AppData\Local\Temp"
New-Item -ItemType Directory -Force $env:APPDATA, $env:TEMP | Out-Null
$env:USERNAME = [Environment]::UserName
$me = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
if ($me.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'still an administrator' }
cmd /c mklink "$env:TEMP\probe" "$env:TEMP\nothing" 2>&1 | Out-Null
if ($LASTEXITCODE -eq 0) { throw 'this user can make symlinks' }
"running as $env:USERNAME in $own"
'@)
$before += $vars.GetEnumerator() | ForEach-Object { "`$env:$($_.Key) = $(Quote $_.Value)" }
$before += "Set-Location $(Quote "$root\repo\go")", '$global:LASTEXITCODE = 0'

$runs = foreach ($i in 1..$Command.Count) {
    $name = '測試 使用者' + ($i -gt 1 ? " $i" : '')
    $secret = Join-Path $env:RUNNER_TEMP "standard-user-$i.txt"
    if (-not (Test-Path $secret)) {
        # The password guards nothing: the machine is thrown away after the job.
        $password = 'Aa1!' + [guid]::NewGuid().ToString('N')
        New-LocalUser -Name $name -Password (ConvertTo-SecureString $password -AsPlainText -Force) -PasswordNeverExpires | Out-Null
        Add-LocalGroupMember -SID 'S-1-5-32-545' -Member $name # Users
        Set-Content $secret $password
    }
    $wrapper = "$root\run-$i.ps1"
    Set-Content -Path $wrapper -Value ($before + $Command[$i - 1] + 'exit $LASTEXITCODE') -Encoding utf8BOM

    $password = ConvertTo-SecureString (Get-Content $secret) -AsPlainText -Force
    $log = Join-Path $env:RUNNER_TEMP "standard-user-$i.log"
    $errorLog = Join-Path $env:RUNNER_TEMP "standard-user-$i.err"
    $process = Start-Process (Get-Process -Id $PID).Path -Credential ([pscredential]::new("$env:COMPUTERNAME\$name", $password)) `
        -LoadUserProfile -WorkingDirectory $root -PassThru -RedirectStandardOutput $log -RedirectStandardError $errorLog `
        -ArgumentList "-NoProfile -NonInteractive -ExecutionPolicy Bypass -File $wrapper"
    $null = $process.Handle # without it ExitCode stays empty
    @{ Process = $process; Log = $log; ErrorLog = $errorLog }
}

# Show the output while it runs, so that a hang says where it is; that of the
# second command after the first is done.
[Console]::OutputEncoding = [Text.UTF8Encoding]::new()
foreach ($run in $runs) {
    $seen = 0
    do {
        $done = $run.Process.WaitForExit(5000)
        if (Test-Path $run.Log) {
            $stream = [IO.File]::Open($run.Log, 'Open', 'Read', 'ReadWrite')
            $stream.Position = $seen
            $bytes = [byte[]]::new($stream.Length - $seen)
            $count = $stream.Read($bytes, 0, $bytes.Length)
            $stream.Close()
            $seen += $count
            [Console]::Out.Write([Text.Encoding]::UTF8.GetString($bytes, 0, $count))
        }
    } until ($done)
    Get-Content -Encoding utf8 $run.ErrorLog
}
if ($runs | Where-Object { $_.Process.ExitCode -ne 0 }) { exit 1 }
exit 0

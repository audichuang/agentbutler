# The app, installed by its setup, takes the next version through its own updater;
# then the uninstaller. An aghub 2.x beside it is left alone. $Releases has
# $env:FIRST and $env:NEXT of ci/release. For a throwaway runner.
param([Parameter(Mandatory)][string]$Releases, [Parameter(Mandatory)][string]$Out)
if (-not $env:GITHUB_ACTIONS) { throw 'for a throwaway runner only' }
$Bin = $Releases
$first = $env:FIRST
$next = $env:NEXT
. "$PSScriptRoot/../env/lib.ps1"
$Releases = (Resolve-Path $Releases).Path
StartSuite 'upgrade'

$dir = Join-Path $env:LOCALAPPDATA 'AgentButler'
$app = Join-Path $dir 'AgentButler.exe'
$prefs = Join-Path $env:APPDATA 'com.audichuang.agentbutler\store.json'
$log = Join-Path $env:LOCALAPPDATA 'com.audichuang.agentbutler\logs\agentbutler.log'
$served = Join-Path $env:RUNNER_TEMP 'served'
$startMenu = Join-Path ([Environment]::GetFolderPath('Programs')) 'AgentButler.lnk'
$run = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'

function Serve([string]$version) { Copy-Item -Force "$Releases\$version\latest-windows.json" "$served\latest.json" }
# Not the one that the setup starts for a moment to change PATH.
# The command in bin has the same process name.
function Running { Get-Process AgentButler -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $app -and $_.CommandLine -notlike '*-cli-path*' } | Select-Object -First 1 }
function Version { if (Test-Path $app) { (Get-Item $app).VersionInfo.ProductVersion } }
# The app, once it runs as $version and shows its window.
function GoApp([string]$version) {
    $ok = Until { (Version) -eq $version -and (Running) } 90
    if (-not $ok) {
        Get-Process | Where-Object { $_.Modules.FileName -like "$dir\*" } | ForEach-Object { Say "     $($_.Name) $($_.Id) has a file of $dir open" }
        throw "version $version does not run from $app; there is $(Version), running: $((Get-Process AgentButler -ErrorAction SilentlyContinue).Path)"
    }
    $p = Running
    $hwnd = MainWindow $p.Id
    if ($hwnd -eq [IntPtr]::Zero) { throw "$version has no window" }
    Front $hwnd
    Settle $hwnd
    @{ p = $p; hwnd = $hwnd; run = $version }
}
function Shows($go, [string]$text) { [bool](UiaAll $go.hwnd | Where-Object { $_.Current.Name -like "*$text*" }) }
function Expect([scriptblock]$test, [string]$what, [int]$seconds = 30) { Check (Until $test $seconds) $what }
function Entries {
    'HKCU:\Software', 'HKLM:\Software', 'HKLM:\Software\WOW6432Node' | ForEach-Object {
        Get-ItemProperty "$_\Microsoft\Windows\CurrentVersion\Uninstall\*" -ErrorAction SilentlyContinue | Where-Object { $_.PSObject.Properties['DisplayName'] -and $_.DisplayName -like '*AgentButler*' }
    }
}
function Shortcuts {
    $shell = New-Object -ComObject WScript.Shell
    $places = 'Programs', 'CommonPrograms', 'Desktop', 'CommonDesktopDirectory' | ForEach-Object { [Environment]::GetFolderPath($_) }
    Get-ChildItem $places -Recurse -Filter '*AgentButler*.lnk' | ForEach-Object { "$($_.FullName) -> $($shell.CreateShortcut($_.FullName).TargetPath)" } | Sort-Object -Unique
}
function RunEntry { (Get-Item $run -ErrorAction SilentlyContinue)?.GetValue('AgentButler') }
function OneCopy([string]$version) {
    $entries = @(Entries)
    Check ($entries.Count -eq 1 -and $entries[0].DisplayName -eq 'AgentButler' -and $entries[0].Publisher -eq 'audichuang' -and $entries[0].DisplayVersion -eq $version) "one entry in the installed apps: $(($entries | ForEach-Object { "$($_.DisplayName) $($_.DisplayVersion) by $($_.Publisher) $($_.UninstallString)" }) -join '; ')"
    Check ($entries[0].InstallLocation -eq "`"$dir`"" -and $entries[0].UninstallString -eq "`"$dir\uninstall.exe`"") "for $dir"
    $links = @(Shortcuts)
    Check ($links.Count -eq 2 -and @($links | Where-Object { $_.EndsWith("-> $app") }).Count -eq 2) "one shortcut in the start menu and one on the desktop: $($links -join '; ')"
    Check ((Get-ItemPropertyValue 'HKCU:\Software\Classes\aghub\shell\open\command' '(default)') -eq "`"$app`" `"%1`"") 'aghub:// opens this copy'
}
function ItsFiles {
    $files = @(Get-ChildItem $dir -Recurse -File -Name | Sort-Object)
    Check (($files -join ' ') -eq 'AgentButler.exe bin\agentbutler.exe uninstall.exe') "its files: $($files -join ' ')"
    # As a terminal opened from now on finds it.
    $paths = @([Environment]::GetEnvironmentVariable('Path', 'User') -split ';' | Where-Object { $_ -eq "$dir\bin" })
    Check ($paths.Count -eq 1) 'its command is on PATH, once'
    $says = & "$dir\bin\agentbutler.exe" --version
    Check ($says -eq "agentbutler $(Version)") "and is of the same version: $says"
}
function DataKept {
    $s = Get-Content -Raw $prefs | ConvertFrom-Json
    Check ($s.theme -eq 'dark' -and $s.language -eq 'zh-Hant') "theme and language: $($s.theme) $($s.language)"
    Check ("$($s.starredSkills)" -match 'pdf') "favourites: $($s.starredSkills)"
    Check (($s.skillTags | ConvertTo-Json -Compress) -match 'work') "tags: $($s.skillTags | ConvertTo-Json -Compress)"
    Check ($s.projects[0].path -eq '/tmp/demo') "projects: $($s.projects | ConvertTo-Json -Compress)"
}
function Press($go, [string]$name, [string]$type = 'Button') { Click (Find $go.hwnd $name $type) }
function About($go) { Press $go (T 'settings'); Press $go (T 'application') 'TabItem'; Settle $go.hwnd }

$skill = Join-Path $env:USERPROFILE '.claude\skills\pdf'
New-Item -ItemType Directory -Force $skill, $served | Out-Null
Set-Content (Join-Path $skill 'SKILL.md') "---`nname: pdf`ndescription: Reads PDF files.`n---`n`n# pdf`n"
Copy-Item -Recurse -Force "$Releases\*" $served
New-Item -ItemType Directory -Force (Split-Path $prefs) | Out-Null
Set-Content $prefs '{"version":7,"theme":"dark","language":"zh-Hant","starredSkills":["pdf"],"skillTags":{"pdf":["work"]},"projects":[{"id":"11111111-1111-4111-8111-111111111111","name":"demo","path":"/tmp/demo"}],"onboardingProgress":{"hasSeenWelcome":true}}'
# What an installed aghub 2.x has.
$aghub = Join-Path $env:LOCALAPPDATA 'aghub'
$aghubEntry = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\aghub'
New-Item -ItemType Directory -Force $aghub | Out-Null
'aghub.exe', 'uninstall.exe' | ForEach-Object { Set-Content (Join-Path $aghub $_) 'aghub 2.x' }
New-Item -Force $aghubEntry | New-ItemProperty -Name DisplayName -Value 'aghub' | Out-Null
New-Item -Force 'HKCU:\Software\akrc\aghub' -Value $aghub | Out-Null
if (-not (Test-Path $run)) { New-Item -Force $run | Out-Null }
Set-ItemProperty $run 'aghub' "$aghub\aghub.exe"
$server = Start-Process node -ArgumentList "$PSScriptRoot/server.mjs", $served -PassThru -NoNewWindow -RedirectStandardOutput (Join-Path $Out 'server.log') -RedirectStandardError (Join-Path $Out 'server.err.log')

Scenario 'installed by its setup' {
    Start-Process "$Releases\$first\AgentButler_$($first)_x64-setup.exe" -ArgumentList '/P' -Wait
    Start-Process $app -ArgumentList '-autostart', 'on' -Wait
    Start-Process $startMenu
    $go = GoApp $first
    OneCopy $first
    ItsFiles
    Expect { Shows $go 'demo' } 'the project is in the window'
    Check (Shows $go (T 'settings')) 'the window is in Traditional Chinese'
    Check (Test-Path $log) 'the log is under its identifier'
    Check ("$(RunEntry)" -like "*$app*") "start at login is on: $(RunEntry)"
    About $go
    $box = Find $go.hwnd (T 'settingsAutostartToggleLabel') ''
    Check ($box.GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern).Current.ToggleState -eq 'On') 'and the setting says so'
    WindowShot 'about' $go.hwnd
    Start-Process 'aghub://import?type=skill&source=owner/repo&name=probe'
    Expect { Shows $go 'probe' } 'a deep link reaches it'
    WindowShot 'link' $go.hwnd
    Check (@(Get-Process AgentButler | Where-Object Path -EQ $app).Count -eq 1) 'in the same process'
}

Scenario 'it updates itself' {
    $p = Running
    $p.Kill(); $null = $p.WaitForExit(5000)
    Start-Process $startMenu
    $go = GoApp $first
    About $go
    node "$PSScriptRoot/spoil.mjs" "$Releases\$next\latest-windows.json" "$served\latest.json"
    Press $go (T 'checkForUpdates')
    Press $go (T 'downloadAndInstall')
    Expect { Shows $go (T 'updateError') } 'a changed signature is refused'
    WindowShot 'refused' $go.hwnd
    Check ((Version) -eq $first -and -not $go.p.HasExited) 'and changes nothing'
    Serve $next
    Press $go (T 'checkAgain')
    Expect { Shows $go $next } 'the next version is offered'
    WindowShot 'offered' $go.hwnd
    Press $go (T 'downloadAndInstall')
    $go = GoApp $next
    OneCopy $next
    ItsFiles
    DataKept
    Check ("$(RunEntry)" -like "*$app*") "start at login is still on: $(RunEntry)"
    Check (@(Get-Process 'agentbutler-*installer*' -ErrorAction SilentlyContinue).Count -eq 0) 'the installer does not run any more'
    About $go
    Expect { Shows $go $next } 'it runs as the new version'
    Press $go (T 'checkForUpdates')
    Expect { Shows $go (T 'noUpdatesAvailable') } 'and is up to date'
    Serve $first
    Press $go (T 'checkAgain')
    Start-Sleep -Seconds 3
    Check (Shows $go (T 'noUpdatesAvailable')) 'an older version is not offered'
    Say "     left in TEMP: $((Get-ChildItem $env:TEMP -Filter 'agentbutler-*' -Name) -join ' ')"
}

Scenario 'uninstalling it' {
    Start-Process (Join-Path $dir 'uninstall.exe') -ArgumentList '/P' -Wait
    Expect { -not (Test-Path $dir) } 'its folder is gone'
    Check (-not (Running)) 'it does not run any more'
    Check (@(Entries).Count -eq 0) 'no entry in the installed apps'
    Check (@(Shortcuts).Count -eq 0) 'no shortcut'
    Check ($null -eq (RunEntry)) 'no start at login'
    Check (([Environment]::GetEnvironmentVariable('Path', 'User') -split ';') -notcontains "$dir\bin") 'nothing on PATH'
    Check (-not (Test-Path 'HKCU:\Software\Classes\aghub')) 'no aghub://'
    Check (Test-Path $prefs) 'the settings stay, as the box to delete them was not ticked'
    Check (((Get-ChildItem $aghub -Name | Sort-Object) -join ' ') -eq 'aghub.exe uninstall.exe') 'the folder of aghub 2.x is as it was'
    Check ((Get-ItemPropertyValue $aghubEntry DisplayName) -eq 'aghub' -and (Get-ItemPropertyValue 'HKCU:\Software\akrc\aghub' '(default)') -eq $aghub -and (Get-ItemPropertyValue $run 'aghub') -eq "$aghub\aghub.exe") 'and so are its registry entries'
}

Copy-Item $log, $prefs $Out -ErrorAction SilentlyContinue
$server.Kill()
FinishSuite

# The updater on a company PC: a firewall stops what does not take the proxy, which is
# only in the Windows settings, by its address or by a script (PAC), and wants the
# logged-in user (NTLM, Negotiate). It downloads and verifies
# a published archive of the CLI. ../go/ci/blockproxy checks the sign-in with Windows itself.
if (-not $env:GITHUB_ACTIONS) { throw 'for a throwaway runner only' }
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path "$PSScriptRoot/../..").Path
$work = Join-Path $env:RUNNER_TEMP 'sign-in-proxy'
New-Item -ItemType Directory -Force $work | Out-Null
go -C "$root/../go" build -o "$work\blockproxy.exe" ./ci/blockproxy
if ($LASTEXITCODE) { throw 'blockproxy does not build' }
go -C $root test -c -o "$work\updater.test.exe" ./internal/updater
if ($LASTEXITCODE) { throw 'the test does not build' }

# Programs read the settings again only when told.
Add-Type -Namespace Lab -Name WinINet -MemberDefinition @'
[DllImport("wininet.dll")] public static extern bool InternetSetOption(IntPtr session, int option, IntPtr buffer, int length);
'@
$settings = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings'
function Set-SystemProxy([int]$enable, [string]$server, [string]$script) {
    Set-ItemProperty $settings ProxyServer $server
    Set-ItemProperty $settings ProxyEnable $enable
    if ($script) { Set-ItemProperty $settings AutoConfigURL $script }
    else { Remove-ItemProperty $settings AutoConfigURL -ErrorAction SilentlyContinue }
    foreach ($option in 39, 37) { [void][Lab.WinINet]::InternetSetOption([IntPtr]::Zero, $option, [IntPtr]::Zero, 0) }
}

$rule = 'agentbutler-updater-test'
Set-NetFirewallProfile -All -Enabled True # off on the runners
netsh advfirewall firewall add rule name=$rule dir=out action=block profile=any program="$work\updater.test.exe" | Out-Null
if ($LASTEXITCODE) { throw 'no firewall rule' }
$env:AGHUB_SIGN_IN_PROXY = '1'
foreach ($case in 'NTLM address', 'Negotiate address', 'Negotiate script', 'Negotiate script NO_PROXY') {
    $scheme, $by, $no = -split $case
    $env:NO_PROXY = if ($no) { 'intranet.example' } else { $null }
    Set-Content -Encoding utf8NoBOM "$work\policy.json" "{`"Auth`": `"$scheme`"}"
    $log = "$work\$case.log"
    $url = "$work\$case.url"
    $proxy = Start-Process "$work\blockproxy.exe" -PassThru -NoNewWindow -RedirectStandardOutput $url -ArgumentList '-policy', "`"$work\policy.json`"", '-log', "`"$log`""
    try {
        for ($i = 0; $i -lt 50 -and -not (Get-Content $url -ErrorAction SilentlyContinue); $i++) { Start-Sleep -Milliseconds 200 }
        $at = Get-Content $url -TotalCount 1
        if ($by -eq 'script') { Set-SystemProxy 0 '' "$at/proxy.pac" } else { Set-SystemProxy 1 ($at -replace '^http://', '') }
        Push-Location "$root/internal/updater"
        & "$work\updater.test.exe" '-test.v' '-test.run' '^TestThroughASignInProxy$'
        $code = $LASTEXITCODE
        Pop-Location
        Get-Content $log
        if ($code) { throw "$case`: the updater did not get through" }
        if (-not (Select-String -Quiet -SimpleMatch "\$env:USERNAME" $log)) { throw "$case`: nobody signed in" }
    } finally {
        Set-SystemProxy 0 ''
        Stop-Process $proxy
    }
}
$env:NO_PROXY = $null
netsh advfirewall firewall delete rule name=$rule | Out-Null

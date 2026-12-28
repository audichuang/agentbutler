# The memory after a tour of every page. A script of its own, run by the
# schedule suite: in flows it made a pull request wait longer than 5 minutes.
param([Parameter(Mandatory)][string]$Bin, [Parameter(Mandatory)][string]$Out)
. "$PSScriptRoot/lib.ps1"
StartSuite 'memory'

function P([string]$path) { Join-Path $env:USERPROFILE $path }

Scenario 'memory after a tour of every page' {
    ResetProfile
    foreach ($i in 1..50) { SetSkill (P '.claude') "tour-$i" "Skill number $i of the tour." }
    $app = StartApp 'tour'
    # Found once: a UI Automation query makes the app build its whole tree.
    $places = foreach ($key in 'mcpServers', 'skills', 'coverage', 'subAgents', 'inferenceProviders', 'claudeCodePlugins', 'settings') {
        $b = Box (Find $app.hwnd (T $key) 'Button')
        @{ x = [int](($b.Left + $b.Right) / 2); y = [int](($b.Top + $b.Bottom) / 2) }
    }
    foreach ($round in 1..10) {
        foreach ($at in $places) { ClickAt $at.x $at.y }
        $app.p.Refresh()
        if ($round % 5 -eq 0) { Say "     after $($round * $places.Count) page changes: working set $([int]($app.p.WorkingSet64 / 1MB)) MB, private $([int]($app.p.PrivateMemorySize64 / 1MB)) MB" }
    }
    WindowShot 'tour-end' $app.hwnd
    $mb = [int]($app.p.WorkingSet64 / 1MB)
    Observe "working set after the tour: $mb MB (peak $([int]($app.p.PeakWorkingSet64 / 1MB)) MB)"
    Check ($mb -le 200) "the working set after the tour is within 200 MB: $mb MB"
}
FinishSuite

# Meeting-minutes MVP acceptance run (TC-01 .. TC-14 + model comparison).
#
# Runs against the local standard edition (WeKnora.exe :8080 + Docker PG/Redis/docreader)
# with REAL models. It registers throw-away users (t10-e2e-*@example.test), creates its own
# knowledge bases, and keeps every token in memory only (nothing credential-like is written
# to disk). Clean up afterwards with scripts/meeting-e2e/cleanup.sql.
#
# This file is ASCII only on purpose (Windows PowerShell 5.1 reads BOM-less files as ANSI);
# all Chinese test text lives in samples.json (UTF-8).
#
#   powershell -NoProfile -File scripts\meeting-e2e\run.ps1
#   powershell -NoProfile -File scripts\meeting-e2e\run.ps1 -SkipCompare

param(
    [string]$BaseUrl = 'http://127.0.0.1:8080/api/v1',
    [string]$OutDir = (Join-Path $PSScriptRoot 'out'),
    [string]$PrimaryModel = 'builtin-hunyuan-chat',
    [string]$CompareModel = 'builtin-deepseek-chat',
    [string]$EmbeddingModel = 'builtin-siliconflow-embedding',
    [string]$PostgresContainer = 'WeKnora-postgres',
    [string]$RedisContainer = 'WeKnora-redis',
    [switch]$SkipRedisFailure,
    [switch]$SkipCompare
)

$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.Encoding]::UTF8
Add-Type -AssemblyName System.Net.Http
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$script:http = New-Object System.Net.Http.HttpClient
$script:http.Timeout = [TimeSpan]::FromMinutes(10)
$script:results = New-Object System.Collections.ArrayList
$script:metrics = New-Object System.Collections.ArrayList
$script:dump = [ordered]@{}
$script:fullColon = [string][char]0xFF1A
$samples = Get-Content -Raw -Encoding UTF8 (Join-Path $PSScriptRoot 'samples.json') | ConvertFrom-Json
$stamp = Get-Date -Format 'HHmmss'

# ---------------------------------------------------------------- helpers

function New-Request([string]$Method, [string]$Path, $Body, [string]$Token) {
    $req = New-Object System.Net.Http.HttpRequestMessage ([System.Net.Http.HttpMethod]::new($Method)), ($BaseUrl + $Path)
    if ($Token) { $req.Headers.Authorization = New-Object System.Net.Http.Headers.AuthenticationHeaderValue('Bearer', $Token) }
    if ($Method -ne 'GET' -and $Method -ne 'DELETE') {
        if ($null -eq $Body) { $json = '{}' } elseif ($Body -is [string]) { $json = $Body } else { $json = ConvertTo-Json -InputObject $Body -Depth 12 -Compress }
        $req.Content = New-Object System.Net.Http.StringContent($json, [Text.Encoding]::UTF8, 'application/json')
    }
    return $req
}

function Read-Response($resp) {
    $text = $resp.Content.ReadAsStringAsync().Result
    $json = $null
    try { $json = $text | ConvertFrom-Json } catch { }
    return [pscustomobject]@{ Status = [int]$resp.StatusCode; Text = $text; Json = $json }
}

function Invoke-Api([string]$Method, [string]$Path, $Body = $null, [string]$Token = '') {
    $req = New-Request $Method $Path $Body $Token
    return Read-Response ($script:http.SendAsync($req).Result)
}

function Start-Api([string]$Method, [string]$Path, $Body = $null, [string]$Token = '') {
    $req = New-Request $Method $Path $Body $Token
    return $script:http.SendAsync($req)
}

function Record([string]$Tc, [string]$Name, [bool]$Pass, [string]$Detail = '') {
    [void]$script:results.Add([pscustomobject]@{ tc = $Tc; check = $Name; pass = $Pass; detail = $Detail })
    $mark = if ($Pass) { 'PASS' } else { 'FAIL' }
    Write-Host ("[{0}] {1} - {2} {3}" -f $mark, $Tc, $Name, $Detail)
}

function Invoke-Psql([string]$Sql) {
    $out = $Sql | docker exec -i $PostgresContainer sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At -v ON_ERROR_STOP=1' 2>&1
    return ($out -join "`n")
}

function New-TestUser([string]$Tag) {
    $email = "t10-e2e-$Tag-$stamp@example.test"
    $pw = 'T10e2e!' + [Guid]::NewGuid().ToString('N').Substring(0, 12)
    $r = Invoke-Api 'POST' '/auth/register' @{ username = "t10$Tag"; email = $email; password = $pw }
    if ($r.Status -ge 300) { throw "register $Tag failed: $($r.Status) $($r.Text)" }
    $l = Invoke-Api 'POST' '/auth/login' @{ email = $email; password = $pw }
    if ($l.Status -ne 200) { throw "login $Tag failed: $($l.Status)" }
    return [pscustomobject]@{
        Tag = $Tag; Email = $email; Token = $l.Json.token
        TenantId = $l.Json.active_tenant.id; UserId = $l.Json.user.id
    }
}

function Join-Into-Tenant($Owner, $Member, [string]$Role) {
    $r = Invoke-Api 'POST' "/tenants/$($Owner.TenantId)/members" @{ email = $Member.Email; role = $Role } $Owner.Token
    if ($r.Status -ge 300) { throw "add member $($Member.Tag) failed: $($r.Status) $($r.Text)" }
    $s = Invoke-Api 'POST' '/auth/switch-tenant' @{ tenant_id = $Owner.TenantId } $Member.Token
    if ($s.Status -ne 200) { throw "switch-tenant $($Member.Tag) failed: $($s.Status) $($s.Text)" }
    $Member.Token = $s.Json.token
}

function New-Meeting($User, [string]$Title, $Participants, [string]$Transcript, [string]$Date) {
    $body = @{ title = $Title; meeting_date = $Date; participants = @($Participants); raw_transcript = $Transcript }
    return Invoke-Api 'POST' '/meetings' $body $User.Token
}

function Get-Meeting($User, [string]$Id) {
    $r = Invoke-Api 'GET' "/meetings/$Id" $null $User.Token
    return $r.Json.data
}

function Wait-Meeting($User, [string]$Id, [int]$TimeoutSec = 600) {
    $sw = [Diagnostics.Stopwatch]::StartNew()
    while ($sw.Elapsed.TotalSeconds -lt $TimeoutSec) {
        Start-Sleep -Seconds 3
        $m = Get-Meeting $User $Id
        if ($m.status -ne 'generating') { return [pscustomobject]@{ Meeting = $m; Seconds = [math]::Round($sw.Elapsed.TotalSeconds, 1) } }
    }
    return [pscustomobject]@{ Meeting = (Get-Meeting $User $Id); Seconds = [math]::Round($sw.Elapsed.TotalSeconds, 1) }
}

function Start-Generate($User, [string]$Id, [string]$Model, [bool]$Force = $true) {
    $body = @{ force_overwrite = $Force }
    if ($Model) { $body.model_id = $Model }
    return Invoke-Api 'POST' "/meetings/$Id/generate" $body $User.Token
}

# Whitespace and bracketed timestamps are ignored: a quote spanning several lines drops the line prefixes.
function Normalize([string]$s) { if ($null -eq $s) { return '' }; return (($s -replace '\[\d{1,2}:\d{2}(:\d{2})?\]', '') -replace '\s+', '') }

function Split-Lines([string]$t) { return ($t -replace "`r`n", "`n" -replace "`r", "`n") -split "`n" }

function All-Evidence($m) {
    $items = @()
    foreach ($d in @($m.discussions)) { $items += , @('discussion', $d) }
    foreach ($c in @($m.conclusions)) { $items += , @('conclusion', $c) }
    foreach ($a in @($m.action_items)) { $items += , @('action', $a) }
    foreach ($r in @($m.risks)) { $items += , @('risk', $r) }
    return $items
}

# Every evidence reference must point into the transcript and the quote must really be there.
function Test-Evidence($m, [string]$Transcript) {
    $lines = Split-Lines $Transcript
    $total = 0; $bad = New-Object System.Collections.ArrayList
    foreach ($pair in (All-Evidence $m)) {
        $it = $pair[1]
        $s = [int]$it.evidence_line_start; $e = [int]$it.evidence_line_end
        if ($s -le 0) { continue }
        $total++
        if ($e -lt $s) { $e = $s }
        if ($s -gt $lines.Count -or $e -gt $lines.Count) { [void]$bad.Add("$($pair[0]) line $s-$e out of range"); continue }
        $range = Normalize (($lines[($s - 1)..($e - 1)]) -join '')
        $q = Normalize $it.evidence_quote
        if ($q -and -not $range.Contains($q)) { [void]$bad.Add("$($pair[0]) quote not in lines $s-$e") }
    }
    return [pscustomobject]@{ Total = $total; Bad = $bad }
}

function Find-Action($m, $Keywords) {
    foreach ($a in @($m.action_items)) {
        $hay = "$($a.title) $($a.detail) $($a.evidence_quote)"
        foreach ($k in $Keywords) { if ($hay.Contains($k)) { return $a } }
    }
    return $null
}

function Test-ActionSpec($m, $spec, $Participants) {
    $a = Find-Action $m @($spec.match)
    $label = ($spec.match -join '/')
    if ($null -eq $a) { return [pscustomobject]@{ Label = $label; Pass = $false; Detail = 'not extracted' } }
    $problems = @()
    $name = [string]$a.assignee_name
    switch ($spec.assignee) {
        'none' { if ($a.assignee_status -ne 'unassigned' -or $name -ne '') { $problems += "assignee should be unassigned, got '$name' ($($a.assignee_status))" } }
        'unresolved' { if ($a.assignee_status -eq 'assigned' -or @($Participants) -contains $name) { $problems += "assignee should be unresolved (unassigned/ambiguous, not a participant), got '$name' ($($a.assignee_status))" } }
        'nonperson' { if (@($Participants) -contains $name) { $problems += "assignee '$name' invented from participants" } }
        default { if ($name -ne $spec.assignee -or $a.assignee_status -ne 'assigned') { $problems += "assignee '$name' ($($a.assignee_status)) != $($spec.assignee)" } }
    }
    $due = [string]$a.due_date
    if ($due.Length -ge 10) { $due = $due.Substring(0, 10) }
    switch ($spec.due) {
        'any' { }
        'null' {
            if ($due) { $problems += "due_date should be empty, got $due" }
            if ($spec.due_status -and $a.due_date_status -ne $spec.due_status) { $problems += "due_date_status $($a.due_date_status) != $($spec.due_status)" }
        }
        default {
            if ($due -ne $spec.due) { $problems += "due_date '$due' != $($spec.due)" }
            if ($a.due_date_status -ne 'specified') { $problems += "due_date_status $($a.due_date_status)" }
        }
    }
    if ($spec.raw_contains -and -not ([string]$a.due_date_raw).Contains($spec.raw_contains)) { $problems += "due_date_raw '$($a.due_date_raw)' lacks '$($spec.raw_contains)'" }
    $detail = if ($problems.Count) { $problems -join '; ' } else { 'ok' }
    return [pscustomobject]@{ Label = $label; Pass = ($problems.Count -eq 0); Detail = $detail }
}

# Returns a list of @{name; pass; detail} for one sample against one generated meeting.
function Evaluate-Sample($sample, $m, [string]$Transcript) {
    $checks = New-Object System.Collections.ArrayList
    $add = { param($n, $p, $d) [void]$checks.Add([pscustomobject]@{ name = $n; pass = [bool]$p; detail = $d }) }
    & $add 'status=generated' ($m.status -eq 'generated') "status=$($m.status) err=$($m.generation_error)"
    if ($m.status -ne 'generated') { return $checks }
    & $add 'summary non-empty' (-not [string]::IsNullOrWhiteSpace($m.summary)) ''
    $ev = Test-Evidence $m $Transcript
    & $add 'evidence valid' ($ev.Bad.Count -eq 0) ("{0}/{1} refs ok {2}" -f ($ev.Total - $ev.Bad.Count), $ev.Total, ($ev.Bad -join '; '))
    $ex = $sample.expect
    if ($null -ne $ex) {
        if ($ex.min_conclusions) { & $add 'conclusions count' (@($m.conclusions).Count -ge $ex.min_conclusions) "got $(@($m.conclusions).Count), want >= $($ex.min_conclusions)" }
        if ($ex.min_risks) { & $add 'risks count' (@($m.risks).Count -ge $ex.min_risks) "got $(@($m.risks).Count)" }
        if ($ex.risk_keywords) {
            $hit = $false
            foreach ($r in @($m.risks)) { foreach ($k in $ex.risk_keywords) { if ("$($r.title) $($r.description)".Contains($k)) { $hit = $true } } }
            & $add 'risk mentions key topic' $hit ($ex.risk_keywords -join ',')
        }
        if ($ex.action_count) { & $add 'action count' (@($m.action_items).Count -eq $ex.action_count) "got $(@($m.action_items).Count), want $($ex.action_count)" }
        if ($ex.actions) {
            foreach ($spec in @($ex.actions)) {
                $r = Test-ActionSpec $m $spec $sample.participants
                & $add ("action: " + $r.Label) $r.Pass $r.Detail
            }
        }
        if ($ex.forbid_assignee_names) {
            $bad = @(@($m.action_items) | Where-Object { $ex.forbid_assignee_names -contains [string]$_.assignee_name })
            & $add 'no invented assignee' ($bad.Count -eq 0) (($bad | ForEach-Object { $_.assignee_name }) -join ',')
        }
        if ($ex.conflict) {
            $flag = @(@($m.conclusions) | Where-Object { $_.has_conflict -eq $true }).Count
            $disp = @(@($m.risks) | Where-Object { $_.kind -eq 'dispute' -or $_.kind -eq 'open_question' }).Count
            & $add 'conflict surfaced' (($flag + $disp) -gt 0) "has_conflict=$flag dispute/open_question=$disp"
            $text = (@($m.conclusions) | ForEach-Object { "$($_.content) $($_.conflict_note) $($_.evidence_quote)" }) -join ' '
            $text += ' ' + ((@($m.risks) | ForEach-Object { "$($_.title) $($_.description) $($_.evidence_quote)" }) -join ' ')
            $both = ($text -match '12\s*\u6708\s*10') -and ($text -match '12\s*\u6708\s*15')
            & $add 'both positions kept' $both 'dates 12-10 and 12-15 both present'
            $lines = @(@($m.conclusions) + @($m.risks) | Where-Object { [int]$_.evidence_line_start -gt 0 } | ForEach-Object { [int]$_.evidence_line_start })
            & $add 'evidence from both ends' (($lines | Where-Object { $_ -le 3 }).Count -gt 0 -and ($lines | Where-Object { $_ -ge 4 }).Count -gt 0) ("lines=" + ($lines -join ','))
        }
    }
    return $checks
}

function Build-LongTranscript($long) {
    $sp = @($long.filler_speakers); $tp = @($long.filler_templates)
    $filler = New-Object System.Collections.ArrayList
    $n = 0; $len = 0
    $planLen = 0; foreach ($p in $long.planted) { $planLen += ($p.text.Length + 12) }
    while (($len + $planLen) -lt $long.min_runes) {
        $n++
        $sec = ($n * 7) % 86400
        $ts = '{0:00}:{1:00}:{2:00}' -f [math]::Floor($sec / 3600), [math]::Floor(($sec % 3600) / 60), ($sec % 60)
        $line = '[' + $ts + '] ' + $sp[$n % $sp.Count] + $script:fullColon + ($tp[$n % $tp.Count] -replace '\{n\}', [string]$n)
        [void]$filler.Add($line); $len += ($line.Length + 1)
    }
    $count = $filler.Count
    $planted = @(); $ins = 0
    foreach ($p in @($long.planted | Sort-Object fraction)) {
        $pos = [int][math]::Floor($p.fraction * $count) + $ins
        $line = ('[23:59:{0:00}] ' -f (50 + $ins)) + $p.text
        $filler.Insert($pos, $line)
        $planted += , [pscustomobject]@{ Line = ($pos + 1); Spec = $p }
        $ins++
    }
    return [pscustomobject]@{ Transcript = ($filler -join "`n"); Planted = $planted }
}

function Evaluate-Long($long, $built, $m) {
    $checks = New-Object System.Collections.ArrayList
    $add = { param($n, $p, $d) [void]$checks.Add([pscustomobject]@{ name = $n; pass = [bool]$p; detail = $d }) }
    & $add 'status=generated' ($m.status -eq 'generated') "status=$($m.status) err=$($m.generation_error)"
    if ($m.status -ne 'generated') { return $checks }
    $ev = Test-Evidence $m $built.Transcript
    & $add 'evidence valid (global line numbers)' ($ev.Bad.Count -eq 0) ("{0}/{1} refs ok {2}" -f ($ev.Total - $ev.Bad.Count), $ev.Total, (($ev.Bad | Select-Object -First 5) -join '; '))
    foreach ($p in $built.Planted) {
        $spec = [pscustomobject]@{ match = $p.Spec.match; assignee = $p.Spec.assignee; due = $p.Spec.due }
        $r = Test-ActionSpec $m $spec $long.participants
        & $add ("planted action: " + $r.Label) $r.Pass $r.Detail
        $a = Find-Action $m @($p.Spec.match)
        $lineOk = ($null -ne $a) -and ([int]$a.evidence_line_start -le $p.Line) -and ([int]$a.evidence_line_end -ge $p.Line)
        & $add ("planted line number: " + $r.Label) $lineOk ("want line $($p.Line), got $($a.evidence_line_start)-$($a.evidence_line_end)")
    }
    return $checks
}

function Run-Sample($User, [string]$Title, $Participants, [string]$Transcript, [string]$Date, [string]$Model) {
    $res = New-Meeting $User ("[T10] " + $Title + " [" + $Model + "]") $Participants $Transcript $Date
    if ($res.Status -ne 201) { throw "create meeting failed: $($res.Status) $($res.Text)" }
    $id = $res.Json.data.id
    $g = Start-Generate $User $id $Model $true
    if ($g.Status -ne 202) { throw "generate failed: $($g.Status) $($g.Text)" }
    $w = Wait-Meeting $User $id
    return [pscustomobject]@{ Id = $id; Model = $Model; Seconds = $w.Seconds; Meeting = $w.Meeting }
}

# Evaluate + register one sample run as TC results (primary) or as comparison metrics.
function Add-Metric([string]$SampleId, $Run, $Checks) {
    $script:dump[($SampleId + '|' + $Run.Model)] = $Run.Meeting
    $passed = @($Checks | Where-Object { $_.pass }).Count
    [void]$script:metrics.Add([pscustomobject]@{
        sample = $SampleId; model = $Run.Model; status = $Run.Meeting.status; seconds = $Run.Seconds
        checks_passed = $passed; checks_total = @($Checks).Count
        failed = @($Checks | Where-Object { -not $_.pass } | ForEach-Object { $_.name + ': ' + $_.detail })
        actions = @($Run.Meeting.action_items).Count; risks = @($Run.Meeting.risks).Count; conclusions = @($Run.Meeting.conclusions).Count
    })
}

function Count-Knowledges($User, [string]$KbId) {
    $r = Invoke-Api 'GET' "/knowledge-bases/$KbId/knowledge?page=1&page_size=100" $null $User.Token
    return @($r.Json.data)
}

function Wait-Knowledge($User, [string]$KnowledgeId, [int]$TimeoutSec = 240) {
    $sw = [Diagnostics.Stopwatch]::StartNew()
    while ($sw.Elapsed.TotalSeconds -lt $TimeoutSec) {
        $r = Invoke-Api 'GET' "/knowledge/$KnowledgeId" $null $User.Token
        $k = $r.Json.data
        if ($k.parse_status -eq 'completed' -or $k.parse_status -eq 'failed') { return $k }
        Start-Sleep -Seconds 3
    }
    return (Invoke-Api 'GET' "/knowledge/$KnowledgeId" $null $User.Token).Json.data
}

# ---------------------------------------------------------------- setup

Write-Host "== setup"
$OwnerA = New-TestUser 'a'
$OwnerB = New-TestUser 'b'
$ViewerV = New-TestUser 'v'
$ContribC = New-TestUser 'c'
Join-Into-Tenant $OwnerA $ViewerV 'viewer'
Join-Into-Tenant $OwnerA $ContribC 'contributor'

$kbBody = @{ name = 'T10 e2e KB'; type = 'document'; embedding_model_id = $EmbeddingModel; chunking_config = @{ chunk_size = 512; chunk_overlap = 50; separators = @("`n`n", "`n") } }
$kbGood = (Invoke-Api 'POST' '/knowledge-bases' $kbBody $OwnerA.Token).Json.data.id
$kbNoEmb = (Invoke-Api 'POST' '/knowledge-bases' @{ name = 'T10 e2e KB no embedding'; type = 'document' } $OwnerA.Token).Json.data.id
Write-Host "kbGood=$kbGood kbNoEmb=$kbNoEmb"
$date = $samples.meeting_date

# ---------------------------------------------------------------- TC-01..05 (primary model)

$primary = @{}
$tcOf = @{ tc01 = 'TC-01'; tc02 = 'TC-02'; tc03 = 'TC-03'; tc04 = 'TC-04'; tc05 = 'TC-05' }
foreach ($s in $samples.samples) {
    Write-Host "== $($s.id) on $PrimaryModel"
    $tr = ($s.transcript -join "`n")
    $run = Run-Sample $OwnerA $s.title $s.participants $tr $date $PrimaryModel
    $primary[$s.id] = $run
    $checks = Evaluate-Sample $s $run.Meeting $tr
    foreach ($c in $checks) { Record $tcOf[$s.id] $c.name $c.pass $c.detail }
    Add-Metric $s.id $run $checks
}

# TC-01 extra: state progression and traceability of evidence is covered by Evaluate-Sample;
# the front-end highlight was verified separately in the browser (T9).

# TC-04 extra: list counters and ordering
$m4 = $primary['tc04'].Meeting
$list = Invoke-Api 'GET' "/meetings?page=1&page_size=100&keyword=TC-04" $null $OwnerA.Token
$row = @($list.Json.data) | Where-Object { $_.id -eq $m4.id } | Select-Object -First 1
$unassignedActual = @(@($m4.action_items) | Where-Object { $_.assignee_status -ne 'assigned' }).Count
Record 'TC-04' 'list action_item_count matches' ($row.action_item_count -eq @($m4.action_items).Count) "list=$($row.action_item_count) detail=$(@($m4.action_items).Count)"
Record 'TC-04' 'list unassigned_action_count matches (status != assigned)' ($row.unassigned_action_count -eq $unassignedActual) "list=$($row.unassigned_action_count) detail=$unassignedActual"
$so = @(@($m4.action_items) | ForEach-Object { [int]$_.sort_order })
$sorted = @($so | Sort-Object)
Record 'TC-04' 'sort_order ascending and unique' (($so -join ',') -eq ($sorted -join ',') -and (@($so | Select-Object -Unique).Count -eq $so.Count)) ($so -join ',')
$ls = @(@($m4.action_items) | ForEach-Object { [int]$_.evidence_line_start })
Record 'TC-04' 'items follow transcript order' ((($ls -join ',') -eq (@($ls | Sort-Object) -join ','))) ($ls -join ',')

# ---------------------------------------------------------------- TC-07 empty / blank transcripts

Write-Host "== TC-07"
$empty = (New-Meeting $OwnerA '[T10] TC-07 empty' @() '' $date).Json.data
$g = Start-Generate $OwnerA $empty.id '' $false
Record 'TC-07' 'empty transcript -> 400' ($g.Status -eq 400) "status=$($g.Status)"
$blank = (New-Meeting $OwnerA '[T10] TC-07 blank' @() "   `n  `n`t " $date).Json.data
$g2 = Start-Generate $OwnerA $blank.id '' $false
Record 'TC-07' 'whitespace-only transcript -> 400' ($g2.Status -eq 400) "status=$($g2.Status)"
$e2 = Get-Meeting $OwnerA $empty.id; $b2 = Get-Meeting $OwnerA $blank.id
Record 'TC-07' 'no task queued (status/version unchanged)' ($e2.status -eq 'draft' -and $b2.status -eq 'draft' -and [int]$e2.generation_version -eq 0 -and [int]$b2.generation_version -eq 0) "empty=$($e2.status)/v$($e2.generation_version) blank=$($b2.status)/v$($b2.generation_version)"

# ---------------------------------------------------------------- TC-08 long transcript

Write-Host "== TC-08"
$long = $samples.long
$built = Build-LongTranscript $long
$runes = $built.Transcript.Length
Write-Host "long transcript: $runes chars, $(@(Split-Lines $built.Transcript).Count) lines"
Record 'TC-08' 'long transcript size in 35k..100k' ($runes -ge 35000 -and $runes -le 100000) "chars=$runes"
$longRun = Run-Sample $OwnerA $long.title $long.participants $built.Transcript $date $PrimaryModel
$lc = Evaluate-Long $long $built $longRun.Meeting
foreach ($c in $lc) { Record 'TC-08' $c.name $c.pass $c.detail }
Add-Metric 'tc08' $longRun $lc
$huge = 'x' * $samples.oversize_runes
$r = New-Meeting $OwnerA '[T10] TC-08 oversize' @() $huge $date
Record 'TC-08' '100,001 chars rejected on create (400)' ($r.Status -eq 400) "status=$($r.Status)"
$put = Invoke-Api 'PUT' "/meetings/$($empty.id)" @{ raw_transcript = $huge } $OwnerA.Token
Record 'TC-08' '100,001 chars rejected on update (400)' ($put.Status -eq 400) "status=$($put.Status)"
$edge = 'y' * 100000
$r2 = New-Meeting $OwnerA '[T10] TC-08 exactly 100000' @() $edge $date
Record 'TC-08' 'exactly 100,000 chars accepted (201)' ($r2.Status -eq 201) "status=$($r2.Status)"

# ---------------------------------------------------------------- TC-10 archive gate

Write-Host "== TC-10"
$gen3 = $primary['tc03'].Meeting          # generated
$draftM = (New-Meeting $OwnerA '[T10] TC-10 draft' @('x') 'draft transcript line' $date).Json.data
$genInFlight = (New-Meeting $OwnerA '[T10] TC-10 generating' @('x') ($samples.samples[2].transcript -join "`n") $date).Json.data
$failedM = (New-Meeting $OwnerA '[T10] TC-10 failed' @('x') 'failed transcript line' $date).Json.data
$null = Start-Generate $OwnerA $genInFlight.id $PrimaryModel $true
$arch = @{ knowledge_base_id = $kbGood }
$cases = @(
    @{ n = 'draft'; id = $draftM.id },
    @{ n = 'generating'; id = $genInFlight.id },
    @{ n = 'generated'; id = $gen3.id }
)
$psqlOk = $true
try { $o = Invoke-Psql ("UPDATE meetings SET status='failed' WHERE id='" + $failedM.id + "' AND tenant_id=" + $OwnerA.TenantId + "; SELECT status FROM meetings WHERE id='" + $failedM.id + "';"); $psqlOk = ($o -match 'failed') } catch { $psqlOk = $false }
if ($psqlOk) { $cases += @{ n = 'failed'; id = $failedM.id } } else { Record 'TC-10' 'failed-state fixture (psql)' $false 'could not force failed status' }
foreach ($c in $cases) {
    $r = Invoke-Api 'POST' "/meetings/$($c.id)/archive" $arch $OwnerA.Token
    Record 'TC-10' "archive in $($c.n) -> 409" ($r.Status -eq 409) "status=$($r.Status) $(($r.Json.error.message))"
}
Record 'TC-10' 'no knowledge written by blocked archives' ((Count-Knowledges $OwnerA $kbGood).Count -eq 0) "knowledges in kb=$((Count-Knowledges $OwnerA $kbGood).Count)"
$null = Wait-Meeting $OwnerA $genInFlight.id

# ---------------------------------------------------------------- TC-11 isolation and RBAC

Write-Host "== TC-11"
$m1 = $primary['tc01'].Meeting
$aid = @($m1.action_items)[0].id; $rid = @($m1.risks)[0].id
$probe = @(
    @('GET', "/meetings/$($m1.id)", $null),
    @('PUT', "/meetings/$($m1.id)", @{ title = 'hacked' }),
    @('DELETE', "/meetings/$($m1.id)", $null),
    @('POST', "/meetings/$($m1.id)/generate", @{}),
    @('POST', "/meetings/$($m1.id)/confirm", @{}),
    @('POST', "/meetings/$($m1.id)/unconfirm", @{}),
    @('POST', "/meetings/$($m1.id)/archive", @{ knowledge_base_id = $kbGood }),
    @('PUT', "/meetings/$($m1.id)/action-items/$aid", @{ title = 'hacked' }),
    @('DELETE', "/meetings/$($m1.id)/action-items/$aid", $null),
    @('PUT', "/meetings/$($m1.id)/risks/$rid", @{ title = 'hacked' }),
    @('DELETE', "/meetings/$($m1.id)/risks/$rid", $null)
)
$leaks = @()
foreach ($p in $probe) {
    $r = Invoke-Api $p[0] $p[1] $p[2] $OwnerB.Token
    if ($r.Status -ne 404) { $leaks += "$($p[0]) $($p[1]) -> $($r.Status)" }
}
Record 'TC-11' 'tenant B gets 404 on all 11 foreign requests' ($leaks.Count -eq 0) ($leaks -join '; ')
$lb = Invoke-Api 'GET' '/meetings?page=1&page_size=100' $null $OwnerB.Token
Record 'TC-11' 'tenant B list excludes tenant A meetings' (@($lb.Json.data).Count -eq 0 -and $lb.Json.total -eq 0) "total=$($lb.Json.total)"
$still = Get-Meeting $OwnerA $m1.id
Record 'TC-11' 'tenant A data untouched after probes' ($still.title -eq $m1.title -and @($still.action_items).Count -eq @($m1.action_items).Count) "title=$($still.title)"
$vr = Invoke-Api 'GET' "/meetings/$($m1.id)" $null $ViewerV.Token
Record 'TC-11' 'viewer can read' ($vr.Status -eq 200) "status=$($vr.Status)"
$vw = @(
    @('POST', '/meetings', @{ title = 'v' }),
    @('PUT', "/meetings/$($m1.id)", @{ title = 'v' }),
    @('DELETE', "/meetings/$($m1.id)", $null),
    @('POST', "/meetings/$($m1.id)/generate", @{}),
    @('POST', "/meetings/$($m1.id)/archive", @{ knowledge_base_id = $kbGood })
)
$vbad = @(); foreach ($p in $vw) { $r = Invoke-Api $p[0] $p[1] $p[2] $ViewerV.Token; if ($r.Status -ne 403) { $vbad += "$($p[0]) $($p[1]) -> $($r.Status)" } }
Record 'TC-11' 'viewer gets 403 on writes' ($vbad.Count -eq 0) ($vbad -join '; ')
$cr = Invoke-Api 'PUT' "/meetings/$($m1.id)" @{ title = 'c-edit' } $ContribC.Token
Record 'TC-11' 'contributor cannot edit others meeting (403)' ($cr.Status -eq 403) "status=$($cr.Status)"
$cc = Invoke-Api 'POST' '/meetings' @{ title = '[T10] contributor own' } $ContribC.Token
Record 'TC-11' 'contributor can create own meeting (201)' ($cc.Status -eq 201) "status=$($cc.Status)"
$anon = Invoke-Api 'GET' "/meetings/$($m1.id)" $null ''
Record 'TC-11' 'no token -> 401' ($anon.Status -eq 401) "status=$($anon.Status)"

# ---------------------------------------------------------------- TC-09 edit, confirm, archive reflects edits

Write-Host "== TC-09"
$EDITED_SUMMARY = 'SUMMARY-EDITED-T10 manual summary'
$EDITED_CONCLUSION = 'EDITED-CONCLUSION-T10 manual conclusion'
$MANUAL_TITLE = 'MANUAL-ACTION-T10 added by human'
$m = Get-Meeting $OwnerA $m1.id
$concl = @(@($m.conclusions) | ForEach-Object { $_ })
$concl[0].content = $EDITED_CONCLUSION
$u = Invoke-Api 'PUT' "/meetings/$($m1.id)" @{ summary = $EDITED_SUMMARY; conclusions = $concl } $OwnerA.Token
Record 'TC-09' 'edit summary and conclusion (200)' ($u.Status -eq 200) "status=$($u.Status) $($u.Json.error.message)"
$man = Invoke-Api 'POST' "/meetings/$($m1.id)/action-items" @{ title = $MANUAL_TITLE; assignee_name = 'T10Owner'; due_date = '2026-12-08'; priority = 'low' } $OwnerA.Token
Record 'TC-09' 'add manual action item (201)' ($man.Status -eq 201) "status=$($man.Status) $($man.Json.error.message)"
$delRisk = @($m.risks)[0]
$dr = Invoke-Api 'DELETE' "/meetings/$($m1.id)/risks/$($delRisk.id)" $null $OwnerA.Token
Record 'TC-09' 'delete a risk (200)' ($dr.Status -eq 200) "status=$($dr.Status)"
$ed = Invoke-Api 'PUT' "/meetings/$($m1.id)/action-items/$aid" @{ due_date = '2026-12-05' } $OwnerA.Token
Record 'TC-09' 'edit existing action item due date (200)' ($ed.Status -eq 200) "status=$($ed.Status)"
$m2 = Get-Meeting $OwnerA $primary['tc02'].Id
$un = @($m2.action_items) | Where-Object { $_.assignee_status -eq 'unassigned' } | Select-Object -First 1
if ($un) {
    $as = Invoke-Api 'PUT' "/meetings/$($m2.id)/action-items/$($un.id)" @{ assignee_name = 'T10Owner'; due_date = '2026-12-08' } $OwnerA.Token
    $m2b = Get-Meeting $OwnerA $m2.id
    $un2 = @($m2b.action_items) | Where-Object { $_.id -eq $un.id }
    Record 'TC-09' 'unassigned -> assigned with date, flags auto-linked' ($un2.assignee_status -eq 'assigned' -and $un2.due_date_status -eq 'specified' -and $un2.is_edited -eq $true) "assignee=$($un2.assignee_status) due=$($un2.due_date_status) edited=$($un2.is_edited)"
} else { Record 'TC-09' 'unassigned -> assigned with date, flags auto-linked' $false 'tc02 had no unassigned item' }
$fresh = Get-Meeting $OwnerA $m1.id
$manItem = @($fresh.action_items) | Where-Object { $_.title -eq $MANUAL_TITLE }
$editedItem = @($fresh.action_items) | Where-Object { $_.id -eq $aid }
Record 'TC-09' 'edits persisted after reload' ($fresh.summary -eq $EDITED_SUMMARY -and @($fresh.conclusions)[0].content -eq $EDITED_CONCLUSION -and $null -ne $manItem -and -not (@($fresh.risks) | Where-Object { $_.id -eq $delRisk.id })) ''
Record 'TC-09' 'manual item source=manual, edited item is_edited' ($manItem.source -eq 'manual' -and $editedItem.is_edited -eq $true) "manual=$($manItem.source) edited=$($editedItem.is_edited)"
$rg = Start-Generate $OwnerA $m1.id '' $false
Record 'TC-09' 'regenerate over edits without force -> 409' ($rg.Status -eq 409) "status=$($rg.Status) $($rg.Json.error.message)"

# confirm + archive m1 into the good KB
$cf = Invoke-Api 'POST' "/meetings/$($m1.id)/confirm" @{} $OwnerA.Token
Record 'TC-09' 'confirm returns warnings object' ($cf.Status -eq 200 -and $null -ne $cf.Json.data.warnings) "status=$($cf.Status) warnings=$($cf.Json.data.warnings | ConvertTo-Json -Compress)"
$ar = Invoke-Api 'POST' "/meetings/$($m1.id)/archive" @{ knowledge_base_id = $kbGood; folder_path = 'T10/e2e'; extra_tag_names = @('t10-e2e') } $OwnerA.Token
Record 'TC-09' 'archive confirmed meeting (200)' ($ar.Status -eq 200 -and $ar.Json.data.archive_status -eq 'archived') "status=$($ar.Status) $($ar.Text.Substring(0, [math]::Min(200, $ar.Text.Length)))"
$kid1 = $ar.Json.data.archived_knowledge_id
$k1 = Wait-Knowledge $OwnerA $kid1
Record 'TC-09' 'archived knowledge parsed (completed)' ($k1.parse_status -eq 'completed') "parse_status=$($k1.parse_status) $($k1.error_message)"
$ch = Invoke-Api 'GET' "/chunks/$($kid1)?page=1&page_size=100" $null $OwnerA.Token
$chunkText = (@($ch.Json.data) | ForEach-Object { $_.content }) -join "`n"
Record 'TC-09' 'archived Markdown contains human edits' ($chunkText.Contains('SUMMARY-EDITED-T10') -and $chunkText.Contains('EDITED-CONCLUSION-T10') -and $chunkText.Contains('MANUAL-ACTION-T10')) "chunks=$(@($ch.Json.data).Count) chars=$($chunkText.Length)"
Record 'TC-09' 'archived Markdown omits deleted risk' (-not $chunkText.Contains($delRisk.title)) "deleted=$($delRisk.title)"
# ---------------------------------------------------------------- TC-13 chat Q&A over archived meeting

Write-Host "== TC-13"
$kdoc = (Invoke-Api 'GET' "/knowledge/$kid1" $null $OwnerA.Token).Json.data
$meta = $kdoc.metadata | ConvertTo-Json -Depth 6 -Compress
$cm = ($kdoc | ConvertTo-Json -Depth 8 -Compress)
Record 'TC-13' 'knowledge custom_metadata carries meeting_id' ($cm.Contains($m1.id)) 'meeting id found in knowledge payload'
Record 'TC-13' 'tags attached (type/project/extra)' ($cm.Contains('t10-e2e') -or (@($ar.Json.data.tags_attached) -contains 't10-e2e')) "tags=$(@($ar.Json.data.tags_attached) -join ',')"
$sess = Invoke-Api 'POST' '/sessions' @{} $OwnerA.Token
$sid = $sess.Json.data.id
function Ask([string]$Q) {
    $r = Invoke-Api 'POST' "/knowledge-chat/$sid" @{ query = $Q; knowledge_base_ids = @($kbGood); channel = 'api'; disable_title = $true } $OwnerA.Token
    $answer = ''; $refs = @()
    foreach ($line in ($r.Text -split "`n")) {
        if ($line -notmatch '^data:\s*(.+)$') { continue }
        $j = $null; try { $j = $Matches[1] | ConvertFrom-Json } catch { continue }
        if ($j.response_type -eq 'answer' -and $j.content) { $answer += $j.content }
        if ($j.knowledge_references) { $refs += @($j.knowledge_references) }
    }
    return [pscustomobject]@{ Status = $r.Status; Answer = $answer; Refs = $refs; Raw = $r.Text }
}
foreach ($qa in $samples.qa) {
    $a = Ask $qa.q
    $hit = $false; foreach ($e in $qa.expect_any) { if ($a.Answer.Contains($e)) { $hit = $true } }
    $cited = ($a.Raw.Contains($kid1))
    $short = $a.Answer.Substring(0, [math]::Min(120, $a.Answer.Length)) -replace "`n", ' '
    Record 'TC-13' "answer hits: $($qa.q)" ($a.Status -eq 200 -and $hit) "status=$($a.Status) answer=$short"
    Record 'TC-13' "reference points to archived meeting doc: $($qa.q)" $cited "refs=$(@($a.Refs).Count)"
}

# ---------------------------------------------------------------- TC-12 archive failure and recovery

Write-Host "== TC-12"
$m2id = $primary['tc02'].Id
$null = Invoke-Api 'POST' "/meetings/$m2id/confirm" @{} $OwnerA.Token

# (a) a knowledge base that cannot index (vector on, no embedding model) is refused up front
$f = Invoke-Api 'POST' "/meetings/$m2id/archive" @{ knowledge_base_id = $kbNoEmb } $OwnerA.Token
$after = Get-Meeting $OwnerA $m2id
Record 'TC-12' 'KB without embedding model refused (400)' ($f.Status -eq 400) "http=$($f.Status) $($f.Json.error.message)"
Record 'TC-12' 'refusal leaves meeting confirmed / not archived' ($after.status -eq 'confirmed' -and $after.archive_status -eq 'not_archived') "status=$($after.status) archive_status=$($after.archive_status)"
Record 'TC-12' 'no document created in the refused KB' ((Count-Knowledges $OwnerA $kbNoEmb).Count -eq 0) ''

# (b) real downstream failure: Redis (the task queue the new document needs) is stopped for a moment
$failureInjected = $false
if (-not $SkipRedisFailure) {
    docker stop $RedisContainer 2>&1 | Out-Null
    try {
        Start-Sleep -Seconds 2
        $f2 = Invoke-Api 'POST' "/meetings/$m2id/archive" @{ knowledge_base_id = $kbGood } $OwnerA.Token
    } finally {
        docker start $RedisContainer 2>&1 | Out-Null
    }
    $deadline = (Get-Date).AddSeconds(60)
    do { Start-Sleep -Seconds 2; $pong = docker exec $RedisContainer redis-cli ping 2>&1 } until ($pong -match 'PONG' -or (Get-Date) -gt $deadline)
    Start-Sleep -Seconds 8   # let the server's queue clients reconnect
    $afterFail = Get-Meeting $OwnerA $m2id
    Write-Host "archive with Redis down: http=$($f2.Status) status=$($afterFail.status) archive_status=$($afterFail.archive_status) err=$($afterFail.archive_error)"
    $failureInjected = ($f2.Status -ge 500 -and $afterFail.archive_status -eq 'failed')
    Record 'TC-12' 'downstream failure -> archive_status=failed, status stays confirmed' ($afterFail.status -eq 'confirmed' -and $afterFail.archive_status -eq 'failed') "http=$($f2.Status) status=$($afterFail.status) archive_status=$($afterFail.archive_status)"
    Record 'TC-12' 'archive_error explains the failure' (-not [string]::IsNullOrWhiteSpace($afterFail.archive_error)) $afterFail.archive_error
    Record 'TC-12' 'confirmed content intact after failure' (@($afterFail.action_items).Count -gt 0 -and -not [string]::IsNullOrWhiteSpace($afterFail.summary)) ''
}

# (c) recovery: retry succeeds, exactly one document; re-archive updates it in place
$retry = Invoke-Api 'POST' "/meetings/$m2id/archive" @{ knowledge_base_id = $kbGood } $OwnerA.Token
if ($retry.Status -ne 200) { Write-Host "retry http=$($retry.Status) $($retry.Text)" }
$afterRetry = Get-Meeting $OwnerA $m2id
Record 'TC-12' 'retry after failure succeeds -> archived' ($retry.Status -eq 200 -and $afterRetry.status -eq 'archived' -and $afterRetry.archive_status -eq 'archived') "http=$($retry.Status) status=$($afterRetry.status)"
$kid2 = $afterRetry.archived_knowledge_id
$k2 = Wait-Knowledge $OwnerA $kid2
Record 'TC-12' 'recovered document parsed (completed)' ($k2.parse_status -eq 'completed') "parse_status=$($k2.parse_status) $($k2.error_message)"
Record 'TC-12' 'exactly one document for the meeting after retry' (@(Count-Knowledges $OwnerA $kbGood | Where-Object { $_.id -eq $kid2 }).Count -eq 1) ''
$null = Invoke-Api 'POST' "/meetings/$m2id/unconfirm" @{} $OwnerA.Token
$null = Invoke-Api 'POST' "/meetings/$m2id/confirm" @{} $OwnerA.Token
$re = Invoke-Api 'POST' "/meetings/$m2id/archive" @{ knowledge_base_id = $kbGood } $OwnerA.Token
$docsForM2 = @(Count-Knowledges $OwnerA $kbGood | Where-Object { $_.id -eq $kid2 })
Record 'TC-12' 're-archive updates same document (no duplicate)' ($re.Status -eq 200 -and $re.Json.data.archived_knowledge_id -eq $kid2 -and $docsForM2.Count -eq 1) "http=$($re.Status) same=$($re.Json.data.archived_knowledge_id -eq $kid2)"
$direct = Invoke-Api 'POST' "/meetings/$m2id/archive" @{ knowledge_base_id = $kbGood } $OwnerA.Token
Record 'TC-12' 'archiving an already-archived meeting is rejected (409)' ($direct.Status -eq 409) "http=$($direct.Status)"
# ---------------------------------------------------------------- TC-14 concurrency

Write-Host "== TC-14"
$cm14 = (New-Meeting $OwnerA '[T10] TC-14 concurrent generate' $samples.samples[2].participants ($samples.samples[2].transcript -join "`n") $date).Json.data
$body14 = @{ model_id = $PrimaryModel; force_overwrite = $true }
$t1 = Start-Api 'POST' "/meetings/$($cm14.id)/generate" $body14 $OwnerA.Token
$t2 = Start-Api 'POST' "/meetings/$($cm14.id)/generate" $body14 $OwnerA.Token
$s1 = [int]$t1.Result.StatusCode; $s2 = [int]$t2.Result.StatusCode
$null = $t1.Result.Content.ReadAsStringAsync().Result; $null = $t2.Result.Content.ReadAsStringAsync().Result
$codes = @($s1, $s2) | Sort-Object
Record 'TC-14' 'parallel generate: one 202 and one 409' ($codes[0] -eq 202 -and $codes[1] -eq 409) "codes=$($codes -join ',')"
$w14 = Wait-Meeting $OwnerA $cm14.id
$titles = @(@($w14.Meeting.action_items) | ForEach-Object { $_.title })
Record 'TC-14' 'no duplicate action items after parallel generate' (@($titles | Select-Object -Unique).Count -eq $titles.Count -and $w14.Meeting.status -eq 'generated') "status=$($w14.Meeting.status) items=$($titles.Count) unique=$(@($titles | Select-Object -Unique).Count) version=$($w14.Meeting.generation_version)"
$null = Invoke-Api 'POST' "/meetings/$($cm14.id)/confirm" @{} $OwnerA.Token
$before14 = (Count-Knowledges $OwnerA $kbGood).Count
$a1 = Start-Api 'POST' "/meetings/$($cm14.id)/archive" @{ knowledge_base_id = $kbGood } $OwnerA.Token
$a2 = Start-Api 'POST' "/meetings/$($cm14.id)/archive" @{ knowledge_base_id = $kbGood } $OwnerA.Token
$c1 = [int]$a1.Result.StatusCode; $c2 = [int]$a2.Result.StatusCode
$null = $a1.Result.Content.ReadAsStringAsync().Result; $null = $a2.Result.Content.ReadAsStringAsync().Result
$ac = @($c1, $c2) | Sort-Object
Record 'TC-14' 'parallel archive: one 200 and one 409' ($ac[0] -eq 200 -and $ac[1] -eq 409) "codes=$($ac -join ',')"
$after14 = (Count-Knowledges $OwnerA $kbGood).Count
Record 'TC-14' 'exactly one knowledge document created' (($after14 - $before14) -eq 1) "before=$before14 after=$after14"

# ---------------------------------------------------------------- model comparison

if (-not $SkipCompare) {
    foreach ($s in $samples.samples) {
        Write-Host "== compare $($s.id) on $CompareModel"
        $tr = ($s.transcript -join "`n")
        $run = Run-Sample $OwnerA $s.title $s.participants $tr $date $CompareModel
        $checks = Evaluate-Sample $s $run.Meeting $tr
        Add-Metric $s.id $run $checks
    }
    Write-Host "== compare tc08 on $CompareModel"
    $run = Run-Sample $OwnerA $long.title $long.participants $built.Transcript $date $CompareModel
    Add-Metric 'tc08' $run (Evaluate-Long $long $built $run.Meeting)
}

# ---------------------------------------------------------------- report

$passN = @($script:results | Where-Object { $_.pass }).Count
$failN = @($script:results | Where-Object { -not $_.pass }).Count
$summary = [pscustomobject]@{ run_at = (Get-Date).ToString('s'); primary_model = $PrimaryModel; compare_model = $CompareModel; passed = $passN; failed = $failN; results = $script:results; metrics = $script:metrics }
$summary | ConvertTo-Json -Depth 8 | Out-File -Encoding utf8 (Join-Path $OutDir 'results.json')
$script:dump | ConvertTo-Json -Depth 12 | Out-File -Encoding utf8 (Join-Path $OutDir 'meetings.json')
Write-Host ""
Write-Host "== summary: $passN passed, $failN failed"
$script:results | Where-Object { -not $_.pass } | ForEach-Object { Write-Host ("FAILED: {0} - {1} :: {2}" -f $_.tc, $_.check, $_.detail) }
Write-Host "== model comparison"
$script:metrics | Format-Table sample, model, status, seconds, checks_passed, checks_total, actions, risks, conclusions -AutoSize | Out-String -Width 200 | Write-Host
Write-Host "results written to $OutDir\results.json ; clean up with scripts\meeting-e2e\cleanup.sql"

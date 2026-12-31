#!/usr/bin/env pwsh
# actions.ps1 输入动作（type / drag）离线自测：内存存根模拟主窗口与控件树，不开 socket、不碰真实
# 应用、不发系统键鼠；树里的文字全是虚构占位。有失败项时以退出码 2 结束。
[CmdletBinding()]
param([string]$LibPath = (Join-Path $PSScriptRoot 'actions.ps1'))
$ErrorActionPreference = 'Stop'
. $LibPath

$MainTitle = 'QA Dev'
$script:Calls = [Collections.Generic.List[object]]::new()
$script:Scene = @{}
$script:TreeReads = 0
$script:ById = @{}
$script:Values = @{}      # 存根里的控件值：setValue 写这里，下一次读树才看得到
$script:WantId = ''
$script:WantText = ''
$script:DragFrom = ''
$script:DragTo = ''
$script:Win = [pscustomobject]@{ id = 1; title = $MainTitle; kind = 'content'; visible = $true; focused = $false
  bounds = [pscustomobject]@{ x = 0; y = 0; width = 880; height = 580 }
  contentBounds = [pscustomobject]@{ x = 0; y = 0; width = 880; height = 580 } }

function New-Node($NodeId, $Role, $Label, $X, $Y, $W, $H, $States, $Actions, $Key, $Value) {
  [pscustomobject]@{ id = $NodeId; role = $Role; key = $Key; label = $Label; value = $Value
    bounds = [pscustomobject]@{ x = $X; y = $Y; width = $W; height = $H }
    states = @($States); actions = @($Actions) } }

function New-Tree {
  $nodes = @(
    # 文本字段：空值、非空、密码、只读、非文本控件、离屏、禁用各一个。
    (New-Node '3001' 'textField' '搜索' 200 60 300 32 @('focusable') @('focus', 'setValue') 'search' ''),
    (New-Node '3002' 'textField' '名称' 200 110 300 32 @('focusable') @('focus', 'setValue') 'name' '旧值'),
    (New-Node '3003' 'textField' '密码' 200 160 300 32 @('focusable', 'password') @('focus', 'setValue') 'pwd' ''),
    (New-Node '3004' 'textField' '只读' 200 210 300 32 @('focusable', 'readOnly') @('focus', 'setValue') 'ro' '固定'),
    (New-Node '3005' 'slider' '音量' 200 260 300 24 @('focusable') @('increment', 'decrement') 'vol' $null),
    (New-Node '3006' 'textField' '离屏' 200 310 300 32 @('focusable', 'offscreen') @('focus', 'setValue') 'off' ''),
    (New-Node '3007' 'textField' '禁用' 200 360 300 32 @('focusable', 'disabled') @('focus', 'setValue') 'dis' ''),
    # 拖动手柄：前两个没有 press（可见手柄也要能拖），第三个有 press，最后一个越出内容区。
    (New-Node '4001' 'button' 'Reorder: A' 220 420 24 24 @('focusable') @() 'grip-a' $null),
    (New-Node '4002' 'button' 'Reorder: B' 220 460 24 24 @('focusable') @() 'grip-b' $null),
    (New-Node '4003' 'button' 'Reorder: C' 220 500 24 24 @('focusable') @('press') 'grip-c' $null),
    (New-Node '4004' 'button' 'Reorder: 越界' 860 560 40 40 @('focusable') @() 'grip-out' $null),
    # comboBox 也算可输入控件（Dev 搜索框就是 comboBox）。
    (New-Node '3009' 'comboBox' '来源' 520 60 300 32 @('focusable') @('focus', 'setValue') 'src' ''),
    # 与 4001 中心只差 4 DIP：不同控件但距离过近，必须按误点击拒绝。
    (New-Node '4006' 'button' 'Reorder: 近' 224 420 24 24 @('focusable') @() 'grip-near' $null)
  )
  if ($script:Scene.DupField) {
    $nodes += New-Node '3008' 'textField' '搜索' 520 110 300 32 @('focusable') @('focus', 'setValue') 'search-2' ''
  }
  if ($script:Scene.DupGrip) { $nodes += New-Node '4005' 'button' 'Reorder: A' 300 420 24 24 @('focusable') @() 'grip-a2' $null }
  # 第二次及以后的读树里目标变了：验证「发送前复读、两端没变才发」。
  if ($script:Scene.StaleField -and $script:TreeReads -ge 2) { $nodes = @($nodes | Where-Object { $_.id -ne '3001' }) }
  if ($script:Scene.StaleFrom -and $script:TreeReads -ge 2) { $nodes = @($nodes | Where-Object { $_.id -ne '4001' }) }
  if ($script:Scene.RelabelField -and $script:TreeReads -ge 2) {
    foreach ($n in $nodes) { if ("$($n.key)" -ceq 'search') { $n.label = '已改名' } }
  }
  if ($script:Scene.RelabelTo -and $script:TreeReads -ge 2) {
    foreach ($n in $nodes) { if ("$($n.key)" -ceq 'grip-b') { $n.label = '已改名' } }
  }
  # 第二次读树时某一端的坐标变了：验证「两端位置没变才发」。
  if ($script:Scene.MoveFrom -and $script:TreeReads -ge 2) {
    foreach ($n in $nodes) { if ("$($n.key)" -ceq 'grip-a') { $n.bounds.y += 12 } }
  }
  if ($script:Scene.MoveTo -and $script:TreeReads -ge 2) {
    foreach ($n in $nodes) { if ("$($n.key)" -ceq 'grip-b') { $n.bounds.y += 12 } }
  }
  foreach ($n in $nodes) { if ($script:Values.ContainsKey($n.id)) { $n.value = $script:Values[$n.id] } }
  $script:ById = @{}
  foreach ($n in $nodes) { $script:ById[$n.id] = $n }
  $focus = $null
  if ($script:Scene.FocusSelf) { $focus = '3001' }
  if ($script:Scene.FocusOther) { $focus = '3002' }
  [pscustomobject]@{ window = 1; focus = $focus; nodes = $nodes }
}

function Invoke-App([string]$Method, $Params) {
  # QA-STUB：只记录请求并回内存里的树；setValue 写进 $script:Values，模拟真实控件状态。
  $call = [pscustomobject]@{ method = $Method; params = $Params }
  $script:Calls.Add($call)
  switch ($Method) {
    'windows' { [pscustomobject]@{ windows = @($script:Win) } }
    'tree' { $script:TreeReads++; New-Tree }
    'idle' { [pscustomobject]@{} }
    'act' {
      if ("$($Params.action)" -eq 'setValue' -and -not $script:Scene.NoApply) {
        $script:Values["$($Params.id)"] = [string]$Params.text
      }
      [pscustomobject]@{}
    }
    'input' { [pscustomobject]@{} }
    default { throw "存根没有实现 $Method" }
  }
}
function Get-Windows {
  # QA-STUB：只回虚构窗口
  @($script:Win)
}
function Resolve-MainWindow([int]$Window) {
  # QA-STUB：不解析真实窗口
  $script:Win
}
# 安全闸：库若在调用时重新定义通道函数，存根就失效；发现被覆盖立刻停，绝不真连 socket。
function Assert-Stubs {
  foreach ($n in 'Invoke-App', 'Get-Windows', 'Resolve-MainWindow') {
    if ((Get-Command $n).ScriptBlock.ToString() -notmatch 'QA-STUB') { throw "$n 被库覆盖，存根失效，停止。" }
  }
}

$script:Fails = 0
function Check($Title, [bool]$Ok, $Detail = '') {
  if ($Ok) { Write-Host "  PASS $Title" } else { $script:Fails++; Write-Host "  FAIL $Title $Detail" }
}

function Run-Case($CaseName, $CaseArgs, $Scene = @{}, $ExpectOk = $true, $ExpectedCount = 0, $Extra = $null) {
  Assert-Stubs
  $script:Scene = $Scene; $script:TreeReads = 0; $script:Calls.Clear()
  # 场景键一律用 ContainsKey + 索引取：Hashtable 自带 .Values / .Keys / .Count，会盖掉同名场景键。
  $script:Values = @{}
  if ($Scene.ContainsKey('Values')) { $script:Values = $Scene['Values'] }
  $script:Win.focused = [bool]$Scene.Focused
  $errText = ''; $resultJson = ''
  try { $resultJson = Invoke-QAAction @CaseArgs } catch { $errText = $_.Exception.Message }
  $script:LastError = $errText
  Assert-Stubs
  $sent = @($script:Calls | Where-Object { $_.method -in 'act', 'input', 'menu', 'eval' })
  Check "$CaseName：成功/拒绝符合预期" (($errText -ne '') -ne $ExpectOk) $errText
  Check "$CaseName：动作次数 $ExpectedCount" ($sent.Count -eq $ExpectedCount) "实际 $($sent.Count)"
  if ($Extra) { & $Extra $sent $resultJson }
}

# ---- type：只发一次 act setValue，按 ID，不发 input（不按回车），发后重新读树核对，不回显内容 ----
$typeExtra = { param($SentCalls, $ResultJson)
  Check 'type 不发 input 事件（不按回车）' (@($SentCalls | Where-Object { $_.method -eq 'input' }).Count -eq 0)
  $acts = @($SentCalls | Where-Object { $_.method -eq 'act' })
  if ($acts.Count -ne 1) { return }
  $p = $acts[0].params
  Check '用 act setValue' ("$($p.action)" -eq 'setValue') "实际 $($p.action)"
  Check '按 ID 发送，未用 key' ($p.ContainsKey('id') -and -not $p.ContainsKey('key'))
  Check '目标 ID 正确' ([string]$p.id -ceq $script:WantId) "实际 $($p.id)"
  Check '写入文字正确' ([string]$p.text -ceq $script:WantText) "实际 $($p.text)"
  if ($script:WantText) { Check '结果不输出写入内容' ("$ResultJson" -notmatch [regex]::Escape($script:WantText)) "$ResultJson" }
  Check '发送前复读 + 发后回读（至少三次读树）' ($script:TreeReads -ge 3) "读树 $($script:TreeReads) 次"
}
# 发送了但按预期被拒的用例（如回读不符）不比对 ID 与文字：它验的是「只发一次、不重放」。
$typeBasicExtra = { param($SentCalls, $ResultJson)
  Check 'type 不发 input 事件（不按回车）' (@($SentCalls | Where-Object { $_.method -eq 'input' }).Count -eq 0)
  $acts = @($SentCalls | Where-Object { $_.method -eq 'act' })
  if ($acts.Count -eq 1) { Check '用 act setValue' ("$($acts[0].params.action)" -eq 'setValue') "实际 $($acts[0].params.action)" }
}
function Run-TypeCase($CaseName, $CaseArgs, $Scene, $ExpectOk, $ExpectedCount, $WantId = '', $WantText = '') {
  $script:WantId = $WantId; $script:WantText = $WantText
  $extra = if ($WantId) { $typeExtra } else { $typeBasicExtra }
  Run-Case $CaseName $CaseArgs $Scene $ExpectOk $ExpectedCount $extra
}

# ---- drag：单次 input，pointerMove→pointerDown→若干 pointerMove→pointerUp，中心到中心 ----
$dragExtra = { param($SentCalls, $ResultJson)
  $in = @($SentCalls | Where-Object { $_.method -eq 'input' })
  Check 'drag 只发一次 input（中途不会断）' ($in.Count -eq 1) "实际 $($in.Count)"
  Check 'drag 不走 act' (@($SentCalls | Where-Object { $_.method -eq 'act' }).Count -eq 0)
  if ($in.Count -ne 1 -or -not $script:DragFrom) { return }
  $ev = @($in[0].params.events)
  $types = @($ev | ForEach-Object { $_.type })
  $mid = if ($types.Count -ge 5) { @($types[2..($types.Count - 2)]) } else { @() }
  Check '事件顺序 pointerMove→pointerDown→若干 pointerMove→pointerUp' (
    $types.Count -ge 5 -and $types[0] -eq 'pointerMove' -and $types[1] -eq 'pointerDown' -and
    $types[-1] -eq 'pointerUp' -and @($mid | Where-Object { $_ -ne 'pointerMove' }).Count -eq 0) ($types -join ',')
  Check '中间至少两步插值' ($mid.Count -ge 2) "实际 $($mid.Count)"
  $s = $script:ById[$script:DragFrom].bounds; $d = $script:ById[$script:DragTo].bounds
  $sx = $s.x + $s.width / 2; $sy = $s.y + $s.height / 2
  $dx = $d.x + $d.width / 2; $dy = $d.y + $d.height / 2
  $near = { param($p, $x, $y) [Math]::Abs($p.x - $x) -lt 0.5 -and [Math]::Abs($p.y - $y) -lt 0.5 }
  Check '起点是控件中心' (& $near $ev[0] $sx $sy) "$($ev[0].x),$($ev[0].y)"
  Check 'pointerDown 在起点' (& $near $ev[1] $sx $sy) "$($ev[1].x),$($ev[1].y)"
  Check 'pointerUp 在终点中心' (& $near $ev[-1] $dx $dy) "$($ev[-1].x),$($ev[-1].y)"
  $out = @($ev | Where-Object { $_.x -lt 0 -or $_.y -lt 0 -or $_.x -gt 880 -or $_.y -gt 580 }).Count
  Check '所有坐标都在窗口内容区内' ($out -eq 0) "越界 $out 个"
  $dist = { param($p) [Math]::Sqrt([Math]::Pow($p.x - $dx, 2) + [Math]::Pow($p.y - $dy, 2)) }
  $ok = $true; $prev = & $dist $ev[1]
  foreach ($m in $ev[2..($ev.Count - 2)]) { $cur = & $dist $m; if ($cur -gt $prev + 0.5) { $ok = $false }; $prev = $cur }
  Check '逐步靠近终点' $ok
  Check '结果不回原文' ("$ResultJson" -notmatch 'Reorder') "$ResultJson"
}
function Run-DragCase($CaseName, $CaseArgs, $Scene, $ExpectOk, $ExpectedCount, $FromId = '', $ToId = '') {
  $script:DragFrom = $FromId; $script:DragTo = $ToId
  # 拒绝类用例本来就没有事件可查：只核对动作次数，不把「没发」报成顺序错。
  $extra = if ($ExpectOk) { $dragExtra } else { $null }
  Run-Case $CaseName $CaseArgs $Scene $ExpectOk $ExpectedCount $extra
}

$previewExtra = { param($SentCalls, $ResultJson)
  $text = "$ResultJson"
  Check 'Preview 不回原文' ($text -notmatch '搜索|Reorder|旧值') $text
  $parsed = $null; try { $parsed = $text | ConvertFrom-Json } catch { $parsed = $null }
  Check 'Preview 结果是 JSON' ($null -ne $parsed) $text
  if ($null -eq $parsed) { return }
  if ($script:WantId) {
    Check 'Preview 命中数量为 1' ($parsed.count -eq 1) $text
    Check 'Preview 回 ID / 角色 / 边界' ($text -match $script:WantId -and $parsed.candidates[0].role -and
      $parsed.candidates[0].bounds.width -is [ValueType]) $text
  }
}
function Run-PreviewCase($CaseName, $CaseArgs, $Scene, $WantId = '') {
  $script:WantId = $WantId
  Run-Case $CaseName $CaseArgs $Scene $true 0 $previewExtra
}

# ---- type 用例 ----
Run-TypeCase 'type 空字段写入' @{ Action = 'type'; Key = 'search'; Text = '占位词'; Window = 1 } @{} $true 1 '3001' '占位词'
Run-TypeCase 'type -Replace 覆盖非空' @{ Action = 'type'; Key = 'name'; Text = '新占位'; Replace = $true; Window = 1 } @{} $true 1 '3002' '新占位'
Run-TypeCase 'type -Clear 清空' @{ Action = 'type'; Key = 'name'; Clear = $true; Window = 1 } @{} $true 1 '3002' ''
Run-TypeCase 'type 非空字段默认拒绝' @{ Action = 'type'; Key = 'name'; Text = '新占位'; Window = 1 } @{} $false 0
Run-TypeCase 'type 密码字段拒绝' @{ Action = 'type'; Key = 'pwd'; Text = '占位词'; Window = 1 } @{} $false 0
Run-TypeCase 'type 只读字段拒绝' @{ Action = 'type'; Key = 'ro'; Text = '占位词'; Replace = $true; Window = 1 } @{} $false 0
Run-TypeCase 'type 非文本控件拒绝' @{ Action = 'type'; Key = 'vol'; Text = '占位词'; Window = 1 } @{} $false 0
Run-TypeCase 'type 离屏字段拒绝' @{ Action = 'type'; Key = 'off'; Text = '占位词'; Window = 1 } @{} $false 0
Run-TypeCase 'type 禁用字段拒绝' @{ Action = 'type'; Key = 'dis'; Text = '占位词'; Window = 1 } @{} $false 0
Run-TypeCase 'type 含换行拒绝' @{ Action = 'type'; Key = 'search'; Text = "上`n下"; Window = 1 } @{} $false 0
Run-TypeCase 'type 含回车拒绝' @{ Action = 'type'; Key = 'search'; Text = "上`r下"; Window = 1 } @{} $false 0
Run-TypeCase 'type 别的字段正在输入拒绝' @{ Action = 'type'; Key = 'search'; Text = '占位词'; Window = 1 } @{ FocusOther = $true } $false 0
Run-TypeCase 'type 焦点在本目标可用' @{ Action = 'type'; Key = 'search'; Text = '占位词'; Window = 1 } @{ FocusSelf = $true } $true 1 '3001' '占位词'
Run-TypeCase 'type 同名歧义拒绝' @{ Action = 'type'; Label = '搜索'; Text = '占位词'; Window = 1 } @{ DupField = $true } $false 0
Run-TypeCase 'type 发送前目标消失拒绝' @{ Action = 'type'; Key = 'search'; Text = '占位词'; Window = 1 } @{ StaleField = $true } $false 0
Run-TypeCase 'type 发送前目标改名拒绝' @{ Action = 'type'; Label = '搜索'; Text = '占位词'; Window = 1 } @{ RelabelField = $true } $false 0
Run-TypeCase 'type 回读不符拒绝（不重放）' @{ Action = 'type'; Key = 'search'; Text = '占位词'; Window = 1 } @{ NoApply = $true } $false 1
Run-TypeCase 'type 不给选择器拒绝' @{ Action = 'type'; Text = '占位词'; Window = 1 } @{} $false 0
Run-TypeCase 'type 前台拒绝' @{ Action = 'type'; Key = 'search'; Text = '占位词'; Window = 1 } @{ Focused = $true } $false 0
Run-PreviewCase 'type -Preview 零操作（可不带文字）' @{ Action = 'type'; Key = 'search'; Preview = $true; Window = 1 } @{} '3001'
Run-TypeCase 'type comboBox 中文写入' @{ Action = 'type'; Key = 'src'; Text = '中文占位词'; Window = 1 } @{} $true 1 '3009' '中文占位词'
Run-TypeCase 'type 中文覆盖非空' @{ Action = 'type'; Key = 'name'; Text = '另一段中文'; Replace = $true; Window = 1 } @{} $true 1 '3002' '另一段中文'
Run-TypeCase 'type comboBox 非空默认拒绝' @{ Action = 'type'; Key = 'src'; Text = '中文占位词'; Window = 1 } @{ Values = @{ '3009' = '已有内容' } } $false 0

# ---- drag 用例 ----
Run-DragCase 'drag 无 press 手柄' @{ Action = 'drag'; Label = 'Reorder: A'; ToLabel = 'Reorder: B'; Window = 1 } @{} $true 1 '4001' '4002'
Run-DragCase 'drag 有 press 手柄' @{ Action = 'drag'; Label = 'Reorder: C'; ToLabel = 'Reorder: A'; Window = 1 } @{} $true 1 '4003' '4001'
Run-DragCase 'drag -Key / -ToKey 组合' @{ Action = 'drag'; Key = 'grip-b'; ToKey = 'grip-c'; Window = 1 } @{} $true 1 '4002' '4003'
Run-DragCase 'drag 同点拒绝' @{ Action = 'drag'; Label = 'Reorder: A'; ToLabel = 'Reorder: A'; Window = 1 } @{} $false 0
Run-DragCase 'drag 终点越界拒绝' @{ Action = 'drag'; Label = 'Reorder: A'; ToLabel = 'Reorder: 越界'; Window = 1 } @{} $false 0
Run-DragCase 'drag 同名歧义拒绝' @{ Action = 'drag'; Label = 'Reorder: A'; ToLabel = 'Reorder: B'; Window = 1 } @{ DupGrip = $true } $false 0
Run-DragCase 'drag 发送前起点消失拒绝' @{ Action = 'drag'; Label = 'Reorder: A'; ToLabel = 'Reorder: B'; Window = 1 } @{ StaleFrom = $true } $false 0
Run-DragCase 'drag 发送前终点改名拒绝' @{ Action = 'drag'; Label = 'Reorder: A'; ToLabel = 'Reorder: B'; Window = 1 } @{ RelabelTo = $true } $false 0
Run-DragCase 'drag 不给终点拒绝' @{ Action = 'drag'; Label = 'Reorder: A'; Window = 1 } @{} $false 0
Run-DragCase 'drag 前台拒绝' @{ Action = 'drag'; Label = 'Reorder: A'; ToLabel = 'Reorder: B'; Window = 1 } @{ Focused = $true } $false 0
Run-DragCase 'drag 两端过近拒绝（会退化成误点击）' @{ Action = 'drag'; Key = 'grip-a'; ToKey = 'grip-near'; Window = 1 } @{} $false 0
Run-DragCase 'drag 发送前起点位置变化拒绝' @{ Action = 'drag'; Key = 'grip-a'; ToKey = 'grip-b'; Window = 1 } @{ MoveFrom = $true } $false 0
Run-DragCase 'drag 发送前终点位置变化拒绝' @{ Action = 'drag'; Key = 'grip-a'; ToKey = 'grip-b'; Window = 1 } @{ MoveTo = $true } $false 0
Run-PreviewCase 'drag -Preview 零操作' @{ Action = 'drag'; Label = 'Reorder: A'; ToLabel = 'Reorder: B'; Preview = $true; Window = 1 } @{}

Write-Host "失败 $script:Fails 项"
if ($script:Fails) { exit 2 }

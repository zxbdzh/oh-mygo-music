#!/usr/bin/env pwsh
# actions.ps1 动作库离线自测：内存存根模拟主窗口与控件树。不开 socket、不跑 qa.ps1、不碰真实
# 应用；树里的行全是虚构占位，不读真实账号。有失败项时以退出码 2 结束。
[CmdletBinding()]
param([string]$LibPath = (Join-Path $PSScriptRoot 'actions.ps1'))
$ErrorActionPreference = 'Stop'
. $LibPath
# 库复用 qa.ps1 的 $MainTitle 与三个入口，这里用存根补齐（函数体带 QA-STUB 标记）。
$MainTitle = 'QA Dev'
$script:Calls = [Collections.Generic.List[object]]::new()
$script:Scene = @{}; $script:Offset = 0; $script:Expanded = $false; $script:Page = 0; $script:ById = @{}
$script:TreeReads = 0; $script:MenuShown = $false
$script:Win = [pscustomobject]@{ id = 1; title = $MainTitle; kind = 'content'; visible = $true; focused = $false
  bounds = [pscustomobject]@{ x = 0; y = 0; width = 880; height = 580 }
  contentBounds = [pscustomobject]@{ x = 0; y = 0; width = 880; height = 580 } }
function New-Node($NodeId, $Role, $Label, $X, $Y, $W, $H, $States, $Actions, $Key = '') {
  if (-not $Key) { $Key = $Label }  # 导航 key 就是 label：只有按 ID press 才不会误伤同名非导航控件
  [pscustomobject]@{ id = $NodeId; role = $Role; key = $Key; label = $Label
    bounds = [pscustomobject]@{ x = $X; y = $Y; width = $W; height = $H }
    states = @($States); actions = @($Actions) } }
function New-Tree {
  $more = if ($script:Expanded) { @('focusable', 'expandable', 'expanded') } else { @('focusable', 'expandable') }
  $back = if ($script:Scene.Disabled) { @('focusable', 'disabled') } else { @('focusable') }
  $nodes = @(
    (New-Node '1001' 'disclosure' '更多页面' 0 80 200 36 $more @('press', 'expand', 'collapse')),
    (New-Node '1002' 'button' '最近播放' 0 120 200 36 @('focusable') @('press', 'focus')),
    (New-Node '1003' 'button' '返回' 0 10 60 30 $back @('press', 'focus')),
    (New-Node '1004' 'button' '前进' 70 10 60 30 @('focusable') @('press', 'focus')),
    (New-Node '900' 'list' '主列表' 200 145 680 345 @() @() "main-list-$($script:Page)"))
  # 真正同 Key 重复：侧栏两个导航的 key 都等于 label，必须拒绝。
  if ($script:Scene.SameKey) { $nodes += New-Node '1009' 'disclosure' '更多页面' 0 320 200 36 @('focusable') @('press') }
  # 同名不同 Key：侧栏里的歌单也叫「最近播放」，key 是歌单 ID，不许被当成导航点掉。
  if ($script:Scene.Decoy) { $nodes += New-Node '1009' 'button' '最近播放' 0 320 200 36 @('focusable') @('press') 'playlist-42' }
  if ($script:Scene.Dialog) { $nodes += New-Node '1008' 'dialog' '确认' 240 200 400 180 @() @() 'modal' }
  if ($script:Scene.Typing) { $nodes += New-Node '1005' 'textField' '搜索' 200 60 300 32 @('focusable') @('focus', 'setValue') }
  # 普通控件场景（Gen）：大整数 ID 用 2^53+1，double 装不下，用来验证 ID 不丢精度。
  if ($script:Scene.Gen) {
    $nodes += New-Node '9007199254740993' 'button' '播放全部' 220 150 160 36 @('focusable') @('press', 'focus') 'play-all'
    $nodes += New-Node '2002' 'menuItem' '播放全部' 220 200 160 36 @('focusable') @('press') 'play-all-menu'
    $nodes += New-Node '2003' 'button' '下载' 220 250 120 36 @('focusable') @('press') 'dl-1'
    $nodes += New-Node '2004' 'button' '下载' 360 250 120 36 @('focusable') @('press') 'dl-2'
    $nodes += New-Node '2005' 'button' '删除' 220 300 120 36 @('focusable', 'disabled') @('press') 'del'
    $nodes += New-Node '2006' 'text' '说明' 220 350 300 24 @() @() 'hint'
    $nodes += New-Node '2007' 'menuButton' '更多操作' 220 400 140 36 @('focusable') @('press') 'more-actions'
  }
  # Stale：第二次读树时目标已消失，用来验证动作前重新检查、失效目标不发动作。
  if ($script:Scene.Stale -and $script:TreeReads -ge 2) {
    $nodes = @($nodes | Where-Object { $_.id -ne '9007199254740993' })
  }
  # Relabel：第二次读树时目标 ID 还在但标签已变，用来验证动作前重新检查、目标变了不发动作。
  if ($script:Scene.Relabel -and $script:TreeReads -ge 2) {
    foreach ($n in $nodes) { if ("$($n.key)" -ceq 'play-all') { $n.label = '已改名' } }
  }
  if ($script:MenuShown) { $nodes += New-Node '2008' 'menu' '菜单' 240 420 200 120 @() @() 'popup-menu' }
  # 第一个完整行带 posInSet，且 y>=145、y+height<=contentBounds.height-90（580-90=490）。
  0..5 | ForEach-Object {
    $nodes += [pscustomobject]@{ id = "90$($_ + 1)"; parent = '900'; role = 'listItem'; label = "占位行 $($script:Offset + $_ + 1)"
      bounds = [pscustomobject]@{ x = 200; y = 150 + 56 * $_; width = 680; height = 56 }
      states = @('focusable'); actions = @('press'); posInSet = $script:Offset + $_ + 1; setSize = 40 } }
  $script:ById = @{}; foreach ($n in $nodes) { $script:ById[$n.id] = $n }
  [pscustomobject]@{ window = 1; focus = $(if ($script:Scene.Typing) { '1005' } else { $null }); nodes = $nodes } }
function Test-Hit($Call, $NodeId) {  # act 只认 ID；input 按坐标落在元素范围内
  $p = $Call.params; $node = $script:ById[$NodeId]
  if (-not $node) { return $false }  # 目标已不在树里：不算命中，让用例正常报 FAIL
  $b = $node.bounds
  if ($Call.method -eq 'act') { return ("$($p.id)" -eq $NodeId) }
  foreach ($e in @($p.events)) {
    if ($e.type -in 'click', 'pointerDown', 'pointerUp' -and $e.x -ge $b.x -and $e.x -le ($b.x + $b.width) -and
        $e.y -ge $b.y -and $e.y -le ($b.y + $b.height)) { return $true } }
  return $false }
function Invoke-App([string]$Method, $Params) {
  # QA-STUB：只记录请求并回内存里的树
  $call = [pscustomobject]@{ method = $Method; params = $Params }
  $script:Calls.Add($call)
  switch ($Method) {
    'windows' { [pscustomobject]@{ windows = @($script:Win) } }
    'tree' { $script:TreeReads++; New-Tree }
    'idle' { [pscustomobject]@{} }
    'act' {
      if (Test-Hit $call '1001') { $script:Expanded = $true }
      elseif ((Test-Hit $call '1002') -or (Test-Hit $call '1003') -or (Test-Hit $call '1004')) { $script:Page++ }  # 导航后正文换页
      elseif ($script:Scene.MenuOpen -and (Test-Hit $call '2007')) { $script:MenuShown = $true }  # 普通控件：树不变，或只多出菜单
      [pscustomobject]@{} }
    'input' {
      $sentDy = [int](@($Params.events | Where-Object { $_.type -eq 'wheel' })[0].dy)
      # Frozen：滚动后第一行 posInSet 不变，用来验证「无变化就拒绝、不重试」。
      if (-not $script:Scene.Frozen) { $script:Offset = [Math]::Max(0, $script:Offset + $(if ($sentDy -gt 0) { 2 } else { -2 })) }
      [pscustomobject]@{} }
    default { throw "存根没有实现 $Method" } } }
function Get-Windows {
  # QA-STUB：只回虚构窗口
  @($script:Win) }
function Resolve-MainWindow([int]$Window) {
  # QA-STUB：不解析真实窗口
  $script:Win }
# 安全闸：库若在调用时重新定义通道函数，存根就失效；发现被覆盖立刻停，绝不真连 socket。
function Assert-Stubs {
  # 标记必须写在函数体内部：ScriptBlock.ToString() 不含函数外的行尾注释。
  foreach ($n in 'Invoke-App', 'Get-Windows', 'Resolve-MainWindow') {
    if ((Get-Command $n).ScriptBlock.ToString() -notmatch 'QA-STUB') { throw "$n 被库覆盖，存根失效，停止。" } } }
$script:Fails = 0
function Check($Title, [bool]$Ok, $Detail = '') {
  if ($Ok) { Write-Host "  PASS $Title" } else { $script:Fails++; Write-Host "  FAIL $Title $Detail" } }
$moreExtra = { param($SentCalls, $ResultJson, $WantDy) Check '更多页面已展开' $script:Expanded }
$wheelExtra = { param($SentCalls, $ResultJson, $WantDy)
  $gotDy = [int](@($SentCalls[0].params.events | Where-Object { $_.type -eq 'wheel' })[0].dy)
  Check "滚轮 dy=$WantDy" ($gotDy -eq $WantDy) "实际 $gotDy" }
$inspectExtra = { param($SentCalls, $ResultJson, $WantDy) Check 'inspect 不输出行内容' ("$ResultJson" -notmatch '占位行') "$ResultJson" }
$decoyExtra = { param($SentCalls, $ResultJson, $WantDy)
  Check '同名不同 Key 的歌单未被点击' (@($SentCalls | Where-Object { Test-Hit $_ '1009' }).Count -eq 0)
  Check '导航后主区已换页' ($script:Page -ge 1) }
function Run-Case($CaseName, $CaseArgs, $Scene = @{}, $ExpectOk = $true, $ExpectedCount = 0, $TargetId = '', $WantDy = 0, $StartOffset = 0, $Extra = $null) {
  Assert-Stubs
  $script:Scene = $Scene; $script:Offset = $StartOffset; $script:Expanded = $false; $script:Page = 0
  $script:TreeReads = 0; $script:MenuShown = $false
  $script:Win.focused = [bool]$Scene.Focused; $script:Calls.Clear()
  $errText = ''; $resultJson = ''
  try { $resultJson = Invoke-QAAction @CaseArgs } catch { $errText = $_.Exception.Message }
  $script:LastError = $errText; $script:LastTarget = $TargetId
  Assert-Stubs
  $sent = @($script:Calls | Where-Object { $_.method -in 'act', 'input', 'menu', 'eval' })
  $hit = @($sent | Where-Object { -not $TargetId -or (Test-Hit $_ $TargetId) })
  Check "$CaseName：成功/拒绝符合预期" (($errText -ne '') -ne $ExpectOk) $errText
  Check "$CaseName：只发 $ExpectedCount 次且命中目标" ($sent.Count -eq $ExpectedCount -and $hit.Count -eq $ExpectedCount) "动作 $($sent.Count) 个，命中 $($hit.Count) 个"
  if ($TargetId) { Check "$CaseName：按 ID press，未用 key" (@($sent | Where-Object { $_.method -eq 'act' -and
      $_.params.ContainsKey('id') -and -not $_.params.ContainsKey('key') }).Count -eq $ExpectedCount) }
  if ($Extra) { & $Extra $sent $resultJson $WantDy } }
Run-Case 'inspect 只读' @{ Action = 'inspect'; Window = 1 } @{} $true 0 '' 0 0 $inspectExtra
Run-Case 'click 更多页面（唯一 disclosure，展开）' @{ Action = 'click'; Label = '更多页面'; Window = 1 } @{} $true 1 '1001' 0 0 $moreExtra
Run-Case 'click 最近播放' @{ Action = 'click'; Label = '最近播放'; Window = 1 } @{} $true 1 '1002'
Run-Case 'click 最近播放（侧栏有同名不同 Key 歌单）' @{ Action = 'click'; Label = '最近播放'; Window = 1 } @{ Decoy = $true } $true 1 '1002' 0 0 $decoyExtra
Run-Case 'back' @{ Action = 'back'; Window = 1 } @{} $true 1 '1003'
Run-Case 'forward' @{ Action = 'forward'; Window = 1 } @{} $true 1 '1004'
Run-Case 'page-down 300' @{ Action = 'page-down'; Pixels = 300; Window = 1 } @{} $true 1 '' 300 0 $wheelExtra
Run-Case 'page-up 300' @{ Action = 'page-up'; Pixels = 300; Window = 1 } @{} $true 1 '' -300 4 $wheelExtra
Run-Case '前台拒绝' @{ Action = 'click'; Label = '更多页面'; Window = 1 } @{ Focused = $true } $false
Run-Case '同 Key 重复拒绝' @{ Action = 'click'; Label = '更多页面'; Window = 1 } @{ SameKey = $true } $false
Run-Case '禁用拒绝' @{ Action = 'back'; Window = 1 } @{ Disabled = $true } $false
Run-Case '输入中拒绝' @{ Action = 'click'; Label = '更多页面'; Window = 1 } @{ Typing = $true } $false
Run-Case '弹窗拒绝' @{ Action = 'click'; Label = '更多页面'; Window = 1 } @{ Dialog = $true } $false
Run-Case '0 像素拒绝' @{ Action = 'page-down'; Pixels = 0; Window = 1 } @{} $false
Run-Case '负像素拒绝' @{ Action = 'page-down'; Pixels = -300; Window = 1 } @{} $false
Run-Case '无变化反馈拒绝（不重试）' @{ Action = 'page-down'; Pixels = 300; Window = 1 } @{ Frozen = $true } $false 1

# ---- 任意可点击控件：-Label / -Key / -Id / -Role 组合精确 AND，-Preview 只列候选 ----
# 这些用例针对尚未落盘的扩展接口；接口名或参数名不同会在此直接失败，不会静默通过。
$bigIdText = '9007199254740993'  # 2^53+1：double 装不下，用来验证 ID 不丢精度
$bigIdExtra = { param($SentCalls, $ResultJson, $WantDy)
  $actCall = @($SentCalls | Where-Object { $_.method -eq 'act' })[0]
  $sentId = if ($actCall) { "$($actCall.params.id)" } else { '<未发送>' }
  $sentType = if ($actCall -and $actCall.params.id) { $actCall.params.id.GetType().Name } else { '-' }
  Check '大整数 ID 按字符串原样发送' ($null -ne $actCall -and $actCall.params.id -is [string] -and
    $actCall.params.id -ceq $bigIdText) "实际 $sentId ($sentType)" }
$ambigExtra = { param($SentCalls, $ResultJson, $WantDy)
  Check '歧义报错给出可消歧的 id 与 role' ("$script:LastError" -match $bigIdText -and
    "$script:LastError" -match '2002' -and "$script:LastError" -match 'menuItem') "实际：$script:LastError" }
$previewExtra = { param($SentCalls, $ResultJson, $WantDy)
  $text = "$ResultJson"
  Check 'Preview 不泄露原文' ($text -notmatch '下载') $text
  $parsed = $null; try { $parsed = $text | ConvertFrom-Json } catch { $parsed = $null }
  Check 'Preview count 解析为 2' ($null -ne $parsed -and $parsed.count -eq 2) $text
  $firstWidth = if ($parsed) { $parsed.candidates[0].bounds.width } else { $null }
  Check 'Preview candidates[0].bounds.width 解析为数值 120' ($firstWidth -is [ValueType] -and [double]$firstWidth -eq 120) "实际 $firstWidth" }
$menuExtra = { param($SentCalls, $ResultJson, $WantDy) Check '打开菜单后不误报失败' $script:MenuShown }
Run-Case 'click -Key（普通控件，发送一次）' @{ Action = 'click'; Key = 'play-all'; Window = 1 } @{ Gen = $true } $true 1 $bigIdText 0 0 $bigIdExtra
Run-Case 'click -Id（大整数 ID 不丢精度）' @{ Action = 'click'; Id = $bigIdText; Window = 1 } @{ Gen = $true } $true 1 $bigIdText 0 0 $bigIdExtra
Run-Case 'click -Label 同名（button 与 menuItem）歧义拒绝' @{ Action = 'click'; Label = '播放全部'; Window = 1 } @{ Gen = $true } $false 0 '' 0 0 $ambigExtra
Run-Case 'click -Label -Role 组合定位' @{ Action = 'click'; Label = '播放全部'; Role = 'button'; Window = 1 } @{ Gen = $true } $true 1 $bigIdText 0 0 $bigIdExtra
Run-Case 'click -Label -Key 组合定位' @{ Action = 'click'; Label = '下载'; Key = 'dl-2'; Window = 1 } @{ Gen = $true } $true 1 '2004'
Run-Case 'click 普通控件后树不变也不报错' @{ Action = 'click'; Key = 'dl-1'; Window = 1 } @{ Gen = $true } $true 1 '2003'
Run-Case 'click 打开菜单不误报失败' @{ Action = 'click'; Key = 'more-actions'; Window = 1 } @{ Gen = $true; MenuOpen = $true } $true 1 '2007' 0 0 $menuExtra
Run-Case 'click 禁用控件拒绝' @{ Action = 'click'; Key = 'del'; Window = 1 } @{ Gen = $true } $false
Run-Case 'click 非 press 控件拒绝' @{ Action = 'click'; Key = 'hint'; Window = 1 } @{ Gen = $true } $false
Run-Case 'click 失效 ID 拒绝（动作前重新检查）' @{ Action = 'click'; Id = $bigIdText; Window = 1 } @{ Gen = $true; Stale = $true } $false
Run-Case 'click 目标 ID 还在但标签已变（动作前重新检查）拒绝' @{ Action = 'click'; Id = $bigIdText; Window = 1 } @{ Gen = $true; Relabel = $true } $false
Run-Case 'click 不给选择器拒绝' @{ Action = 'click'; Window = 1 } @{ Gen = $true } $false
Run-Case 'click -Preview 零输入' @{ Action = 'click'; Label = '下载'; Preview = $true; Window = 1 } @{ Gen = $true } $true 0 '' 0 0 $previewExtra
Run-Case 'back 不接受 -Id' @{ Action = 'back'; Id = '1003'; Window = 1 } @{} $false
Write-Host "失败 $script:Fails 项"
if ($script:Fails) { exit 2 }

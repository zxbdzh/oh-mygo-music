#!/usr/bin/env pwsh
# 输入与拖拽动作库：只提供函数，没有 param、不做顶层执行。
# 由 actions.ps1 dot-source 后经 Invoke-QAAction 调用；复用 qa.ps1 的 Invoke-App /
# Resolve-MainWindow / Get-Windows / $MainTitle 与 actions.ps1 的 Get-QaWindow /
# Test-QaSendable / New-QaCandidate。
# 只走 MyGo 应用内通道：type 用 act setValue，drag 用一次 input 指针事件；
# 不发系统键鼠、不抢前台、不按回车、不回显写入内容。

# 读窗口与树。Get-QaView 一见到输入焦点就停，而 type 允许焦点就在目标字段上，所以这里自己读。
function Get-QaInputView([int]$Window) {
  $win = Get-QaWindow $Window
  $t = Invoke-App 'tree' @{ window = $win.id }
  if ($t.window -ne $win.id -or -not $t.nodes) { throw '没有取得当前窗口的控件树。' }
  $nodes = @($t.nodes | Where-Object { $_.states -notcontains 'offscreen' })
  [pscustomobject]@{
    win   = $win
    size  = $win.contentBounds
    nodes = $nodes
    focus = [string]$t.focus
    modal = @($nodes | Where-Object { $_.role -in 'dialog', 'alertDialog', 'menu', 'popup' })
  }
}

function Assert-QaNoModal($View) {
  if ($View.modal.Count) { throw '有对话框或菜单，停止。' }
}

# 焦点在别的可输入字段上就停；焦点就在允许的节点上放行。
function Assert-QaFocusFree($View, [string[]]$AllowedIds = @()) {
  if (-not $View.focus) { return }
  if ($AllowedIds -contains $View.focus) { return }
  $busy = @($View.nodes | Where-Object {
      [string]$_.id -ceq $View.focus -and $_.role -in 'textField', 'comboBox'
    })
  if ($busy.Count) { throw '有正在输入的其它字段，停止。' }
}

# 敏感字段：state 标了密码，或 key / label 命中敏感词，一律不写。
function Test-QaSensitive($Node) {
  $name = '(?i)pass(word|wd)?|密码|口令|secret|token|api[\s_-]?key|密钥|令牌|\bpin\b|验证码|verification|\botp\b'
  (@($Node.states) -match '(?i)pass') -or ([string]$Node.key -match $name) -or ([string]$Node.label -match $name)
}

# 可输入字段：textField / comboBox + setValue，且可写、非敏感、在内容区内、可见。
function Select-QaTextTargets($View, [string]$Label, [string]$Key, [string]$Id, [string]$Role) {
  @($View.nodes | Where-Object {
      $_.role -in 'textField', 'comboBox' -and $_.actions -contains 'setValue' -and
      (Test-QaSendable $View $_) -and
      $_.states -notcontains 'disabled' -and $_.states -notcontains 'readOnly' -and
      -not (Test-QaSensitive $_) -and
      (-not $Label -or ([string]$_.label) -ceq $Label) -and
      (-not $Key -or ([string]$_.key) -ceq $Key) -and
      (-not $Id -or ([string]$_.id) -ceq $Id) -and
      (-not $Role -or ([string]$_.role) -ceq $Role)
    })
}

# 拖拽两端：可见、在内容区内、未禁用、宽高为正、id 可发送；不要求 press（可见手柄常没有）。
function Select-QaDragTargets($View, [string]$Label, [string]$Key, [string]$Id, [string]$Role) {
  @($View.nodes | Where-Object {
      (Test-QaSendable $View $_) -and $_.states -notcontains 'disabled' -and
      (-not $Label -or ([string]$_.label) -ceq $Label) -and
      (-not $Key -or ([string]$_.key) -ceq $Key) -and
      (-not $Id -or ([string]$_.id) -ceq $Id) -and
      (-not $Role -or ([string]$_.role) -ceq $Role)
    })
}

function Get-QaCenter($Node) {
  [pscustomobject]@{
    x = [Math]::Round([double]($Node.bounds.x + $Node.bounds.width / 2), 1)
    y = [Math]::Round([double]($Node.bounds.y + $Node.bounds.height / 2), 1)
  }
}

function Get-QaDistance($A, $B) {
  [Math]::Sqrt([Math]::Pow($A.x - $B.x, 2) + [Math]::Pow($A.y - $B.y, 2))
}

# 两端是否仍是同一节点：id / role / key / label 全等才算没变。
function Test-QaSameNode($A, $B) {
  [string]$A.id -ceq [string]$B.id -and [string]$A.role -ceq [string]$B.role -and
  [string]$A.key -ceq [string]$B.key -and [string]$A.label -ceq [string]$B.label
}

# 位置是否没动：坐标与尺寸逐项相等。
function Test-QaSameRect($A, $B) {
  $a = $A.bounds; $b = $B.bounds
  $a.x -eq $b.x -and $a.y -eq $b.y -and $a.width -eq $b.width -and $a.height -eq $b.height
}

# type / drag 的统一入口：$P 是 qa.ps1 经 Invoke-QAAction 转发来的参数表。
# 参数不合规在读树之前就拒绝；只报实际发出的动作，不回显文字与字段内容。
function Invoke-QAInput {
  [CmdletBinding()]
  param([Parameter(Mandatory)][hashtable]$P)

  $action  = [string]$P.Action
  $label   = [string]$P.Label
  $key     = [string]$P.Key
  $id      = [string]$P.Id
  $role    = [string]$P.Role
  $preview = [bool]$P.Preview
  $toLabel = [string]$P.ToLabel
  $toKey   = [string]$P.ToKey
  $toId    = [string]$P.ToId
  $toRole  = [string]$P.ToRole
  $text    = [string]$P.Text
  $replace = [bool]$P.Replace
  $clear   = [bool]$P.Clear
  $window  = [int]$P.Window

  if ($action -eq 'type') {
    if ($toLabel -or $toKey -or $toId -or $toRole) { throw 'type 不接受 -ToLabel / -ToKey / -ToId / -ToRole。' }
    if (-not ($label -or $key -or $id)) { throw 'type 必须至少给 -Label、-Key、-Id 之一。' }
    if ($clear -and $text) { throw '-Clear 与 -Text 不能同时给。' }
    if ($clear -and $replace) { throw '-Clear 不需要 -Replace。' }
    if (-not $preview -and -not $clear -and -not $text) { throw 'type 必须给 -Text 或 -Clear；只列候选用 -Preview。' }
    if ($text -match "[`r`n]") { throw '-Text 不能包含回车或换行。' }
  } elseif ($action -eq 'drag') {
    if ($text -or $replace -or $clear) { throw 'drag 不接受 -Text / -Replace / -Clear。' }
    if (-not ($label -or $key -or $id)) { throw 'drag 必须至少给 -Label、-Key、-Id 之一。' }
    if (-not ($toLabel -or $toKey -or $toId)) { throw 'drag 必须至少给 -ToLabel、-ToKey、-ToId 之一。' }
  } else {
    throw "未知动作：$action"
  }

  $v = Get-QaInputView $window
  Assert-QaNoModal $v
  $result = [ordered]@{ action = $action; window = $v.win.id }

  if ($action -eq 'type') {
    $cands = @(Select-QaTextTargets $v $label $key $id $role)
    if ($preview) {
      $result.count = $cands.Count
      $result.candidates = @($cands | ForEach-Object { New-QaCandidate $_ })
      return $result
    }
    if ($cands.Count -ne 1) {
      $ids = @($cands | ForEach-Object { "$($_.id)/$($_.role)" }) -join ', '
      throw "匹配到 $($cands.Count) 个可输入字段，不猜；可用 -Preview 核对，或用这些 id / role 消歧：$ids"
    }
    $target = $cands[0]
    Assert-QaFocusFree $v @([string]$target.id)
    if (-not $clear -and [string]$target.value -and -not $replace) {
      throw '字段已有内容：覆盖必须显式给 -Replace。'
    }

    # 发送前复读：窗口、唯一命中、节点四要素与内容都没变才发。
    $again = Get-QaInputView $window
    Assert-QaNoModal $again
    $recheck = @(Select-QaTextTargets $again $label $key $id $role)
    if ($again.win.id -ne $v.win.id -or $recheck.Count -ne 1 -or
        -not (Test-QaSameNode $recheck[0] $target) -or
        [string]$recheck[0].value -cne [string]$target.value) {
      throw '发送前窗口或目标已变化，不发送。'
    }
    Assert-QaFocusFree $again @([string]$recheck[0].id)

    $send = if ($clear) { '' } else { $text }
    # 只发 act setValue：不带 key 事件，不按回车，不碰系统输入。
    $null = Invoke-App 'act' @{ window = $v.win.id; id = [string]$recheck[0].id; action = 'setValue'; text = $send }

    # 发后重新读树：先核对仍是同一个字段，再比对值；都不输出内容；不符就报，不重试。
    $after = Get-QaInputView $window
    if ($after.win.id -ne $v.win.id) { throw '主窗口已变化，停止。' }
    $node = @($after.nodes | Where-Object { [string]$_.id -ceq [string]$recheck[0].id })[0]
    if (-not $node -or -not (Test-QaSameNode $node $recheck[0])) { throw '写入后读不到目标字段或字段身份已变，不重试。' }
    if ([string]$node.value -cne $send) { throw '写入后读回的值与预期不符，不重试。' }

    $result.id = [string]$recheck[0].id
    $result.role = $recheck[0].role
    $result.cleared = [bool]$clear
    $result.sent = $true
    $result.verified = $true
    return $result
  }

  # drag：起点与终点都要唯一、可见、在内容区内；焦点在别的输入字段上就停。
  Assert-QaFocusFree $v
  $from = @(Select-QaDragTargets $v $label $key $id $role)
  $to = @(Select-QaDragTargets $v $toLabel $toKey $toId $toRole)
  if ($preview) {
    $result.fromCount = $from.Count
    $result.from = @($from | ForEach-Object { New-QaCandidate $_ })
    $result.toCount = $to.Count
    $result.to = @($to | ForEach-Object { New-QaCandidate $_ })
    return $result
  }
  if ($from.Count -ne 1) { throw "起点匹配到 $($from.Count) 个控件，不猜；可用 -Preview 核对。" }
  if ($to.Count -ne 1) { throw "终点匹配到 $($to.Count) 个控件，不猜；可用 -Preview 核对。" }
  if ([string]$from[0].id -ceq [string]$to[0].id) { throw '起点与终点是同一个控件，停止。' }
  $a = Get-QaCenter $from[0]
  $b = Get-QaCenter $to[0]
  # 中心重合或距离过短都会退化成一次点击，按下去就是真实操作，必须拒。
  if ((Get-QaDistance $a $b) -lt 5) { throw '两端中心距离不足 5 DIP，会变成误点击，停止。' }

  # 发送前复读两端：窗口、尺寸、唯一命中、四要素与坐标都没变才发。
  $again = Get-QaInputView $window
  Assert-QaNoModal $again
  Assert-QaFocusFree $again
  $from2 = @(Select-QaDragTargets $again $label $key $id $role)
  $to2 = @(Select-QaDragTargets $again $toLabel $toKey $toId $toRole)
  if ($again.win.id -ne $v.win.id -or
      $again.size.width -ne $v.size.width -or $again.size.height -ne $v.size.height -or
      $from2.Count -ne 1 -or $to2.Count -ne 1 -or
      -not (Test-QaSameNode $from2[0] $from[0]) -or -not (Test-QaSameNode $to2[0] $to[0]) -or
      -not (Test-QaSameRect $from2[0] $from[0]) -or -not (Test-QaSameRect $to2[0] $to[0])) {
    throw '发送前窗口尺寸或两端已变化，不发送。'
  }

  # 一次 input 发完移动、按下、逐步移动、抬起：中途失败不会留下半截按下，也不重放
  # （重放可能把已经生效的拖拽再做一遍）。失败就报错，状态由人工核对。
  $steps = 8
  $events = @(
    @{ type = 'pointerMove'; x = $a.x; y = $a.y }
    @{ type = 'pointerDown'; x = $a.x; y = $a.y; button = 'left' }
  )
  for ($i = 1; $i -le $steps; $i++) {
    $t = $i / ($steps + 1)
    $events += @{
      type = 'pointerMove'
      x    = [Math]::Round($a.x + ($b.x - $a.x) * $t, 1)
      y    = [Math]::Round($a.y + ($b.y - $a.y) * $t, 1)
    }
  }
  $events += @{ type = 'pointerMove'; x = $b.x; y = $b.y }
  $events += @{ type = 'pointerUp'; x = $b.x; y = $b.y; button = 'left' }
  $null = Invoke-App 'input' @{ window = $v.win.id; events = $events }

  $result.from = [ordered]@{ id = [string]$from[0].id; role = $from[0].role }
  $result.to = [ordered]@{ id = [string]$to[0].id; role = $to[0].role }
  $result.steps = $steps
  $result.sent = $true
  return $result
}

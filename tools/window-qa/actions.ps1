#!/usr/bin/env pwsh
# 常驻验收动作库：只提供函数，没有 param、不做顶层执行、不 dot-source qa.ps1。
# 由 qa.ps1 的新动作分支 dot-source 后调用 Invoke-QAAction，
# 直接复用 qa.ps1 里的 Invoke-App / Resolve-MainWindow / Get-Windows / $MainTitle。
# 只走 MyGo 自动化通道，不发系统键鼠、不抢前台。

# 输入与拖拽（type / drag）的实现在 input.ps1，由本文件按需 dot-source 后转发参数。
# 主窗口必须唯一、未最小化（最小化时 bounds 会被移到 -30000 之外）、不在前台。
function Get-QaWindow([int]$Window) {
  $target = Resolve-MainWindow $Window
  if ($target.bounds.x -le -30000 -or $target.bounds.y -le -30000) { throw '主窗口已最小化，停止后台验收。' }
  # 用最后一次读取的窗口列表复核唯一性，并按这一次的 focused 判前台。
  $same = @(Get-Windows | Where-Object {
      $_.visible -and $_.kind -eq 'content' -and $_.title -ceq $MainTitle -and
      $_.bounds.x -gt -30000 -and $_.bounds.y -gt -30000
    })
  if ($same.Count -ne 1 -or $same[0].id -ne $target.id) {
    throw "符合条件的主窗口有 $($same.Count) 个：必须只有一个。"
  }
  if ($same[0].focused) { throw '播放器在前台，停止后台验收。' }
  $same[0]
}

# 每次都重新取窗口与树，不复用上一帧的节点 ID。
function Get-QaView([int]$Window) {
  $win = Get-QaWindow $Window
  $t = Invoke-App 'tree' @{ window = $win.id }
  if ($t.window -ne $win.id -or -not $t.nodes) { throw '没有取得当前窗口的控件树。' }
  $nodes = @($t.nodes | Where-Object { $_.states -notcontains 'offscreen' })
  if ($nodes | Where-Object { $_.role -in 'dialog', 'alertDialog', 'menu', 'popup' -or
      ($_.id -eq $t.focus -and $_.role -in 'textField', 'comboBox') }) {
    throw '有对话框、菜单或正在输入的字段，停止。'
  }
  $size = $win.contentBounds
  $lists = @($nodes | Where-Object { $_.role -eq 'list' -and $_.bounds.x -gt 160 -and $_.bounds.width -gt 300 })
  $list = if ($lists.Count -eq 1) { $lists[0] } else { $null }
  # 正文行：避开吸顶表头（y < 145）和底栏（最后 90），且必须带 posInSet，排除不可见行。
  $rows = @($nodes | Where-Object {
      $list -and $_.role -eq 'listItem' -and $_.parent -eq $list.id -and $_.posInSet -and
      $_.bounds.y -ge 145 -and ($_.bounds.y + $_.bounds.height) -le ($size.height - 90)
    } | Sort-Object { $_.bounds.y })
  [pscustomobject]@{ win = $win; size = $size; nodes = $nodes; list = $list; rows = $rows }
}

# 主区结构签名：容器 role/key 加可见标题，只回哈希，不输出原文。
function Get-QaSignature($View) {
  $parts = @($View.nodes | Where-Object {
      $_.bounds.x -gt 160 -and $_.role -in 'list', 'grid', 'table', 'scroll', 'heading', 'main', 'region'
    } | ForEach-Object { "$($_.role)/$($_.key)/$($_.label)" })
  $text = ($parts -join '|') + "|rows=$($View.rows.Count)"
  $sha = [System.Security.Cryptography.SHA256]::Create()
  try {
    $bytes = $sha.ComputeHash([System.Text.Encoding]::UTF8.GetBytes($text))
    return (-join ($bytes[0..3] | ForEach-Object { $_.ToString('x2') }))
  } finally {
    $sha.Dispose()
  }
}

# 执行一次后先 idle 等待，再重新取窗口与树核对。
function Get-QaSettled([int]$Window) {
  $null = Invoke-App 'idle' @{ window = $Window; timeout = 3500 }
  Get-QaView $Window
}

# KeyIsLabel：主侧栏导航的 key 与 label 相等（已实测），同名歌单的 key 是歌单 ID，靠这条排除。
function Find-QaButtons($View, [string[]]$Names, [string]$Role, [scriptblock]$Region, [bool]$KeyIsLabel = $false) {
  @($View.nodes | Where-Object {
      $_.role -eq $Role -and $_.label -cin $Names -and $_.actions -contains 'press' -and
      $_.states -notcontains 'disabled' -and $_.bounds.width -gt 0 -and $_.bounds.height -gt 0 -and
      (-not $KeyIsLabel -or ($_.key -and $_.key -ceq $_.label)) -and
      (& $Region $_)
    })
}

function Get-QaButton($View, [string[]]$Names, [string]$Role, [scriptblock]$Region, [bool]$KeyIsLabel = $false) {
  $found = @(Find-QaButtons $View $Names $Role $Region $KeyIsLabel)
  if ($found.Count -ne 1) {
    throw "没有唯一可点的「$($Names -join '/')」（role=$Role，命中 $($found.Count) 个）。"
  }
  $b = $found[0]
  if ($b.bounds.x -lt 0 -or $b.bounds.y -lt 0 -or
      ($b.bounds.x + $b.bounds.width) -gt $View.size.width -or
      ($b.bounds.y + $b.bounds.height) -gt $View.size.height) {
    throw '目标按钮越出窗口内容区，停止。'
  }
  $b
}

# 已经在目标页：按钮自己标了 current，或主区已有同名标题。此时不乱点。
function Test-QaCurrent($View, $Button, [string]$Name) {
  $cur = $Button.PSObject.Properties['current']
  if ($cur -and $cur.Value -and "$($cur.Value)" -ne 'false') { return $true }
  $title = @($View.nodes | Where-Object {
      $_.role -eq 'heading' -and $_.bounds.x -gt 160 -and $_.label -ceq $Name
    })
  return $title.Count -gt 0
}

# 可点候选：窗口内容区内、可见（非 offscreen）、未禁用、有 press、宽高为正。
function Get-QaPressable($View) {
  @($View.nodes | Where-Object {
      $_.actions -contains 'press' -and $_.states -notcontains 'disabled' -and
      $_.bounds.width -gt 0 -and $_.bounds.height -gt 0 -and
      $_.bounds.x -ge 0 -and $_.bounds.y -ge 0 -and
      ($_.bounds.x + $_.bounds.width) -le $View.size.width -and
      ($_.bounds.y + $_.bounds.height) -le $View.size.height
    })
}

# 普通控件选择器：给了哪几项就按 AND 精确匹配；ID 按字符串比对，不做数值转换。
# 没有 id、id 为 0 或不是十进制数字串的节点一律不算候选。
function Select-QaTargets($View, [string]$Label, [string]$Key, [string]$Id, [string]$Role) {
  @(Get-QaPressable $View | Where-Object {
      (Test-QaSendable $View $_) -and
      (-not $Label -or ([string]$_.label) -ceq $Label) -and
      (-not $Key -or ([string]$_.key) -ceq $Key) -and
      (-not $Id -or ([string]$_.id) -ceq $Id) -and
      (-not $Role -or ([string]$_.role) -ceq $Role)
    })
}

# 目标必须整个落在窗口内容区内，且 id 是可发送的十进制数字串（预览与发送口径一致）。
function Test-QaSendable($View, $Node) {
  $Node.id -and ([string]$Node.id) -match '^[0-9]+$' -and ([string]$Node.id) -ne '0' -and
  $Node.bounds.width -gt 0 -and $Node.bounds.height -gt 0 -and
  $Node.bounds.x -ge 0 -and $Node.bounds.y -ge 0 -and
  ($Node.bounds.x + $Node.bounds.width) -le $View.size.width -and
  ($Node.bounds.y + $Node.bounds.height) -le $View.size.height
}
# 候选只回 id / role / bounds，不回 label、key 等原文。
function New-QaCandidate($Node) {
  # bounds 逐字段重建为对象，避免被序列化成字符串或带上无关字段。
  [ordered]@{
    id     = [string]$Node.id
    role   = $Node.role
    bounds = [ordered]@{
      x      = $Node.bounds.x
      y      = $Node.bounds.y
      width  = $Node.bounds.width
      height = $Node.bounds.height
    }
  }
}

function Invoke-QAAction {
  [CmdletBinding()]
  param(
    [Parameter(Mandatory)][string]$Action,
    [string]$Label = '',
    [string]$Key = '',
    [string]$Id = '',
    [string]$Role = '',
    [switch]$Preview,
    [Nullable[int]]$Pixels = $null,
    [string]$Text = '',
    [string]$ToLabel = '',
    [string]$ToKey = '',
    [string]$ToId = '',
    [string]$ToRole = '',
    [switch]$Replace,
    [switch]$Clear,
    [int]$Window = 0
  )

  # 未知动作先拒绝，绝不让它落到滚动分支。
  $known = @('inspect', 'click', 'back', 'forward', 'page-down', 'page-up', 'type', 'drag')
  if ($known -notcontains $Action) { throw "未知动作：$Action（只支持 $($known -join ' / ')）" }

  # 输入与拖拽走独立库：参数原样转发，由库先校验参数再读树。
  if ($Action -in 'type', 'drag') {
    if ($null -ne $Pixels) { throw "$Action 不接受 -Pixels。" }
    $inputLib = Join-Path $PSScriptRoot 'input.ps1'
    if (-not (Test-Path $inputLib)) { throw "缺少 $inputLib" }
    . $inputLib
    $p = @{
      Action  = $Action
      Label   = $Label
      Key     = $Key
      Id      = $Id
      Role    = $Role
      Text    = $Text
      ToLabel = $ToLabel
      ToKey   = $ToKey
      ToId    = $ToId
      ToRole  = $ToRole
      Replace = [bool]$Replace
      Clear   = [bool]$Clear
      Window  = $Window
    }
    if ($Preview) { $p.Preview = $true }
    return (Invoke-QAInput $p | ConvertTo-Json -Compress -Depth 6)
  }
  # 侧栏导航快捷语义用的名字与 role；其它控件一律走普通选择器。
  $navNames = @('更多页面', 'More pages', '最近播放', 'Recently Played')
  $roles = @{
    '更多页面'        = 'disclosure'
    'More pages'      = 'disclosure'
    '最近播放'        = 'button'
    'Recently Played' = 'button'
  }
  $back = @('返回', 'Back')
  $forward = @('前进', 'Forward')
  $sidebar = { param($n) $n.bounds.x -lt 160 }
  $topBar = { param($n) $n.bounds.y -ge 0 -and $n.bounds.y -lt 55 }
  $scrolling = $Action -in 'page-down', 'page-up'

  # 参数组合先校验，不合规就在发请求前拒绝。
  if ($Action -eq 'click') {
    if (-not ($Label -or $Key -or $Id)) { throw 'click 必须至少给 -Label、-Key、-Id 之一。' }
  } elseif ($Label -or $Key -or $Id -or $Role -or $Preview) {
    throw "$Action 不接受 -Label / -Key / -Id / -Role / -Preview。"
  }
  if ($Text -or $ToLabel -or $ToKey -or $ToId -or $ToRole -or $Replace -or $Clear) {
    throw "$Action 不接受 -Text / -ToLabel / -ToKey / -ToId / -ToRole / -Replace / -Clear。"
  }
  if (-not $scrolling -and $null -ne $Pixels) { throw "$Action 不接受 -Pixels。" }
  if ($scrolling -and $null -ne $Pixels -and $Pixels -le 0) { throw '-Pixels 必须是正整数。' }

  $v = Get-QaView $Window
  $result = [ordered]@{ action = $Action; window = $v.win.id }

  switch ($Action) {
    'inspect' {
      # 只给计数和静态入口是否可用，不输出歌名、账号等私有内容。
      $result.nodes = $v.nodes.Count
      $result.listRows = $v.rows.Count
      $result.page = Get-QaSignature $v
      $result.back = @(Find-QaButtons $v $back 'button' $topBar).Count -eq 1
      $result.forward = @(Find-QaButtons $v $forward 'button' $topBar).Count -eq 1
      $result.nav = @($navNames | Where-Object {
          @(Find-QaButtons $v @($_) $roles[$_] $sidebar $true).Count -eq 1
        })
    }
    'click' {
      # 旧快捷语义：只给 -Label 且是已知侧栏导航时，按导航规则匹配（role 固定、侧栏区域、
      # key=label），同名歌单因此点不到；显式给了其它选择器就按普通控件。
      $shortcut = $null
      if ($Label -and -not $Key -and -not $Id -and -not $Role) {
        $shortcut = $navNames | Where-Object { $_ -ieq $Label } | Select-Object -First 1
      }
      if ($shortcut) {
        $role = $roles[$shortcut]
        if ($Preview) {
          # 预览同样只列窗口边界内、确实可发送的候选；实际点击逻辑不变。
          $cands = @(Find-QaButtons $v @($shortcut) $role $sidebar $true | Where-Object { Test-QaSendable $v $_ })
          $result.count = $cands.Count
          $result.candidates = @($cands | ForEach-Object { New-QaCandidate $_ })
          break
        }
        $b = Get-QaButton $v @($shortcut) $role $sidebar $true
        if ($role -eq 'disclosure') {
          $was = $b.states -contains 'expanded'
          $null = Invoke-App 'act' @{ window = $v.win.id; id = [string]$b.id; action = 'press' }
          $after = Get-QaSettled $Window
          if ($after.win.id -ne $v.win.id) { throw '主窗口已变化，停止。' }
          $now = (Get-QaButton $after @($shortcut) $role $sidebar $true).states -contains 'expanded'
          if ($now -eq $was) { throw '「更多页面」收展状态没有变化，停止。' }
          $result.label = $shortcut
          $result.expanded = $now
        } else {
          if (Test-QaCurrent $v $b $shortcut) {
            # 同页再点没有意义，也不该为了凑一次跳转而乱点。
            $result.label = $shortcut
            $result.skipped = $true
            break
          }
          $before = Get-QaSignature $v
          $null = Invoke-App 'act' @{ window = $v.win.id; id = [string]$b.id; action = 'press' }
          $after = Get-QaSettled $Window
          if ($after.win.id -ne $v.win.id) { throw '主窗口已变化，停止。' }
          if ((Get-QaSignature $after) -ceq $before) { throw '未证实跳转，请 inspect，不重试。' }
          $result.label = $shortcut
          $result.changed = $true
        }
        break
      }

      # 普通控件：选择器按 AND 精确匹配，只在唯一命中时发送一次 act press。
      $cands = @(Select-QaTargets $v $Label $Key $Id $Role)
      if ($Preview) {
        # 只列候选 id / role / bounds 与数量，不发动作、不回原文；零匹配就返回 count=0。
        $result.count = $cands.Count
        $result.candidates = @($cands | ForEach-Object { New-QaCandidate $_ })
        break
      }
      if ($cands.Count -ne 1) {
        $ids = @($cands | ForEach-Object { "$($_.id)/$($_.role)" }) -join ', '
        throw "匹配到 $($cands.Count) 个控件，不猜；可用 -Preview 核对，或用这些 id / role 消歧：$ids"
      }
      $target = $cands[0]
      # 发送前重新取窗口与树，用同样的全条件再查一遍：仍唯一，且 id / role / key / label
      # 与第一次完全相同才发；只按 ID 相同不够安全。
      $again = Get-QaView $Window
      $recheck = @(Select-QaTargets $again $Label $Key $Id $Role)
      if ($again.win.id -ne $v.win.id -or $recheck.Count -ne 1 -or
          [string]$recheck[0].id -cne [string]$target.id -or
          [string]$recheck[0].role -cne [string]$target.role -or
          [string]$recheck[0].key -cne [string]$target.key -or
          [string]$recheck[0].label -cne [string]$target.label) {
        throw '发送前窗口或目标已变化，不发送。'
      }
      # 只报告已发送：不核对页面是否变化，打开菜单或弹窗不算失败，也不重放。
      $null = Invoke-App 'act' @{ window = $v.win.id; id = [string]$target.id; action = 'press' }
      $result.id = [string]$target.id
      $result.role = $target.role
      $result.sent = $true
    }
    { $_ -in 'back', 'forward' } {
      $names = if ($Action -eq 'back') { $back } else { $forward }
      $b = Get-QaButton $v $names 'button' $topBar
      $before = Get-QaSignature $v
      $null = Invoke-App 'act' @{ window = $v.win.id; id = [string]$b.id; action = 'press' }
      $after = Get-QaSettled $Window
      if ($after.win.id -ne $v.win.id) { throw '主窗口已变化，停止。' }
      if ((Get-QaSignature $after) -ceq $before) { throw '未证实跳转，请 inspect，不重试。' }
      $result.changed = $true
    }
    { $_ -in 'page-down', 'page-up' } {
      if (-not $v.list -or -not $v.rows.Count) { throw '当前页没有可滚动的主列表。' }
      $dy = if ($null -ne $Pixels) { $Pixels } else { [int]($v.size.height * 0.55) }
      $max = [int]($v.size.height * 0.9)
      if ($dy -gt $max) { $dy = $max }
      $lb = $v.list.bounds
      $x = [int]($lb.x + $lb.width * 0.55)
      $y = [int]($v.size.height * 0.54)
      if ($x -lt 180 -or $x -ge $v.size.width -or $y -lt $lb.y -or $y -ge ($lb.y + $lb.height)) {
        throw '滚动位置不在主列表内。'
      }
      $first = $v.rows[0]
      if ($Action -eq 'page-up') { $dy = -$dy }
      $null = Invoke-App 'input' @{
        window = $v.win.id
        events = @(@{ type = 'wheel'; x = $x; y = $y; dx = 0; dy = $dy; precise = $true })
      }
      $after = Get-QaSettled $Window
      if ($after.win.id -ne $v.win.id) { throw '主窗口已变化，停止。' }
      if ($after.size.width -ne $v.size.width -or $after.size.height -ne $v.size.height) {
        throw '窗口尺寸已变化，停止。'
      }
      if (-not $after.list) { throw '滚动后主列表消失，停止。' }
      $sameList = if ($v.list.key -and $after.list.key) { $after.list.key -ceq $v.list.key } else { $after.list.id -eq $v.list.id }
      if (-not $sameList) { throw '主列表已变化，停止。' }
      if (-not $after.rows.Count) { throw '滚动后没有可见正文行，停止。' }
      $now = $after.rows[0]
      # 小像素滚动可能换不了第一行：同一行的 y 位移也算证实。
      $same = @($after.rows | Where-Object { $first.key -and $_.key -ceq $first.key })[0]
      $shift = if ($same) { $first.bounds.y - $same.bounds.y } else { $null }
      $setDelta = $now.posInSet - $first.posInSet
      $moved = if ($Action -eq 'page-down') {
        ($setDelta -gt 0) -or ($null -ne $shift -and $shift -gt 0)
      } else {
        ($setDelta -lt 0) -or ($null -ne $shift -and $shift -lt 0)
      }
      if (-not $moved) {
        throw "未证实翻页（第一行 posInSet $($first.posInSet)→$($now.posInSet)，同行位移 $shift），不重试。"
      }
      $result.pixels = [Math]::Abs($dy)
      $result.rows = @($first.posInSet, $now.posInSet)
      $result.shift = $shift
    }
    default { throw "未知动作：$Action" }
  }
  # 深度必须够：候选里的 bounds 是嵌套对象，默认深度 2 会把它截断成字符串并报警告。
  $result | ConvertTo-Json -Compress -Depth 6
}

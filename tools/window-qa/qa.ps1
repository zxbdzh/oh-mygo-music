#!/usr/bin/env pwsh
# 窗口验收入口：pwsh -File tools/window-qa/qa.ps1 <action> [-Window <id>]
#
# actions:
#   prepare   agent-guard status + 串行构建 capture.exe（WGC 单窗抓帧）
#   start     后台启动专用验证 Dev（子进程里设 env，旧 Dev 在跑则拒绝）
#   serve     start 派生的内部动作：在子进程里设 env 后前台跑 mygo dev
#   windows   列出应用窗口（需要专用 Dev 的 socket）
#   tree      打印控件树；默认只在唯一可见主窗口时选中，可用 -Window 指定
#   capture   手动跑一次 WGC 截图；不需要 socket、不需要窗口 ID，普通 Dev 也可用
#   compare   同一轮里框架截图（socket）+ WGC 截图，输出两张 PNG
#   inspect   常驻动作：不带私有内容的摘要（无需有歌）
#   click     常驻动作：按下控件（-Label / -Key / -Id 至少一个，-Role 可选，-Preview 只列候选）
#   back      常驻动作：顶部历史返回
#   forward   常驻动作：顶部历史前进
#   page-down 常驻动作：主列表向下滚一屏（-Pixels 正整数，超出一屏按一屏封顶）
#   page-up   常驻动作：主列表向上滚一屏
#   type      常驻动作：向文本字段写入文字（-Label / -Key / -Id 至少一个，-Text 或 -Clear）
#   drag      常驻动作：从控件中心拖到另一控件中心（-Label 起点 -ToLabel 终点，其余选择器同理）
# 常驻动作的实现在 actions.ps1（纯函数库），这里只做入口与参数转发。
#
# 环境变量只在本次脚本进程（及 start 派生的子进程）里设置，不写用户/系统环境，
# 不改全局 go.work，不碰共享缓存。
[CmdletBinding()]
param(
  [Parameter(Mandatory, Position = 0)]
  [ValidateSet('prepare', 'start', 'serve', 'windows', 'tree', 'capture', 'compare',
    'inspect', 'click', 'back', 'forward', 'page-down', 'page-up', 'type', 'drag')]
  [string]$Action,
  # tree / compare 可选：不给时只在「唯一可见窗口」时自动选中。
  [int]$Window = 0,
  # 工具产物目录：默认本用户 LocalAppData 私有目录，按项目根路径隔离（固定不变）。
  [string]$OutDir = '',
  [string]$ShotRoot = 'F:/tmp/ego/shots/mygo-music/window-qa',
  # click 选择器：至少给一个，组合按 AND 精确匹配；ID 按字符串比对（64 位十进制不转浮点）。
  [string]$Label = '',
  [string]$Key = '',
  [string]$Id = '',
  [string]$Role = '',
  # click 只列匹配的可用候选 id / role / bounds 与数量，不发动作、不回原文。
  [switch]$Preview,
  # type：要写入的文字（不按回车；输出里不回显）；-Replace 覆盖已有内容，-Clear 清空。
  [string]$Text = '',
  [switch]$Replace,
  [switch]$Clear,
  # drag：终点的选择器，组合按 AND 精确匹配；起点沿用上面的 -Label / -Key / -Id / -Role。
  [string]$ToLabel = '',
  [string]$ToKey = '',
  [string]$ToId = '',
  [string]$ToRole = '',
  # page-down / page-up 可选：缺省按可用高度的一屏；显式 0 或负数在发请求前拒绝。
  [Nullable[int]]$Pixels = $null
)

$ErrorActionPreference = 'Stop'
# 本脚本派生的每一棵进程树都固定 CGO_ENABLED=0：验收构建不依赖 cgo，行为可复现。
# 脚本进程固定 UTF8：hc 在中文路径下按控制台默认编码（gb2312）输出会乱码，
# 会让「是否已有 Dev」的判定读到错路径。
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$OutputEncoding = [Text.UTF8Encoding]::new($false)
$env:CGO_ENABLED = '0'

$Root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path

# 专用 Dev 的窗口标题与进程名（mygo dev 的 devConfig 在应用名后加 " Dev"）。
$MainTitle = 'Oh MyGo Music Dev'
$DevProcName = 'Oh MyGo Music Dev'
# 只认这两个终端名；同目录下的 pi 等其它终端不算 Dev。
$QaTerminalNames = @('mygo-music-qa', 'mygo-music-dev')

# 同一项目固定一个短标识：根路径的 SHA256 前 8 位，工具目录与 socket 都按它隔离。
function Get-RootKey {
  $sha = [System.Security.Cryptography.SHA256]::Create()
  try {
    $bytes = $sha.ComputeHash([System.Text.Encoding]::UTF8.GetBytes($Root.ToLowerInvariant()))
    return -join ($bytes[0..3] | ForEach-Object { $_.ToString('x2') })
  } finally {
    $sha.Dispose()
  }
}

$RootKey = Get-RootKey
$BaseDir = Join-Path $env:LOCALAPPDATA "mygo-music-qa\$RootKey"
if (-not $OutDir) { $OutDir = Join-Path $BaseDir 'tools' }
# 固定 socket：用户私有目录 + 短路径（Windows AF_UNIX 路径长度有限），按项目隔离。
$SocketDir = Join-Path $BaseDir 'sock'
$SocketPath = Join-Path $SocketDir 'q.sock'
$CaptureExe = Join-Path $OutDir 'capture.exe'
$BuildCapture = Join-Path $PSScriptRoot 'build-capture.cmd'
$IoTimeoutMs = 15000

function Fail([string]$Message) {
  Write-Error "qa: $Message"
  exit 1
}

function Ensure-Dirs {
  foreach ($d in @($OutDir, $SocketDir)) {
    if (-not (Test-Path $d)) { New-Item -ItemType Directory -Path $d -Force | Out-Null }
  }
}

# 直接 connect 探活：不用 Test-Path（残留的 socket 文件不代表有人在听）。
function Test-SocketLive {
  if ($SocketPath.Length -gt 100) { Fail "socket 路径过长（$($SocketPath.Length)）：Windows AF_UNIX 上限约 107 字符" }
  $s = [System.Net.Sockets.Socket]::new(
    [System.Net.Sockets.AddressFamily]::Unix,
    [System.Net.Sockets.SocketType]::Stream,
    [System.Net.Sockets.ProtocolType]::Unspecified)
  try {
    $s.Connect([System.Net.Sockets.UnixDomainSocketEndPoint]::new($SocketPath))
    return $true
  } catch {
    return $false
  } finally {
    $s.Dispose()
  }
}

# 发一行 JSON 请求，读一行 JSON 响应；只返回 result，不打印响应体。
function Invoke-App([string]$Method, $Params) {
  if ($SocketPath.StartsWith('tcp:', 'OrdinalIgnoreCase')) { Fail 'socket 必须是 Unix 域套接字，不接受 TCP' }
  if (-not (Test-SocketLive)) {
    Fail "没有应用监听 $SocketPath：先手动跑 qa.ps1 start（专用验证 Dev）"
  }
  $req = @{ id = 1; method = $Method }
  if ($null -ne $Params) { $req.params = $Params }
  $line = ($req | ConvertTo-Json -Compress -Depth 6) + "`n"

  $s = [System.Net.Sockets.Socket]::new(
    [System.Net.Sockets.AddressFamily]::Unix,
    [System.Net.Sockets.SocketType]::Stream,
    [System.Net.Sockets.ProtocolType]::Unspecified)
  try {
    $s.SendTimeout = $IoTimeoutMs
    $s.ReceiveTimeout = $IoTimeoutMs
    $s.Connect([System.Net.Sockets.UnixDomainSocketEndPoint]::new($SocketPath))
    $stream = [System.Net.Sockets.NetworkStream]::new($s, $false)
    $stream.ReadTimeout = $IoTimeoutMs
    $stream.WriteTimeout = $IoTimeoutMs
    $bytes = [System.Text.Encoding]::UTF8.GetBytes($line)
    try {
      $stream.Write($bytes, 0, $bytes.Length)
      $stream.Flush()
      $reader = [System.IO.StreamReader]::new($stream, [System.Text.Encoding]::UTF8)
      $resp = $reader.ReadLine()
    } catch [System.IO.IOException] {
      Fail "$Method 读写超时或连接中断（${IoTimeoutMs}ms）"
    }
  } finally {
    $s.Dispose()
  }
  if ([string]::IsNullOrWhiteSpace($resp)) { Fail "$Method 无响应" }
  $obj = $resp | ConvertFrom-Json
  if ($obj.PSObject.Properties.Name -contains 'error' -and $null -ne $obj.error) {
    Fail "$Method 失败：$($obj.error.code) $($obj.error.message)"
  }
  return $obj.result
}

function Get-Windows { (Invoke-App 'windows' $null).windows }

function Get-CanonicalPath([string]$Path) {
  return [System.IO.Path]::GetFullPath($Path).TrimEnd('\', '/')
}

# 取终端的启动命令。只用于判定，不打印其中任何参数。
function Get-TerminalArgv([string]$Address) {
  $raw = ''
  try { $raw = (& hc get $Address --json | Out-String) } catch { Fail "hc get $Address 失败：无法确认该终端是不是 mygo dev，先人工确认再重跑" }
  if ($LASTEXITCODE -ne 0) { Fail "hc get $Address 退出码 $LASTEXITCODE：先人工确认，再重跑" }
  if ([string]::IsNullOrWhiteSpace($raw)) { Fail "hc get $Address 没有输出：先人工确认，再重跑" }
  try { $doc = $raw | ConvertFrom-Json } catch { Fail "hc get $Address --json 解析失败：先人工确认，再重跑" }
  if ($doc.PSObject.Properties.Name -contains 'argv') { return @($doc.argv) }
  if ($doc.PSObject.Properties.Name -contains 'terminal' -and $doc.terminal.PSObject.Properties.Name -contains 'argv') {
    return @($doc.terminal.argv)
  }
  Fail "hc get $Address --json 没有 argv：先人工确认，再重跑"
}

# argv 里是否有相邻的 a、b（区分大小写无关），不扫任意子串。
function Test-Adjacent([string[]]$Argv, [string]$A, [string]$B) {
  for ($i = 0; $i -lt $Argv.Count - 1; $i++) {
    if ($Argv[$i] -ieq $A -and $Argv[$i + 1] -ieq $B) { return $true }
  }
  return $false
}

# argv 是否是验收专用 Dev。只认两种精确形状，不做任意字符串匹配：
#   1. 本脚本自己起的：'-File' 紧接本脚本绝对路径（$PSCommandPath），且带 'serve'；
#   2. 普通 dev：相邻的 'mygo' 'dev'（build、-web、-platform 都不算）。
function Test-MygoDevArgv([string[]]$Argv) {
  $self = Get-CanonicalPath $PSCommandPath
  for ($i = 0; $i -lt $Argv.Count; $i++) {
    if ($Argv[$i] -ieq '-File' -and $i + 1 -lt $Argv.Count -and
        (Get-CanonicalPath $Argv[$i + 1]) -ieq $self -and
        ($Argv -icontains 'serve')) { return $true }
  }
  if (-not (Test-Adjacent $Argv 'mygo' 'dev')) { return $false }
  if ($Argv -icontains 'build') { return $false }
  if (($Argv -join ' ') -match '(?i)(^|\s)-(web|platform)(\s|$)') { return $false }
  return $true
}

# 旧 Dev 是否还在。只认硬证据，hc 探测失败就停，不猜：
#   1. 固定 socket 仍有人听；
#   2. 名为「Oh MyGo Music Dev」且路径正在本仓 .mygo 下的进程；
#   3. hc 终端里 cwd 规范路径等于本仓根、名字是验收专用名、且启动命令确实是 mygo dev。
function Test-DevRunning {
  if (Test-SocketLive) { return $true }
  $mygoPrefix = (Get-CanonicalPath (Join-Path $Root '.mygo')) + '\'
  foreach ($p in Get-Process -Name $DevProcName -ErrorAction SilentlyContinue) {
    try {
      if ($p.Path -and (Get-CanonicalPath $p.Path).StartsWith($mygoPrefix, [StringComparison]::OrdinalIgnoreCase)) { return $true }
    } catch { }
  }
  $raw = ''
  try { $raw = (& hc ls --json | Out-String) } catch { Fail 'hc ls 失败：无法确认是否已有 Dev，先人工确认再重跑' }
  if ($LASTEXITCODE -ne 0) { Fail "hc ls 退出码 $LASTEXITCODE：无法确认是否已有 Dev，先人工确认再重跑" }
  try { $doc = $raw | ConvertFrom-Json } catch { Fail 'hc ls --json 解析失败：无法确认是否已有 Dev，先人工确认再重跑' }
  if ($null -eq $doc -or -not ($doc.PSObject.Properties.Name -contains 'terminals')) {
    Fail 'hc ls --json 没有 terminals 字段：无法确认是否已有 Dev，先人工确认再重跑'
  }
  $rootCanon = Get-CanonicalPath $Root
  foreach ($t in @($doc.terminals)) {
    if (-not $t.cwd) { continue }
    if ((Get-CanonicalPath $t.cwd) -ine $rootCanon) { continue }
    if ($QaTerminalNames -notcontains $t.name) { continue }
    if ("$($t.state)" -match '(?i)finish|exit|dead|stop') { continue }
    if (Test-MygoDevArgv (Get-TerminalArgv $t.address)) { return $true }
  }
  return $false
}

# 主窗口：只接受 visible + kind=content + 标题精确等于「Oh MyGo Music Dev」。
# 小窗、登录窗、隐藏窗一律排除；显式 -Window 也要满足同一条件。
function Resolve-MainWindow([int]$Id) {
    $ws = @(Get-Windows)
    $main = @($ws | Where-Object { $_.visible -and $_.kind -eq 'content' -and $_.title -ceq $MainTitle })
  if ($Id -gt 0) {
    $target = $main | Where-Object { $_.id -eq $Id }
    if (-not $target) { Fail "窗口 $Id 不是主窗口：只接受可见的 content 窗口且标题精确为「$MainTitle」" }
    return $target
  }
  if ($main.Count -ne 1) {
    Fail "符合主窗口条件（可见、content、标题「$MainTitle」）的窗口有 $($main.Count) 个：确认 Dev 已启动且主窗口可见后再试"
  }
  return $main[0]
}

function New-ShotDir {
  $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
  $dir = Join-Path $ShotRoot $stamp
  if (Test-Path $dir) {
    # 同秒内已有目录：加随机短后缀另开一轮，不覆盖上一轮截图。
    $rnd = -join (1..4 | ForEach-Object { '{0:x}' -f (Get-Random -Maximum 16) })
    $dir = Join-Path $ShotRoot "$stamp-$rnd"
  }
  New-Item -ItemType Directory -Path $dir -Force | Out-Null
  return $dir
}

# 插件 capture 的结果固定是 { png: base64, width, height }。
function Save-FrameworkPng($Result, [string]$Path) {
  if ($null -eq $Result -or -not ($Result.PSObject.Properties.Name -contains 'png')) {
    Fail 'capture 结果缺少 png 字段'
  }
  $bytes = [Convert]::FromBase64String([string]$Result.png)
  if ($bytes.Length -lt 8 -or $bytes[1] -ne 0x50 -or $bytes[2] -ne 0x4E -or $bytes[3] -ne 0x47) {
    Fail 'capture 结果不是 PNG'
  }
  $fs = [System.IO.FileStream]::new($Path, [System.IO.FileMode]::CreateNew, [System.IO.FileAccess]::Write)
  try { $fs.Write($bytes, 0, $bytes.Length) } finally { $fs.Dispose() }
}

function Invoke-Wgc([string]$PngPath) {
  if (Test-Path $PngPath) { Fail "$PngPath 已存在：必须是新路径" }
  if (-not (Test-Path $CaptureExe)) { Fail "缺少 $CaptureExe：先跑 qa.ps1 prepare" }
  & $CaptureExe $Root $PngPath
  if ($LASTEXITCODE -ne 0) { Fail "capture.exe 退出码 $LASTEXITCODE" }
  if (-not (Test-Path $PngPath)) { Fail "capture.exe 没有写出 $PngPath" }
}

# 选择器参数只属于 click / type / drag。任何其它动作（含 prepare / start / capture 等旧动作）
# 带上它们都在执行任何动作前拒绝，避免用户以为在预览。
$selectorActions = @('click', 'type', 'drag')
if ($selectorActions -notcontains $Action -and ($Preview -or $Label -or $Key -or $Id -or $Role)) {
  Fail "$Action 不接受 -Label / -Key / -Id / -Role / -Preview（这些只属于 click / type / drag）"
}
if ($Action -ne 'type' -and ($Text -or $Replace -or $Clear)) {
  Fail "$Action 不接受 -Text / -Replace / -Clear（这些只属于 type）"
}
if ($Action -ne 'drag' -and ($ToLabel -or $ToKey -or $ToId -or $ToRole)) {
  Fail "$Action 不接受 -ToLabel / -ToKey / -ToId / -ToRole（这些只属于 drag）"
}

switch ($Action) {
  'prepare' {
    if (-not (Test-Path (Join-Path $Root 'e2e_windows.go'))) { Fail "缺少 $Root\e2e_windows.go" }
    if (-not (Test-Path $BuildCapture)) { Fail "缺少 $BuildCapture" }
    Ensure-Dirs
    Write-Host 'qa: agent-guard status'
    & agent-guard status
    if ($LASTEXITCODE -ne 0) { Fail "agent-guard status 退出码 $LASTEXITCODE" }
    Write-Host "qa: 串行构建 capture.exe -> $OutDir"
    & agent-guard run -- $BuildCapture $OutDir
    if ($LASTEXITCODE -ne 0) { Fail "build-capture 退出码 $LASTEXITCODE" }
    if (-not (Test-Path $CaptureExe)) { Fail "没有生成 $CaptureExe" }
    Write-Host "qa: capture.exe 就绪：$CaptureExe"
    Write-Host "qa: socket 固定为 $SocketPath（项目键 $RootKey）"
    Write-Host 'qa: 下一步：pwsh -File tools/window-qa/qa.ps1 start'
  }

  'start' {
    Ensure-Dirs
    if (Test-DevRunning) {
      Fail '已有 Dev 在运行（含正在构建的）：请先正常退出旧 Dev（不杀进程、不双开），再手动重跑 start'
    }
    # 环境在子进程（serve）里设，hc 不继承本进程变量也能生效。
    $pwsh = (Get-Command pwsh -ErrorAction Stop).Source
    & hc run --bg --json --no-notify --name mygo-music-qa --cwd $Root -- $pwsh -NoProfile -File $PSCommandPath serve
    if ($LASTEXITCODE -ne 0) { Fail "hc run 退出码 $LASTEXITCODE" }
    Write-Host "qa: 已提交后台启动（socket $SocketPath）；用 qa.ps1 windows 确认窗口后再 tree/compare"
  }

  'serve' {
    # 只影响这一棵进程树：固定 Unix socket、只给验收构建加 e2e 标签、
    # 拒绝继承 MM_SHOTS 与任何外部 MYGO_AUTOMATION（尤其 tcp:）。
    if ($env:MYGO_AUTOMATION -and $env:MYGO_AUTOMATION -ne $SocketPath) {
      Write-Host 'qa: 忽略外部 MYGO_AUTOMATION，改用固定 Unix socket'
    }
    if ($env:MM_SHOTS) { Write-Host 'qa: 忽略外部 MM_SHOTS' }
    $env:MYGO_AUTOMATION = $SocketPath
    $env:GOFLAGS = '-tags=e2e'
    Remove-Item Env:MM_SHOTS -ErrorAction SilentlyContinue
    Write-Host "qa: 专用验证 Dev 启动中（socket $SocketPath）"
    Write-Host 'qa: agent-guard status'
    & agent-guard status
    if ($LASTEXITCODE -ne 0) { Fail "agent-guard status 退出码 $LASTEXITCODE" }
    & agent-guard run -- go tool mygo dev -background
    exit $LASTEXITCODE
  }

  'windows' {
    # 只输出验收需要的字段，不输出 Webview URL 等页面信息。
    Get-Windows | ForEach-Object {
      [pscustomobject]@{
        id      = $_.id
        title   = $_.title
        kind    = $_.kind
        visible = $_.visible
        bounds  = $_.bounds
      }
    } | ConvertTo-Json -Depth 6
  }

  'tree' {
    $target = Resolve-MainWindow $Window
    Invoke-App 'tree' @{ window = $target.id } | ConvertTo-Json -Depth 12
  }

  'capture' {
    # 独立可用：只要 Dev 在跑（普通 Dev 也行），不碰 socket；WGC 侧不认窗口 ID。
    if ($Window -ne 0) { Fail 'capture 不接受 -Window：WGC 侧只抓 Dev 的可见主窗口' }
    $png = Join-Path (New-ShotDir) 'wgc.png'
    Invoke-Wgc $png
    Write-Host "qa: WGC 截图 $png"
  }

  'compare' {
    $target = Resolve-MainWindow $Window
    $dir = New-ShotDir
    $fw = Join-Path $dir "framework-w$($target.id).png"
    $wgc = Join-Path $dir 'wgc.png'
    Save-FrameworkPng (Invoke-App 'capture' @{ window = $target.id }) $fw
    Invoke-Wgc $wgc
    Write-Host "qa: 框架截图 $fw（窗口 $($target.id)）"
    Write-Host "qa: WGC 截图  $wgc（Dev 可见主窗口）"
    Write-Host 'qa: 两张图是先后两次抓取，不是同一帧；内容不同属正常，判读时以各自窗口为准'
  }

  { $_ -in 'inspect', 'click', 'back', 'forward', 'page-down', 'page-up', 'type', 'drag' } {
    # actions.ps1 只是函数库：复用本脚本的 Invoke-App / Resolve-MainWindow / $MainTitle。
    $lib = Join-Path $PSScriptRoot 'actions.ps1'
    if (-not (Test-Path $lib)) { Fail "缺少 $lib" }
    . $lib
    try {
      $params = @{
        Action = $Action
        Label  = $Label
        Key    = $Key
        Id     = $Id
        Role   = $Role
        Pixels = $Pixels
        Text    = $Text
        ToLabel = $ToLabel
        ToKey   = $ToKey
        ToId    = $ToId
        ToRole  = $ToRole
        Window = $Window
      }
      if ($Preview) { $params.Preview = $true }
      if ($Replace) { $params.Replace = $true }
      if ($Clear) { $params.Clear = $true }
      Invoke-QAAction @params
    } catch {
      Fail "动作 $Action 失败：$($_.Exception.Message)"
    }
  }
}

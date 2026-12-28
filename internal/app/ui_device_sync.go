package app

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	ds "mygo-music/internal/devicesync"
)

func (a *app) deviceSettings(row settingsRow, block settingsBlock) {
	d, p := &a.device, a.pal
	refresh := func() { bump(a.settingsRev) }
	line := func(label string) {
		block(label, func() {
			ui.Text(label).Style(s.FontSize(12.5), s.LineHeight(1.45), s.TextColor(p.muted), s.Margin(5, 0, 9, 0))
		})
	}
	buttons := func(fn func()) {
		block("配置同步 WebDAV", func() { ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Margin(8, 0)).Children(fn) })
	}
	button := func(label string, fn func()) { actionButton(label).Key(label).Disabled(d.busy).OnClick(fn) }
	primary := func(label string, fn func()) {
		pillButton(nil, label, p.accent, p.onAccent).Key(label).Disabled(d.busy).OnClick(fn)
	}
	field := func(label, hint string, value *string, secret bool) {
		block(label, func() {
			ui.Row().Key(label).Style(s.Gap(10), s.Align(s.Center), s.Margin(5, 0)).Children(func() {
				ui.Text(label).Style(s.Width(92), s.FontSize(13), s.TextColor(p.muted))
				draftInput(value).Password(secret).Placeholder(hint).Key(label).Label(label).Disabled(d.busy).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13))
			})
		})
	}
	if d.busy {
		line("正在核对配置，请稍候…")
	} else if d.message != "" {
		line(d.message)
	}
	if d.plan != nil && d.plan.mode != syncAuto {
		a.devicePreview(row, block, line, buttons, button, primary)
		return
	}
	if d.confirm == "unlock" {
		line("输入新同步密码或恢复码。确认差异前，保留本机配置和原密钥。")
		field("同步密码", "也可输入恢复码", &d.secret, true)
		buttons(func() {
			button("取消", a.cancelDevice)
			primary("解锁并预览", func() { a.beginDevice(syncJoin) })
		})
		return
	}
	if d.rotate {
		line("先撤销遗失设备的网盘访问。更换密钥后其他电脑需要重新解锁，旧副本和平台授权仍需单独处理。")
		field("新同步密码", "不能与网盘密码相同", &d.secret, true)
		buttons(func() {
			button("取消", a.cancelDevice)
			primary("生成新恢复码", func() { a.beginDevice(syncRotate) })
		})
		return
	}
	if d.enabled() {
		status := "已连接"
		if !d.base.Last.IsZero() {
			status = "上次成功 " + d.base.Last.Local().Format("01-02 15:04")
		}
		if d.dirty && d.base.Common != nil && a.settingsPage == "device-sync" {
			// 通过上次基准统计，排除只保留在本机的账号、路径和停用分组。
			p := devicePlan{base: d.base, groups: d.base.Groups, original: a.deviceValues(d.base.Groups)}
			p.cloud.Items = d.base.Common
			p.compare()
			if n := len(p.diffs); n > 0 {
				status += fmt.Sprintf(" · 本机待核对 %d 项", n)
			}
		}
		if d.conflicts > 0 {
			status += fmt.Sprintf(" · %d 项冲突", d.conflicts)
		}
		line(status + "  ·  " + d.cfg.Directory + "oh-mygo-sync/")
		buttons(func() {
			primary("立即同步", func() { a.beginDevice(syncAuto) })
			button("查看差异", func() { a.beginDevice(syncReview) })
		})
		line("启动时同步，修改停止 10 秒后上传，每 5 分钟检查网盘。")
	} else {
		line("默认关闭。通过自己的 HTTPS WebDAV 同步设置、音源和账号资料。播放记录和队列留在本机。")
		if a.settings.Listening != nil {
			row("使用听书连接", "单独存放配置，不影响听书进度。", func() {
				switchSetting(&d.reuse, "", func() {
					if d.reuse {
						d.cfg = *a.settings.Listening
						d.pass = ""
					}
					refresh()
				}).Label("使用听书连接").Disabled(d.busy)
			})
		}
		if !d.reuse {
			field("网盘地址", "https://example.com/dav/", &d.cfg.Server, false)
			field("目录", "默认 myMusic", &d.cfg.Directory, false)
			field("用户名", "WebDAV 用户名", &d.cfg.Username, false)
			field("网盘密码", "仅保存到系统凭据库", &d.pass, true)
		}
		field("同步密码", "解锁时也可输入恢复码", &d.secret, true)
		buttons(func() {
			primary("解锁并预览", func() { a.beginDevice(syncJoin) })
			button("创建新空间", func() { a.beginDevice(syncCreate) })
		})
	}
	settingsHeading(block, "同步范围", iconDatabase)
	group := func(label, desc string, skip *bool) {
		row(label, desc, func() {
			on := !*skip
			switchSetting(&on, "", func() {
				*skip = !on
				if d.enabled() {
					a.beginDevice(syncReview)
				} else {
					refresh()
				}
			}).Label(label).Key(label).Disabled(d.busy)
		})
	}
	group("界面布局", "启动页、侧栏和播放栏顺序、面板宽度", &d.groups.SkipLayout)
	group("在线单曲歌词", "版本选择、样式、校准和纯音乐标记", &d.groups.SkipSongs)
	if !d.enabled() {
		return
	}
	a.deviceRecords(row, line, buttons, button)
	settingsHeading(block, "安全与设备", iconSettings)
	buttons(func() {
		button("重新保护同步数据", func() { d.rotate = true; d.message = ""; refresh() })
		button("重新解锁", func() { d.confirm = "unlock"; d.message = ""; refresh() })
		button("关闭同步", a.disableDevice)
	})
	line("关闭后清除这台电脑的同步密钥，保留本机配置、平台登录和网盘数据。")
}

type deviceButtons func(func())
type deviceButton func(string, func())

func (a *app) devicePreview(row settingsRow, block settingsBlock, line func(string), buttons deviceButtons, button, primary deviceButton) {
	d := &a.device
	p := d.plan
	refresh := func() { bump(a.settingsRev) }
	up, down, pending := 0, 0, 0
	for _, x := range p.diffs {
		switch x.Choice {
		case ds.Local:
			up++
		case ds.Remote:
			down++
		default:
			pending++
		}
	}
	line(p.cfg.Server + p.cfg.Directory + "oh-mygo-sync/")
	if p.code != "" {
		// 恢复码只在主动打开的保存页显示，不出现在差异预览和设置搜索里。
		if p.savingCode && a.settingsQuery == "" {
			line("请离线保存恢复码。持有它和网盘文件的人可以解锁全部同步数据。")
			block("恢复码", func() {
				ui.Text(p.code).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(a.pal.text))
			})
			buttons(func() {
				button("返回预览", func() { p.savingCode = false; refresh() })
				button("复制恢复码", func() {
					if copyText(p.code) != nil {
						d.message = "复制失败，请手动保存"
					} else {
						d.message = "已复制，请妥善保管"
					}
					refresh()
				})
				primary("已保存，确认同步", a.confirmDevice)
			})
			return
		}
		line("确认前请先保存恢复码，用于忘记密码时解锁。")
	}
	line(fmt.Sprintf("将上传 %d 项    将应用 %d 项    待选择 %d 项", up, down, pending))
	buttons(func() {
		button("取消", a.cancelDevice)
		if p.code == "" {
			primary("确认同步", a.confirmDevice)
		} else {
			primary("保存恢复码", func() {
				if pending > 0 {
					d.message = "请先选择冲突项使用哪一边"
				} else {
					d.message, a.settingsQuery, a.settingsPage = "", "", "device-sync"
					p.savingCode = true
				}
				refresh()
			})
		}
	})
	if len(p.diffs) > 0 {
		choose := func(c ds.Choice) {
			for i, x := range p.diffs {
				if !recordKey(x.Name) && x.Here != "" && x.There != "" {
					p.diffs[i].Choice = c
				}
			}
			refresh()
		}
		buttons(func() {
			button("优先本机", func() { choose(ds.Local) })
			button("优先网盘", func() { choose(ds.Remote) })
		})
		const size = 8
		if len(p.diffs) > size {
			buttons(func() {
				if d.offset > 0 {
					button("上一页", func() { d.offset -= size; refresh() })
				}
				ui.Text(fmt.Sprintf("%d / %d", d.offset/size+1, (len(p.diffs)+size-1)/size)).Style(s.FontSize(12))
				if d.offset+size < len(p.diffs) {
					button("下一页", func() { d.offset += size; refresh() })
				}
			})
		}
		for i := d.offset; i < min(d.offset+size, len(p.diffs)); i++ {
			x := &p.diffs[i]
			desc := "本机 " + syncDisplay(x.Name, x.Here) + "   ·   网盘 " + syncDisplay(x.Name, x.There)
			label := deviceLabel(x.Name)
			if x.Conflict {
				label = "冲突 · " + label
			}
			row(label, desc, func() {
				ui.Row().Key(x.Name).Style(s.Gap(6)).Children(func() {
					for _, c := range []ds.Choice{ds.Local, ds.Remote} {
						if !x.Conflict && (c == ds.Local && x.Here == "" || c == ds.Remote && x.There == "") {
							continue
						}
						name := "本机"
						if c == ds.Remote {
							name = "网盘"
						}
						if x.Choice == c {
							name = "✓ " + name
						}
						button(name, func() { x.Choice = c; refresh() })
					}
				})
			})
		}
	}
	for _, k := range slices.Sorted(maps.Keys(p.remote)) {
		if !recordKey(k) || p.remote[k] == "null" {
			continue
		}
		if strings.HasPrefix(k, "source/") && p.original[k] == "" {
			line("缺少 " + deviceLabel(k) + " · " + syncDisplay(k, p.remote[k]) + " · 同步后需单独核对权限")
		}
		if strings.HasPrefix(k, "account/") && p.original[k] != p.remote[k] {
			line(deviceLabel(k) + " · " + syncDisplay(k, p.remote[k]) + " · 保留本机登录，未登录时需重新验证")
		}
	}
}

func recordKey(k string) bool {
	return strings.HasPrefix(k, "account/") || strings.HasPrefix(k, "source/")
}
func (a *app) deviceRecords(row settingsRow, line func(string), buttons deviceButtons, button deviceButton) {
	d := &a.device
	current := a.deviceValues(syncGroups{SkipLayout: true, SkipSongs: true})
	change := func(k, x string) {
		d.editKey, d.editValue = k, x
		a.beginDevice(syncReview)
	}
	for _, k := range slices.Sorted(maps.Keys(d.base.Common)) {
		if !recordKey(k) {
			continue
		}
		v, local := d.base.Common[k], current[k]
		if v == "null" && local == "" {
			continue
		}
		name := deviceLabel(k)
		desc := syncDisplay(k, v)
		source := strings.HasPrefix(k, "source/")
		if local == "" {
			lib := a.libOf(strings.TrimPrefix(k, "account/music/"))
			if strings.HasPrefix(k, "account/music/") && lib != nil && (lib.accountFailed || lib.accountBusy) {
				desc += " · 暂时无法核验本机账号"
			} else if strings.HasPrefix(k, "account/mv/") && a.mvCredential != "" {
				desc += " · 保留本机登录，请在 MV 设置中核验身份"
			} else if source {
				desc += " · 本机未安装，安装前需核对来源和权限"
			} else {
				desc += " · 请在本机重新登录"
			}
		} else if local != v {
			desc += " · 本机保留 " + syncDisplay(k, local)
		}
		row(name, desc, func() {
			ui.Row().Key(k).Style(s.Gap(5)).Children(func() {
				if source && local == "" {
					var src syncSource
					json.Unmarshal([]byte(v), &src)
					if src.Repo != "" {
						button("查看权限", func() {
							if a.installer.busy {
								return
							}
							a.cancelInstall()
							a.installer.github, a.installer.repo, a.installer.err = true, src.Repo, ""
							ensureSignal(&a.installer.open).Set(true)
							a.openPlugins()
							a.fetchInstall(strings.TrimPrefix(k, "source/"))
						})
					}
				}
				if local != "" && local != v {
					button("改用本机", func() { d.confirm = "replace/" + k; bump(a.settingsRev) })
				}
				if v != "null" {
					button("移出同步", func() { d.confirm = "remove/" + k; bump(a.settingsRev) })
				}
			})
		})
		if d.confirm == "remove/"+k || d.confirm == "replace/"+k {
			value := local
			warning := "将用本机资料替换网盘记录，其他电脑的登录保持不变。"
			if d.confirm == "remove/"+k {
				value = "null"
				warning = "新设备不再恢复这条记录。保留已装插件和各设备登录。"
			}
			line(warning)
			buttons(func() {
				button("取消", a.cancelDevice)
				button("核对变更", func() { change(k, value) })
			})
		}
	}
}

func syncDisplay(k, x string) string {
	if x == "" {
		return "无"
	}
	if x == "null" {
		return "已移除"
	}
	if strings.HasPrefix(k, "account/") {
		var profile syncProfile
		json.Unmarshal([]byte(x), &profile)
		if profile.ID == "" {
			return "需重新扫码"
		}
		return profile.Name + " (" + profile.ID + ")"
	}
	if strings.HasPrefix(k, "source/") {
		var src syncSource
		json.Unmarshal([]byte(x), &src)
		if src.Repo == "" {
			return "本机来源"
		}
		return src.Repo
	}
	if strings.HasPrefix(k, "song/overrides/") {
		if strings.Contains(x, "\"instrumental\":true") {
			return "纯音乐"
		}
		return "已选歌词"
	}
	switch x {
	case "true":
		return "开"
	case "false":
		return "关"
	case "\"dark\"":
		return "深色"
	case "\"light\"":
		return "浅色"
	case "\"system\"":
		return "跟随系统"
	}
	x = strings.Trim(x, "\"")
	if len([]rune(x)) > 50 {
		return string([]rune(x)[:48]) + "…"
	}
	if x == "" {
		return "默认"
	}
	return x
}

func deviceLabel(k string) string {
	kind, id, _ := strings.Cut(k, "/")
	id = strings.ReplaceAll(id, "\x00", " · ")
	switch kind {
	case "pref":
		if name := syncLabels[id]; name != "" {
			return name
		}
		return "偏好 · " + id
	case "account":
		return "账号 · " + strings.NewReplacer("music/", "听歌 · ", "upload/", "投稿 · ", "mv/", "MV · ").Replace(id)
	case "source":
		return "音源 · " + id
	case "enabled":
		return "启用 · " + id
	case "sources":
		return "音源顺序"
	case "layout":
		return "布局 · " + strings.NewReplacer("sidebarWidth", "侧栏宽度", "railWidth", "右栏宽度", "start", "启动页", "order/", "顺序 · ", "hidden/", "隐藏 · ").Replace(id)
	}
	return strings.NewReplacer("layers/", "歌词样式 · ", "offsets/", "歌词校准 · ", "originalChinese/", "中文原文 · ", "overrides/", "歌词版本 · ").Replace(id)
}

var syncLabels = map[string]string{
	"language": "语言", "appearance": "外观", "accent": "强调色", "accentFollowsCover": "强调色跟随封面", "glass": "玻璃效果", "reduceMotion": "减少动态效果", "coverBackdrop": "封面背景", "coverBackdropStyle": "背景样式", "growFromCover": "封面展开动画", "smoke": "烟雾", "fog": "雾化", "quality": "播放音质", "normalize": "音量均衡", "crossfadeEnabled": "淡入淡出", "crossfadeDurationMs": "交叉淡化时长", "autoMixEnabled": "自动混音", "playbackFadeEnabled": "播放淡化", "pauseFadeOutMs": "暂停淡出时长", "playFadeInMs": "播放淡入时长", "autoMatchLyrics": "自动匹配歌词", "hidePlaybackTranslation": "隐藏译文", "hideRomanization": "隐藏罗马音", "playbackLayers": "歌词层次", "lyricsScript": "歌词字形", "lyricsOffsetMs": "歌词偏移", "hotComments": "热门评论", "cardTemplate": "歌词卡模板", "cardSquare": "方形歌词卡", "cardPalette": "歌词卡配色", "cardFont": "歌词卡字体", "cardAlignment": "歌词卡对齐", "cardTextSize": "歌词卡字号", "hideCardTranslation": "隐藏卡片译文", "downloadQuality": "下载音质", "downloadLyrics": "下载歌词", "downloadCoverOff": "关闭封面下载", "promptDownload": "下载前询问", "globalShortcuts": "全局快捷键",
}

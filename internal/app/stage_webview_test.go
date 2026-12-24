package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 用真实但隐藏的系统 WebView 取像素；普通 ui.Tester 只会画出网页所在的洞。
func TestFoliaEmbeddedFrames(t *testing.T) {
	dir := framesDir(t)
	if os.Getenv("MM_WEBVIEW_FRAMES") != "1" {
		t.Skip("set MM_WEBVIEW_FRAMES=1 to capture the system webview")
	}
	// 隐藏宿主只用于验收，关闭浏览器的后台限流，避免冷启动脚本被挂起。
	const flags = "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"
	t.Setenv(flags, strings.TrimSpace(os.Getenv(flags)+" --disable-background-timer-throttling --disable-renderer-backgrounding --disable-backgrounding-occluded-windows"))
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	var webpageURL string
	if os.Getenv("MM_STAGE_BACKGROUNDS") == "1" {
		fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<body style="background:#264878;color:white;font:32px sans-serif">Local stage background</body>`)
		}))
		defer fixture.Close()
		key, err := x509.MarshalPKIXPublicKey(fixture.Certificate().PublicKey)
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(key)
		// 仅放行当前测试进程刚生成的环回证书；产品不会更改浏览器信任配置。
		t.Setenv(flags, strings.TrimSpace(os.Getenv(flags)+" --ignore-certificate-errors-spki-list="+base64.StdEncoding.EncodeToString(digest[:])))
		webpageURL = fixture.URL
	}
	var result error
	onMainThread(func() {
		a, fixture := stagePreviewSong()
		a.registerStageProtocol()
		if os.Getenv("MM_STAGE_HOST") == "1" {
			out := audio.NewPlayer(&silence{})
			out.SetVolume(0)
			a.pl.Attach(out)
			out.Seek(24 * time.Second)
			defer out.Close()
			mygo.App.WhenReady(func() {
				a.settings.StageStyle = "fume"
				a.settings.HotComments = true
				// Windows 会暂停隐藏窗口内的子网页。子视图保留真实命中范围，
				// 页面和视频导出一样在独立隐藏窗口里绘制，沿用播放器的通信和首帧确认。
				a.win = mygo.NewWindow(mygo.WindowOptions{Title: "Stage controls", Hidden: true, SkipTaskbar: true,
					Width: 1200, Height: 800, Content: ui.View(func() {})})
				view := mygo.NewWindow(mygo.WindowOptions{Title: "Stage renderer", Hidden: true, SkipTaskbar: true,
					Width: 1200, Height: 800, UseContentSize: true, URL: "about:blank",
					Page: mygo.PageOptions{Untrusted: true, Session: mygo.NewEphemeralSession(), BackgroundThrottling: mygo.ThrottlingOff}})
				if a.win == nil || view == nil {
					result = fmt.Errorf("could not create hidden stage windows")
					mygo.App.Quit()
					return
				}
				var err error
				a.stageWeb.view, err = a.win.NewWebView(mygo.WebViewOptions{URL: "about:blank", Page: mygo.PageOptions{Untrusted: true}})
				if err != nil {
					result = err
					mygo.App.Quit()
					return
				}
				// 直接在间奏打开，有热评也要先挂上网页，否则收不到首帧回执。
				cs := a.commentsFor(a.pl.Current())
				cs.loaded = true
				cs.list = []music.Comment{{ID: "initial", Author: "Listener", Text: "The tide is out.", Likes: 8}}
				a.stageWeb.open = true
				a.connectWebStage(view.Page())
				driver := ui.NewTester(a.view, 1200, 800)
				go func() {
					defer mygo.App.Quit()
					ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
					defer cancel()
					// 通过与生产相同的渲染器信号撤下遮罩。
					var presented bool
					for !presented {
						mygo.RunOnMain(func() {
							driver.Frame()
							presented = a.stageWeb.presented
						})
						if ctx.Err() != nil {
							result = fmt.Errorf("stage loading did not clear after the first scene")
							return
						}
						time.Sleep(20 * time.Millisecond)
					}
					mygo.RunOnMain(func() {
						settled(driver)
						_, loading := driver.Find(T("Preparing lyric stage…"))
						if _, shown := driver.Find("View Comments"); !shown || loading {
							result = fmt.Errorf("initial interlude: comment visible %t, loading %t", shown, loading)
							return
						}
						cs.list = nil
						bump(cs.rev)
						a.pl.Seek(15900 * time.Millisecond)
					})
					if result != nil {
						return
					}
					for {
						mygo.RunOnMain(func() { driver.Frame() })
						val, err := view.Page().EvalContext(ctx, `window.ohStage?.index()`)
						if val == float64(2) {
							break
						}
						if ctx.Err() != nil {
							diagnostic, stop := context.WithTimeout(context.Background(), 3*time.Second)
							info, _ := view.Page().EvalContext(diagnostic, `JSON.stringify({url:location.href,ready:document.readyState,error:document.documentElement.dataset.stageError,bridge:typeof window.ohStage,fonts:document.fonts.status,text:document.body.innerText.slice(0,200)})`)
							stop()
							result = fmt.Errorf("real player bridge did not receive lyrics: %v, %v, page %v", val, err, info)
							return
						}
						time.Sleep(70 * time.Millisecond)
					}
					mygo.RunOnMain(func() {
						// 隐藏控件时上下边缘都应透出真实网页，标题栏仅保留输入命中区。
						settled(driver)
						if _, ok := driver.Find("Progress"); ok || driver.WebViewAt(ui.Point{X: 580, Y: 790}) == nil {
							result = fmt.Errorf("stage playback controls were not initially hidden")
							return
						}
						frame := driver.Image()
						if frame.RGBAAt(300, 5).A != 0 || frame.RGBAAt(300, 790).A != 0 {
							result = fmt.Errorf("stage did not cover the top and bottom edges")
						}
					})
					if result != nil {
						return
					}
					// 事件从网页一侧发出，确认原生宿主确实会收到移动并唤出播控。
					if _, err := view.Page().EvalContext(ctx, `window.dispatchEvent(new PointerEvent('pointermove',{clientX:580,clientY:200}))`); err != nil {
						result = err
						return
					}
					for {
						var shown bool
						mygo.RunOnMain(func() { driver.Frame(); shown = a.stageControls.shown })
						if shown {
							break
						}
						if ctx.Err() != nil {
							result = fmt.Errorf("pointer movement inside the webpage did not reveal native controls")
							return
						}
						time.Sleep(20 * time.Millisecond)
					}
					var beforeMove time.Time
					mygo.RunOnMain(func() {
						beforeMove = a.stageControls.until
						driver.Advance(time.Second)
					})
					// 控件已经显示后，网页内继续移动也必须续期，不能每两秒闪退一次。
					if _, err := view.Page().EvalContext(ctx, `new Promise(resolve=>setTimeout(()=>{window.dispatchEvent(new PointerEvent('pointermove',{clientX:600,clientY:210}));resolve(true)},250))`); err != nil {
						result = err
						return
					}
					for {
						var extended bool
						mygo.RunOnMain(func() { driver.Frame(); extended = a.stageControls.until.After(beforeMove) })
						if extended {
							break
						}
						if ctx.Err() != nil {
							result = fmt.Errorf("continued webpage movement did not extend native controls")
							return
						}
						time.Sleep(20 * time.Millisecond)
					}
					mygo.RunOnMain(func() {
						driver.MoveTo(ui.Point{X: 580, Y: 200})
						settled(driver)
						if driver.WebViewAt(ui.Point{X: 580, Y: 10}) != nil {
							result = fmt.Errorf("stage webview covered the window drag strip")
							return
						}
						progress, ok := driver.Find("Progress")
						if !ok || driver.WebViewAt(ui.Point{X: progress.X + progress.W/2, Y: progress.Y + progress.H/2}) != nil {
							result = fmt.Errorf("stage webview covered the native progress bar after hovering")
							return
						}
						play, ok := driver.Find("Play/Pause")
						if !ok || driver.WebViewAt(ui.Point{X: play.X + play.W/2, Y: play.Y + play.H/2}) != nil {
							result = fmt.Errorf("stage webview covered the native play button after hovering")
							return
						}
						// Attach 从播放状态开始，暂停后切换样式和定位，不依赖播放时钟推进。
						if err := driver.Click("Play/Pause"); err != nil || a.pl.Playing() {
							result = fmt.Errorf("native play control did not pause playback: %v", err)
							return
						}
						rect, ok := driver.Find("More")
						if !ok || driver.WebViewAt(ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}) != nil {
							result = fmt.Errorf("stage webview covered native style menu")
							return
						}
						if driver.WebViewAt(ui.Point{X: 580, Y: 200}) == nil {
							result = fmt.Errorf("native controls blocked the middle of the stage")
							return
						}
						if a.npWindowTheme != mygo.ThemeLight {
							result = fmt.Errorf("light stage window buttons: theme %v, background %v", a.npWindowTheme, a.stagePalette.ink.bg)
							return
						}
						if err := clickNPMore(driver, "Stage Style"); err != nil {
							result = err
							return
						}
						if driver.WebViewAt(ui.Point{X: 150, Y: 200}) != nil || driver.WebViewAt(ui.Point{X: 580, Y: 200}) != a.stageWeb.view || driver.WebViewAt(ui.Point{X: 1050, Y: 200}) != a.stageWeb.view {
							result = fmt.Errorf("stage webpage input did not follow the side panel")
							return
						}
						// 收起前一组，让场景卡片进入可点击区域，不依赖上方有几行样式。
						if err := driver.Click("Beat-driven"); err != nil {
							result = err
							return
						}
						settled(driver)
						if err := driver.Click("Monet"); err != nil {
							result = err
							return
						}
						driver.Frame()
						if a.stageStyleFor(a.pl.Current()) != "monet" {
							result = fmt.Errorf("style panel left stage style at %q", a.stageStyleFor(a.pl.Current()))
							return
						}
					})
					if result != nil {
						return
					}
					for {
						mygo.RunOnMain(func() { driver.Frame() })
						val, e := view.Page().EvalContext(ctx, `!!document.querySelector('[data-visualizer-style=monet]:not([inert])')`)
						if val == true {
							break
						}
						if ctx.Err() != nil {
							info, _ := view.Page().EvalContext(ctx, `JSON.stringify([...document.querySelectorAll('[data-visualizer-style]')].map(e=>[e.dataset.visualizerStyle,e.inert]))`)
							result = fmt.Errorf("native style change did not reach renderer: %v, setting %q, last %q, forced %v, layers %v", e, a.stageStyleFor(a.pl.Current()), a.stageWeb.last.style, a.stageWeb.force, info)
							return
						}
						time.Sleep(40 * time.Millisecond)
					}
					mygo.RunOnMain(func() {
						for _, label := range []string{"Background", "Common", "Adjust", "Style settings"} {
							if result = driver.Click(label); result != nil {
								return
							}
						}
					})
					if result != nil {
						return
					}
					for {
						val, err := view.Page().EvalContext(ctx, `!!document.querySelector('aside.options nav button')`)
						if val == true {
							break
						}
						if ctx.Err() != nil {
							result = fmt.Errorf("style settings did not open: %v", err)
							return
						}
						time.Sleep(40 * time.Millisecond)
					}
					if _, err := view.Page().EvalContext(ctx, `document.querySelector('aside.options nav button:nth-child(2)').click()`); err != nil {
						result = err
						return
					}
					// 点击通用背景的开关，本地桥只能更新试用草稿。
					for {
						val, err := view.Page().EvalContext(ctx, `(() => { const control = document.querySelector('aside.options [role=switch]'); if (!control) return false; control.click(); return true; })()`)
						if val == true {
							break
						}
						if ctx.Err() != nil {
							result = fmt.Errorf("common background controls did not render: %v", err)
							return
						}
						time.Sleep(35 * time.Millisecond)
					}
					for {
						var saved bool
						mygo.RunOnMain(func() {
							driver.Frame()
							var tuning struct{ DisableVignette bool }
							_ = json.Unmarshal(a.stageLookFor(a.pl.Current()).Tunings["bg:common"], &tuning)
							saved = tuning.DisableVignette && a.settings.StageTunings["bg:common"] == nil
						})
						if saved {
							break
						}
						if ctx.Err() != nil {
							result = fmt.Errorf("common background switch did not reach settings")
							return
						}
						time.Sleep(35 * time.Millisecond)
					}
					if png, err := view.CapturePage(); err == nil && len(png) > 0 {
						if err := os.WriteFile(filepath.Join(dir, "stage-background-settings-light.png"), png, 0644); err != nil {
							result = err
							return
						}
					} else {
						result = fmt.Errorf("empty background settings screenshot: %v", err)
						return
					}
					if _, err := view.Page().EvalContext(ctx, `document.querySelector('aside.options nav button:last-child').click()`); err != nil {
						result = err
						return
					}
					_, err := view.Page().EvalContext(ctx, `fetch('../action/'+location.hash.slice(1),{method:'POST',body:JSON.stringify({action:'seek',instance:Number(new URLSearchParams(location.search).get('instance')),epoch:1,value:8})}).then(r=>r.status)`)
					if err != nil {
						result = err
						return
					}
					for {
						mygo.RunOnMain(func() { driver.Frame() })
						pos, err := view.Page().EvalContext(ctx, `window.ohStage.position()`)
						if pos == float64(8) {
							break
						}
						if ctx.Err() != nil {
							result = fmt.Errorf("seek did not return through the host: %v, %v", pos, err)
							return
						}
						time.Sleep(40 * time.Millisecond)
					}
					mygo.RunOnMain(func() {
						if result = driver.Click("Apply to this song"); result != nil {
							return
						}
						a.setStageFullScreen(true)
						if !a.win.IsFullScreen() {
							result = fmt.Errorf("stage did not enter the operating-system full screen")
							return
						}
						a.setStageFullScreen(false)
						if a.win.IsFullScreen() {
							result = fmt.Errorf("stage did not restore the window after full screen")
							return
						}
						driver.SetDark(true)
						if a.npWindowTheme != mygo.ThemeDark {
							result = fmt.Errorf("changing the desktop theme did not update the stage title bar")
							return
						}
						driver.SetDark(false)
						tr := a.pl.Current()
						driver.SetPreferences(ui.Preferences{ReduceMotion: true})
						a.pl.Seek(24 * time.Second)
						settled(driver)
						// 模拟暂停在间奏时热评才返回，沿用评论页的刷新信号。
						cs := a.commentsFor(tr)
						cs.loaded = true
						cs.list = []music.Comment{{ID: "one", Author: "Listener", Text: "A quiet moment by the sea.", Likes: 12}}
						bump(cs.rev)
						settled(driver)
						if _, ok := driver.Find("View Comments"); !ok || driver.WebViewAt(ui.Point{X: 580, Y: 200}) != nil {
							result = fmt.Errorf("quiet comment did not hide the stage webpage")
							return
						}
						var frame bytes.Buffer
						if err := png.Encode(&frame, driver.Image()); err != nil {
							result = err
							return
						}
						if err := os.WriteFile(filepath.Join(dir, "stage-host-quiet-light.png"), frame.Bytes(), 0644); err != nil {
							result = err
							return
						}
						a.pl.Seek(8 * time.Second)
						settled(driver)
						if _, ok := driver.Find("View Comments"); ok || driver.WebViewAt(ui.Point{X: 580, Y: 200}) != a.stageWeb.view {
							result = fmt.Errorf("leaving an interlude did not restore the stage webpage")
							return
						}
						a.pl.Seek(24 * time.Second)
						settled(driver)
						if err := driver.Click("View Comments"); err != nil {
							result = err
							return
						}
						// 间奏热评打开右栏，只有真正切到歌词页才卸载网页并恢复深色标题栏。
						settled(driver)
						if a.npPane.Peek() != paneStage || a.npDrawer.Peek() != paneComments || !a.webStageVisible() {
							result = fmt.Errorf("quiet comment did not open the comments drawer on the stage")
							return
						}
						a.pl.Seek(8 * time.Second)
						settled(driver)
						if driver.WebViewAt(ui.Point{X: 580, Y: 200}) != a.stageWeb.view || driver.WebViewAt(ui.Point{X: 1050, Y: 200}) != nil {
							result = fmt.Errorf("stage webpage input overlapped the comments drawer")
							return
						}
						if result = driver.Click("Lyrics"); result != nil {
							return
						}
						settled(driver)
						if a.npPane.Peek() != paneLyrics || a.npDrawer.Peek() != 0 || a.npWindowTheme != mygo.ThemeDark {
							result = fmt.Errorf("switching to lyrics did not dismiss comments and restore the dark title bar")
							return
						}
						if a.stageWeb.open || a.stageWeb.view != nil {
							result = fmt.Errorf("stage webpage remained after leaving the stage")
						}
					})
				}()
			})
			if err := mygo.App.Run(); err != nil {
				result = err
			}
			return
		}
		origin := stageOrigin
		if source := os.Getenv("MM_STAGE_REFERENCE"); source != "" {
			if _, err := os.Stat(filepath.Join(source, "mygo", "index.html")); err != nil {
				result = err
				return
			}
			origin = "stagebaseline://localhost"
			if err := mygo.Protocol.HandleFunc("stagebaseline", func(w http.ResponseWriter, r *http.Request) {
				switch filepath.Ext(r.URL.Path) {
				case ".js":
					w.Header().Set("Content-Type", "text/javascript")
				case ".css":
					w.Header().Set("Content-Type", "text/css")
				case ".woff2":
					w.Header().Set("Content-Type", "font/woff2")
				case ".html":
					w.Header().Set("Content-Type", "text/html")
				}
				data, err := os.ReadFile(filepath.Join(source, filepath.FromSlash(strings.TrimPrefix(r.URL.Path, "/"))))
				if err != nil {
					http.NotFound(w, r)
					return
				}
				_, _ = w.Write(data)
			}); err != nil {
				result = err
				return
			}
		}
		mygo.App.WhenReady(func() {
			width, height := 1200, 800
			if os.Getenv("MM_STAGE_MOTION") == "1" {
				width, height = 900, 640
			}
			if os.Getenv("MM_STAGE_PERF") != "" {
				width, height = 1750, 1160
			}
			if raw := os.Getenv("MM_STAGE_WIDTH"); raw != "" {
				var err error
				width, err = strconv.Atoi(raw)
				if err == nil {
					height, err = strconv.Atoi(os.Getenv("MM_STAGE_HEIGHT"))
				}
				if err != nil || width < 300 || height < 300 {
					result = fmt.Errorf("invalid capture dimensions")
					mygo.App.Quit()
					return
				}
			}
			// Windows 会把隐藏宿主的子 WebView 一并停画。与视频导出一样让页面直接占用隐藏窗口。
			view := mygo.NewWindow(mygo.WindowOptions{
				Title: "Stage frame test", Hidden: true, SkipTaskbar: true, Width: width, Height: height, UseContentSize: true,
				URL:  origin + "/mygo/index.html?obs=1",
				Page: mygo.PageOptions{Untrusted: true, Session: mygo.NewEphemeralSession(), BackgroundThrottling: mygo.ThrottlingOff},
			})
			if view == nil {
				result = fmt.Errorf("no hidden host")
				mygo.App.Quit()
				return
			}
			go func() {
				defer mygo.App.Quit()
				page := view.Page()
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
				defer cancel()
				startup := time.Now().Add(20 * time.Second)
				for {
					value, err := page.EvalContext(ctx, `Boolean(window.ohStage)`)
					if err == nil && value == true {
						break
					}
					if time.Now().After(startup) || ctx.Err() != nil {
						info, _ := page.EvalContext(ctx, `[location.href,document.title,document.body.innerText.slice(0,150),document.readyState]`)
						result = fmt.Errorf("renderer startup: %v, %v, %v", value, err, info)
						return
					}
					time.Sleep(100 * time.Millisecond)
				}
				// 模组有自己的异常处理，启动失败时外层容器和背景仍可能正常显示。
				if _, err := page.EvalContext(ctx, `(() => {
					const root = document.documentElement;
					const fail = message => { root.dataset.stageError ||= String(message); };
					window.addEventListener('error', e => fail(e.message));
					window.addEventListener('unhandledrejection', e => fail(e.reason));
					const log = console.error;
					console.error = (...args) => { fail(args.join(' ')); log(...args); };
				})()`); err != nil {
					result = err
					return
				}
				song := a.pl.Current()
				scene := map[string]any{"epoch": 1, "seed": "tide", "mode": "fume", "bg": "latent", "title": song.Name, "artist": song.ArtistNames(), "duration": 42, "light": false, "subtitle": true, "lang": "zh-CN", "lines": webLines(fixture), "fontScale": 1,
					"theme": map[string]any{"name": "Tide", "fontStyle": "serif", "backgroundColor": "#152333", "primaryColor": "#fff5da", "secondaryColor": "#a4c3d4", "accentColor": "#f8ba62", "animationIntensity": "normal"}}
				if os.Getenv("MM_STAGE_COVER") == "1" {
					var encoded bytes.Buffer
					if err := png.Encode(&encoded, coverImage(s.Hex("#a04e37"), s.Hex("#2f799e"))); err != nil {
						result = err
						return
					}
					scene["cover"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(encoded.Bytes())
				}
				for _, style := range stageStyles {
					mode := style.id
					if mode == "" {
						mode = "classic"
					}
					if filter := os.Getenv("MM_STAGE_MODES"); filter != "" && !slices.Contains(strings.Split(filter, ","), mode) {
						continue
					}
					if origin != stageOrigin && !(mode == "classic" || mode == "fume" || mode == "cadenza" || mode == "partita") {
						continue
					}
					scene["mode"] = mode
					raw, _ := json.Marshal(scene)
					if _, err := page.EvalContext(ctx, "ohStage.update("+string(raw)+`,{epoch:1,pos:15.9,rate:1,playing:false})`); err != nil {
						result = fmt.Errorf("%s: %w", mode, err)
						return
					}
					deadline := time.Now().Add(12 * time.Second)
					for {
						// 确认旧层离场，重型场景还须在自己的样式层完成画布初始化。
						val, err := page.EvalContext(ctx, `(() => {
							const layers = document.querySelectorAll('[data-visualizer-style]');
							const layer = layers[0];
							if (layers.length !== 1 || layer.dataset.visualizerStyle !== '`+mode+`' || !layer.childElementCount) return false;
							if (`+strconv.FormatBool(origin == stageOrigin)+` && (document.documentElement.dataset.held !== '1' || layer.querySelector('[data-picture-arriving]'))) return false;
							const canvas = ['machi','metaphor','lumiere','hanabi','sonnet','tempera','nebbia','diorama','fume','cadenza','mod:visualizer52hz:rings','mod:sweet-lyrics:sweet-lyrics'];
							return !canvas.includes(layer.dataset.visualizerStyle) || !!layer.querySelector('canvas');
						})()`)
						if err != nil {
							result = err
							return
						}
						if val == true {
							break
						}
						if time.Now().After(deadline) {
							diagnostic, _ := page.EvalContext(ctx, `JSON.stringify({layers:[...document.querySelectorAll('[data-visualizer-style]')].map(el=>[el.dataset.visualizerStyle,el.querySelectorAll('canvas').length]),text:document.body.innerText,reason:document.documentElement.dataset.stageError,log:window.stageDiagnostics})`)
							result = fmt.Errorf("%s empty renderer %v", mode, diagnostic)
							return
						}
						time.Sleep(50 * time.Millisecond)
					}
					if origin != stageOrigin {
						// 对照版没有暂停标记，仍需给样式的入场动画留时间。
						time.Sleep(600 * time.Millisecond)
					}
					if failure, err := page.EvalContext(ctx, `document.documentElement.dataset.stageError || ''`); err != nil || failure != "" {
						result = fmt.Errorf("%s renderer error: %v, %v", mode, failure, err)
						return
					}
					png, err := view.CapturePage()
					if err != nil || len(png) < 500 {
						result = fmt.Errorf("%s capture %d bytes: %v", mode, len(png), err)
						return
					}
					if err = os.WriteFile(filepath.Join(dir, strings.ReplaceAll(mode, ":", "-")+".png"), png, 0644); err != nil {
						result = err
						return
					}
					if origin == stageOrigin && mode == "classic" {
						if result = checkStaticCommonBackground(ctx, page, view, scene); result != nil {
							return
						}
					}
					if origin == stageOrigin && (mode == "fume" || mode == "cadenza") {
						if err := checkStageReading(ctx, page, mode, scene); err != nil {
							result = err
							return
						}
					}
					if os.Getenv("MM_STAGE_SPECIAL") == "1" && mode == "cadenza" {
						lines := webLines(fixture)
						empty := []stageWebLine{}
						type sample struct {
							name    string
							lines   []stageWebLine
							loading bool
						}
						presets := []sample{
							{"verse", lines, false}, {"instrumental", empty, false}, {"loading", empty, true},
						}
						chorus := slices.Clone(lines)
						chorus[2].Chorus = true
						presets = append(presets, sample{"chorus", chorus, false})
						rapid := []stageWebLine{{Text: "风", Start: 16, End: 16.08, Timed: true, Words: []stageWebWord{{"风", 16, 16.08}}}, {Text: "潮", Start: 16.08, End: 16.22, Timed: true, Words: []stageWebWord{{"潮", 16.08, 16.22}}}}
						presets = append(presets, sample{"rapid", rapid, false})
						for _, preset := range presets {
							scene["lines"], scene["loading"] = preset.lines, preset.loading
							data, _ := json.Marshal(scene)
							at := 15.9
							if preset.name == "rapid" {
								at = 16.04
							}
							_, err := page.EvalContext(ctx, fmt.Sprintf("ohStage.update(%s,{epoch:1,pos:%f,rate:1,playing:false})", data, at))
							if err != nil {
								result = err
								return
							}
							time.Sleep(500 * time.Millisecond)
							pixels, err := view.CapturePage()
							if err != nil {
								result = err
								return
							}
							if err = os.WriteFile(filepath.Join(dir, "cadenza-"+preset.name+".png"), pixels, 0644); err != nil {
								result = err
								return
							}
						}
						scene["lines"], scene["loading"] = lines, false
					}
					if os.Getenv("MM_STAGE_PERF") != "" {
						_, err := page.EvalContext(ctx, `ohStage.update(null,{epoch:1,pos:13,rate:1,playing:true})`)
						if err != nil {
							result = err
							return
						}
						metrics, err := page.EvalContext(ctx, `new Promise(resolve=>{let times=[],last=0;const start=performance.now();function tick(now){if(last && now-start>350)times.push(now-last);last=now;if(times.length<120){requestAnimationFrame(tick);return}times.sort((a,b)=>a-b);let gl=document.createElement('canvas').getContext('webgl');let ext=gl?.getExtension('WEBGL_debug_renderer_info');resolve({p50:times[60],p95:times[114],p99:times[118],renderer:ext?gl.getParameter(ext.UNMASKED_RENDERER_WEBGL):'unknown',width:innerWidth,height:innerHeight,dpi:devicePixelRatio})}requestAnimationFrame(tick)})`)
						if err != nil {
							result = err
							return
						}
						_, err = page.EvalContext(ctx, `ohStage.update(null,{epoch:1,pos:15.9,rate:1,playing:false})`)
						if err != nil {
							result = err
							return
						}
						b, _ := json.MarshalIndent(metrics, "", "  ")
						if err = os.WriteFile(filepath.Join(dir, strings.ReplaceAll(mode, ":", "-")+"-performance.json"), b, 0644); err != nil {
							result = err
							return
						}
					}
					if os.Getenv("MM_STAGE_BACKGROUNDS") == "1" && mode == "classic" {
						for _, bg := range stageBackgrounds {
							scene["bg"] = bg.id
							if bg.id == "url" {
								scene["url"] = webpageURL
							}
							raw, _ := json.Marshal(scene)
							_, err := page.EvalContext(ctx, "ohStage.update("+string(raw)+`,{epoch:1,pos:15.9,rate:1,playing:true})`)
							if err != nil {
								result = err
								return
							}
							until := time.Now().Add(6 * time.Second)
							for {
								ok, e := page.EvalContext(ctx, `[...document.querySelectorAll('[data-visualizer-background]')].some(el=>el.dataset.visualizerBackground==='`+bg.id+`' && !el.inert)`)
								if e != nil {
									result = e
									return
								}
								if ok == true {
									break
								}
								if time.Now().After(until) {
									result = fmt.Errorf("background did not switch to %s", bg.id)
									return
								}
								time.Sleep(60 * time.Millisecond)
							}
							time.Sleep(750 * time.Millisecond)
							if bg.id == "url" {
								got, err := page.EvalContext(ctx, `document.querySelector('[data-visualizer-background=url] iframe')?.sandbox.value`)
								if err != nil || got != "allow-scripts" {
									result = fmt.Errorf("background iframe sandbox: %v, %v", got, err)
									return
								}
							}
							data, err := view.CapturePage()
							if err != nil {
								result = err
								return
							}
							if err = os.WriteFile(filepath.Join(dir, "background-"+bg.id+".png"), data, 0644); err != nil {
								result = err
								return
							}
						}
						_, err := page.EvalContext(ctx, `ohStage.update(null,{epoch:1,pos:15.9,rate:1,playing:false})`)
						if err != nil {
							result = err
							return
						}
						scene["bg"] = "latent"
					}
					if os.Getenv("MM_STAGE_SIZES") == "1" && mode == "fume" {
						// 隐藏的原生窗口不会布局响应 SetSize，尺寸必须在进程创建时设置。
						for _, scale := range []float64{1, 1.25, 1.5} {
							page.SetZoomFactor(scale)
							for _, phase := range []string{"normal", "reduced"} {
								scene["reduced"] = phase == "reduced"
								snapshot, _ := json.Marshal(scene)
								if _, err := page.EvalContext(ctx, "ohStage.update("+string(snapshot)+`,{epoch:1,pos:15.9,rate:1,playing:false})`); err != nil {
									result = err
									return
								}
								time.Sleep(350 * time.Millisecond)
								data, err := view.CapturePage()
								if err != nil {
									result = err
									return
								}
								file := fmt.Sprintf("%s-%dx%d-%d-%s.png", mode, width, height, int(scale*100), phase)
								if err = os.WriteFile(filepath.Join(dir, file), data, 0644); err != nil {
									result = err
									return
								}
							}
						}
					}
					if os.Getenv("MM_STAGE_MOTION") == "1" {
						if err := captureStageMotion(ctx, page, view, dir, mode, scene); err != nil {
							result = err
							return
						}
					}
					if origin == stageOrigin && slices.Contains([]string{"classic", "partita", "cadenza", "fume", "nebbia", "mod:visualizer52hz:rings", "mod:iron-time:iron-time"}, mode) {
						// 逐个测主打主题和曾在暂停时空白的样式，防止只有循环最后一项接受暂停验收。
						if result = checkStagePause(ctx, page, view, mode); result != nil {
							return
						}
					}
				}
			}()
		})
		if err := mygo.App.Run(); err != nil {
			result = err
		}
	})
	if result != nil {
		t.Fatal(result)
	}
}

func checkStagePause(ctx context.Context, page *mygo.Page, view *mygo.Window, label string) error {
	// 背景淡入用的是浏览器合成动画，可能比歌词的帧时钟更晚结束。
	until := time.Now().Add(8 * time.Second)
	for {
		stopped, err := page.EvalContext(ctx, `document.documentElement.dataset.held === '1' && !document.getAnimations().some(a => a.playState === 'running' && Number.isFinite(a.effect?.getComputedTiming().endTime))`)
		if err != nil {
			return err
		}
		if stopped == true {
			break
		}
		if time.Now().After(until) {
			return fmt.Errorf("%s did not settle after pause", label)
		}
		time.Sleep(50 * time.Millisecond)
	}
	before, err := page.EvalContext(ctx, `ohStage.frames()`)
	if err != nil {
		return err
	}
	first, err := view.CapturePage()
	if err != nil {
		return err
	}
	time.Sleep(10 * time.Second)
	after, err := page.EvalContext(ctx, `ohStage.frames()`)
	if err != nil {
		return err
	}
	second, err := view.CapturePage()
	if err != nil || before != after || len(first) == 0 || !bytes.Equal(first, second) {
		return fmt.Errorf("%s paused renderer kept drawing: %v to %v, capture %v", label, before, after, err)
	}
	return nil
}

// 静态通用背景以前会同时丢失图形和暗角；在页面上逐项确认两层独立显隐。
func checkStaticCommonBackground(ctx context.Context, page *mygo.Page, view *mygo.Window, scene map[string]any) error {
	common := make(map[string]any, len(scene))
	for k, v := range scene {
		common[k] = v
	}
	// 宿主只在换歌、换词等场景发送歌词。调背景时不重新触发异步分词和排版。
	delete(common, "lines")
	common["bg"], common["reduced"] = "common", true
	clock := `,{epoch:1,pos:15.9,rate:1,playing:false})`
	for _, settings := range []struct{ hideShapes, hideVignette bool }{{true, false}, {false, true}, {true, true}, {}} {
		common["bgTuning"] = map[string]bool{"disableGeometricBackground": settings.hideShapes, "disableVignette": settings.hideVignette}
		data, err := json.Marshal(common)
		if err != nil {
			return err
		}
		if _, err := page.EvalContext(ctx, "ohStage.update("+string(data)+clock); err != nil {
			return err
		}
		probe := fmt.Sprintf(`(() => {
			const layer=document.querySelector('[data-visualizer-background=common]:not([inert])');
			if (!layer) return false;
			const shapes=layer.querySelector('[data-common-shapes]');
			const vignette=[...layer.querySelectorAll('[style*="radial-gradient"]')].find(el=>
				!el.hasAttribute('data-common-shapes') && el.style.backgroundImage.includes('40%%'));
			const visible=el => !!el && el.getBoundingClientRect().width > 0 && getComputedStyle(el).backgroundImage !== 'none';
			return visible(shapes)===%t && visible(vignette)===%t;
		})()`, !settings.hideShapes, !settings.hideVignette)
		until := time.Now().Add(4 * time.Second)
		for {
			ok, err := page.EvalContext(ctx, probe)
			if err != nil {
				return err
			}
			if ok == true {
				break
			}
			if time.Now().After(until) {
				return fmt.Errorf("static common background did not honor hideShapes=%t, hideVignette=%t", settings.hideShapes, settings.hideVignette)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	if err := checkStagePause(ctx, page, view, "static common background"); err != nil {
		return err
	}
	data, err := json.Marshal(scene)
	if err != nil {
		return err
	}
	_, err = page.EvalContext(ctx, "ohStage.update("+string(data)+clock)
	return err
}

// 用真实舞台检查同一词里的字素推进和降低动效的排版，正向与倒拖使用相同时间锚点。
func checkStageReading(ctx context.Context, page *mygo.Page, mode string, scene map[string]any) error {
	const sample = "潮声入梦"
	if mode == "fume" {
		software, err := page.EvalContext(ctx, `document.documentElement.dataset.software === '1'`)
		if err != nil {
			return err
		}
		if software != true {
			if os.Getenv("MM_STAGE_REQUIRE_SOFTWARE") == "1" {
				return fmt.Errorf("software rendering was requested but WebView used hardware")
			}
			return nil
		}
	}
	testScene := make(map[string]any, len(scene))
	for key, value := range scene {
		testScene[key] = value
	}
	testScene["reduced"] = true
	testScene["lines"] = []stageWebLine{{Text: sample, Start: 13, End: 17, Timed: true,
		Words: []stageWebWord{{Text: sample, Start: 13, End: 17}}},
		{Text: "天色微明", Start: 24, End: 29, Timed: true, Words: []stageWebWord{{Text: "天色微明", Start: 24, End: 29}}}}
	data, err := json.Marshal(testScene)
	if err != nil {
		return err
	}
	var position string
	for i, step := range []struct {
		sec  float64
		word string
	}{{13.25, "潮"}, {14.25, "声"}, {13.25, "潮"}} {
		next := "null"
		if i == 0 {
			next = string(data)
		}
		if _, err := page.EvalContext(ctx, fmt.Sprintf("ohStage.update(%s,{epoch:1,pos:%f,rate:1,playing:false})", next, step.sec)); err != nil {
			return err
		}
		var script string
		if mode == "fume" {
			script = `(() => {const box=[...document.querySelectorAll('[data-visualizer-style=fume] div')].find(e=>e.textContent==='潮声入梦' && e.children.length===4 && e.firstElementChild?.tagName==='SPAN');
				const stamp=box?.parentElement.querySelector('i');const active=box && [...box.children].find(e=>e.style.color==='rgb(248, 186, 98)');
				return active && stamp?.style.display==='block' && stamp.offsetLeft===box.offsetLeft+active.offsetLeft ? active.textContent : '';})()`
		} else {
			script = `(() => {const node=[...document.querySelectorAll('[data-visualizer-style=cadenza] [aria-hidden=true]')].find(e=>e.style.willChange==='transform' && e.innerText.includes('潮'));
				return node && node.style.transform.includes('rotate(0deg)') ? node.style.transform : '';})()`
		}
		deadline := time.Now().Add(4 * time.Second)
		for {
			raw, err := page.EvalContext(ctx, script)
			if err != nil {
				return err
			}
			value, _ := raw.(string)
			if mode == "fume" && value == step.word || mode == "cadenza" && value != "" {
				if mode == "cadenza" {
					if position != "" && position != value {
						return fmt.Errorf("reduced-motion word moved within the line at %.2f: %q to %q", step.sec, position, value)
					}
					position = value
				}
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("%s reading at %.2f: got %q, expected %s", mode, step.sec, value, step.word)
			}
			time.Sleep(30 * time.Millisecond)
		}
	}
	data, err = json.Marshal(scene)
	if err != nil {
		return err
	}
	_, err = page.EvalContext(ctx, "ohStage.update("+string(data)+`,{epoch:1,pos:15.9,rate:1,playing:false})`)
	return err
}

func captureStageMotion(ctx context.Context, page *mygo.Page, view *mygo.Window, dir, mode string, scene map[string]any) error {
	folder := filepath.Join(dir, strings.ReplaceAll(mode, ":", "-"))
	if err := os.MkdirAll(folder, 0755); err != nil {
		return err
	}
	claim := map[string]bool{"classic": true, "fume": true, "cadenza": true, "partita": true}[mode]
	frames := 18
	if claim {
		frames = 72
	}
	start := 13.0
	// 另开一段从预卷到换句，锚点之间由原版动画循环真实连续播放。
	if _, err := page.EvalContext(ctx, fmt.Sprintf("ohStage.update(null,{epoch:1,pos:%f,rate:1,playing:true})", start-.35)); err != nil {
		return err
	}
	time.Sleep(350 * time.Millisecond)
	started := time.Now()
	var timeline []float64
	for i := 0; i < frames; i++ {
		target := started.Add(time.Duration(i) * time.Second / 12)
		if d := time.Until(target); d > 0 {
			time.Sleep(d)
		}
		current, err := page.EvalContext(ctx, `ohStage.position()`)
		if err != nil {
			return err
		}
		seconds, ok := current.(float64)
		if !ok {
			return fmt.Errorf("invalid clock %v", current)
		}
		timeline = append(timeline, seconds)
		png, err := view.CapturePage()
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(folder, fmt.Sprintf("frame-%03d.png", i)), png, 0644); err != nil {
			return err
		}
		if seconds-start >= float64(frames)/12 {
			break
		}
	}
	times, _ := json.Marshal(timeline)
	if err := os.WriteFile(filepath.Join(folder, "timeline.json"), times, 0644); err != nil {
		return err
	}
	for _, ms := range []int{12900, 13009, 13010, 13011, 14600, 15900, 17789, 17790, 17791, 18190, 26000, 33849, 33850, 34700, 36100, 39100} {
		if !claim && ms != 15900 {
			continue
		}
		_, err := page.EvalContext(ctx, fmt.Sprintf("ohStage.update(null,{epoch:1,pos:%.3f,rate:1,playing:false})", float64(ms)/1000))
		if err != nil {
			return err
		}
		time.Sleep(100 * time.Millisecond)
		png, err := view.CapturePage()
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(folder, fmt.Sprintf("at-%05d.png", ms)), png, 0644); err != nil {
			return err
		}
	}
	return nil
}

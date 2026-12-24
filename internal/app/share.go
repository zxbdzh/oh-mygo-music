package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
	"mygo-music/internal/sharecard"
)

type shareDraft struct {
	open                    *ui.Signal[bool]
	track                   music.Track
	position                time.Duration
	current                 bool
	loading                 bool
	loadError               error
	lines                   []lyrics.Line
	selected                map[int]bool
	selectionAnchor         int
	hasSelectionAnchor      bool
	loadSerial              int
	cover                   image.Image
	coverLoading            bool
	coverError              error
	timingReliable          bool
	display                 lyricDisplayCache
	renderSerial            int
	rendering               bool
	renderError             error
	preview                 *ui.Bitmap
	png                     []byte
	pngURL                  string
	exporting               bool
	status                  string
	onlineMode              string
	cardOnline              bool
	onlineQuality           string
	onlineURL               string
	onlineID                string
	onlineRequestKey        string
	onlineRequestSnapshot   string
	onlinePublishedSnapshot string
	onlineRevision          uint64
	onlinePublishedRevision uint64
	onlinePublishing        bool
	onlineError             error
	backgroundTask          *backgroundTask
	metadata                *shareMetadata
	shareClient             *shareClient
	cardSnapshot            *sharecard.Card
	presentation            *sharePresentation
	shareCover              []byte
	clipStart, clipEnd      time.Duration
	clipHead                time.Duration
	clipPreview             *player.ClipPreview
	clipPreviewCancel       context.CancelFunc
	clipPreviewLoading      bool
	clipPreviewActive       bool
	clipPreviewSerial       int
	// thumbs 是模板缩略图栏的状态：按模板 id 记一张图，capacity 记放不下的模板。
	thumbs        map[string]*ui.Bitmap
	thumbCapacity map[string]bool
	// thumbFill 是正在跑的缩略图填充；nil 表示没有填充在途。
	thumbFill *thumbFill
	// qr 是拖动后二维码在卡片上的比例位置；nil 表示沿用模板原位。
	qr           *sharecard.QRPlacement
	qrGeneration int // 松开拖动后换一个拖动节点，避免旧偏移回弹
	qrDrag       ui.Point
	qrRect       image.Rectangle // 当前预览 PNG 里二维码块的像素位置
	qrRectOK     bool
}

type sharePresentation struct {
	template        string
	square          bool
	hideTranslation bool
	// 四个外观开关全局一套，换模板不改变它们；零值即默认。
	palette   string
	font      string
	alignment string
	textSize  string
	lyrics    lyrics.DisplayOptions
}

func (a *app) sharePresentation(draft *shareDraft) *sharePresentation {
	if draft.presentation == nil {
		draft.presentation = &sharePresentation{
			template: a.settings.CardTemplate, square: a.settings.CardSquare,
			hideTranslation: a.settings.HideCardTranslation,
			palette:         a.settings.CardPalette, font: a.settings.CardFont,
			alignment: a.settings.CardAlignment, textSize: a.settings.CardTextSize,
			lyrics: a.lyricOptions(&draft.track, a.settings.HideCardTranslation),
		}
	}
	return draft.presentation
}

// appearance 把四个开关写进渲染用的卡片，四个开关的取值与 sharecard 的常量同形。
func (p *sharePresentation) appearance(card *sharecard.Card) {
	card.Palette, card.Font = sharecard.CardPalette(p.palette), sharecard.CardFont(p.font)
	card.Alignment, card.TextSize = sharecard.CardAlignment(p.alignment), sharecard.CardTextSize(p.textSize)
}

// qrPlacement 把草稿里的二维码位置交给渲染；nil 时各模板使用原来的角落。
func (draft *shareDraft) qrPlacement() sharecard.QRPlacement {
	if draft.qr == nil {
		return sharecard.QRPlacement{}
	}
	return *draft.qr
}

func (draft *shareDraft) clipRange() (time.Duration, time.Duration, bool) {
	if draft.clipEnd > draft.clipStart {
		return draft.clipStart, draft.clipEnd, true
	}
	return shareClipRange(draft.lines, draft.selected, draft.track.Length(), draft.timingReliable)
}

func (a *app) openShare(track music.Track) {
	if track.Source == "" && a.library != nil {
		track.Source = a.library.id
	}
	track.Artists = slices.Clone(track.Artists)
	// 同一首歌再次打开时接回上次的草稿：已生成的链接、后台任务和编辑选择都还在，
	// 不必重新点「生成收听链接」，任务列表也不会堆出重复条目。
	if old := a.sharing; old != nil && old.track.ID == track.ID && old.track.Source == track.Source {
		a.stopSharePreview(old)
		ensureSignal(&old.open).Set(true)
		if task := old.backgroundTask; task != nil && !task.removed {
			task.open = func() { a.openBackgroundShare(old) }
		} else {
			// 任务已被清除后不能再把它当作可复制的发布结果。
			old.backgroundTask, old.metadata, old.shareClient, old.shareCover = nil, nil, nil, nil
		}
		a.sharing = old
		a.requestShareRender()
		return
	}
	if a.sharing != nil {
		a.stopSharePreview(a.sharing)
		a.sharing.closeSheet()
	}
	draft := &shareDraft{
		open: ui.NewSignal(true), track: track, selected: make(map[int]bool),
		onlineMode: "full", onlineQuality: a.settings.Quality,
		cardOnline: strings.TrimSpace(a.settings.ShareServerURL) != "",
	}
	if current := a.pl.Current(); current != nil && a.lyricKey(current) == a.lyricKey(&track) {
		// 只用校准位置预选正在显示的句子；导出、在线快照和裁剪仍用来源时间戳。
		draft.current, draft.position = true, a.lyricPosition()
		// 当前队列项已经核实的录音身份必须跟随分享，不能退回目录默认版本。
		if current.PlaybackID != "" {
			draft.track.PlaybackID = current.PlaybackID
		}
	}
	a.sharing = draft
	a.loadShareLyrics(draft)
	a.loadShareCover(draft)
	a.requestShareRender()
}

func (a *app) loadShareLyrics(draft *shareDraft) {
	lib := a.libOf(draft.track.Source)
	answer := a.betterLyricsOverrides.Get(a.betterLyricsSongKey(draft.track))
	if answer == nil {
		if lib == nil {
			draft.loadError = music.ErrUnavailable
			return
		}
		if !lib.can("lyrics") {
			return
		}
	}
	draft.loading, draft.loadError = true, nil
	draft.loadSerial++
	serial, id := draft.loadSerial, draft.track.ID
	fromSource := answer == nil
	go func() {
		// 分享列表项不经过播放器加载流程，必须在这里复用 BetterLyrics 覆盖。
		var err error
		if answer == nil {
			answer, err = lib.src.Lyrics(id)
		}
		lines := lyrics.FromSource(answer)
		a.post(func() {
			// 同一来源同 ID 的重试也必须匹配代次，关闭的草稿不接收旧结果。
			if a.sharing != draft || !ensureSignal(&draft.open).Get() || draft.loadSerial != serial {
				return
			}
			if fromSource && a.libOf(lib.id) == lib {
				a.sourceResult(lib, "Lyrics", err)
			}
			draft.loading, draft.loadError = false, err
			if err == nil {
				draft.lines = lines
				draft.timingReliable = reliableShareTiming(answer, lines)
				if len(draft.selected) == 0 {
					if index := initialShareLine(lines, draft.position, draft.current); index >= 0 {
						draft.selected[index] = true
					}
				}
			}
			a.requestShareRender()
		})
	}()
}

func initialShareLine(lines []lyrics.Line, position time.Duration, current bool) int {
	var valid []int
	for index, line := range lines {
		if strings.TrimSpace(line.Text) != "" && !lyrics.IsCredit(line.Text) {
			valid = append(valid, index)
		}
	}
	if len(valid) == 0 {
		return -1
	}
	if !current || lines[valid[len(valid)-1]].At <= lines[valid[0]].At {
		return valid[0]
	}
	for _, index := range valid {
		if position < lines[index].At || position < lines[index].End {
			return index
		}
	}
	return valid[len(valid)-1]
}

func (a *app) shareLines(draft *shareDraft) []lyrics.Line {
	if len(draft.lines) == 0 {
		return nil
	}
	options := a.lyricOptions(&draft.track, a.settings.HideCardTranslation)
	if draft.presentation != nil {
		options = draft.presentation.lyrics
		options.HideTranslation = draft.presentation.hideTranslation
	}
	cache := &draft.display
	if cache.source != &draft.lines[0] || cache.options != options || cache.count != len(draft.lines) {
		*cache = lyricDisplayCache{source: &draft.lines[0], count: len(draft.lines), options: options, shown: lyrics.Display(draft.lines, options)}
	}
	return cache.shown
}

func (a *app) shareFragment(draft *shareDraft) []sharecard.Line {
	return sharecard.Select(a.shareLines(draft), draft.selected, !a.sharePresentation(draft).hideTranslation)
}

// copyShareLyrics 复制歌词文本，成功返回 true，由触发它的按钮显示对勾。
func (a *app) copyShareLyrics(draft *shareDraft) bool {
	text := sharecard.Text(a.shareFragment(draft))
	if text == "" {
		return false
	}
	if err := copyText(text); err != nil {
		a.say(T("Could not copy lyrics"))
		return false
	}
	return true
}

func (a *app) loadShareCover(draft *shareDraft) {
	if draft.track.Album.ImageURL == "" {
		return
	}
	key := sized(draft.track.Album.ImageURL, 1200)
	load := a.art.hold(key)
	draft.coverLoading, draft.coverError = true, nil
	go func() {
		a.art.load(key, load)
		a.post(func() {
			a.art.letGo(key, load)
			if a.sharing != draft || !ensureSignal(&draft.open).Get() {
				return
			}
			draft.coverLoading, draft.coverError, draft.cover = false, load.err, load.img
			a.requestShareRender()
		})
	}()
}

func (a *app) requestShareRender() {
	draft := a.sharing
	a.requestShareRenderFor(draft)
}

// 迟到的导出结果只刷新自己的任务，不能覆盖后来打开的分享草稿。
func (a *app) shareChanged(draft *shareDraft) {
	if a.sharing == draft {
		bump(a.shareRev)
	}
	if draft.backgroundTask != nil {
		bump(a.tasksRev)
	}
}

func (a *app) requestShareRenderFor(draft *shareDraft) {
	if draft == nil || (!ensureSignal(&draft.open).Get() && draft.backgroundTask == nil) {
		return
	}
	defer a.shareChanged(draft)
	draft.renderSerial++
	draft.png, draft.preview, draft.renderError, draft.pngURL = nil, nil, nil, ""
	draft.qrRect, draft.qrRectOK = image.Rectangle{}, false
	// 内容一变旧缩略图就作废：先换占位，等新的主预览完成后再重算。
	draft.thumbs, draft.thumbCapacity = nil, nil
	draft.stopThumbFill()
	if draft.loading || draft.coverLoading || draft.rendering {
		return
	}
	serial := draft.renderSerial
	revision := draft.onlineRevision
	draft.rendering = true
	cardURL := a.shareCardURL(draft)
	presentation := a.sharePresentation(draft)
	card := sharecard.Card{Title: draft.track.Name, Artist: draft.track.ArtistNames(), URL: cardURL,
		Template: presentation.template, Square: presentation.square, Cover: draft.cover, Lines: a.shareFragment(draft),
		QR: draft.qrPlacement()}
	presentation.appearance(&card)
	if draft.cardSnapshot != nil {
		card = *draft.cardSnapshot
		card.URL = cardURL
	}
	go func() {
		data, err := sharecard.Render(card)
		// 二维码矩形要与这张 PNG 一起生效，预览拖动区域才能对准图片。
		rect, rectOK := card.QRRect()
		a.post(func() {
			if a.sharing != draft && draft.backgroundTask == nil {
				return
			}
			defer a.shareChanged(draft)
			draft.rendering = false
			// 连续操作最多保留一个渲染任务，过期结果只触发最新快照，不回写旧图片。
			if serial != draft.renderSerial || revision != draft.onlineRevision {
				a.requestShareRenderFor(draft)
				return
			}
			draft.renderError = err
			if err == nil {
				draft.preview, draft.renderError = ui.DecodeBitmap(data)
				if draft.renderError == nil {
					draft.png = data
					draft.pngURL = cardURL
					draft.qrRect, draft.qrRectOK = rect, rectOK
				}
			}
			if draft.renderError != nil && draft.backgroundTask != nil {
				draft.backgroundTask.status = T("Online link ready; image unavailable. Open to edit.")
			}
			// 缩略图内容跟着当前卡片走，主预览出图后才开始算。
			a.fillShareThumbs(draft, serial, card, data)
		})
	}()
}

// shareThumb 是一张缩略图的渲染结果；交给主线程前已在后台解码并缩放。
type shareThumb struct {
	id     string
	data   []byte
	bitmap *ui.Bitmap
	err    error
}

// thumbFill 是一次缩略图填充的取消开关；函数不能比较，用指针认出哪一轮还在生效。
type thumbFill struct{ cancel context.CancelFunc }

// stopThumbFill 让还在跑的缩略图填充停下：面板关闭或内容变化后不必再渲染剩下的模板。
func (draft *shareDraft) stopThumbFill() {
	if fill := draft.thumbFill; fill != nil {
		fill.cancel()
		draft.thumbFill = nil
	}
}

// closeSheet 用代码收起分享页，并停掉还在跑的缩略图填充：面板视图没挂载时没人替它取消，
// 剩下的模板会白渲染完。
func (draft *shareDraft) closeSheet() {
	ensureSignal(&draft.open).Set(false)
	draft.stopThumbFill()
}

// renderShareCard 是缩略图的渲染入口，测试替换它来观察填充在途被取消。
var renderShareCard = sharecard.Render

// fillShareThumbs 在主预览完成后按栏内顺序逐张补齐模板缩略图：当前模板在主预览是竖版时
// 直接由主预览缩小得到，其余模板在后台渲染；序号过期的结果一律不写回。
func (a *app) fillShareThumbs(draft *shareDraft, serial int, card sharecard.Card, preview []byte) {
	// 面板已关闭或内容又变了：这次填充整体作废。
	if !ensureSignal(&draft.open).Get() || serial != draft.renderSerial {
		return
	}
	draft.stopThumbFill()
	ctx, cancel := context.WithCancel(context.Background())
	fill := &thumbFill{cancel: cancel}
	draft.thumbFill = fill
	draft.thumbs, draft.thumbCapacity = map[string]*ui.Bitmap{}, map[string]bool{}
	go func() {
		for _, template := range cardTemplates {
			// 面板已关闭或内容已变：剩下的模板不再渲染。
			if ctx.Err() != nil {
				return
			}
			thumb := shareThumb{id: template.id}
			// 主预览是竖版时它就是当前模板的缩略图源，不必再渲染一次。
			if template.id == card.Template && !card.Square && len(preview) > 0 {
				thumb.data = preview
			} else {
				thumbCard := card
				thumbCard.Template, thumbCard.Square = template.id, false
				thumb.data, thumb.err = renderShareCard(thumbCard)
			}
			// 解码和缩放都留在后台，UI 线程只接收现成的位图。
			if thumb.err == nil {
				thumb.bitmap, thumb.err = decodeShareThumb(thumb.data)
				thumb.data = nil
			}
			a.post(func() {
				// 期间内容又变了，或面板已关闭：这一张作废，不写回。
				if ctx.Err() != nil || !ensureSignal(&draft.open).Get() || serial != draft.renderSerial {
					return
				}
				switch {
				case errors.Is(thumb.err, sharecard.ErrCapacity):
					draft.thumbCapacity[thumb.id] = true
				case thumb.err == nil:
					draft.thumbs[thumb.id] = thumb.bitmap
				}
				a.shareChanged(draft)
			})
		}
		// 填充收尾也回到主线程：仍是这一轮时才清掉开关。上下文到收尾回调里才取消，
		// 排在它前面的缩略图回调还要靠它判断自己有没有被叫停。
		a.post(func() {
			defer cancel()
			if draft.thumbFill == fill {
				draft.thumbFill = nil
			}
		})
	}()
}

// decodeShareThumb 把一张卡片 PNG 缩到缩略图的固定尺寸；主预览源图也走这里，
// 两条来源的缩略图清晰度一致。
func decodeShareThumb(data []byte) (*ui.Bitmap, error) {
	source, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	scaled := image.NewRGBA(image.Rect(0, 0, shareThumbWidth, shareThumbHeight))
	xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), source, source.Bounds(), xdraw.Over, nil)
	return ui.NewBitmap(scaled), nil
}

func (a *app) openBackgroundShare(draft *shareDraft) {
	if a.sharing != nil && a.sharing != draft {
		a.stopSharePreview(a.sharing)
		a.sharing.closeSheet()
	}
	// 已提交任务保留独立快照，重新编辑不能反过来改变它的结果或重试参数。
	if !draft.onlinePublishing {
		editor := *draft
		editor.selected = maps.Clone(draft.selected)
		if draft.presentation != nil {
			presentation := *draft.presentation
			editor.presentation = &presentation
		}
		// 位置按值复制，编辑草稿不能反过来改掉已发布快照的二维码。
		if draft.qr != nil {
			qr := *draft.qr
			editor.qr = &qr
		}
		// 任务、交付所需快照与客户端保留给复制/保存动作；编辑后重新发布时会重建。
		editor.cardSnapshot = nil
		editor.rendering, editor.exporting = false, false
		draft = &editor
	}
	ensureSignal(&draft.open).Set(true)
	a.sharing = draft
	a.requestShareRenderFor(draft)
}

func (a *app) shareCardURL(draft *shareDraft) string {
	if !draft.cardOnline {
		return draft.track.URL
	}
	if a.onlineLinkMatchesDraft(draft) {
		return draft.onlineURL
	}
	// 在线卡片尚未发布时不回退到原曲，避免预览和最终导出含义不一致。
	return ""
}

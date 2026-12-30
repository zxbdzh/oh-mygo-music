package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/png"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"mygo-music/internal/i18n"
	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
	"mygo-music/internal/sharecard"
)

// 重点和断行按原歌词行号公开，寄语、落款和日期只用于本机图片。
type shareEdits struct {
	highlight                int            // 行号从 1 起，0 表示没有重点句
	breaks                   map[int]string // 按零基索引保存仅插入换行后的原文
	message, signature, date string
}

type shareDraft struct {
	open                    *ui.Signal[bool]
	track                   music.Track
	album                   *albumShare
	position                time.Duration
	current                 bool
	openAdvisor             bool
	loading                 bool
	loadError               error
	lines                   []lyrics.Line
	selected                map[int]bool
	edits                   shareEdits
	sheet                   *shareSheet
	advisor                 *cardAdvisor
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
	shareCoverImage         image.Image // 封面缓存中的不可变对象，对应 shareCover 的编码内容。
	shareCoverHash          string
	clipEditor              *clipEditor
	clipPaddingSet          bool // 前后留白可以显式设为零，与未设置时默认一秒区分。
	clipLead, clipTail      time.Duration
	clipStart, clipEnd      time.Duration
	fadeInMs, fadeOutMs     int
	clipHead                time.Duration
	// thumbs 是模板缩略图栏的状态：按模板 id 记一张图，capacity 记放不下的模板。
	thumbs        map[string]*ui.Bitmap
	thumbCapacity map[string]bool
	thumbSource   sharecard.Card
	previews      map[string]shareThumb
	thumbOrder    []string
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
	return draft.followRange(draft.clipPadding())
}

// 任务入口只认自己的版本；歌曲入口优先恢复最近编辑的同来源草稿。
func (a *app) findShareDraft(track music.Track, task *backgroundTask) *shareDraft {
	matches := func(d *shareDraft) bool {
		if task != nil {
			return d.backgroundTask == task && d.cardSnapshot == nil
		}
		return d.album == nil && track.ID != "" && d.track.Source == track.Source && d.track.ID == track.ID &&
			(track.PlaybackID == "" || d.track.PlaybackID == track.PlaybackID)
	}
	if a.sharing != nil && matches(a.sharing) {
		return a.sharing
	}
	for _, draft := range a.parkedShares {
		if matches(draft) {
			return draft
		}
	}
	return nil
}

// 只在内存中留最近四份未发布的改稿；已发布的随任务移除，切歌时释放候选图。
func (a *app) switchShareDraft(next *shareDraft) {
	old := a.sharing
	if old == next {
		return
	}
	if old != nil {
		a.closeShareClip(old)
		old.closeSheet()
		old.clearShareThumbs()
		if old.cardSnapshot == nil && !old.exporting {
			old.preview, old.png = nil, nil
		}
		e := old.edits
		if old.sheet != nil || old.backgroundTask != nil || old.onlineRevision != 0 || old.clipEnd > old.clipStart || old.qr != nil || e.highlight != 0 ||
			len(e.breaks) != 0 || e.message != "" || e.signature != "" || e.date != "" {
			a.parkedShares = append([]*shareDraft{old}, a.parkedShares...)
		}
	}
	local := 0
	a.parkedShares = slices.DeleteFunc(a.parkedShares, func(d *shareDraft) bool {
		if d == next {
			return true
		}
		if task := d.backgroundTask; task != nil {
			return task.removed || task == next.backgroundTask
		}
		local++
		return local > 4
	})
	a.sharing = next
}

func (a *app) openShare(track music.Track) {
	if a.leaveShareClip(func() { a.openShare(track) }) {
		return
	}
	if track.Source == "" && a.library != nil {
		track.Source = a.library.id
	}
	track.Artists = slices.Clone(track.Artists)
	// 先确定录音再找草稿，同一目录 ID 的不同版本不能共用切点。
	current := a.pl.Current()
	playing := sameTrack(current, &track) && (track.PlaybackID == "" || track.PlaybackID == current.PlaybackID)
	if playing {
		track.PlaybackID = current.PlaybackID
	}
	if old := a.findShareDraft(track, nil); old != nil {
		a.openBackgroundShare(old)
		return
	}
	draft := &shareDraft{
		open: ui.NewSignal(true), track: track, selected: make(map[int]bool),
		onlineMode: "full", onlineQuality: a.settings.Quality,
		cardOnline: strings.TrimSpace(a.settings.ShareServerURL) != "",
	}
	if playing {
		// 只用校准位置预选正在显示的句子；导出、在线快照和裁剪仍用来源时间戳。
		draft.current, draft.position = true, a.lyricPosition()
	}
	a.switchShareDraft(draft)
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
			// 同曲重开会复用草稿。关闭期间也要结束加载，但过期请求不能覆盖新歌词。
			if draft.loadSerial != serial {
				return
			}
			if a.sharing == draft && fromSource && ensureSignal(&draft.open).Peek() && a.libOf(lib.id) == lib {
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
			if a.sharing == draft || a.quickShare == draft {
				a.requestShareRenderFor(draft)
			}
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
		// 编码放在封面加载协程，首次点击发布不再在 UI 线程压缩整张图。
		cover, encodeErr := encodeShareCover(load.img)
		coverHash := ""
		if len(cover) > 0 {
			coverHash = fmt.Sprintf("%x", sha256.Sum256(cover))
		}
		a.post(func() {
			a.art.letGo(key, load)
			draft.coverLoading, draft.coverError, draft.cover = false, load.err, load.img
			if encodeErr == nil {
				draft.shareCover, draft.shareCoverImage = cover, load.img
				draft.shareCoverHash = coverHash
			}
			if a.sharing == draft || a.quickShare == draft {
				a.requestShareRenderFor(draft)
			}
		})
	}()
}

func (a *app) requestShareRender() {
	draft := a.sharing
	a.requestShareRenderFor(draft)
}

// 迟到的导出结果只刷新自己的任务，不能覆盖后来打开的分享草稿。
func (a *app) shareChanged(draft *shareDraft) {
	if a.sharing == draft || a.quickShare == draft {
		bump(a.shareRev)
	}
	if draft.backgroundTask != nil {
		bump(a.tasksRev)
	}
}

// 卡面和网页共享行标识，但只有本机成品允许携带私人文字。
func (a *app) shareImageCard(draft *shareDraft) sharecard.Card {
	p := a.sharePresentation(draft)
	edits := draft.edits
	byline := strings.TrimSpace(edits.signature)
	if edits.date != "" {
		if byline != "" {
			byline += "  ·  "
		}
		byline += edits.date
	}
	card := sharecard.Card{
		Title: draft.track.Name, Artist: draft.track.ArtistNames(), Cover: draft.cover,
		Template: p.template, Square: p.square, QR: draft.qrPlacement(),
		Lines:   sharecard.SelectForCard(a.shareLines(draft), draft.selected, !p.hideTranslation, edits.highlight, edits.breaks),
		Message: strings.TrimSpace(edits.message), Byline: byline,
	}
	if draft.album != nil {
		card.Lines = []sharecard.Line{{Text: T("Album") + " · " + i18n.Songs(len(draft.album.tracks))}}
		// 短标题放在封面下方，长标题仍由页脚负责省略，不让曲名挤掉二维码。
		if len([]rune(card.Title)) <= 32 {
			card.Lines[0].Translation = card.Lines[0].Text
			card.Lines[0].Text, card.Lines[0].Highlight = card.Title, true
		}
	}
	p.appearance(&card)
	return card
}

// 只忽略模板本身。封面由图片缓存提供不可变指针，歌词是本轮独立的值快照。
func sameShareContent(a, b sharecard.Card) bool {
	return a.Square == b.Square && a.Cover == b.Cover && a.URL == b.URL && a.QR == b.QR &&
		a.Title == b.Title && a.Artist == b.Artist && a.Message == b.Message && a.Byline == b.Byline &&
		a.Palette == b.Palette && a.Font == b.Font && a.TextSize == b.TextSize && a.Alignment == b.Alignment &&
		slices.Equal(a.Lines, b.Lines)
}

func (draft *shareDraft) clearShareThumbs() {
	draft.thumbSource = sharecard.Card{}
	draft.thumbs, draft.thumbCapacity, draft.previews = nil, nil, nil
}

func (a *app) requestShareRenderFor(draft *shareDraft) {
	if draft == nil || (!ensureSignal(&draft.open).Get() && draft.backgroundTask == nil && a.quickShare != draft) {
		return
	}
	defer a.shareChanged(draft)
	draft.renderSerial++
	// 已生成的建议依赖当时的内容；手改不能让旧试排、断点和缩略图继续生效。
	if s := draft.advisor; s != nil && (len(s.options) > 0 || s.choice != nil) {
		s.options, s.choice, s.trial, s.compare = nil, nil, nil, nil
		s.notice = T("Draft changed. Request new suggestions.")
	}
	draft.png, draft.preview, draft.renderError, draft.pngURL = nil, nil, nil, ""
	draft.qrRect, draft.qrRectOK = image.Rectangle{}, false
	draft.stopThumbFill()
	if draft.loading || draft.coverLoading {
		draft.clearShareThumbs()
		return
	}
	var card sharecard.Card
	if draft.cardSnapshot != nil {
		card = *draft.cardSnapshot
	} else {
		card = a.shareImageCard(draft)
	}
	card.URL = a.shareCardURL(draft)
	if !sameShareContent(draft.thumbSource, card) {
		draft.clearShareThumbs()
	}
	if draft.rendering {
		return
	}
	serial, revision := draft.renderSerial, draft.onlineRevision
	draft.rendering = true
	cached := draft.previews[card.Template]
	capacity := draft.thumbCapacity[card.Template]
	go func() {
		data, rect := cached.data, cached.rect
		var err error
		if capacity {
			err = sharecard.ErrCapacity
		} else if len(data) == 0 {
			data, rect, err = sharecard.RenderWithQR(card)
		}
		var bitmap *ui.Bitmap
		if err == nil {
			bitmap, err = ui.DecodeBitmap(data)
		}
		a.post(func() {
			draft.rendering = false
			if a.sharing != draft && a.quickShare != draft && draft.cardSnapshot == nil {
				return
			}
			defer a.shareChanged(draft)
			// 连续操作最多保留一个渲染任务，过期结果只触发最新快照，不回写旧图片。
			if serial != draft.renderSerial || revision != draft.onlineRevision {
				a.requestShareRenderFor(draft)
				return
			}
			draft.renderError = err
			if err == nil {
				draft.preview, draft.png, draft.pngURL = bitmap, data, card.URL
				draft.qrRect, draft.qrRectOK = rect, !rect.Empty()
			}
			if err != nil && draft.backgroundTask != nil && draft.cardSnapshot != nil {
				draft.backgroundTask.status = T("Online link ready; image unavailable. Open to edit.")
			}
			// 只有快捷入口发起的第一次渲染能推进操作，在线成品回写时必须等用户点复制。
			if a.quickShare == draft && draft.cardSnapshot == nil {
				switch {
				case a.quitting:
				case err != nil:
					a.say(T("Could not create the card"))
				case draft.cardOnline:
					a.publishOnlineShare(draft)
					if draft.onlineError != nil {
						a.say(draft.status)
					}
				default:
					a.copyShareImage(draft)
				}
				return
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
	rect   image.Rectangle
	bitmap *ui.Bitmap
	err    error
}

// thumbFill 是一次缩略图填充的取消开关；函数不能比较，用指针认出哪一轮还在生效。
type thumbFill struct{ cancel context.CancelFunc }

// stopThumbFill 让还在跑的缩略图填充停下：面板关闭或内容变化后不必再渲染剩下的模板。
func (draft *shareDraft) stopThumbFill() {
	if draft.open != nil && !draft.open.Peek() {
		// 误关当前草稿保留候选缓存；切歌或提交快照才释放，回来无需重画整组。
		if draft.cardSnapshot != nil {
			draft.clearShareThumbs()
		}
		draft.stopCardAI()
	}
	if fill := draft.thumbFill; fill != nil {
		fill.cancel()
		draft.thumbFill = nil
	}
}

// closeSheet 用代码收起分享页，并停掉还在跑的缩略图填充：面板视图没挂载时没人替它取消，
// 剩下的模板会白渲染完。
func (draft *shareDraft) closeSheet() {
	draft.stopCardAI()
	ensureSignal(&draft.open).Set(false)
	draft.stopThumbFill()
}

// renderShareCard 是缩略图的渲染入口，测试替换它来观察填充在途被取消。
var renderShareCard = sharecard.RenderWithQR

// 先只渲染首屏九款，切类时只补新分类；大图缓存只保留当前分类和正在编辑的卡片。
const shareFeaturedCount = 9

func (a *app) prioritizeShareThumbs(d *shareDraft, ids []string) {
	if slices.Equal(ids, d.thumbOrder) {
		return
	}
	d.thumbOrder = slices.Clone(ids)
	if d.rendering || d.thumbs == nil || d.loading || d.coverLoading || !ensureSignal(&d.open).Peek() {
		return
	}
	card := d.thumbSource
	card.Template = a.sharePresentation(d).template
	a.fillShareThumbs(d, d.renderSerial, card, d.png)
}

// 切换模板保留已生成的 PNG、落点和容量状态，中断后只补尚未完成的模板。
func (a *app) fillShareThumbs(draft *shareDraft, serial int, card sharecard.Card, preview []byte) {
	// 面板已关闭或内容又变了：这次填充整体作废。
	if draft.album != nil || !ensureSignal(&draft.open).Get() || serial != draft.renderSerial {
		return
	}
	draft.stopThumbFill()
	if draft.thumbs == nil || !sameShareContent(draft.thumbSource, card) {
		draft.thumbSource = card
		draft.thumbs, draft.thumbCapacity = map[string]*ui.Bitmap{}, map[string]bool{}
		draft.previews = map[string]shareThumb{}
	}
	// 主预览先入缓存：即使还没轮到缩略图，快速切走再切回也不必重画。
	if id := card.Template; len(draft.previews[id].data) == 0 {
		if errors.Is(draft.renderError, sharecard.ErrCapacity) {
			draft.thumbCapacity[id] = true
		} else if len(preview) > 0 && draft.renderError == nil {
			draft.previews[id] = shareThumb{id: id, data: preview, rect: draft.qrRect}
		}
	}
	var missing []shareThumb
	ids := draft.thumbOrder
	if len(ids) == 0 {
		for _, t := range cardTemplates[:min(len(cardTemplates), shareFeaturedCount)] {
			ids = append(ids, t.id)
		}
	}
	if !slices.Contains(ids, card.Template) {
		ids = append(slices.Clone(ids), card.Template)
	}
	for id := range draft.previews {
		if !slices.Contains(ids, id) {
			delete(draft.previews, id)
		}
	}
	for _, id := range ids {
		if draft.thumbs[id] == nil && !draft.thumbCapacity[id] {
			thumb := draft.previews[id]
			thumb.id = id
			missing = append(missing, thumb)
		}
	}
	if len(missing) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	fill := &thumbFill{cancel: cancel}
	draft.thumbFill = fill
	render := renderShareCard
	go func() {
		for _, thumb := range missing {
			if ctx.Err() != nil {
				return
			}
			if len(thumb.data) == 0 {
				thumbCard := card
				thumbCard.Template = thumb.id
				thumb.data, thumb.rect, thumb.err = render(thumbCard)
			}
			// 解码和缩放都留在后台，UI 线程只接收现成的位图。
			if thumb.err == nil {
				thumb.bitmap, thumb.err = decodeShareThumb(thumb.data)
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
					draft.previews[thumb.id] = thumb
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
	height := shareThumbHeight
	if source.Bounds().Dx() == source.Bounds().Dy() {
		height = shareThumbWidth
	}
	scaled := image.NewRGBA(image.Rect(0, 0, shareThumbWidth, height))
	xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), source, source.Bounds(), xdraw.Over, nil)
	return ui.NewBitmap(scaled), nil
}

func (a *app) openBackgroundShare(draft *shareDraft) {
	if a.leaveShareClip(func() { a.openBackgroundShare(draft) }) {
		return
	}
	if task := draft.backgroundTask; task != nil {
		if task.removed {
			// 清除任务后不能再用它领取发布结果。
			draft.backgroundTask, draft.metadata, draft.shareClient, draft.shareCover = nil, nil, nil, nil
			draft.shareCoverImage = nil
			draft.shareCoverHash = ""
			draft.cardSnapshot = nil
		} else if editor := a.findShareDraft(draft.track, task); editor != nil {
			draft = editor
		}
	}
	a.closeShareClip(draft)
	// 只在第一次离开发布快照时复制，之后重新打开沿用已应用的本地编辑。
	if draft.cardSnapshot != nil && !draft.onlinePublishing {
		draft.closeSheet()
		editor := *draft
		// 发布结果和编辑器不能共用输入状态，否则新寄语会锁住原任务的重试。
		draft.sheet = nil
		editor.selected = maps.Clone(draft.selected)
		editor.open = ui.NewSignal(true)
		editor.edits.breaks = maps.Clone(draft.edits.breaks)
		editor.clearShareThumbs()
		editor.thumbFill = nil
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
	a.switchShareDraft(draft)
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

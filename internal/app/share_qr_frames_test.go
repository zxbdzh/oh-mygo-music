package app

import (
	"bytes"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// 设置 MM_FRAMES 后保存分享卡片二维码的目视验收图：入口、拖动前后、复位、
// 五模板两比例、长短歌词、无链接和在线链接更新。测试不打开前台窗口。
func TestShareQRCodeFrames(t *testing.T) {
	dir := framesDir(t)
	defer i18n.SetLanguage(i18n.English)
	i18n.SetLanguage(i18n.Chinese)
	coverServer := frameCoverServer(t)
	defer coverServer.Close()
	a := newTestApp()
	posted := posts(a)
	fake(a).lyrics = func(string) (*music.Lyrics, error) {
		return &music.Lyrics{
			LRC:         "[00:01]讓風慢慢經過\n[00:04]你會聽見遠方\n[00:08]我們一起出發",
			Translation: "[00:01]Let the evening wind pass softly.\n[00:04]You will hear the world beyond.\n[00:08]We will find our way together.",
		}, nil
	}
	track := frameShareTrack(coverServer.URL)
	a.settings.CardTemplate, a.settings.CardSquare = "", false

	// 正常入口：歌曲菜单 → 更多 → 分享卡片。
	tester := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.songMenu(&track, 22, a.pal.text)
		a.shareDialog()
	}, 1200, 800)
	tester.Frame()
	if err := tester.Click(T("More")); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(tester, T("Share Card…")); err != nil {
		t.Fatal(err)
	}
	frameSharePreview(t, posted, tester)
	saveFrame(t, dir, "share-qr-entry.png", tester.Image())

	// 拖动前、拖动中、松手后、复位。
	box, ok := tester.Find(T("Move QR Code"))
	if !ok {
		t.Fatal("no QR handle on the normal entry")
	}
	// 拖到封面右侧的空白区，代表自定义位置；途中保留一张拖动中的定位框。
	centerX, centerY := box.X+box.W/2, box.Y+box.H/2
	tester.Press(ui.Point{X: centerX, Y: centerY}, 0)
	tester.MoveTo(ui.Point{X: centerX + 26, Y: centerY - 271})
	tester.Frame()
	saveFrame(t, dir, "share-qr-dragging.png", tester.Image())
	tester.Release(ui.Point{X: centerX + 26, Y: centerY - 271})
	frameSharePreview(t, posted, tester)
	saveFrame(t, dir, "share-qr-moved.png", tester.Image())
	saveCardPNG(t, dir, "share-qr-moved-minimal-portrait.png", a.sharing.png)
	if got, want := decodeCardQR(t, a.sharing.png), track.URL; got != want {
		t.Fatalf("exported QR = %q, want %q", got, want)
	}
	t.Logf("moved minimal portrait: qr=%+v rect=%v", *a.sharing.qr, a.sharing.qrRect)

	// 换模板后位置按比例保留，再换比例也保留。
	tester.Click(T("Card Template"))
	if err := chooseMenuItem(tester, T("Cinematic")); err != nil {
		t.Fatal(err)
	}
	frameSharePreview(t, posted, tester)
	saveFrame(t, dir, "share-qr-template-cinematic.png", tester.Image())
	saveCardPNG(t, dir, "share-qr-moved-cinematic-portrait.png", a.sharing.png)
	if got, want := decodeCardQR(t, a.sharing.png), track.URL; got != want {
		t.Fatalf("cinematic portrait QR = %q, want %q", got, want)
	}
	if a.sharing.qr == nil {
		t.Fatal("changing the template dropped the QR position")
	}
	tester.Click(T("Card Size"))
	if err := chooseMenuItem(tester, T("Square (1:1)")); err != nil {
		t.Fatal(err)
	}
	frameSharePreview(t, posted, tester)
	saveFrame(t, dir, "share-qr-size-square.png", tester.Image())
	saveCardPNG(t, dir, "share-qr-moved-cinematic-square.png", a.sharing.png)
	if got, want := decodeCardQR(t, a.sharing.png), track.URL; got != want {
		t.Fatalf("cinematic square QR = %q, want %q", got, want)
	}
	if a.sharing.qr == nil {
		t.Fatal("changing the size dropped the QR position")
	}
	if err := tester.Click(T("Reset QR Position")); err != nil {
		t.Fatal(err)
	}
	frameSharePreview(t, posted, tester)
	saveFrame(t, dir, "share-qr-reset.png", tester.Image())
	if a.sharing.qr != nil {
		t.Fatal("reset kept the custom QR position")
	}

	// 五模板 × 两比例，每张都选满三句双语歌词。
	for _, template := range []struct{ id, name string }{
		{"", "minimal"}, {"cinema", "cinematic"}, {"vinyl", "vinyl"}, {"polaroid", "polaroid"}, {"ticket", "ticket"},
	} {
		for _, square := range []bool{false, true} {
			ratio := "portrait"
			if square {
				ratio = "square"
			}
			a.settings.CardTemplate, a.settings.CardSquare = template.id, square
			a.openShare(track)
			grid := ui.NewTester(func() {
				c := ui.Current()
				a.pal = paletteFor(c.Theme())
				a.shareDialog()
			}, 1200, 800)
			frameSharePreview(t, posted, grid)
			for index := 2; index <= 3; index++ {
				if err := grid.Click(Tf("Select lyric %d", index)); err != nil {
					t.Fatal(err)
				}
			}
			frameSharePreview(t, posted, grid)
			name := "share-qr-" + template.name + "-" + ratio
			saveFrame(t, dir, name+".png", grid.Image())
			saveCardPNG(t, dir, name+"-export.png", a.sharing.png)
			if _, ok := grid.Find(T("Move QR Code")); !ok {
				t.Fatalf("%s: no QR handle", name)
			}
		}
	}

	// 短歌词与长歌词（三句双语）在同一模板下的对比。
	a.settings.CardTemplate, a.settings.CardSquare = "", false
	a.openShare(track)
	short := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.shareDialog()
	}, 1200, 800)
	frameSharePreview(t, posted, short)
	saveFrame(t, dir, "share-qr-lyrics-short.png", short.Image())
	for index := 2; index <= 3; index++ {
		if err := short.Click(Tf("Select lyric %d", index)); err != nil {
			t.Fatal(err)
		}
	}
	frameSharePreview(t, posted, short)
	saveFrame(t, dir, "share-qr-lyrics-long.png", short.Image())


	// 在线链接发布后二维码换成听歌链接，自定义位置不变。
	shareServer := frameShareServer(t)
	defer shareServer.Close()
	previousSecret := getShareServiceSecret
	getShareServiceSecret = func(string) ([]byte, error) { return []byte("frame-token"), nil }
	defer func() { getShareServiceSecret = previousSecret }()
	a.settings.ShareServerURL = shareServer.URL
	a.settings.CardTemplate, a.settings.CardSquare = "", false
	a.openShare(track)
	online := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.shareDialog()
		a.backgroundTasksLayer()
	}, 1200, 800)
	frameSharePreview(t, posted, online)
	if err := online.Click(T("Create Listen Link")); err != nil {
		t.Fatal(err)
	}
	until(t, posted, func() bool {
		online.Frame()
		return a.sharing.onlineURL != ""
	})
	// 发布后编辑页收起，从后台任务重新打开。
	// 草稿是在配置分享服务之前建的，发布不会自动把卡片链接换成听歌链接，要像用户一样手动切换。
	if err := online.Click(Tf("Open task: %s", track.Name)); err != nil {
		t.Fatal(err)
	}
	frameSharePreview(t, posted, online)
	if err := online.Click(T("Card Link")); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenuItem(online, T("Online Listening Link")); err != nil {
		t.Fatal(err)
	}
	frameSharePreview(t, posted, online)
	saveFrame(t, dir, "share-qr-online.png", online.Image())
	box, ok = online.Find(T("Move QR Code"))
	if !ok {
		t.Fatal("online card has no QR handle")
	}
	online.Press(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2}, 0)
	online.MoveTo(ui.Point{X: box.X + box.W/2 + 26, Y: box.Y + box.H/2 - 271})
	online.Release(ui.Point{X: box.X + box.W/2 + 26, Y: box.Y + box.H/2 - 271})
	frameSharePreview(t, posted, online)
	saveFrame(t, dir, "share-qr-online-moved.png", online.Image())
	saveCardPNG(t, dir, "share-qr-online-moved-export.png", a.sharing.png)
	if got := decodeCardQR(t, a.sharing.png); got != a.sharing.onlineURL {
		t.Fatalf("online exported QR = %q, want %q", got, a.sharing.onlineURL)
	}
	if a.sharing.qr == nil {
		t.Fatal("publishing the online link dropped the QR position")
	}

	// 没有歌曲链接时成品不画二维码，也就不出现拖动框。
	// 同一首歌再次打开会接回上次的草稿，所以这里换一首没有链接的歌，并关掉分享服务回到原曲页面。
	a.settings.ShareServerURL = ""
	noLink := track
	noLink.ID, noLink.URL = track.ID+"-no-link", ""
	a.openShare(noLink)
	noQR := ui.NewTester(func() {
		c := ui.Current()
		a.pal = paletteFor(c.Theme())
		a.shareDialog()
	}, 1200, 800)
	frameSharePreview(t, posted, noQR)
	if _, ok := noQR.Find(T("Move QR Code")); ok {
		t.Fatal("no-link card offered a QR handle")
	}
	saveFrame(t, dir, "share-qr-no-link.png", noQR.Image())
}

// frameSharePreview waits for the card, then draws the frames the drag handle
// needs the picture's layout from.
func frameSharePreview(t *testing.T, posted chan func(), tester *ui.Tester) {
	t.Helper()
	until(t, posted, func() bool { tester.Frame(); _, ok := tester.Find(T("Card Preview")); return ok })
	tester.Frame()
	tester.Frame()
}

func frameShareTrack(coverURL string) music.Track {
	track := music.Track{ID: "qr-frames", Source: "fake", Name: "北方的夜 · Northern Lights",
		Artists: []music.Artist{{Name: "The Polar Lights"}}, Duration: 200_000,
		URL: "https://example.com/song/northern-lights?from=share"}
	track.Album.ImageURL = coverURL + "/cover.png"
	return track
}

// frameCoverServer serves a cover the normal share flow can fetch.
func frameCoverServer(t *testing.T) *httptest.Server {
	t.Helper()
	cover := coverImage(s.RGB(28, 94, 132), s.RGB(214, 162, 78))
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, cover); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "image/png")
		_, _ = writer.Write(encoded.Bytes())
	}))
	return server
}

// frameShareServer reuses an existing listening link, so no audio is needed.
func frameShareServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/shares/reuse" {
			http.NotFound(writer, request)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"id":"qr-online","status":"ready","url":"https://share.example/s/qr-online"}`))
	}))
}

func saveCardPNG(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	if len(data) == 0 {
		t.Fatalf("%s: no exported PNG", name)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// decodeCardQR reads the QR out of an exported card, proving the picture at the
// custom position is still scannable.
func decodeCardQR(t *testing.T, data []byte) string {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	binary, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		t.Fatal(err)
	}
	result, err := qrcode.NewQRCodeReader().Decode(binary, map[gozxing.DecodeHintType]interface{}{gozxing.DecodeHintType_TRY_HARDER: true})
	if err != nil {
		t.Fatalf("scan exported card: %v", err)
	}
	return strings.TrimSpace(result.GetText())
}

package sharecard_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	imageDraw "golang.org/x/image/draw"
	"mygo-music/internal/sharecard"
)

// 从生产 PNG 回读实际尺寸与二维码，避免只验证预览或二维码编码器本身。
func TestRenderPNGKeepsSizeAndQRCode(t *testing.T) {
	link := "https://example.com/song?id=42&source=original"
	data, err := sharecard.Render(sharecard.Card{Title: "A quiet evening", Artist: "The Polar Lights", URL: link,
		Lines: []sharecard.Line{{Text: "We walk beneath the northern sky", Translation: "我們走在北方的天空下"}}})
	if err != nil {
		t.Fatal(err)
	}
	image, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if image.Bounds().Dx() != 1200 || image.Bounds().Dy() != 1600 {
		t.Fatalf("image size: %v", image.Bounds())
	}
	binary, err := gozxing.NewBinaryBitmapFromImage(image)
	if err != nil {
		t.Fatal(err)
	}
	result, err := qrcode.NewQRCodeReader().Decode(binary, nil)
	if err != nil || result.GetText() != link {
		t.Fatalf("decoded QR: %v, %v", result, err)
	}
}

// 九种构图、两种尺寸的最终成品及受控缩图都能读出歌曲链接。
func TestRenderLayoutsKeepScannableQRCode(t *testing.T) {
	for _, template := range []string{"", "cinema", "vinyl", "polaroid", "ticket", "poster", "note", "cassette", "story"} {
		for _, square := range []bool{false, true} {
			name := template + "-portrait"
			if square {
				name = template + "-square"
			}
			t.Run(name, func(t *testing.T) {
				card := frameCard(template, square)
				data, err := sharecard.Render(card)
				if err != nil {
					t.Fatal(err)
				}
				decoded, err := png.Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				wantHeight := 1600
				if square {
					wantHeight = 1200
				}
				if decoded.Bounds().Size() != image.Pt(1200, wantHeight) {
					t.Fatal(decoded.Bounds())
				}
				assertQR(t, decoded, card.URL)
				small := image.NewRGBA(image.Rect(0, 0, 600, wantHeight/2))
				imageDraw.CatmullRom.Scale(small, small.Bounds(), decoded, decoded.Bounds(), draw.Src, nil)
				var compressed bytes.Buffer
				if err := jpeg.Encode(&compressed, small, &jpeg.Options{Quality: 85}); err != nil {
					t.Fatal(err)
				}
				jpegImage, err := jpeg.Decode(&compressed)
				if err != nil {
					t.Fatal(err)
				}
				assertQR(t, jpegImage, card.URL)
			})
		}
	}
}

// 浅色大字报的大号粗体笔画曾干扰定位，二维码要能从完整海报中识别。
func TestPosterLargeLightLyricsKeepQRScannable(t *testing.T) {
	for _, palette := range []sharecard.CardPalette{sharecard.PaletteLight, sharecard.PaletteMonochrome} {
		card := frameCard("poster", true)
		card.Palette, card.TextSize = palette, sharecard.TextSizeLarge
		img, err := png.Decode(bytes.NewReader(mustRender(t, card)))
		if err != nil {
			t.Fatal(err)
		}
		assertQR(t, img, card.URL)
	}
}

// 自定义位置把二维码整体移进画幅并夹在安全边距内，任何角落都仍能扫出链接。
func TestRenderQRCodeAtCustomPosition(t *testing.T) {
	link := "https://example.com/song/northern-lights?from=share"
	for _, test := range []struct {
		name    string
		square  bool
		qr      sharecard.QRPlacement
		wantMin image.Point
	}{
		{"top left", false, sharecard.QRPlacement{X: 0, Y: 0, Set: true}, image.Pt(sharecard.QRMargin, sharecard.QRMargin)},
		{"bottom right clamp", false, sharecard.QRPlacement{X: 2, Y: 2, Set: true}, image.Pt(sharecard.CardWidth-sharecard.QRMargin, 1600-sharecard.QRMargin)},
		{"square clear of lyrics", true, sharecard.QRPlacement{X: .5, Y: .25, Set: true}, image.Pt(600, 300)},
	} {
		t.Run(test.name, func(t *testing.T) {
			card := frameCard("", test.square)
			card.QR = test.qr
			data, box, err := sharecard.RenderWithQR(card)
			if err != nil {
				t.Fatal(err)
			}
			if box.Empty() {
				t.Fatal("no QR box")
			}
			if test.name == "bottom right clamp" {
				if box.Max.X != sharecard.CardWidth-sharecard.QRMargin || box.Max.Y != 1600-sharecard.QRMargin {
					t.Fatalf("clamped box = %v", box)
				}
			} else if box.Min != test.wantMin {
				t.Fatalf("QR box starts at %v, want %v", box.Min, test.wantMin)
			}
			decoded, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if decoded.Bounds().Dx() != sharecard.CardWidth {
				t.Fatalf("image size: %v", decoded.Bounds())
			}
			// 只裁出预期位置再读码，确认二维码确实移动了而不是残留在原位。
			crop := image.NewRGBA(image.Rect(0, 0, box.Dx()+16, box.Dy()+16))
			draw.Draw(crop, image.Rect(8, 8, 8+box.Dx(), 8+box.Dy()), decoded, box.Min, draw.Src)
			assertQR(t, crop, link)
		})
	}
}

// 拖到方形便签正文中间时要避开重点句、译文和寄语，不能只移动预览里的蓝框。
func TestDraggedQRAvoidsEditedCardText(t *testing.T) {
	card := frameCard("note", true)
	card.Lines[0].Highlight = true
	card.Message, card.Byline = "Keep this moment.", "A friend"
	card.QR = sharecard.QRPlacement{X: .48, Y: .35, Set: true}
	data, box, err := sharecard.RenderWithQR(card)
	if err != nil {
		t.Fatal(err)
	}
	// 方形便签的正文居中排在纸上；中部这一条应始终留给文字。
	if box.Empty() || box.Overlaps(image.Rect(0, 380, 1200, 576)) {
		t.Fatalf("QR still covers the text: %v", box)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	assertQR(t, img, card.URL)
}

// 未拖动时二维码保持在模板原来的右下角，老卡片的构图不因新功能改变。
func TestRenderQRCodeKeepsDefaultCorner(t *testing.T) {
	for _, test := range []struct {
		template string
		right    int
	}{{"", 1112}, {"cinema", 1112}, {"vinyl", 1112}, {"polaroid", 1088}, {"ticket", 1088}} {
		card := frameCard(test.template, false)
		_, box, err := sharecard.RenderWithQR(card)
		if err != nil || box.Empty() {
			t.Fatalf("%q: missing QR box: %v", test.template, err)
		}
		if box.Max.X != test.right || box.Max.Y != 1600-64 {
			t.Fatalf("%q: QR box = %v, want right %d and bottom %d", test.template, box, test.right, 1600-64)
		}
	}
}

func assertQR(t *testing.T, img image.Image, want string) {
	t.Helper()
	binary, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		t.Fatal(err)
	}
	result, err := qrcode.NewQRCodeReader().Decode(binary, map[gozxing.DecodeHintType]interface{}{gozxing.DecodeHintType_TRY_HARDER: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.GetText() != want {
		t.Fatalf("QR = %q", result.GetText())
	}
}

func frameCard(template string, square bool) sharecard.Card {
	cover := image.NewRGBA(image.Rect(0, 0, 600, 600))
	for row := range 600 {
		for column := range 600 {
			shade := color.RGBA{uint8(36 + row/7), uint8(68 + row/5), uint8(88 + row/8), 255}
			if row > 340+column/6 {
				shade = color.RGBA{33, uint8(61 + (row-340)/10), 65, 255}
			}
			if (column-410)*(column-410)+(row-178)*(row-178) < 54*54 {
				shade = color.RGBA{246, 221, 171, 255}
			}
			cover.SetRGBA(column, row, shade)
		}
	}
	return sharecard.Card{Title: "北方的夜 · Northern Lights", Artist: "The Polar Lights / 星野", URL: "https://example.com/song/northern-lights?from=share", Template: template, Square: square, Cover: cover,
		Lines: []sharecard.Line{{Text: "让风慢慢经过", Translation: "Let the evening wind pass softly."}}}
}

// 空歌词仍可导出，超容量返回明确错误而不是截断的 PNG。
func TestRenderEmptyAndOverflow(t *testing.T) {
	for _, template := range []string{"", "cinema", "vinyl", "polaroid", "ticket", "poster", "note", "cassette", "story"} {
		card := sharecard.Card{Title: "An instrumental", Template: template, Square: true}
		if _, err := sharecard.Render(card); err != nil {
			t.Fatalf("empty %s: %v", template, err)
		}
		card.Lines = []sharecard.Line{{Text: strings.Repeat("A long lyric ", 200)}}
		data, err := sharecard.Render(card)
		if !errors.Is(err, sharecard.ErrCapacity) || len(data) != 0 {
			t.Fatalf("overflow %s: %d bytes, %v", template, len(data), err)
		}
	}
}

// 方形卡片原先被封面和过大的二维码挤占，三段双语歌词也无法正常分享。
func TestRenderThreeBilingualLinesFitEveryTemplate(t *testing.T) {
	for _, template := range []string{"", "cinema", "vinyl", "polaroid", "ticket", "poster", "note", "cassette", "story"} {
		card := frameCard(template, true)
		card.Lines = []sharecard.Line{
			{Text: "让风慢慢经过", Translation: "Let the evening wind pass softly."},
			{Text: "你会听见远方", Translation: "You will hear the world beyond."},
			{Text: "我们一起出发", Translation: "We will find our way together."},
		}
		data, err := sharecard.Render(card)
		if err != nil {
			t.Fatalf("%q: %v", template, err)
		}
		decoded, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		assertQR(t, decoded, card.URL)
	}
}

// 方形大字报和磁带原先给插图留了固定高度，三句带译文的长句即使缩字也导不出。
func TestSquareCardsMakeRoomForLongLyrics(t *testing.T) {
	for _, template := range []string{"poster", "cassette"} {
		t.Run(template, func(t *testing.T) {
			card := frameCard(template, true)
			card.URL = "https://example.com/s/12345678"
			card.Lines = []sharecard.Line{
				{Text: "そう長くは続かないだろうと誰もが気づいているのに", Translation: "谁都知道这样的日子撑不了多久，可谁也没有先停下来"},
				{Text: "雨上がりの交差点で探していたのは見覚えのある傘", Translation: "在雨过天晴的路口，寻找那把熟悉的伞"},
				{Text: "夜明け前の駅で誰かを待っているふりをしていただけ", Translation: "在黎明前的车站，只是假装在等一个人"},
			}
			mustRender(t, card)
		})
	}
}

// 歌曲信息也参与容量计算，异常长的元数据不能在底部被悄悄裁掉。
func TestRenderRejectsOverflowingMetadata(t *testing.T) {
	for _, template := range []string{"", "cinema", "vinyl", "polaroid", "ticket", "poster", "note", "cassette", "story"} {
		card := frameCard(template, true)
		card.Title = strings.Repeat("A very long song title ", 100)
		data, err := sharecard.Render(card)
		if !errors.Is(err, sharecard.ErrCapacity) || len(data) != 0 {
			t.Fatalf("%q metadata overflow: %d bytes, %v", template, len(data), err)
		}
	}
}

// 当前字号放不下时会缩小字号，仍超出下限才返回 ErrCapacity。
func TestRenderShrinksLyricsBeforeCapacity(t *testing.T) {
	card := frameCard("poster", false)
	card.Lines = []sharecard.Line{
		{Text: strings.Repeat("A lyric ", 6)},
		{Text: strings.Repeat("Another lyric ", 6)},
		{Text: strings.Repeat("The last lyric ", 6)},
	}
	if data, err := sharecard.Render(card); err != nil || len(data) == 0 {
		t.Fatalf("shrinkable lyrics: %d bytes, %v", len(data), err)
	}
	card.Lines = []sharecard.Line{{Text: strings.Repeat("Too much lyric ", 500)}}
	if data, err := sharecard.Render(card); !errors.Is(err, sharecard.ErrCapacity) || len(data) != 0 {
		t.Fatalf("lyrics below minimum: %d bytes, %v", len(data), err)
	}
}

// BenchmarkRenderSingleCard measures a typical poster export after font initialization.
func BenchmarkRenderSingleCard(b *testing.B) {
	card := frameCard("poster", false)
	if _, err := sharecard.Render(card); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		if _, err := sharecard.Render(card); err != nil {
			b.Fatal(err)
		}
	}
}

// 外观开关影响底色和封面采样，并验证宋体使用真实字形。
func TestRenderAppearanceSwitches(t *testing.T) {
	cover := image.NewRGBA(image.Rect(0, 0, 40, 40))
	draw.Draw(cover, cover.Bounds(), image.NewUniform(color.RGBA{220, 30, 40, 255}), image.Point{}, draw.Src)
	gray, err := png.Decode(bytes.NewReader(mustRender(t, sharecard.Card{Template: "poster", Square: true, Cover: cover, Palette: sharecard.PaletteMonochrome})))
	if err != nil {
		t.Fatal(err)
	}
	pixel := color.NRGBAModel.Convert(gray.At(970, 180)).(color.NRGBA)
	if pixel.R != pixel.G || pixel.G != pixel.B || pixel.R < 85 || pixel.R > 91 {
		t.Fatalf("monochrome cover pixel = %#v, want gray with source luminance", pixel)
	}
	light, err := png.Decode(bytes.NewReader(mustRender(t, sharecard.Card{Template: "note", Square: true, Palette: sharecard.PaletteLight})))
	if err != nil {
		t.Fatal(err)
	}
	dark, err := png.Decode(bytes.NewReader(mustRender(t, sharecard.Card{Template: "note", Square: true, Palette: sharecard.PaletteDark})))
	if err != nil {
		t.Fatal(err)
	}
	lightPixel := color.NRGBAModel.Convert(light.At(12, 12)).(color.NRGBA)
	darkPixel := color.NRGBAModel.Convert(dark.At(12, 12)).(color.NRGBA)
	if int(lightPixel.R)+int(lightPixel.G)+int(lightPixel.B) <= int(darkPixel.R)+int(darkPixel.G)+int(darkPixel.B) {
		t.Fatalf("palette brightness light=%#v dark=%#v", lightPixel, darkPixel)
	}
	base := mustRender(t, sharecard.Card{Template: "note", Square: true, Lines: []sharecard.Line{{Text: "宋体歌词"}}})
	serif := mustRender(t, sharecard.Card{Template: "note", Square: true, Font: sharecard.FontSerif, Lines: []sharecard.Line{{Text: "宋体歌词"}}})
	if bytes.Equal(base, serif) {
		t.Fatal("serif rendering is identical to sans rendering")
	}
}

// 原先做成深底的模板切到浅色时，正文区域也必须变亮，不能用深字覆盖深底。
func TestRenderLightPaletteChangesDarkTemplateSurfaces(t *testing.T) {
	for _, template := range []string{"vinyl", "cassette", "story"} {
		card := frameCard(template, true)
		card.Palette = sharecard.PaletteLight
		img, err := png.Decode(bytes.NewReader(mustRender(t, card)))
		if err != nil {
			t.Fatal(err)
		}
		red, green, blue, _ := img.At(50, 760).RGBA()
		if min(red, green, blue) < 0xb000 {
			t.Errorf("%s: light background RGB=(%x, %x, %x)", template, red, green, blue)
		}
	}
}

func mustRender(t *testing.T, card sharecard.Card) []byte {
	t.Helper()
	data, err := sharecard.Render(card)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// MM_FRAMES 下导出生产图片供人工视觉检查，不用像素快照断言布局。
func TestShareCardFrames(t *testing.T) {
	directory := os.Getenv("MM_FRAMES")
	if directory == "" {
		t.Skip("MM_FRAMES is not set")
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	var artwork image.Image
	if path := os.Getenv("MM_SHARE_COVER"); path != "" {
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		artwork, _, err = image.Decode(file)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, template := range []string{"", "cinema", "vinyl", "polaroid", "ticket", "poster", "note", "cassette", "story"} {
		for _, square := range []bool{false, true} {
			name := template
			if name == "" {
				name = "minimal"
			}
			if square {
				name += "-square"
			} else {
				name += "-portrait"
			}
			card := frameCard(template, square)
			if artwork != nil {
				card.Cover = artwork
			}
			data, err := sharecard.Render(card)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if err := os.WriteFile(filepath.Join(directory, name+".png"), data, 0o600); err != nil {
				t.Fatal(err)
			}
			card.Lines = []sharecard.Line{
				{Text: "让风慢慢经过", Translation: "Let the evening wind pass softly."},
				{Text: "你会听见远方", Translation: "You will hear the world beyond."},
				{Text: "我们一起出发", Translation: "We will find our way together."},
			}
			data, err = sharecard.Render(card)
			if err != nil {
				t.Fatalf("%s three lines: %v", name, err)
			}
			if err := os.WriteFile(filepath.Join(directory, name+"-three-lines.png"), data, 0o600); err != nil {
				t.Fatal(err)
			}
			card.Cover = nil
			data, err = sharecard.Render(card)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(directory, name+"-no-cover.png"), data, 0o600); err != nil {
				t.Fatal(err)
			}
			card.Cover, card.Lines, card.URL = nil, nil, ""
			data, err = sharecard.Render(card)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(directory, name+"-empty.png"), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	// 长标题和拖动二维码的帧只供人工核对角标避让，不做像素断言。
	longTitle := frameCard("minimal", false)
	longTitle.Title = "一个特别长的歌名 · A Very Long Song Title That Keeps Going On"
	if artwork != nil {
		longTitle.Cover = artwork
	}
	data, err := sharecard.Render(longTitle)
	if err != nil {
		t.Fatalf("long title: %v", err)
	}
	if err := os.WriteFile(filepath.Join(directory, "footer-long-title.png"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	dragged := frameCard("poster", false)
	dragged.QR = sharecard.QRPlacement{X: 0.04, Y: 0.04, Set: true}
	data, err = sharecard.Render(dragged)
	if err != nil {
		t.Fatalf("poster dragged QR: %v", err)
	}
	if err := os.WriteFile(filepath.Join(directory, "poster-qr-dragged.png"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

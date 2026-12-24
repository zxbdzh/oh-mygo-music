package sharecard_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	imageDraw "golang.org/x/image/draw"
	"mygo-music/internal/sharecard"
)

// 测试表独立于应用目录和渲染分支：漏接入口或把两个变体导成同一张图都会失败。
var templateMatrix = [...]string{
	"", "swiss", "magazine", "poster",
	"vinyl", "cd", "polaroid", "ticket", "receipt", "cassette",
	"journal", "note", "note:sticker",
	"walkman", "tiles", "retro", "retro:pixel",
	"chat", "chat:mint", "chat:night", "chat:pop", "chat:mono",
	"cinema", "cyber", "story",
	"ink", "book", "bamboo", "dunhuang",
}

func matrixCard(template string, square bool) sharecard.Card {
	card := frameCard(template, square)
	card.Title, card.Artist = "晚风来信 · Evening Post", "Sample Artist"
	card.URL = "https://example.com/s/card-test"
	card.Lines = []sharecard.Line{
		{Text: "夜色沿街亮起", Translation: "The street lights come on."},
		{Text: "晚风\n捎来一封信", Translation: "The wind brings a letter.", Highlight: true},
	}
	card.Message, card.Byline = "给晚归的朋友", "样例 / 2026.12.24"
	if template == "magazine" {
		// 定稿中的杂志使用宋体和左对齐；这两个开关并非模板锁定项。
		card.Font, card.Alignment = sharecard.FontSerif, sharecard.AlignLeft
	}
	return card
}

// T03：每种外观在两种画幅下都能从整张 PNG 及半尺寸 JPEG 扫回测试链接。
func TestTemplateScannabilityMatrix(t *testing.T) {
	directory := os.Getenv("MM_FRAMES")
	if directory != "" {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	seen := make(map[[32]byte]string)
	for _, template := range templateMatrix {
		for _, square := range []bool{false, true} {
			name := strings.ReplaceAll(template, ":", "-")
			if name == "" {
				name = "minimal"
			}
			wantHeight, suffix := 1600, "-portrait"
			if square {
				wantHeight, suffix = 1200, "-square"
			}
			name += suffix
			t.Run(name, func(t *testing.T) {
				card := matrixCard(template, square)
				data := mustRender(t, card)
				img, err := png.Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				if img.Bounds().Size() != image.Pt(sharecard.CardWidth, wantHeight) {
					t.Fatalf("PNG size: %v", img.Bounds())
				}
				hash := sha256.Sum256(data)
				if other := seen[hash]; other != "" {
					t.Fatalf("same PNG as %s", other)
				}
				seen[hash] = name
				small := image.NewRGBA(image.Rect(0, 0, sharecard.CardWidth/2, wantHeight/2))
				imageDraw.CatmullRom.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
				var compressed bytes.Buffer
				if err := jpeg.Encode(&compressed, small, &jpeg.Options{Quality: 85}); err != nil {
					t.Fatal(err)
				}
				if directory != "" {
					for ext, frame := range map[string][]byte{".png": data, "-half.jpg": compressed.Bytes()} {
						if err := os.WriteFile(filepath.Join(directory, name+ext), frame, 0o600); err != nil {
							t.Fatal(err)
						}
					}
				}
				for _, kind := range []string{"PNG", "half JPEG"} {
					t.Run(kind, func(t *testing.T) {
						if kind == "half JPEG" {
							img, err = jpeg.Decode(&compressed)
							if err != nil {
								t.Fatal(err)
							}
						}
						assertQR(t, img, card.URL)
					})
				}
			})
		}
	}
}

// 强制外观只作用于指定模板；普通模板继续响应用户选择。
func TestTemplateAppearanceConstraints(t *testing.T) {
	book := matrixCard("book", true)
	before := mustRender(t, book)
	book.Font, book.Alignment = sharecard.FontSerif, sharecard.AlignLeft
	if !bytes.Equal(before, mustRender(t, book)) {
		t.Fatal("book did not retain its fixed serif and alignment")
	}
	cyber := matrixCard("cyber", true)
	before = mustRender(t, cyber)
	cyber.Palette = sharecard.PaletteMonochrome
	if !bytes.Equal(before, mustRender(t, cyber)) {
		t.Fatal("cyber did not retain its dark neon palette")
	}
	cyber.Template = "chat:pop"
	before = mustRender(t, cyber)
	cyber.Palette, cyber.Alignment = sharecard.PaletteLight, sharecard.AlignLeft
	if bytes.Equal(before, mustRender(t, cyber)) {
		t.Fatal("chat variant ignored the user appearance")
	}
}

// 三种不同的正文排法都给寄语和拖入的二维码留空间；超容量时不返回残缺图片。
func TestExtendedTemplateTextAndDrag(t *testing.T) {
	for _, template := range []string{"magazine", "chat:mint", "book"} {
		t.Run(template, func(t *testing.T) {
			card := matrixCard(template, true)
			card.Cover = nil
			card.Lines = nil
			mustRender(t, card)
			card.Lines = []sharecard.Line{{Text: "晚风\n捎来一封信", Translation: "A letter arrives in the evening wind.", Highlight: true}}
			card.QR = sharecard.QRPlacement{X: 0.68, Y: 0.47, Set: true}
			if template == "book" {
				card.QR.Y = 0.16
			}
			data, box, err := sharecard.RenderWithQR(card)
			if err != nil || box.Empty() {
				t.Fatalf("dragged QR: %v, %v", box, err)
			}
			if box.Min.Y == int(float64(card.QR.Y)*1200+0.5) {
				t.Fatalf("QR was not moved away from edited text: %v", box)
			}
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			assertQR(t, img, card.URL)
			card.Message = strings.Repeat("Do not cut off this message.\n", 120)
			if data, err := sharecard.Render(card); !errors.Is(err, sharecard.ErrCapacity) || len(data) != 0 {
				t.Fatalf("overflow: %d bytes, %v", len(data), err)
			}
		})
	}
}

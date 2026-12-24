// Command icon 从同一份 Oh 字形生成桌面和官网资源。在仓库根目录运行 go run ./icon。
package main

import (
	"bytes"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"mygo-music/icon/internal/mark"
)

func main() {
	// Icon Composer 需要分层的透明矢量图，不能再套一层圆角。
	for _, doc := range []string{"AppIcon.icon", "AppIcon-dev.icon"} {
		assets := filepath.Join("icon", doc, "Assets")
		write(filepath.Join(assets, "porcelain.svg"), mark.SVG(mark.Porcelain))
		write(filepath.Join(assets, "oh.svg"), mark.SVG(mark.Letters))
		write(filepath.Join(assets, "dot.svg"), mark.SVG(mark.Dot))
	}

	standard := mark.SVG(mark.Tile + mark.Letters + mark.Dot)
	app := encode(ui.MustParseSVG(standard).Image(1024, 1024, nil))
	write("resources/icon.png", app)
	write("resources/icon-dev.png", app)
	write("website/public/icon.png", app)

	// 托盘、侧栏、回顾卡和网站导航均以小尺寸展示。
	small := mark.SVG(mark.Tile + mark.Small)
	write("website/public/favicon.svg", small)
	write("internal/app/tray/tray.png", encode(ui.MustParseSVG(small).Image(256, 256, nil)))
	write("internal/app/tray/tray-template.png", encode(mark.Template(36)))
}

func encode(img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		log.Fatal(err)
	}
	return b.Bytes()
}

func write(path string, data []byte) {
	if err := os.WriteFile(path, data, 0o644); err != nil {
		log.Fatal(err)
	}
}

package sharecard

import "image/color"

// CardPalette 是歌词卡的底色和文字配色。
type CardPalette string

const (
	PaletteFollowCover CardPalette = ""
	PaletteLight       CardPalette = "light"
	PaletteDark        CardPalette = "dark"
	PaletteMonochrome  CardPalette = "monochrome"
)

// CardFont 是歌词和歌名使用的字体。
type CardFont string

const (
	FontSans  CardFont = ""
	FontSerif CardFont = "serif"
)

// CardAlignment 是歌词正文的水平对齐方式。
type CardAlignment string

const (
	AlignCenter CardAlignment = ""
	AlignLeft   CardAlignment = "left"
)

// CardTextSize 是歌词卡的初始字号档位。
type CardTextSize string

const (
	TextSizeSmall  CardTextSize = "small"
	TextSizeMedium CardTextSize = ""
	TextSizeLarge  CardTextSize = "large"
)

func themeForCard(card Card) cardTheme {
	theme := colorsFromCover(card.Cover)
	theme.palette = card.Palette
	switch card.Palette {
	case PaletteLight:
		theme = cardTheme{
			paper: colorNRGBA(247, 246, 240), dark: colorNRGBA(29, 34, 38), accent: colorNRGBA(196, 211, 194),
			ink: colorNRGBA(26, 30, 32), muted: colorNRGBA(92, 102, 101), palette: card.Palette,
		}
	case PaletteDark:
		theme = cardTheme{
			paper: colorNRGBA(24, 28, 32), dark: colorNRGBA(9, 12, 16), accent: colorNRGBA(71, 91, 96),
			ink: colorNRGBA(241, 242, 237), muted: colorNRGBA(177, 184, 181), palette: card.Palette,
		}
	case PaletteMonochrome:
		theme = cardTheme{
			paper: colorNRGBA(255, 255, 255), dark: colorNRGBA(0, 0, 0), accent: colorNRGBA(210, 210, 210),
			ink: colorNRGBA(12, 12, 12), muted: colorNRGBA(88, 88, 88), palette: card.Palette,
		}
	}
	return theme
}

func colorNRGBA(red, green, blue uint8) color.NRGBA {
	return color.NRGBA{R: red, G: green, B: blue, A: 255}
}

func textSizeScale(size CardTextSize) (int, int) {
	switch size {
	case TextSizeSmall:
		return 17, 20
	case TextSizeLarge:
		return 23, 20
	default:
		return 20, 20
	}
}

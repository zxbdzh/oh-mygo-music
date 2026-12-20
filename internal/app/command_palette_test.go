package app

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// ⌘K 打开命令面板，拼音能找到中文命令，Esc 关闭。
func TestCommandPalettePinyin(t *testing.T) {
	i18n.SetLanguage(i18n.Chinese)
	defer i18n.SetLanguage(i18n.English)
	a := newTestApp()
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	st := &a.commandPalette
	if !ensureSignal(&st.open).Peek() {
		t.Fatal("Cmd+K did not open the palette")
	}
	if len(st.matches) == 0 {
		t.Fatal("the palette listed nothing")
	}
	tt.Type("shezhi")
	settled(tt)
	titles := make([]string, len(st.matches))
	for i, m := range st.matches {
		titles[i] = m.title
	}
	if len(st.matches) == 0 || st.matches[0].title != T("Settings…") {
		t.Fatalf("pinyin did not find Settings (query %q): %q", st.query, titles)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ensureSignal(&st.open).Peek() {
		t.Fatal("Escape left the palette open")
	}
}

// 面板直接搜队列里的歌，回车跳到那一首。
func TestCommandPaletteFindsQueueSong(t *testing.T) {
	a := newTestApp()
	a.pl.Cue([]music.Track{song("1", "晴天"), song("2", "雨天")})
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	tt.Type("yutian")
	settled(tt)
	st := &a.commandPalette
	at := -1
	for i, m := range st.matches {
		if m.title == "雨天" {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("pinyin did not find the queued song: %+v", st.matches)
	}
	st.at = at
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ensureSignal(&st.open).Peek() {
		t.Fatal("Enter left the palette open")
	}
	if cur := a.pl.Current(); cur == nil || cur.ID != "2" {
		t.Fatalf("Enter played %v, want the queued song", cur)
	}
}

// 命令面板对齐内容区中轴：有侧栏时让开侧栏，播放页盖住侧栏时按整窗居中。
func TestCommandPaletteCentersOnContent(t *testing.T) {
	a := newTestApp()
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	settled(tt)
	row, ok := tt.Find(T("Settings…"))
	if !ok {
		t.Fatal("the palette has no Settings row")
	}
	const panelW = float32(560)
	side := navWidth(1200)
	if want := side + (1200-side-panelW)/2; math.Abs(float64(row.X-want)) > 1 {
		t.Fatalf("with the sidebar the palette starts at %.1f, want %.1f", row.X, want)
	}
	a.nowPlaying.Set(true)
	settled(tt)
	if row, ok = tt.Find(T("Settings…")); !ok {
		t.Fatal("the palette went away with Now Playing")
	}
	if want := (1200 - panelW) / 2; math.Abs(float64(row.X-want)) > 1 {
		t.Fatalf("over Now Playing the palette starts at %.1f, want %.1f", row.X, want)
	}
}

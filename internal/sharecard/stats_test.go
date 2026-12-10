package sharecard

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// 分享图固定 720x1280，能直接保存，不依赖窗口。
func TestRenderStatsCard(t *testing.T) {
	data, err := RenderStats(StatsCard{
		Title: "2026 Review", BrandMark: "M", TopLabel: "Most Played", ArtistLabel: "Artists",
		Total: "12 hr 40 min", Meta: "48 plays · 32 songs",
		Metrics: [][2]string{{"Active", "18 days"}, {"Streak", "4 days"}, {"New", "12 songs"}},
		TopSong: "Song", TopSongDetail: "12 plays", TopArtist: "Artist",
		PeakLabel: "Peak", PeakHour: "22:00",
		NightLabel: "Latest 23:40", NightTitle: "Song",
		Footer: "On this device",
	})
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != StatsCardWidth || img.Bounds().Dy() != StatsCardHeight {
		t.Fatalf("size %v", img.Bounds().Size())
	}
	if dir := os.Getenv("MM_FRAMES"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, "stats-card.png"), data, 0o644)
	}
}

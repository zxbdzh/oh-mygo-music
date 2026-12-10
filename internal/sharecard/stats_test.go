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
		Title: "2026 年度回顾", Subtitle: "MyGo Music", Total: "12 小时 40 分",
		Meta: "48 次播放 · 32 首歌 · 14 位歌手",
		Metrics: [][2]string{
			{"活跃天数", "18 天"}, {"最长连续", "4 天"},
			{"新听到", "12 首"}, {"单曲最多", "夜航 · 播放 12 次"},
		},
		TopTitle: "最常听",
		Top:      []StatsCardItem{{Name: "夜航", Detail: "30 分钟"}, {Name: "海边的房间", Detail: "20 分钟"}},
		Footer:   "只统计这台设备",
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

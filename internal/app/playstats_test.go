package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func withPlayStatsFile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := playStatsFile
	playStatsFile = func() string { return filepath.Join(dir, "play-stats.jsonl") }
	t.Cleanup(func() { playStatsFile = old })
	return dir
}

// 每次播放追加一行，读回来顺序和内容不变；写坏的行不拖累整份记录。
func TestPlayStatsAppendAndRead(t *testing.T) {
	withPlayStatsFile(t)
	first := playStatsEvent{At: time.Now(), Source: "netease", TrackID: "1", Title: "A", Heard: 60_000}
	second := playStatsEvent{At: time.Now(), Source: "netease", TrackID: "2", Title: "B", Heard: 30_000, Finished: true}
	for _, ev := range []playStatsEvent{first, second} {
		if err := appendPlayStats(ev); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	bad, err := os.OpenFile(playStatsFile(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.WriteString("not json\n"); err != nil {
		t.Fatal(err)
	}
	bad.Close()
	got, err := readPlayStats()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Title != "A" || !got[1].Finished {
		t.Fatalf("read %+v", got)
	}
	if got[0].Heard != 60_000 {
		t.Errorf("heard %d", got[0].Heard)
	}
}

// 汇总按本机时区切天、切小时、切星期，Top 按时长排。
func TestSummarizePlayStats(t *testing.T) {
	at := time.Date(2026, 12, 7, 22, 30, 0, 0, time.Local) // 周一
	events := []playStatsEvent{
		{At: at, Source: "netease", TrackID: "1", Title: "A", Artists: []string{"X"}, Heard: 180_000},
		{At: at.Add(2 * time.Hour), Source: "netease", TrackID: "1", Title: "A", Artists: []string{"X"}, Heard: 60_000},
		{At: at.Add(24 * time.Hour), Source: "local", TrackID: "2", Title: "B", Artists: []string{"Y"}, Heard: 120_000},
	}
	sum := summarizePlayStats(events)
	if sum.TotalMs != 360_000 || sum.Plays != 3 || sum.Songs != 2 || sum.Artists != 2 {
		t.Fatalf("totals %+v", sum)
	}
	if sum.ActiveDays != 2 {
		t.Errorf("active days %d", sum.ActiveDays)
	}
	// 第二条跨到次日 0 点，第三条 24 小时后仍是 22 点、落在周二。
	if sum.Hourly[22] != 300_000 || sum.Hourly[0] != 60_000 || sum.Weekday[0] != 180_000 || sum.Weekday[1] != 180_000 {
		t.Errorf("hourly %v weekday %v", sum.Hourly, sum.Weekday)
	}
	if len(sum.TopSongs) != 2 || sum.TopSongs[0].Name != "A" || sum.TopSongs[0].Ms != 240_000 {
		t.Errorf("top songs %+v", sum.TopSongs)
	}
}

// 导出把同一份记录写成带 summary 的 JSON，保存位置由测试指定。
func TestExportPlayStats(t *testing.T) {
	withPlayStatsFile(t)
	if err := appendPlayStats(playStatsEvent{At: time.Now(), Source: "netease", TrackID: "1", Title: "A", Heard: 60_000}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "out.json")
	old := savePlayStatsAs
	savePlayStatsAs = func(*app, string, string) (string, error) { return path, nil }
	t.Cleanup(func() { savePlayStatsAs = old })

	a := &app{}
	a.exportPlayStats()
	if a.toast != T("Listening history exported") {
		t.Fatalf("toast %q", a.toast)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out playStatsExport
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.App != "mygo-music" || out.Summary.Plays != 1 || len(out.Plays) != 1 {
		t.Fatalf("export %+v", out)
	}
}

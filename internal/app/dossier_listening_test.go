package app

import (
	"strings"
	"testing"
	"time"

	"mygo-music/internal/music"
)

// 档案的收听回顾只报本机按来源和编号记下的次数与最晚时间，乱序写入也要取对，关闭或没有记录时不写。
func TestDossierListening(t *testing.T) {
	a := newTestApp()
	tr := music.Track{Source: a.library.id, ID: "7", Name: "A"}
	older := time.Date(2026, 3, 1, 9, 0, 0, 0, time.Local)
	newer := older.AddDate(0, 0, 2)
	// 乱序写入：先写较新的，再写较旧的；同编号的其他来源不参与。
	a.listenTotals = map[trackKey]listenTotal{}
	for _, ev := range []playStatsEvent{
		{Source: tr.Source, TrackID: tr.ID, At: newer, Heard: 60_000},
		{Source: tr.Source, TrackID: tr.ID, At: older, Heard: 30_000},
		{Source: "other", TrackID: tr.ID, At: newer.AddDate(0, 0, 5), Heard: 60_000},
	} {
		countListen(a.listenTotals, ev)
	}

	got := a.dossierListening(tr)
	for _, want := range []string{Tf("%d plays", 2), T("Last played"), newer.Local().Format("01-02 15:04"), T("On this device only")} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, newer.AddDate(0, 0, 5).Local().Format("01-02 15:04")) {
		t.Fatalf("other source leaked into %q", got)
	}

	// 同编号的其他来源、节目、缺 ID、非当前音源和没有记录的都不写。
	for name, other := range map[string]music.Track{
		"other source": {Source: "other", ID: tr.ID},
		"program":      {Source: tr.Source, ID: tr.ID, ShowID: "9"},
		"no id":        {Source: tr.Source},
		"no source":    {ID: tr.ID},
		"unknown":      {Source: tr.Source, ID: "8"},
	} {
		if text := a.dossierListening(other); text != "" {
			t.Fatalf("%s should not show listening: %q", name, text)
		}
	}

	a.settings.PlayStatsOff = true
	if text := a.dossierListening(tr); text != "" {
		t.Fatalf("history off should not show listening: %q", text)
	}
	a.settings.PlayStatsOff = false

	// 清空统计后缓存一起丢，档案不再显示已删的记录。
	withPlayStatsFile(t)
	a.clearPlayStats()
	if text := a.dossierListening(tr); text != "" {
		t.Fatalf("cleared plays remained in dossier: %q", text)
	}
}

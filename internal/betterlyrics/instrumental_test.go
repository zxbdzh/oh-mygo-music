package betterlyrics

import (
	"path/filepath"
	"testing"

	"mygo-music/internal/music"
)

// 纯音乐标记跨重启有效；无效候选不能覆盖已有选择，也不能导致整个覆盖库下次打不开。
func TestInstrumentalOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "overrides.json")
	s, err := NewOverrideStore(path)
	if err != nil {
		t.Fatal(err)
	}
	k := SongKey{Source: "test", StableID: "1"}
	if err := s.MarkInstrumental(k); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(k, music.Lyrics{}); err == nil {
		t.Fatal("accepted empty lyrics")
	}
	s, err = NewOverrideStore(path)
	if err != nil || !s.Instrumental(k) || s.Get(k) == nil {
		t.Fatal(err)
	}
	if err := s.Put(k, music.Lyrics{LRC: "[00:01.00]test"}); err != nil || s.Instrumental(k) {
		t.Fatal(err)
	}
	if err := s.Delete(k); err != nil || s.Get(k) != nil {
		t.Fatal(err)
	}
}

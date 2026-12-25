package listening

import (
	"context"
	"strings"
)

// Catalog 另走插件调用，整本目录的网络等待不能阻塞暂停、退出等本机写入。
func (s *Session) Catalog(ctx context.Context, point Point) Result {
	book, chapter, _ := strings.Cut(point.ID, "-")
	if book != point.ShowID || !number.MatchString(book) || !number.MatchString(chapter) ||
		point.StartAt < 0 || point.StartAt > 604800000 || point.Tone != "" && !number.MatchString(point.Tone) {
		return Result{Err: invalid}
	}
	r := s.Plugin.Listening(ctx, Request{"op": "catalog", "user": s.User, "id": point.ID, "finished": point.Finished})
	if r.Err != nil || r.Missing {
		return r
	}
	if r.User != s.User || r.Index < 0 || r.Index >= len(r.Queue) || r.End && !point.Finished {
		return Result{Err: invalid}
	}
	// 只有自然播完的章可以推进一个位置，缺章或版本不符不能自动找替代。
	at := r.Index
	if point.Finished && !r.End {
		at--
	}
	if at < 0 || r.Queue[at].ID != point.ID {
		return Result{Err: invalid}
	}
	for i := range r.Queue {
		tr := &r.Queue[i]
		if tr.ShowID != book || !number.MatchString(strings.TrimPrefix(tr.ID, book+"-")) || !strings.HasPrefix(tr.ID, book+"-") {
			return Result{Err: invalid}
		}
		tr.Source, tr.StartAt, tr.Resume = Source, 0, false
		tr.Description = r.Queue[0].Description
	}
	return r
}

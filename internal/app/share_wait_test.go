package app

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-music/internal/sharecard"
)

// 分享渲染等待的两道时限：单次回调最多等 sharePostWait，整个等待最多 shareWaitLimit，
// 后者不随每次回调重置，慢机器上不会无限等下去。
const (
	sharePostWait  = 2 * time.Second
	shareWaitLimit = 15 * time.Second
)

// untilShare 等分享草稿的渲染结果就绪：照常执行主线程回调和 tester.Frame，
// 超时时报告所等阶段和草稿的有效状态，不打印歌词、寄语、链接等内容。
func untilShare(t *testing.T, tester *ui.Tester, posted chan func(), draft *shareDraft, stage string, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(shareWaitLimit)
	for {
		tester.Frame()
		if ready() {
			return
		}
		wait := time.Until(deadline)
		if wait <= 0 {
			t.Fatalf("share render timed out after %s waiting for %s: %s", shareWaitLimit, stage, shareWaitState(draft))
		}
		select {
		case fn := <-posted:
			fn()
		case <-time.After(min(wait, sharePostWait)):
		}
	}
}

// shareWaitState 只给标志和计数，供超时时定位卡在哪一步。
func shareWaitState(draft *shareDraft) string {
	if draft == nil {
		return "draft=nil"
	}
	kind := "none"
	switch {
	case draft.renderError == nil:
	case errors.Is(draft.renderError, sharecard.ErrCapacity):
		kind = "capacity"
	default:
		kind = "other"
	}
	return fmt.Sprintf("open=%t loading=%t coverLoading=%t rendering=%t png=%t preview=%t thumbs=%d/%d capacity=%d fill=%t error=%s",
		ensureSignal(&draft.open).Peek(), draft.loading, draft.coverLoading, draft.rendering,
		len(draft.png) > 0, draft.preview != nil, len(draft.thumbs), shareFeaturedCount, len(draft.thumbCapacity),
		draft.thumbFill != nil, kind)
}

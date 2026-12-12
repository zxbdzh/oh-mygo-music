package app

import (
	"context"
	"testing"
)

// 回归：导出完成后没释放导出槽位，之后每次导出都提示「已有一个律动视频正在导出」。
func TestStageVideoReleasedAfterExport(t *testing.T) {
	a := newTestApp()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	job := &stageVideoJob{track: song("1", "甲"), recordDone: make(chan struct{}), ctx: ctx, cancel: cancel}
	a.stageVideo = job

	a.finishStageVideoRecording(job, nil)

	if a.stageVideo != nil {
		t.Fatal("导出结束后还占着导出槽位")
	}
	if job.status != T("Video exported") {
		t.Fatalf("status %q", job.status)
	}
	if job.recordDone != nil {
		t.Fatal("recordDone 没有关闭")
	}
}

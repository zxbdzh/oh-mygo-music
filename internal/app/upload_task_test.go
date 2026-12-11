package app

import (
	"strings"
	"testing"
)

// 勾了投稿平台就先确认一次公开投递，取消则不导出也不上传。
func TestStageVideoExportAsksBeforePublicUpload(t *testing.T) {
	a := newTestApp()
	a.settings.UploadTargets = "bilibili"
	previousSave := saveStageVideoAs
	saveStageVideoAs = func(*app, string, string) (string, error) { return "", nil }
	t.Cleanup(func() { saveStageVideoAs = previousSave })

	d := stageVideoDraftForTest(a)
	d.targets = []string{"bilibili"}
	a.beginStageVideoExport(d)
	if a.uploadAsk == nil {
		t.Fatal("公开投稿前没有确认")
	}
	if len(a.backgroundTasks) != 0 || a.stageVideo != nil {
		t.Fatal("还没确认就开始导出了")
	}
}

// stageVideoDraftForTest 是面板上最普通的一次导出草稿。
func stageVideoDraftForTest(a *app) stageVideoDraft {
	return a.stageVideoDraftFor(song("1", "甲"), false)
}

// 导出完成后同一张任务卡接着显示上传，传完才结案。
func TestStageVideoUploadContinuesTheSameTask(t *testing.T) {
	a := newTestApp()
	previous := uploadFileFunc
	uploadFileFunc = func(video, title, tag string, cover []byte, targets []string) ([]string, []string, error) {
		return []string{"Bilibili"}, nil, nil
	}
	t.Cleanup(func() { uploadFileFunc = previous })

	job := &stageVideoJob{
		track:      song("1", "甲"),
		outputPath: "out.mp4",
		options:    stageVideoOptions{targets: []string{"bilibili"}},
	}
	job.task = a.newBackgroundTask("甲", "Stage video")
	job.task.status = T("Video exported")
	ch := posts(a)
	a.updateStageVideoTask(job)
	until(t, ch, func() bool { return job.uploaded })

	if job.task.state != backgroundTaskSucceeded {
		t.Fatalf("任务卡停在 %v", job.task.state)
	}
	if !strings.Contains(job.task.status, "Bilibili") {
		t.Fatalf("结案状态没提到上传结果: %q", job.task.status)
	}
}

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
	var got map[string]uploadPostFields
	uploadFileFunc = func(video string, cover []byte, targets []string, posts map[string]uploadPostFields) ([]string, []string, error) {
		got = posts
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
	if fields, ok := got["bilibili"]; !ok || fields.title != "甲" {
		t.Fatalf("投稿字段没按平台给到: %+v", got)
	}
}

// 预设里的标题和简介用 {song}、{artist} 展开，标签按逗号拆开。
func TestUploadPresetFillsTheSongIntoThePost(t *testing.T) {
	a := newTestApp()
	a.settings.UploadPresets = map[string]*uploadPreset{
		"douyin": {Title: "{song}", Description: "{artist}《{song}》律动视频", Tags: "音乐, 律动，，音乐"},
	}

	fields := a.uploadFieldsFor("douyin", song("1", "甲"))

	if fields.title != "甲" {
		t.Fatalf("标题模板没展开: %q", fields.title)
	}
	if fields.description == "" || strings.Contains(fields.description, "{") {
		t.Fatalf("简介模板没展开: %q", fields.description)
	}
	if len(fields.tags) != 2 || fields.tags[0] != "音乐" || fields.tags[1] != "律动" {
		t.Fatalf("标签没拆对: %v", fields.tags)
	}
}

// 没写预设时仍用「歌手 - 歌名」，不因预设为空而投空标题。
func TestUploadPresetFallsBackToTheTrackTitle(t *testing.T) {
	a := newTestApp()
	fields := a.uploadFieldsFor("bilibili", song("1", "甲"))
	if fields.title != "甲" {
		t.Fatalf("默认标题不对: %q", fields.title)
	}
	if len(fields.tags) != 0 || fields.description != "" {
		t.Fatalf("空预设不该带内容: %+v", fields)
	}
}

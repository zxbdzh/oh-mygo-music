package app

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// 缺少同档位文件大小时明确显示估算假设，不为估大小调用 Stream。
func (a *app) downloadEstimate(items []downloadPromptItem, dir, quality string) (bytes float64, assumed, unknown int) {
	for _, item := range items {
		if !item.included || item.reusable(dir, quality) != nil {
			continue
		}
		tr := &item.track
		if stream := a.pl.Stream(); stream != nil && sameTrack(tr, a.pl.Current()) && stream.Quality == quality && stream.Size > 0 && tr.PlaybackID == "" && a.pl.Current().PlaybackID == "" {
			bytes += float64(stream.Size)
			continue
		}
		if tr.Duration <= 0 {
			unknown++
			continue
		}
		switch quality {
		case "standard":
			assumed = 128
		case "high":
			assumed = 320
		case "lossless":
			assumed = 1000
		default:
			unknown++
			continue
		}
		bytes += float64(tr.Duration) * float64(assumed) / 8
	}
	return
}

func (a *app) spaceHint(button ui.Element, tracks []music.Track, prompt *downloadPromptState) {
	hoverTip(a, button, T("Download"), func(panel ui.Element) {
		dir, quality := a.downloadFolder(), a.downloadQuality()
		var items []downloadPromptItem
		if prompt != nil {
			items, dir, quality = prompt.items, prompt.folder, a.resolveDownloadQuality(prompt.quality)
		} else {
			items, _ = a.collectDownloadPromptItems(tracks)
		}
		a.previewPanel(panel)
		panel.Style(s.Width(290), s.Gap(5))
		ui.Text(T("Download")+"  ·  "+a.qualityDisplayName(quality)).Style(s.FontSize(14), s.FontWeight(600))
		bytes, assumed, unknown := a.downloadEstimate(items, dir, quality)
		if bytes > 0 || unknown == 0 {
			info := fmt.Sprintf("%.1f MiB", bytes/(1<<20))
			if assumed != 0 {
				info += fmt.Sprintf("  ·  %d kbps", assumed)
			}
			hintLine(Tf("Estimated audio: %s", info))
		}
		if unknown > 0 {
			hintLine(Tf("Not included in estimate: %d", unknown))
		}
		if dir == "" {
			return
		}
		hintLine(Tf("Folder: %s", dir))
		// 只读卷信息；移出时不再回填，不创建目录也不访问下载任务。
		free := ui.NewSignal("")
		ui.Show(func() bool { return free.Get() != "" }, func() { hintLine(free.Get()) })
		active := true
		ui.OnCleanup(func() { active = false })
		ui.OnCleanup(ui.Current().After(120*time.Millisecond, func() {
			go func() {
				available, ok := diskAvailable(dir)
				a.post(func() {
					if !active || !ok {
						return
					}
					text := Tf("Free space: %s", fmt.Sprintf("%.1f GiB", float64(available)/(1<<30)))
					if bytes > float64(available) {
						text += "  ·  " + T("May not fit")
					}
					free.Set(text)
				})
			}()
		}))
	})
}

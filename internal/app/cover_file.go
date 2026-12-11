package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/local"
	"mygo-music/internal/music"
)

// coverExt 按内容判断封面文件的扩展名，含点；认不出时返回空。
// 另存和随下载都保留源站格式，所以扩展名只能看字节，不能沿用地址的后缀。
func coverExt(b []byte) string {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return ".jpg"
	case len(b) >= 8 && string(b[:4]) == "\x89PNG":
		return ".png"
	case len(b) >= 6 && string(b[:4]) == "GIF8":
		return ".gif"
	case len(b) >= 2 && b[0] == 'B' && b[1] == 'M':
		return ".bmp"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return ".webp"
	case len(b) >= 12 && string(b[4:8]) == "ftyp":
		// AVIF 和 HEIC 都是 ISO 媒体文件，靠 ftyp 的品牌区分。
		switch brand := string(b[8:12]); brand {
		case "avif", "avis":
			return ".avif"
		case "heic", "heix", "hevc", "heim", "heis", "mif1", "msf1":
			return ".heic"
		}
	}
	return ""
}

// loadCoverBytes 取封面的原始字节和扩展名。本地曲库读文件；在线源按原图地址
// 取，不走 SizedImage 的缩图，所以存下来的是源站的分辨率与格式。
func loadCoverBytes(ctx context.Context, u string, localSource bool) ([]byte, string) {
	if u == "" || ctx.Err() != nil {
		return nil, ""
	}
	if path, localFile := music.PathOf(u); localFile {
		// 只有本地曲库能提供文件路径，在线插件不能借封面读取任意文件。
		if !localSource {
			return nil, ""
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > downloadCoverLimit {
			return nil, ""
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, ""
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, downloadCoverLimit+1))
		if err != nil || len(data) > downloadCoverLimit {
			return nil, ""
		}
		return data, coverExt(data)
	}
	ctx, cancel := context.WithTimeout(ctx, downloadResourceTimeout)
	defer cancel()
	data, err := music.FetchImageContext(ctx, u, downloadCoverLimit)
	if err != nil {
		return nil, ""
	}
	return data, coverExt(data)
}

// writeCoverFile 写封面文件；同名文件已存在时保留旧图，不覆盖。
func writeCoverFile(path string, data []byte) bool {
	if path == "" || len(data) == 0 {
		return false
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return false // 已有同名封面，或目录不可写
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close()) == nil
}

// saveDownloadCover 在音频发布后写同名封面。封面是可选的附带产物：
// 取不到、格式认不出或写不进去都只跳过，不影响已完成的下载。
func saveDownloadCover(ctx context.Context, audioPath, imageURL string, localSource bool) bool {
	if imageURL == "" || audioPath == "" || ctx.Err() != nil {
		return false
	}
	data, ext := loadCoverBytes(ctx, imageURL, localSource)
	if ext == "" {
		return false
	}
	path := strings.TrimSuffix(audioPath, filepath.Ext(audioPath)) + ext
	return writeCoverFile(path, data)
}

// 测试替换另存对话框，自动验收不弹原生窗口。
var saveCoverAs = func(a *app, name, ext, directory string) (string, error) {
	kind := strings.ToUpper(strings.TrimPrefix(ext, "."))
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: a.win, Title: T("Save Cover"),
		DefaultPath:       filepath.Join(directory, name+ext),
		Filters:           []mygo.FileFilter{{Name: kind, Extensions: []string{strings.TrimPrefix(ext, ".")}}},
		CreateDirectories: true,
	})
}

// saveCover 取当前歌曲的封面另存到用户选择的位置。取图会联网，不能卡住界面，
// 所以先下到内存，再回主线程弹系统对话框。
func (a *app) saveCover(tr *music.Track) {
	if tr == nil || tr.Album.ImageURL == "" {
		a.toast = T("This song has no cover")
		return
	}
	var fromLocal bool
	if lib := a.trackLib(tr); lib != nil {
		_, fromLocal = lib.src.(*local.Source)
	}
	url := tr.Album.ImageURL
	go func() {
		data, ext := loadCoverBytes(context.Background(), url, fromLocal)
		a.post(func() {
			if a.quitting {
				return
			}
			if ext == "" {
				a.toast = T("Could not get the cover")
				return
			}
			dir, _ := mygo.App.Path(mygo.PathDownloads)
			if a.settings.DownloadDirectory != "" {
				dir = a.settings.DownloadDirectory
			}
			name := downloadBaseName(tr.Name, tr.ArtistNames(), a.settings.DownloadName)
			path, err := saveCoverAs(a, name, ext, dir)
			if err != nil || path == "" {
				return
			}
			if err := os.WriteFile(path, data, 0o644); err != nil {
				a.toast = T("Could not save the cover")
				return
			}
			a.toast = T("Cover saved")
		})
	}()
}

// saveCoverItem 给歌曲菜单加“保存封面…”；没有封面时置灰，并说明原因。
func (a *app) saveCoverItem(m *ui.Menu, tr *music.Track) {
	item := m.Item(T("Save Cover…")).Icon(menuIcon(iconSaveCover))
	if tr == nil || tr.Album.ImageURL == "" {
		item.Disabled(true).Subtitle(T("This song has no cover"))
		return
	}
	if item.Chosen() {
		a.saveCover(tr)
	}
}

// saveCoverButton 是“保存封面”的图标按钮；没有封面时置灰并说明原因。
func (a *app) saveCoverButton(key string, tr *music.Track, size float32, color s.Color) ui.Element {
	c := ui.Current()
	label := T("Save Cover")
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	b := iconButton(c.Key(key), iconSaveCover, size, color, label)
	if tr == nil || tr.Album.ImageURL == "" {
		return b.Disabled(true).Tooltip(T("This song has no cover"))
	}
	b.Tooltip(label)
	b.OnClick(func() {
		a.saveCover(tr)
	})
	return b
}

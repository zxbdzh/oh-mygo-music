package stagevideo

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// 固定的 LGPL Windows 构建；升级时同时更新版本、地址、大小和哈希。
const (
	ffmpegVersion = "n9.1-15-gf808c539ae"
	ffmpegSize    = 82801119
	ffmpegSHA256  = "72de42f51f1010389e26b61e3691c322a8c04350065fabe1e8a26496e114c95d"
	ffmpegURL     = "https://github.com/BtbN/FFmpeg-Builds/releases/download/autobuild-2026-12-08-12-40/ffmpeg-n9.1-15-gf808c539ae-win64-lgpl-shared-9.1.zip"
)

// ffmpegMirrors 是国内常用的 GitHub 代理，官方地址兜底；每个都校验哈希，
// 代理出错时下载下一份。
var ffmpegMirrors = []string{
	"https://ghfast.top/" + ffmpegURL,
	"https://gh-proxy.com/" + ffmpegURL,
	"https://ghproxy.net/" + ffmpegURL,
	ffmpegURL,
}

// FindFFmpeg 返回可用的 ffmpeg：系统 PATH 上的，或已经下载到 baseDir 的。
func FindFFmpeg(baseDir string) (string, bool) {
	if path, err := exec.LookPath("ffmpeg"); err == nil {
		return path, true
	}
	if baseDir == "" {
		return "", false
	}
	exe := filepath.Join(baseDir, "stagevideo-ffmpeg-"+ffmpegVersion, "ffmpeg.exe")
	if info, err := os.Stat(exe); err == nil && info.Mode().IsRegular() {
		return exe, true
	}
	return "", false
}

// EnsureFFmpeg 返回可用的 ffmpeg.exe：已经下载过就直接用，否则下载一次
// LGPL 构建并校验。baseDir 是应用的用户数据目录。
func EnsureFFmpeg(ctx context.Context, baseDir string, progress func(done, total int64)) (string, error) {
	// 系统已经装了 ffmpeg 就直接用：自用的机器上不必再下 80MB 构建。
	if path, ok := FindFFmpeg(baseDir); ok {
		return path, nil
	}
	if runtime.GOOS != "windows" {
		return "", errors.New("stagevideo: automatic ffmpeg download is only for Windows")
	}
	if baseDir == "" {
		return "", errors.New("stagevideo: no directory for ffmpeg")
	}
	target := filepath.Join(baseDir, "stagevideo-ffmpeg-"+ffmpegVersion)
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return "", err
	}
	archive := filepath.Join(baseDir, "stagevideo-ffmpeg-"+ffmpegVersion+".zip.part")
	defer os.Remove(archive)
	var downloadErr error
	for _, mirror := range ffmpegMirrors {
		downloadErr = downloadFFmpeg(ctx, mirror, archive, progress)
		if downloadErr == nil {
			break
		}
		os.Remove(archive)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	if downloadErr != nil {
		return "", downloadErr
	}
	if err := os.MkdirAll(target+".tmp", 0o755); err != nil {
		return "", err
	}
	defer os.RemoveAll(target + ".tmp")
	if err := extractFFmpeg(archive, target+".tmp"); err != nil {
		return "", err
	}
	os.RemoveAll(target)
	if err := os.Rename(target+".tmp", target); err != nil {
		return "", err
	}
	return filepath.Join(target, "ffmpeg.exe"), nil
}

func downloadFFmpeg(ctx context.Context, url, path string, progress func(done, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("stagevideo: ffmpeg download: %s", res.Status)
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".ffmpeg-*.part")
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		file.Close()
		if !ok {
			os.Remove(file.Name())
		}
	}()
	hash := sha256.New()
	var written int64
	buf := make([]byte, 1<<20)
	for {
		n, readErr := res.Body.Read(buf)
		if n > 0 {
			if _, err := file.Write(buf[:n]); err != nil {
				return err
			}
			hash.Write(buf[:n])
			written += int64(n)
			if progress != nil {
				progress(written, res.ContentLength)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if ffmpegSize > 0 && written != ffmpegSize {
		return fmt.Errorf("stagevideo: ffmpeg is %d bytes, want %d", written, ffmpegSize)
	}
	if ffmpegSHA256 != "" {
		got := hex.EncodeToString(hash.Sum(nil))
		if got != ffmpegSHA256 {
			return fmt.Errorf("stagevideo: ffmpeg digest %s, want %s", got, ffmpegSHA256)
		}
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	ok = true
	return nil
}

// extractFFmpeg 只取 zip 里 bin/ 下面的文件和库，挡住跳出目标目录的条目。
func extractFFmpeg(archive, dir string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		name := filepath.ToSlash(entry.Name)
		var rel string
		switch {
		case strings.Contains(name, "/bin/"):
			rel = name[strings.Index(name, "/bin/")+len("/bin/"):]
		case strings.HasSuffix(name, "/LICENSE.txt"):
			// LGPL 要求随二进制保留许可文本。
			rel = "LICENSE.txt"
		default:
			continue
		}
		if rel == "" || strings.Contains(rel, "..") || strings.HasPrefix(rel, "/") {
			continue
		}
		out := filepath.Join(dir, filepath.FromSlash(rel))
		if !strings.HasPrefix(out, dir+string(filepath.Separator)) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		src, err := entry.Open()
		if err != nil {
			return err
		}
		dst, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			src.Close()
			return err
		}
		_, copyErr := io.Copy(dst, src)
		src.Close()
		closeErr := dst.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "ffmpeg.exe")); err != nil {
		return errors.New("stagevideo: the ffmpeg archive has no ffmpeg.exe")
	}
	return nil
}

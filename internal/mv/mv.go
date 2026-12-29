// Package mv 把一首歌对应到一条在线 MV，并把它解析成能直接播放的静音视频流。
//
// 首版只接 B 站：搜索候选由听众确认后写入绑定，没有绑定时也可以由 AutoMatch
// 按严格门槛自己认定一条（Binding.Auto）；解析结果带有效期缓存。
// 视频只是画面，声音仍由播放器负责，所以这里不关心音轨。
package mv

import (
	"errors"
	"time"
)

// ErrUnauthorized 表示登录态失效。换源修不好，应该让听众重新登录。
var ErrUnauthorized = errors.New("mv: sign-in required or expired")

// Candidate 是一次搜索里的一条待确认结果。它不是绑定，听众确认前不生效。
type Candidate struct {
	// Source 是候选来自哪个 MV 源；同一视频 ID 在不同源之间不可互换。
	Source    SourceID
	VideoID   string
	Title     string
	Uploader  string
	Duration  time.Duration
	Thumbnail string
	Score     float64
	Reasons   []string
}

// Binding 是一首歌与一条 MV 的对应关系，键为音源、曲目 ID 和 MV 源。
// 同一首歌可以在每个 MV 源各存一条，Selected 记录当前用哪条。
// 旧版本没有 MVSource 字段，加载时按 B 站处理。
type Binding struct {
	Source      string   `json:"source"`
	TrackID     string   `json:"trackId"`
	MVSource    SourceID `json:"mvSource,omitempty"`
	TrackName   string   `json:"trackName,omitempty"`
	TrackArtist string   `json:"trackArtist,omitempty"`
	VideoID     string   `json:"videoId"`
	Title       string   `json:"title,omitempty"`
	Uploader    string   `json:"uploader,omitempty"`
	Thumbnail   string   `json:"thumbnail,omitempty"`
	DurationMs  int64    `json:"durationMs,omitempty"`
	OffsetMs    int      `json:"offsetMs,omitempty"`
	// Auto 表示这条来自自动匹配，不是听众挑的；听众手动选一条就覆盖它。
	Auto      bool      `json:"auto,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Key 是绑定在存储里的主键。不同 MV 源的同名 ID 会撞，所以必须带上源。
func (b Binding) Key() string { return bindingKey(b.Source, b.TrackID, b.MVSource) }

// SongKey 只标识歌曲，用来记录这首歌当前选中的 MV 源。
func (b Binding) SongKey() string { return songKey(b.Source, b.TrackID) }

func songKey(source, trackID string) string { return source + "\x00" + trackID }

func bindingKey(source, trackID string, mvSource SourceID) string {
	return songKey(source, trackID) + "\x00" + string(normalizeSource(mvSource))
}

// normalizeSource 把旧数据里的空源当作 B 站。
func normalizeSource(id SourceID) SourceID {
	if id == "" {
		return SourceBilibili
	}
	return id
}

// QualityOptions 控制 B 站视频选轨，清晰度优先于同档位的帧率偏好。
type QualityOptions struct {
	MaxHeight   int
	Prefer60FPS bool
}

func (o QualityOptions) Limit() int {
	switch o.MaxHeight {
	case 480, 720:
		return o.MaxHeight
	default:
		return 1080
	}
}

// StreamInfo 只保留所选视频轨的属性，可安全用于界面和诊断。
type StreamInfo struct {
	Height  int    `json:"height,omitempty"`
	Quality int    `json:"quality,omitempty"` // B 站 qn 编号
	FPS     int    `json:"fps,omitempty"`
	Kind    string `json:"kind,omitempty"`
}

// Resolution 返回清晰度档位。裁剪过或不同宽高比的片源，像素高度可能和档位不同。
func (s StreamInfo) Resolution() int {
	switch s.Quality {
	case 16:
		return 360
	case 32:
		return 480
	case 64, 74:
		return 720
	case 80, 112, 116:
		return 1080
	default:
		return s.Height
	}
}

// Resolved 是一条可以直接交给播放器的流。
//
// Cookie 不在这里：登录凭据只存在内存和系统凭据管理器里，
// 代理转发时由 Client 补上，避免随解析缓存写进磁盘。
type Resolved struct {
	StreamInfo
	URL       string            `json:"url"`
	Referer   string            `json:"referer"`
	UA        string            `json:"ua,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	ExpiresAt time.Time         `json:"expiresAt"`
	Codec     string            `json:"codec,omitempty"`
}

// Expired 报告这条流还能不能用；留一分钟余量，避免刚好卡在过期边上。
func (r Resolved) Expired(now time.Time) bool {
	return r.URL == "" || (!r.ExpiresAt.IsZero() && now.Add(time.Minute).After(r.ExpiresAt))
}

// 解析结果的保守有效期。B 站直链的 deadline 通常 45 分钟，这里留出余量。
const resolveTTL = 25 * time.Minute

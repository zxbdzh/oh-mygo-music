package listening

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"time"

	"mygo-music/internal/i18n"
	"mygo-music/internal/music"
)

// Point 只来自当前身份的实际收听，不从混有阅读历史的浏览列表推断。
type Point struct {
	music.Track
	Tone     string `json:"tone"`
	Finished bool   `json:"finished"`
}
type Result struct {
	User     string          `json:"user"`
	Device   string          `json:"device"`
	Binding  string          `json:"binding"`
	Last     int64           `json:"last"`
	Legacy   int             `json:"legacy"`
	Marks    map[string]Mark `json:"marks"`
	Follow   *Follow         `json:"follow"`
	File     File            `json:"file"`
	Latest   *Point          `json:"latest"`
	Index    int             `json:"index"`
	End      bool            `json:"end"`
	Complete bool            `json:"complete"`
	Queue    []music.Track   `json:"queue"`
	Tone     string          `json:"tone"`
	Position int64           `json:"position"`
	Fallback bool            `json:"fallback"`
	Missing  bool            `json:"missing"`
	Speed    Speed           `json:"-"`
	Err      error           `json:"-"`
}

// Follow 是这次合并里另一台设备给出的更新进度，宿主据此跟随正在播的书。
type Follow struct {
	Book string `json:"book"`
	Mark Mark   `json:"mark"`
}

type Request map[string]any

type Plugin interface {
	Listening(context.Context, Request) Result
}

// Session 只属于一次已确认的账号和目录。网络等待不占用插件的本机写入顺序。
type Session struct {
	Plugin       Plugin
	Config       Config
	User, Device string
	binding      string
	ctx          context.Context
	Close        context.CancelFunc
	mu           sync.Mutex
	tail         chan struct{}
	playing      string
	network      sync.Mutex
}

func New(plugin Plugin, c Config, state Result) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	// 即使本机已换 WebDAV 地址，仍用插件当前绑定写本机进度，不向新地址发送。
	binding := state.Binding
	if binding == "" {
		binding = c.Binding()
	}
	return &Session{Plugin: plugin, Config: c, User: state.User, Device: state.Device, binding: binding, ctx: ctx, Close: cancel}
}

func (s *Session) Playing(book string) {
	s.mu.Lock()
	s.playing = book
	s.mu.Unlock()
}

// 事件由播放器线程按顺序入队，暂停不能被早到但晚写入的定时采样覆盖。
func (s *Session) Local(req Request) <-chan Result {
	s.mu.Lock()
	before, done := s.tail, make(chan struct{})
	s.tail = done
	if req["op"] == "merge" {
		req["playing"] = s.playing
	}
	s.mu.Unlock()
	result := make(chan Result, 1)
	go func() {
		defer close(done)
		if before != nil {
			<-before
		}
		req["user"], req["binding"] = s.User, s.binding
		if s.ctx.Err() != nil {
			result <- Result{Err: s.ctx.Err()}
			return
		}
		result <- s.Plugin.Listening(s.ctx, req)
	}()
	return result
}

func (s *Session) Sync() Result {
	return s.SyncWithSpeed(Speed{})
}

func (s *Session) SyncWithSpeed(local Speed) Result {
	s.network.Lock()
	defer s.network.Unlock()
	if s.ctx.Err() != nil {
		return Result{Err: s.ctx.Err()}
	}
	ctx, cancel := context.WithTimeout(s.ctx, 25*time.Second)
	defer cancel()
	folder, err := s.Config.Open(s.User)
	if err != nil {
		return Result{Err: err}
	}
	r := s.exchange(ctx, folder)
	if r.Err == nil && device.MatchString(s.Device) {
		r.Speed = folder.exchangeSpeed(ctx, s.Device, local)
	}
	return r
}

func (s *Session) exchange(ctx context.Context, folder *Folder) Result {
	files, err := folder.Read(ctx)
	if err != nil {
		return Result{Err: err}
	}
	merged := <-s.Local(Request{"op": "merge", "files": files})
	if merged.Err != nil {
		return merged
	}
	if !merged.File.valid(s.Device) {
		return Result{Err: invalid}
	}
	if len(merged.File.Books) > 0 {
		unchanged := false
		for _, file := range files {
			if file.Device == s.Device {
				unchanged = reflect.DeepEqual(file, merged.File)
				break
			}
		}
		if !unchanged {
			if err = folder.Write(ctx, s.Device, merged.File); err != nil {
				merged.Err = err
				return merged
			}
		}
	}
	// 跟随决定挂在 merge 那次结果上，done 只更新时间戳；丢掉它就等于没有跟随。
	done := <-s.Local(Request{"op": "done"})
	if done.Err == nil {
		done.Follow = merged.Follow
	}
	return done
}

func (s *Session) Resume(id string) Result {
	r := <-s.Local(Request{"op": "resume", "id": id})
	if r.Err != nil {
		return r
	}
	if len(r.Queue) > 0 {
		if !number.MatchString(r.Tone) {
			return Result{Err: errors.New(i18n.T("Could not read the voice"))}
		}
		for i := range r.Queue {
			r.Queue[i].Source = Source
		}
	}
	return r
}

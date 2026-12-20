package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"mygo-music/internal/local"
	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

type stageModel struct {
	name, hash string
	size       int64
}

var stageModels = []stageModel{
	{"beat_this-wgsl.bin", "6365ae5ba2e42922772da01fbfd0bde8dd20b7362a679018e78a5f251fe8a967", 41102271},
	{"htdemucs-wgsl.bin", "27d5331a74a4e23b18172b3d59d0378e698fd79bc0d0fed3316da77e3a37d8d1", 91838176},
}

type stageAudioFile struct {
	token                    string
	track                    music.Track
	path, recording, address string
	cache                    *player.Cache
}
type stageBeatState struct {
	dir   string
	ready atomic.Bool
	// 三个页面各持有只读快照，协议线程不读取主线程上的活动任务。
	audio   atomic.Pointer[stageAudioFile]
	video   atomic.Pointer[stageAudioFile]
	preview atomic.Pointer[stageAudioFile]
	cancel  context.CancelFunc
}

func installStageModels(ctx context.Context, dir string, download bool) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	for _, m := range stageModels {
		path := filepath.Join(dir, m.name)
		if f, e := os.Open(path); e == nil {
			h := sha256.New()
			n, e := io.Copy(h, io.LimitReader(f, m.size+1))
			f.Close()
			if e == nil && n == m.size && hex.EncodeToString(h.Sum(nil)) == m.hash {
				continue
			}
		}
		if !download {
			return os.ErrNotExist
		}
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://github.com/chthollyphile/folia-major/releases/download/models-v1/"+m.name, nil)
		if e != nil {
			return e
		}
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			return e
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return fmt.Errorf("model HTTP %d", resp.StatusCode)
		}
		tmp, e := os.CreateTemp(dir, m.name+"-*.part")
		if e != nil {
			resp.Body.Close()
			return e
		}
		h := sha256.New()
		n, e := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, m.size+1))
		resp.Body.Close()
		closeErr := tmp.Close()
		if e == nil {
			e = closeErr
		}
		if e == nil && (n != m.size || hex.EncodeToString(h.Sum(nil)) != m.hash) {
			e = errors.New("invalid stage model digest")
		}
		if e == nil {
			e = os.Rename(tmp.Name(), path)
		}
		if e != nil {
			os.Remove(tmp.Name())
			return e
		}
	}
	return nil
}

func (a *app) prepareStageModels(download bool) {
	s := &a.stageWeb.beats
	if s.cancel != nil || s.ready.Load() || s.dir == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	s.cancel = cancel
	go func() {
		err := installStageModels(ctx, s.dir, download)
		cancel()
		a.post(func() {
			s.cancel = nil
			if err == nil {
				s.ready.Store(true)
				if download && !a.quitting {
					a.settings.StageBeatMode = "on"
					a.settings.save()
					a.say(T("Beat analysis enabled"))
				}
			} else if download {
				a.say(T("Could not download or verify beat models"))
			}
		})
	}()
}

func (a *app) stageBeatMenu(m *ui.Menu) {
	mode := a.stageBeatsFor(a.pl.Current())
	for _, opt := range []struct{ id, label string }{{"", N("Off")}, {"cached", N("Cached analysis only")}, {"on", N("Analyze available audio")}} {
		m.Item(T(opt.label)).Radio(mode == opt.id).Disabled(opt.id == "on" && !a.stageWeb.beats.ready.Load()).OnClick(func() {
			a.settings.StageBeatMode = opt.id
			a.saveStageDisplay()
		})
	}
	if !a.stageWeb.beats.ready.Load() {
		m.Item(T("Download analysis models (133 MB)")).Disabled(a.stageWeb.beats.cancel != nil).OnClick(func() {
			a.prepareStageModels(true)
		})
	}
}

func newStageAudioFile(token string, epoch uint64) *stageAudioFile {
	return &stageAudioFile{token: token, address: fmt.Sprintf("/analysis/%s/%d/audio", token, epoch)}
}

func (a *app) setStageAnalysisTrack(tr *music.Track, epoch uint64) {
	s := &a.stageWeb
	s.beats.audio.Store(nil)
	if a.settings.StageBeatMode != "on" || !s.beats.ready.Load() {
		return
	}
	audio := newStageAudioFile(s.token, epoch)
	audio.track, audio.cache = *tr, a.pl.Cache
	if tr.Source == local.ID && a.local != nil {
		audio.path = a.local.TrackPath(tr.ID)
	}
	if stream := a.pl.Stream(); stream != nil {
		audio.recording = stream.PlaybackID
	}
	s.beats.audio.Store(audio)
}

func (a *app) serveStageAnalysis(w http.ResponseWriter, r *http.Request) {
	s := &a.stageWeb
	rest, ok := strings.CutPrefix(r.URL.Path, "/analysis/"+s.token+"/")
	audio := s.beats.audio.Load()
	if !ok {
		if audio = s.beats.video.Load(); audio != nil {
			rest, ok = strings.CutPrefix(r.URL.Path, "/analysis/"+audio.token+"/")
		}
	}
	if !ok {
		if audio = s.beats.preview.Load(); audio != nil {
			rest, ok = strings.CutPrefix(r.URL.Path, "/analysis/"+audio.token+"/")
		}
	}
	if !ok || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	if rest == "events" {
		key := r.URL.Query().Get("key")
		digest, err := hex.DecodeString(key)
		if err != nil || len(digest) != 32 {
			http.NotFound(w, r)
			return
		}
		file, err := os.Open(filepath.Join(s.beats.dir, key+".json"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		w.Header().Set("Content-Type", "application/json")
		io.Copy(w, io.LimitReader(file, 2<<20))
		return
	}
	if !s.beats.ready.Load() {
		http.NotFound(w, r)
		return
	}
	var f *os.File
	if audio != nil && audio.address == r.URL.Path {
		if audio.path != "" {
			f, _ = os.Open(audio.path)
		} else if audio.cache != nil {
			f = audio.cache.OpenStageAudio(audio.track, audio.recording)
		}
	} else {
		for _, m := range stageModels {
			if rest == m.name {
				f, _ = os.Open(filepath.Join(s.beats.dir, m.name))
				break
			}
		}
	}
	if f == nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "audio", stat.ModTime(), f)
}

func (a *app) saveStageEvents(epoch uint64, value json.RawMessage) {
	s := &a.stageWeb
	if a.settings.StageBeatMode != "on" || epoch != s.epoch || s.song.key == "" || len(value) > 2<<20 {
		return
	}
	var events struct{ Beats, Downbeats []float64 }
	if json.Unmarshal(value, &events) != nil || len(events.Beats) == 0 {
		return
	}
	name := filepath.Join(s.beats.dir, s.song.key+".json")
	go atomicWrite(name, value)
}

func (a *app) initStageModels() {
	if p, err := mygo.App.Path(mygo.PathUserData); err == nil {
		a.stageWeb.beats.dir = filepath.Join(p, "stage-analysis")
		if a.settings.StageBeatMode == "on" {
			a.prepareStageModels(false)
		}
	}
}

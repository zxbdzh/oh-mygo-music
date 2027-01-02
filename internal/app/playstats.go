package app

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"mygo-music/internal/music"
	"mygo-music/internal/player"
)

// 本机听歌统计：每次播放结算追加一行到 play-stats.jsonl。
//
// 与 playreport.go 的平台上报互相独立：关掉某个源的听歌打卡（Record）时
// 本地照样记录，统计只在这台机器上，不联网。
// shortcut: 只在播放结算时落盘，进程被杀最多丢当前这一首；要更细的粒度
// 再加定时快照。
type playStatsEvent struct {
	// At 是起播时间，由结算时刻减去实听时长近似；跨暂停会有几分钟误差，
	// 只影响“某天/某小时”的归属，不影响总时长。
	At      time.Time `json:"at"`
	Source  string    `json:"source"`
	TrackID string    `json:"trackId"`
	Title   string    `json:"title"`
	Artists []string  `json:"artists,omitempty"`
	// 与 Artists 一一对应；旧记录没有这一列时回退首字头像。
	ArtistCovers []string `json:"artistCovers,omitempty"`
	ArtistIDs    []string `json:"artistIds,omitempty"`
	Album        string   `json:"album,omitempty"`
	AlbumID      string   `json:"albumId,omitempty"`
	Cover        string   `json:"cover,omitempty"`
	Duration     int64    `json:"durationMs,omitempty"`
	Heard        int64    `json:"heardMs"`
	Finished     bool     `json:"finished"`
}

// 测试替换成本地临时文件，不碰用户的统计。
var playStatsFile = func() string {
	return filepath.Join(userDataDir(""), "play-stats.jsonl")
}

var playStatsMu sync.Mutex

func appendPlayStats(ev playStatsEvent) error {
	b, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	playStatsMu.Lock()
	defer playStatsMu.Unlock()
	path := playStatsFile()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

func readPlayStats() ([]playStatsEvent, error) {
	f, err := os.Open(playStatsFile())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var events []playStatsEvent
	scanner := bufio.NewScanner(f)
	// 一天几百条，默认 64KB 一行足够；坏行跳过，不让一行弄丢整份统计。
	for scanner.Scan() {
		var ev playStatsEvent
		if json.Unmarshal(scanner.Bytes(), &ev) == nil && ev.Heard > 0 {
			events = append(events, ev)
		}
	}
	return events, scanner.Err()
}

// setupPlayStats 把播放器的每次结算收进本机统计。
func (a *app) setupPlayStats() {
	a.pl.Listened = func(end player.PlayEnd) {
		if a.settings.PlayStatsOff || end.Heard <= 0 {
			return
		}
		// 短听不是明确的“不喜欢”；只在本次 DJ 选歌时临时避开。
		if !end.Finished && end.Heard < 20*time.Second && end.Duration > 40*time.Second && end.Track.ShowID == "" {
			if lib := a.libOf(end.Track.Source); lib != nil {
				lib.djSkipped = append([]music.Track{end.Track}, lib.djSkipped[:min(5, len(lib.djSkipped))]...)
			}
		}
		ev := playStatsEvent{
			At:       time.Now().Add(-end.Heard),
			Source:   end.Track.Source,
			TrackID:  end.Track.ID,
			Title:    end.Track.Name,
			AlbumID:  end.Track.Album.ID,
			Album:    end.Track.Album.Name,
			Cover:    end.Track.Album.ImageURL,
			Duration: end.Duration.Milliseconds(),
			Heard:    end.Heard.Milliseconds(),
			Finished: end.Finished,
		}
		for _, artist := range end.Track.Artists {
			ev.Artists = append(ev.Artists, artist.Name)
			ev.ArtistCovers = append(ev.ArtistCovers, artist.ImageURL)
			ev.ArtistIDs = append(ev.ArtistIDs, artist.ID)
		}
		// 写盘失败不打断播放，下次还能继续记。
		if appendPlayStats(ev) == nil {
			a.listenWrites++
			if a.listenTotals == nil {
				a.listenTotals = make(map[trackKey]listenTotal)
			}
			countListen(a.listenTotals, ev)
		}
		key := trackKey{ev.Source, ev.TrackID}
		a.setRecent(mergeRecent([]music.Track{end.Track}, a.recentTracks), map[trackKey]time.Time{key: ev.At})
		if a.route.page == pageHome || a.route.page == pageRecent || a.route.page == pageSongDossier {
			bump(a.pageRev)
		}
	}
}

// 导出的结构固定为 schema 1，方便同一段提示词直接生成年报。
type playStatsExport struct {
	App        string           `json:"app"`
	Schema     int              `json:"schema"`
	ExportedAt time.Time        `json:"exportedAt"`
	Summary    playStatsSum     `json:"summary"`
	Plays      []playStatsEvent `json:"plays"`
}

type playStatsSum struct {
	TotalMs    int64          `json:"totalMs"`
	Plays      int            `json:"plays"`
	Songs      int            `json:"songs"`
	Artists    int            `json:"artists"`
	ActiveDays int            `json:"activeDays"`
	Daily      []playStatsDay `json:"daily"`
	Hourly     []int64        `json:"hourly"`
	Weekday    []int64        `json:"weekday"`
	TopSongs   []playStatsTop `json:"topSongs"`
	TopArtists []playStatsTop `json:"topArtists"`
	TopAlbums  []playStatsTop `json:"topAlbums"`
	Sources    []playStatsTop `json:"sources"`

	mostPlayed playStatsTop // 仅供回顾使用，导出的榜单仍按时长取前二十。
}

type playStatsDay struct {
	Date string `json:"date"`
	Ms   int64  `json:"ms"`
}

type playStatsTop struct {
	Name   string `json:"name"`
	Artist string `json:"artist,omitempty"`
	Ms     int64  `json:"ms"`
	Plays  int    `json:"plays"`
	Cover  string `json:"cover,omitempty"`
	// ID 与 Source 用来从统计页回到歌曲、歌手或专辑。
	ID     string `json:"id,omitempty"`
	Source string `json:"source,omitempty"`
}

// 统计页的周期；全部不设起点。
type playStatsPeriod int

const (
	playStatsToday playStatsPeriod = iota
	playStatsWeek
	playStatsMonth
	playStatsYear
	playStatsAll
)

// playStatsRange 返回周期的左闭右开区间；“全部”返回零值。
func playStatsRange(period playStatsPeriod, now time.Time) (from, to time.Time) {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch period {
	case playStatsToday:
		return day, day.AddDate(0, 0, 1)
	case playStatsWeek:
		// Go 的 Sunday 是 0：把周一算作一周的开始。
		offset := (int(now.Weekday()) + 6) % 7
		start := day.AddDate(0, 0, -offset)
		return start, start.AddDate(0, 0, 7)
	case playStatsMonth:
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		return start, start.AddDate(0, 1, 0)
	case playStatsYear:
		start := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location())
		return start, start.AddDate(1, 0, 0)
	default:
		return time.Time{}, time.Time{}
	}
}

// 某些平台的头像地址自带裁图参数，再拼尺寸会被拒；统计展示前清掉这些参数。
func statsCoverURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery == "" {
		return raw
	}
	q := u.Query()
	changed := false
	for _, key := range []string{"imageView", "thumbnail", "enlarge", "watermark", "type", "dx", "dy", "image"} {
		if q.Has(key) {
			q.Del(key)
			changed = true
		}
	}
	if !changed {
		return raw
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func filterPlayStats(events []playStatsEvent, from, to time.Time) []playStatsEvent {
	if from.IsZero() {
		return events
	}
	out := make([]playStatsEvent, 0, len(events))
	for _, ev := range events {
		if at := ev.At.Local(); !at.Before(from) && at.Before(to) {
			out = append(out, ev)
		}
	}
	return out
}

// 旧记录没有曲目编号时，首听统计和榜单都按来源和标题区分。
func (ev playStatsEvent) songKey() string {
	if ev.TrackID == "" {
		return ev.Source + "\x00\x00" + ev.Title
	}
	return ev.Source + "\x00" + ev.TrackID
}

func summarizePlayStats(events []playStatsEvent) playStatsSum {
	return summarizePlayStatsBy(events, false)
}

// 先按所选指标排全量记录，再取前二十。导出和回顾始终按时长。
func summarizePlayStatsBy(events []playStatsEvent, byPlays bool) playStatsSum {
	sum := playStatsSum{
		Plays:   len(events),
		Hourly:  make([]int64, 24),
		Weekday: make([]int64, 7),
	}
	songs := map[string]bool{}
	artists := map[string]bool{}
	days := map[string]int64{}
	bySong := map[string]*playStatsTop{}
	byArtist := map[string]*playStatsTop{}
	byAlbum := map[string]*playStatsTop{}
	bySource := map[string]*playStatsTop{}
	add := func(m map[string]*playStatsTop, key, name string, ms int64, cover, artist, id, source string) {
		if name == "" {
			return
		}
		top := m[key]
		if top == nil {
			top = &playStatsTop{Name: name}
			m[key] = top
		}
		top.Ms += ms
		top.Plays++
		if top.Cover == "" {
			top.Cover = cover
		}
		if top.Artist == "" {
			top.Artist = artist
		}
		if top.ID == "" {
			top.ID, top.Source = id, source
		}
	}
	for _, ev := range events {
		at := ev.At.Local()
		day := at.Format("2006-01-02")
		sum.TotalMs += ev.Heard
		days[day] += ev.Heard
		sum.Hourly[at.Hour()] += ev.Heard
		sum.Weekday[(int(at.Weekday())+6)%7] += ev.Heard // 周一起
		key := ev.songKey()
		songs[key] = true
		artist := strings.Join(ev.Artists, " / ")
		add(bySong, key, ev.Title, ev.Heard, statsCoverURL(ev.Cover), artist, ev.TrackID, ev.Source)
		add(byAlbum, ev.Album, ev.Album, ev.Heard, statsCoverURL(ev.Cover), artist, ev.AlbumID, ev.Source)
		for i, name := range ev.Artists {
			artists[name] = true
			cover, id := "", ""
			if i < len(ev.ArtistCovers) {
				cover = ev.ArtistCovers[i]
			}
			if i < len(ev.ArtistIDs) {
				id = ev.ArtistIDs[i]
			}
			add(byArtist, name, name, ev.Heard, statsCoverURL(cover), "", id, ev.Source)
		}
		add(bySource, ev.Source, ev.Source, ev.Heard, "", "", "", "")
	}
	sum.Songs = len(songs)
	sum.Artists = len(artists)
	sum.ActiveDays = len(days)
	for day, ms := range days {
		sum.Daily = append(sum.Daily, playStatsDay{Date: day, Ms: ms})
	}
	sort.Slice(sum.Daily, func(i, j int) bool { return sum.Daily[i].Date < sum.Daily[j].Date })
	// 短歌可能排不进时长榜。先取次数最多的一首，同次数沿用时长榜顺序。
	songRanks := topPlayStats(bySong, len(bySong), byPlays)
	for _, song := range songRanks {
		if song.Plays > sum.mostPlayed.Plays {
			sum.mostPlayed = song
		}
	}
	sum.TopSongs = songRanks[:min(20, len(songRanks))]
	sum.TopArtists = topPlayStats(byArtist, 20, byPlays)
	sum.TopAlbums = topPlayStats(byAlbum, 20, byPlays)
	sum.Sources = topPlayStats(bySource, 20, false)
	return sum
}

func topPlayStats(byName map[string]*playStatsTop, limit int, byPlays bool) []playStatsTop {
	out := make([]playStatsTop, 0, len(byName))
	for _, top := range byName {
		out = append(out, *top)
	}
	sort.Slice(out, func(i, j int) bool {
		if byPlays && out[i].Plays != out[j].Plays {
			return out[i].Plays > out[j].Plays
		}
		if out[i].Ms != out[j].Ms {
			return out[i].Ms > out[j].Ms
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// 统计导出配套的 AI 提示词：只要求模型用文件里的数字，不编造。
const statsAIPrompt = `You are my listening-data visualization designer. Attached is a JSON export from Oh MyGo Music (schema 1): summary holds totals, plays holds each play.

Build a single-file HTML annual report:
1. Use only the numbers in the file. Never invent values; hide anything the file does not have.
2. 1080x1920 portrait, long scroll, Chinese, inline CSS and JS, no external libraries, fonts or images; covers are CSS gradients.
3. Include total time, plays, songs, artists, active days, longest streak, top songs, top artists, monthly trend, 24-hour and weekday distribution, the latest night, and platform split.
4. Add entrance and scroll animation; use tabular numerals; keep it readable without a network.
5. Output one complete index.html that opens by double-clicking.
`

// 回顾页需要的额外事实；首次听歌要对着周期之前的全部记录算。
type playStatsRecap struct {
	Sum           playStatsSum
	LongestStreak int
	FirstTime     int
	FirstTrack    *playStatsEvent
	LatestNight   *playStatsEvent
}

func buildStatsRecap(all []playStatsEvent, from, to time.Time) playStatsRecap {
	inRange := filterPlayStats(all, from, to)
	recap := playStatsRecap{Sum: summarizePlayStats(inRange)}
	recap.LongestStreak = longestStreak(recap.Sum.Daily)
	// 记录可能倒序写入。区分周期前已听过和本期才听过，后者按最早播放时间选首听。
	heardBefore := map[string]bool{}
	if !from.IsZero() {
		for _, ev := range all {
			if ev.At.Before(from) {
				heardBefore[ev.songKey()] = true
			}
		}
	}
	for _, ev := range inRange {
		key := ev.songKey()
		if earlier, seen := heardBefore[key]; !earlier {
			if !seen {
				recap.FirstTime++
				heardBefore[key] = false
			}
			if recap.FirstTrack == nil || ev.At.Before(recap.FirstTrack.At) {
				first := ev
				recap.FirstTrack = &first
			}
		}
		hour := ev.At.Local().Hour()
		if hour >= 5 {
			continue
		}
		if recap.LatestNight == nil || ev.At.After(recap.LatestNight.At) {
			night := ev
			recap.LatestNight = &night
		}
	}
	return recap
}

func longestStreak(days []playStatsDay) int {
	if len(days) == 0 {
		return 0
	}
	best, run := 1, 1
	for i := 1; i < len(days); i++ {
		prev, errPrev := time.Parse("2006-01-02", days[i-1].Date)
		cur, errCur := time.Parse("2006-01-02", days[i].Date)
		if errPrev != nil || errCur != nil {
			continue
		}
		if cur.Sub(prev) == 24*time.Hour {
			run++
			if run > best {
				best = run
			}
		} else {
			run = 1
		}
	}
	return best
}

// 测试替换保存对话框，自动验收不弹原生窗口。
var savePlayStatsAs = func(a *app, name, directory string) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: a.win, Title: T("Export Listening Stats"),
		DefaultPath:       filepath.Join(directory, name),
		Filters:           []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
		CreateDirectories: true,
	})
}

var savePlayStatsCSVAs = func(a *app, name, directory string) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: a.win, Title: T("Export Listening Stats"),
		DefaultPath:       filepath.Join(directory, name),
		Filters:           []mygo.FileFilter{{Name: "CSV", Extensions: []string{"csv"}}},
		CreateDirectories: true,
	})
}

// CSV 是逐次播放明细，交给表格或别的脚本；汇总仍在 JSON 里。
func (a *app) exportPlayStatsCSV() bool {
	events, err := readPlayStats()
	if err != nil {
		a.say(T("Could not read the listening history"))
		return false
	}
	if len(events) == 0 {
		a.say(T("No listening history yet"))
		return false
	}
	directory, _ := mygo.App.Path(mygo.PathDownloads)
	name := "mygo-music-listening-" + time.Now().Format("2006-01-02") + ".csv"
	path, err := savePlayStatsCSVAs(a, name, directory)
	if err != nil || path == "" {
		return false
	}
	var out bytes.Buffer
	writer := csv.NewWriter(&out)
	_ = writer.Write([]string{"startedAt", "source", "trackId", "title", "artists", "album", "heardMs", "finished"})
	for _, ev := range events {
		_ = writer.Write([]string{
			ev.At.Format(time.RFC3339), ev.Source, ev.TrackID, ev.Title,
			strings.Join(ev.Artists, " / "), ev.Album,
			strconv.FormatInt(ev.Heard, 10), strconv.FormatBool(ev.Finished),
		})
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		a.say(T("Could not export the listening history"))
		return false
	}
	if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
		a.say(T("Could not export the listening history"))
		return false
	}
	return true
}

// copyStatsPrompt 复制给 AI 的年度回顾提示词，成功返回 true，由触发它的按钮显示对勾。
func (a *app) copyStatsPrompt() bool {
	if err := copyText(statsAIPrompt); err != nil {
		a.say(T("Could not copy the prompt"))
		return false
	}
	return true
}

// 清空后连内存缓存一起丢，统计页不会再把已删的记录画出来。
func (a *app) clearPlayStats() {
	if err := os.Remove(playStatsFile()); err != nil && !os.IsNotExist(err) {
		a.say(T("Could not clear the listening history"))
		return
	}
	a.statsPage.events = nil
	a.recentGeneration++
	a.listenTotals = nil
	a.recentTracks = nil
	a.recentAt = nil
	a.localSearch.recentDay = 0
	a.statsPage.loaded = false
	a.clearStatsConfirm = false
	a.say(T("Listening history cleared"))
	// 档案页的收听回顾读的是同一份缓存，清空后要让它重画。
	bump(a.pageRev)
	a.redraw()
}

func (a *app) exportPlayStats() bool {
	return a.exportPlayStatsFor(playStatsAll)
}

func statsPeriodSlug(period playStatsPeriod) string {
	switch period {
	case playStatsToday:
		return "today"
	case playStatsWeek:
		return "week"
	case playStatsMonth:
		return "month"
	case playStatsYear:
		return "year"
	default:
		return "all"
	}
}

// exportPlayStatsFor 把一个周期的记录写成 JSON，成功返回 true，由触发它的按钮显示对勾。
func (a *app) exportPlayStatsFor(period playStatsPeriod) bool {
	events, err := readPlayStats()
	if err != nil {
		a.say(T("Could not read the listening history"))
		return false
	}
	from, to := playStatsRange(period, time.Now())
	events = filterPlayStats(events, from, to)
	if len(events) == 0 {
		a.say(T("No listening history yet"))
		return false
	}
	directory, _ := mygo.App.Path(mygo.PathDownloads)
	name := "mygo-music-listening-" + statsPeriodSlug(period) + "-" + time.Now().Format("2006-01-02") + ".json"
	path, err := savePlayStatsAs(a, name, directory)
	if err != nil || path == "" {
		return false
	}
	out := playStatsExport{
		App:        "mygo-music",
		Schema:     1,
		ExportedAt: time.Now(),
		Summary:    summarizePlayStats(events),
		Plays:      events,
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		a.say(T("Could not export the listening history"))
		return false
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		a.say(T("Could not export the listening history"))
		return false
	}
	return true
}

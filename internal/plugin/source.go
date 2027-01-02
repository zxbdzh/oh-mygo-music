package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"strings"
	"time"

	"mygo-music/internal/music"
)

// The answers of a plugin name their tracks without their source, which is
// the plugin: it can't get that wrong, and needn't know its own ID.

func (p *Plugin) stamp(tracks []music.Track) {
	for i := range tracks {
		tracks[i].Source = p.manifest.ID
	}
}

func (p *Plugin) stampBrowse(b *music.Browse) { p.stampSections(b.Sections) }

// 追加区块中的歌曲同样属于插件，避免点播时误用当前选中的其他来源。
func (p *Plugin) stampSections(sections []music.Section) {
	for i := range sections {
		s := &sections[i]
		p.stamp(s.Tracks)
		for k := range s.Playlists {
			p.stamp(s.Playlists[k].Tracks)
		}
	}
}

func (p *Plugin) SignIn() (*music.Account, error) {
	var a music.Account
	if err := p.callWithin(signInTimeout, "signIn", nil, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

func (p *Plugin) SignOut() error { return p.call("signOut", nil, nil) }

// Account is who is signed in, or nil if nobody is.
func (p *Plugin) Account() (*music.Account, error) {
	var a *music.Account
	if err := p.call("account", nil, &a); err != nil {
		return nil, err
	}
	return a, nil
}

// SignInPlatform 固定本次登录目标，不临时修改全局账号或搜索平台。
func (p *Plugin) SignInPlatform(platform string) (*music.Account, error) {
	var a music.Account
	if err := p.callWithin(signInTimeout, "signIn", map[string]string{"platform": platform}, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

func (p *Plugin) SignOutPlatform(platform string) error {
	return p.call("signOut", map[string]string{"platform": platform}, nil)
}

// AccountPlatform 只查询明确平台；旧插件和通用 Source 接口仍保留原来的账号行为。
func (p *Plugin) AccountPlatform(platform string) (*music.Account, error) {
	var a *music.Account
	if err := p.call("account", map[string]string{"platform": platform}, &a); err != nil {
		return nil, err
	}
	return a, nil
}

func (p *Plugin) Search(query string, kind music.SearchKind, offset int) (*music.SearchResult, error) {
	var r music.SearchResult
	err := p.call("search", map[string]any{"query": query, "kind": kind, "offset": offset}, &r)
	if err != nil {
		return nil, err
	}
	p.stamp(r.Tracks)
	for i := range r.Playlists {
		p.stamp(r.Playlists[i].Tracks)
	}
	return &r, nil
}

func (p *Plugin) Suggest(query string) ([]string, error) {
	var out []string
	if err := p.call("suggest", map[string]string{"query": query}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// HotSearches is what people are searching for now, for the empty search field.
func (p *Plugin) HotSearches() ([]string, error) {
	var out []string
	if err := p.call("hotSearches", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *Plugin) Home() (*music.Browse, error) {
	var b music.Browse
	if err := p.call("home", nil, &b); err != nil {
		return nil, err
	}
	p.stampBrowse(&b)
	return &b, nil
}

func (p *Plugin) Browse(page string) (*music.Browse, error) {
	var b music.Browse
	if err := p.call("browse", map[string]string{"page": page}, &b); err != nil {
		return nil, err
	}
	p.stampBrowse(&b)
	return &b, nil
}

// Statistics 复用插件调用桥；没有导出的旧插件仍返回 ErrUnsupported。
func (p *Plugin) Statistics(period string) (*music.Statistics, error) {
	var stats music.Statistics
	if err := p.call("statistics", map[string]string{"period": period}, &stats); err != nil {
		return nil, err
	}
	if err := stats.Validate(); err != nil {
		return nil, err
	}
	return &stats, nil
}

// 空 Key 表示只用插件核实过归属的本机凭据。错误只交固定类别，不转发脚本异常。
func (p *Plugin) QQReport(ctx context.Context, period, key string) music.QQReport {
	if p.manifest.ID != "qqmusic" || !p.Can("qqReportV1") {
		return music.QQReport{Code: "upgrade"}
	}
	input := map[string]string{"period": period}
	if key != "" {
		if !music.ValidQQReportKey(key) {
			return music.QQReport{Code: "format"}
		}
		input["key"] = key
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var raw json.RawMessage
	if err := p.callContext(ctx, "qqReportV1", input, &raw); err != nil {
		return music.QQReport{Code: "network"}
	}
	var r music.QQReport
	if p.diagnostics.echoesQQKey(raw, key) || json.Unmarshal(raw, &r) != nil {
		return music.QQReport{Code: "malformed"}
	}
	switch r.Code {
	case "missing", "unconfirmed", "store", "format", "rejected", "limited", "network", "business", "changed":
		return music.QQReport{Code: r.Code}
	case "":
		if validQQOwner(r.Owner) && r.Statistics.Validate() == nil && r.Statistics.Period == period && r.Footprint != nil && len(r.Footprint.Sections) > 0 {
			p.stampBrowse(r.Footprint)
			return r
		}
	}
	return music.QQReport{Code: "malformed"}
}

func (p *Plugin) Playlists() ([]music.Playlist, error) {
	var ps []music.Playlist
	if err := p.call("playlists", nil, &ps); err != nil {
		return nil, err
	}
	for i := range ps {
		p.stamp(ps[i].Tracks)
	}
	return ps, nil
}

func (p *Plugin) Playlist(id string) (*music.Playlist, error) {
	var pl music.Playlist
	if err := p.call("playlist", map[string]string{"id": id}, &pl); err != nil {
		return nil, err
	}
	p.stamp(pl.Tracks)
	p.stampSections(pl.Sections)
	return &pl, nil
}

// PlaylistTracks asks for the songs after offset, for a playlist too long to
// come whole. A plugin without the action fails the call; the app only asks
// sources that Can("playlistTracks").
func (p *Plugin) PlaylistTracks(id string, offset int) (*music.Page, error) {
	var page music.Page
	if err := p.call("playlistTracks", map[string]any{"id": id, "offset": offset}, &page); err != nil {
		return nil, err
	}
	p.stamp(page.Tracks)
	return &page, nil
}

// 已知曲目只发送 ID，完整云端顺序和增量资料必须来自同一个插件调用。
func (p *Plugin) PlaylistOrder(id string, known []string, liked bool) (*music.PlaylistOrder, error) {
	var order music.PlaylistOrder
	if err := p.call("playlistOrder", map[string]any{"id": id, "known": known, "liked": liked}, &order); err != nil {
		return nil, err
	}
	p.stamp(order.Tracks)
	return &order, nil
}

func (p *Plugin) Album(id string) (*music.AlbumPage, error) {
	var a music.AlbumPage
	if err := p.call("album", map[string]string{"id": id}, &a); err != nil {
		return nil, err
	}
	p.stamp(a.Tracks)
	for i := range a.Tracks {
		track := &a.Tracks[i]
		if track.Album.ID == "" {
			track.Album.ID = id
		}
		if track.Album.ID == id {
			track.AlbumPosition = i + 1
		}
	}
	return &a, nil
}

func (p *Plugin) Artist(id string) (*music.ArtistPage, error) {
	var a music.ArtistPage
	if err := p.call("artist", map[string]string{"id": id}, &a); err != nil {
		return nil, err
	}
	p.stamp(a.Tracks)
	p.stampSections(a.Sections)
	return &a, nil
}

func (p *Plugin) Liked(offset int) (*music.Page, error) {
	var page music.Page
	if err := p.call("liked", map[string]int{"offset": offset}, &page); err != nil {
		return nil, err
	}
	p.stamp(page.Tracks)
	return &page, nil
}

func (p *Plugin) Recent() ([]music.Track, error) {
	var tracks []music.Track
	if err := p.call("recent", nil, &tracks); err != nil {
		return nil, err
	}
	p.stamp(tracks)
	return tracks, nil
}

func (p *Plugin) IsLiked(ids []string) (map[string]bool, error) {
	var liked map[string]bool
	if err := p.call("isLiked", map[string][]string{"ids": ids}, &liked); err != nil {
		return nil, err
	}
	return liked, nil
}

func (p *Plugin) Like(id string, on bool) error {
	return p.call("like", map[string]any{"id": id, "on": on}, nil)
}

func (p *Plugin) LikeEpisode(id string, on bool) error {
	return p.call("likeEpisode", map[string]any{"id": id, "on": on}, nil)
}

func (p *Plugin) CreatePlaylist(name string) (*music.Playlist, error) {
	var pl music.Playlist
	if err := p.call("createPlaylist", map[string]string{"name": name}, &pl); err != nil {
		return nil, err
	}
	return &pl, nil
}

func (p *Plugin) RenamePlaylist(id, name string) error {
	return p.call("renamePlaylist", map[string]string{"id": id, "name": name}, nil)
}

func (p *Plugin) DeletePlaylist(id string) error {
	return p.call("deletePlaylist", map[string]string{"id": id}, nil)
}

func (p *Plugin) AddToPlaylist(id string, trackIDs []string) error {
	return p.call("addToPlaylist", map[string]any{"id": id, "trackIds": trackIDs}, nil)
}

func (p *Plugin) RemoveFromPlaylist(id string, trackIDs []string) error {
	return p.call("removeFromPlaylist", map[string]any{"id": id, "trackIds": trackIDs}, nil)
}

func (p *Plugin) MovePlaylistTrack(id string, from, to int) error {
	return p.call("movePlaylistTrack", map[string]any{"id": id, "from": from, "to": to}, nil)
}

func (p *Plugin) SavePlaylist(id string, on bool) error {
	return p.call("savePlaylist", map[string]any{"id": id, "on": on}, nil)
}

func (p *Plugin) FollowArtist(id string, on bool) error {
	return p.call("followArtist", map[string]any{"id": id, "on": on}, nil)
}

func (p *Plugin) SaveAlbum(id string, on bool) error {
	return p.call("saveAlbum", map[string]any{"id": id, "on": on}, nil)
}

func (p *Plugin) SavedAlbums(offset int) (*music.AlbumList, error) {
	var l music.AlbumList
	if err := p.call("savedAlbums", map[string]int{"offset": offset}, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

func (p *Plugin) Shows() ([]music.Show, error) {
	var out []music.Show
	if err := p.call("shows", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *Plugin) Show(id string, offset int) (*music.ShowPage, error) {
	var page music.ShowPage
	if err := p.call("show", map[string]any{"id": id, "offset": offset}, &page); err != nil {
		return nil, err
	}
	p.stamp(page.Episodes)
	return &page, nil
}

func (p *Plugin) SubscribeShow(id string, on bool) error {
	return p.call("subscribeShow", map[string]any{"id": id, "on": on}, nil)
}

func (p *Plugin) Stations() ([]music.Station, error) {
	var out []music.Station
	if err := p.call("stations", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *Plugin) StationNext(id string) ([]music.Track, error) {
	var tracks []music.Track
	if err := p.call("stationNext", map[string]string{"id": id}, &tracks); err != nil {
		return nil, err
	}
	p.stamp(tracks)
	return tracks, nil
}

// Similar answers songs like the one with id, if the plugin exports similar.
func (p *Plugin) Similar(id string) ([]music.Track, error) {
	var tracks []music.Track
	if err := p.call("similar", map[string]string{"id": id}, &tracks); err != nil {
		return nil, err
	}
	p.stamp(tracks)
	return tracks, nil
}

func (p *Plugin) Comments(trackID string, offset int) (*music.CommentPage, error) {
	var page music.CommentPage
	if err := p.call("comments", map[string]any{"trackId": trackID, "offset": offset}, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

func (p *Plugin) LikeComment(trackID, commentID string, on bool) error {
	return p.call("likeComment", map[string]any{"trackId": trackID, "commentId": commentID, "on": on}, nil)
}

func (p *Plugin) PostComment(trackID, text string) (*music.Comment, error) {
	var cm music.Comment
	if err := p.call("postComment", map[string]string{"trackId": trackID, "text": text}, &cm); err != nil {
		return nil, err
	}
	return &cm, nil
}

func (p *Plugin) CommentsOf(kind, id string, offset int) (*music.CommentPage, error) {
	var page music.CommentPage
	if err := p.call("commentsOf", map[string]any{"kind": kind, "id": id, "offset": offset}, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

func (p *Plugin) LikeCommentOf(kind, id, commentID string, on bool) error {
	return p.call("likeCommentOf", map[string]any{"kind": kind, "id": id, "commentId": commentID, "on": on}, nil)
}

func (p *Plugin) PostCommentOf(kind, id, text string) (*music.Comment, error) {
	var cm music.Comment
	if err := p.call("postCommentOf", map[string]string{"kind": kind, "id": id, "text": text}, &cm); err != nil {
		return nil, err
	}
	return &cm, nil
}

func (p *Plugin) Alternatives(id string) ([]music.Track, error) {
	var tracks []music.Track
	if err := p.call("alternatives", map[string]string{"id": id}, &tracks); err != nil {
		return nil, err
	}
	p.stamp(tracks)
	return tracks, nil
}

// Played tells the plugin a track plays, if it has "played": for its recent
// list, or whatever else it wants to know that for.
func (p *Plugin) Played(t music.Track) {
	if err := p.call("played", map[string]any{"id": t.ID}, nil); err != nil && !errors.Is(err, music.ErrUnsupported) {
		log.Printf("plugin %s: played: %v", p.manifest.ID, err)
	}
}

// Stopped tells the plugin how a play ended, if it has "stopped": for a
// service that counts listening from it. Durations are milliseconds, as a
// track's are.
func (p *Plugin) Stopped(t music.Track, heard, duration, position time.Duration, finished bool) {
	params := map[string]any{
		"id":       t.ID,
		"heard":    heard.Milliseconds(),
		"duration": duration.Milliseconds(),
		"position": position.Milliseconds(),
		"finished": finished,
	}
	if err := p.call("stopped", params, nil); err != nil && !errors.Is(err, music.ErrUnsupported) {
		log.Printf("plugin %s: stopped: %v", p.manifest.ID, err)
	}
}

// Progress tells the plugin where playback stands, if it has "progress": for
// keeping a service's resume point up to date while a track plays.
func (p *Plugin) Progress(t music.Track, position time.Duration) {
	params := map[string]any{"id": t.ID, "position": position.Milliseconds()}
	if err := p.call("progress", params, nil); err != nil && !errors.Is(err, music.ErrUnsupported) {
		log.Printf("plugin %s: progress: %v", p.manifest.ID, err)
	}
}

func (p *Plugin) Lyrics(id string) (*music.Lyrics, error) {
	var l music.Lyrics
	if err := p.call("lyrics", map[string]string{"id": id}, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// LyricsContext 让下载取消与可选歌词超时直接中止插件请求。
func (p *Plugin) LyricsContext(ctx context.Context, id string) (*music.Lyrics, error) {
	var l music.Lyrics
	if err := p.callContext(ctx, "lyrics", map[string]string{"id": id}, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

func (p *Plugin) Stream(id, quality string) (*music.Stream, error) {
	return p.stream(context.Background(), id, quality, true)
}

// StreamContext 让剪辑页关闭时中止插件请求，不必等到播放请求超时。
func (p *Plugin) StreamContext(ctx context.Context, id, quality string) (*music.Stream, error) {
	return p.stream(ctx, id, quality, false)
}

func (p *Plugin) stream(ctx context.Context, id, quality string, recoverLegacyTimeout bool) (*music.Stream, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var result struct {
		music.Stream
		Query map[string]string `json:"privateQuery"`
	}
	if err := p.callWithContext(ctx, "stream", map[string]string{"id": id, "quality": quality}, &result, recoverLegacyTimeout); err != nil {
		return nil, err
	}
	s := result.Stream
	if len(result.Query) != 0 {
		q := url.Values{}
		for k, v := range result.Query {
			q.Set(k, v)
		}
		s.PrivateQuery = q.Encode()
	}
	// The plugin's requestHeaders for audio go with it, under what the
	// stream says itself.
	if u, err := url.Parse(s.URL); err == nil {
		for k, v := range p.HeadersFor(u, KindAudio) {
			if s.Headers == nil {
				s.Headers = map[string]string{}
			}
			if !hasHeader(s.Headers, k) {
				s.Headers[k] = v
			}
		}
	}
	return &s, nil
}

func (p *Plugin) RemotePlay(ids []string, start int, position int64) error {
	return p.call("remotePlay", map[string]any{"ids": ids, "start": start, "position": position}, nil)
}

func (p *Plugin) RemotePause() error  { return p.call("remotePause", nil, nil) }
func (p *Plugin) RemoteResume() error { return p.call("remoteResume", nil, nil) }

func (p *Plugin) RemoteSeek(position int64) error {
	return p.call("remoteSeek", map[string]int64{"position": position}, nil)
}

func (p *Plugin) RemoteVolume(percent int) error {
	return p.call("remoteVolume", map[string]int{"percent": percent}, nil)
}

// RemoteState is what the plugin is playing, or nil if nothing is.
func (p *Plugin) RemoteState() (*music.RemoteState, error) {
	var s *music.RemoteState
	if err := p.call("remoteState", nil, &s); err != nil {
		return nil, err
	}
	return s, nil
}

func (p *Plugin) RemoteDevices() ([]music.Device, error) {
	var ds []music.Device
	if err := p.call("remoteDevices", nil, &ds); err != nil {
		return nil, err
	}
	return ds, nil
}

func (p *Plugin) RemoteUse(deviceID string) error {
	return p.call("remoteUse", map[string]string{"deviceId": deviceID}, nil)
}

var (
	_ music.Source       = (*Plugin)(nil)
	_ music.Recorder     = (*Plugin)(nil)
	_ music.PlayReporter = (*Plugin)(nil)
)

// hasHeader reports whether headers has name, in any case.
func hasHeader(headers map[string]string, name string) bool {
	for k := range headers {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}

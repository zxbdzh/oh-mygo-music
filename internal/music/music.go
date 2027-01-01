// Package music is what the player and its views know of music: tracks,
// albums and the like, whichever source they came from, and what a source
// has to do. Sources are plugins: see internal/plugin.
package music

import (
	"errors"
	"strings"
	"time"
)

// IDs are the source's own and mean nothing outside it.

type Artist struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ImageURL    string `json:"imageUrl,omitempty"`
	Description string `json:"description,omitempty"`
	// Following says the listener follows them, for a source with followArtist.
	Following bool `json:"following,omitempty"`
}

type Album struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	ImageURL string   `json:"imageUrl,omitempty"`
	Artists  []Artist `json:"artists,omitempty"`
	Released string   `json:"released,omitempty"` // as the source has it, such as 2024-03-01
	// Saved says the listener saved it, for a source with saveAlbum.
	Saved bool `json:"saved,omitempty"`
}

// WorkCredits 是音源或文件明确提供的署名，不从歌词、标题或专辑艺人猜测。
type WorkCredits struct {
	Writers   []Artist `json:"writers,omitempty"`
	Producers []Artist `json:"producers,omitempty"`
}

type Track struct {
	ID string `json:"id"`
	// Source is the ID of the source the track came from, which it plays
	// through. The source's own answers leave it out; it's filled in for them.
	Source      string       `json:"source,omitempty"`
	Name        string       `json:"name"`
	Artists     []Artist     `json:"artists,omitempty"`
	Credits     *WorkCredits `json:"workCredits,omitempty"`
	Album       Album        `json:"album"`
	TrackNumber int          `json:"trackNumber,omitempty"`
	DiscNumber  int          `json:"discNumber,omitempty"`
	// 音源没给轨号时，只能用专辑原始曲序判断相邻，不能用播放队列的下标。
	AlbumPosition int   `json:"albumPosition,omitempty"`
	Duration      int64 `json:"duration"` // milliseconds
	// 仅为音源明确列出的本曲可用档位，不能用客户端的全局偏好代替。
	Qualities []string `json:"qualities,omitempty"`
	// PlayCount is how many times the listener played the track, for a source
	// that ranks them.
	PlayCount int `json:"playCount,omitempty"`
	// URL is the track's page at its source, for sharing.
	URL string `json:"url,omitempty"`
	// StartAt is where to start the track, in milliseconds, for a source
	// that keeps how far the listener got: zero plays it from the beginning.
	StartAt int64 `json:"startAt,omitempty"`
	// Resume marks the track a source would continue from even at its start,
	// so a show page can label its play button with that episode.
	Resume bool `json:"resume,omitempty"`
	// Unavailable says the listener can't play it, for a source that knows.
	Unavailable bool `json:"unavailable,omitempty"`
	// 仅在音源明确标为试听时设置。未标注的候选仍需实际取流。
	Preview bool `json:"preview,omitempty"`
	// 该队列位置成功开播的版本；不改原始 ID，也不传播到重复入队的其他位置。
	PlaybackID string `json:"playbackID,omitempty"`

	// An episode of a podcast is a track like any other, that says which show
	// it's of, what it's about and when it came out, as the source has it.
	ShowID      string `json:"showId,omitempty"`
	Description string `json:"description,omitempty"`
	Published   string `json:"published,omitempty"`
}

// ArtistNames joins the track's artists as the credits read.
func (t *Track) ArtistNames() string {
	names := make([]string, len(t.Artists))
	for i, a := range t.Artists {
		names[i] = a.Name
	}
	return strings.Join(names, ", ")
}

func (t *Track) Length() time.Duration { return time.Duration(t.Duration) * time.Millisecond }

type Playlist struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	ImageURL      string  `json:"imageUrl,omitempty"`
	Description   string  `json:"description,omitempty"`
	Owner         string  `json:"owner,omitempty"`
	TrackCount    int     `json:"trackCount,omitempty"`
	OrderRevision string  `json:"orderRevision,omitempty"`
	Mine          bool    `json:"mine,omitempty"`  // the listener's own
	Saved         bool    `json:"saved,omitempty"` // saved from someone else
	Fixed         bool    `json:"fixed,omitempty"` // the listener's, but kept by the source: liked songs, say
	Tracks        []Track `json:"tracks,omitempty"`
	// Sections 是歌单详情页在曲目之后追加的区块，例如相关歌单。
	Sections []Section `json:"sections,omitempty"`
}

// ArtistPage is what an artist's page shows.
type ArtistPage struct {
	Artist Artist  `json:"artist"`
	Tracks []Track `json:"tracks,omitempty"`
	Albums []Album `json:"albums,omitempty"`
	// 有些音源把简介和热门歌曲单独放在详情页；普通曲目顺序不当作热度排名。
	Description string  `json:"description,omitempty"`
	HotTracks   []Track `json:"hotTracks,omitempty"`
	// Sections 是歌手页在专辑之后追加的区块，例如相似歌手。
	Sections []Section `json:"sections,omitempty"`
}

// AlbumPage is what an album's page shows.
type AlbumPage struct {
	Album  Album   `json:"album"`
	Tracks []Track `json:"tracks,omitempty"`
}

// Account is who is signed in to a source.
type Account struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ImageURL string `json:"imageUrl,omitempty"`
	// Page is the Browse page of the listener's own, such as their profile,
	// which the account menu opens as My Page.
	Page string `json:"page,omitempty"`
}

// SearchKind is what a search looks for.
type SearchKind string

const (
	SearchTracks    SearchKind = "tracks"
	SearchAlbums    SearchKind = "albums"
	SearchArtists   SearchKind = "artists"
	SearchPlaylists SearchKind = "playlists"
	SearchShows     SearchKind = "shows"
)

// SearchResult is a page of what a search found; only the kind searched for
// is filled in.
type SearchResult struct {
	Tracks    []Track    `json:"tracks,omitempty"`
	Albums    []Album    `json:"albums,omitempty"`
	Artists   []Artist   `json:"artists,omitempty"`
	Playlists []Playlist `json:"playlists,omitempty"`
	Shows     []Show     `json:"shows,omitempty"`
	More      bool       `json:"more,omitempty"` // there is a next page
}

// Len is how many things the page holds.
func (r *SearchResult) Len() int {
	return len(r.Tracks) + len(r.Albums) + len(r.Artists) + len(r.Playlists) + len(r.Shows)
}

// Page is a page of tracks.
type Page struct {
	Tracks []Track `json:"tracks,omitempty"`
	More   bool    `json:"more,omitempty"`
	Total  int     `json:"total,omitempty"` // 音源已知的完整曲目数，未提供时为零
}

// AlbumList is a page of albums.
type AlbumList struct {
	Albums []Album `json:"albums,omitempty"`
	More   bool    `json:"more,omitempty"`
}

// Show is a podcast. Its episodes are tracks.
type Show struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ImageURL    string `json:"imageUrl,omitempty"`
	Description string `json:"description,omitempty"`
	Publisher   string `json:"publisher,omitempty"`
	// PublisherPage is the Browse page of who publishes it, such as their
	// profile, which their name on the show's page opens.
	PublisherPage string `json:"publisherPage,omitempty"`
	EpisodeCount  int    `json:"episodeCount,omitempty"`
	Subscribed    bool   `json:"subscribed,omitempty"`
}

// ShowPage is a show and a page of its episodes.
type ShowPage struct {
	Show     Show    `json:"show"`
	Episodes []Track `json:"episodes,omitempty"`
	// Related 是详情页的「猜你喜欢」，来源可给可不给。
	Related []Show `json:"related,omitempty"`
	More    bool   `json:"more,omitempty"`
}

// Station is an endless radio: it goes on with what StationNext gives.
type Station struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	ImageURL    string `json:"imageUrl,omitempty"`
}

// Comment is what a listener said of a track.
type Comment struct {
	ID        string `json:"id"`
	Author    string `json:"author"`
	AvatarURL string `json:"avatarUrl,omitempty"`
	Text      string `json:"text"`
	Time      int64  `json:"time,omitempty"` // milliseconds since 1970
	Likes     int    `json:"likes,omitempty"`
	Liked     bool   `json:"liked,omitempty"`
}

// CommentPage is a page of a track's comments.
type CommentPage struct {
	Comments []Comment `json:"comments,omitempty"`
	Total    int       `json:"total,omitempty"` // of all pages, if the source knows
	More     bool      `json:"more,omitempty"`
}

// Browse is a page a source makes up itself, of sections it chooses: what its
// Home shows, and any other opened from a Link, a MorePage or its Navigation.
type Browse struct {
	Title    string `json:"title,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
	// ImageURL is a picture of whom the page is about, such as a listener's
	// avatar, which heads it round, as an artist's photo heads theirs.
	ImageURL string `json:"imageUrl,omitempty"`
	// Description goes under the title, a line to each line of it.
	Description string    `json:"description,omitempty"`
	Sections    []Section `json:"sections,omitempty"`
}

// Input is a field a page shows for text, such as songs to import. It takes
// several lines. Submitting it opens Page with each "{value}" replaced by the
// text, escaped as a URL query value, and asks that page for anew.
type Input struct {
	Label       string `json:"label,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Submit      string `json:"submit,omitempty"`
	Page        string `json:"page"`
}

// Section is a heading over what it lists. A section may hold several kinds,
// shown in the order of the fields.
type Section struct {
	Title string `json:"title,omitempty"`
	// Kind is the source's stable name for this section. The app lays out a
	// page of its own by kind, since a title is localized and may change.
	Kind string `json:"kind,omitempty"`
	// 仅用于来源明确返回的推荐理由，不从歌手或听歌历史推断。
	Reason string `json:"reason,omitempty"`
	// Filters 是排在内容之前的紧凑筛选栏，选中状态由音源提供。
	Filters   []Link     `json:"filters,omitempty"`
	Tracks    []Track    `json:"tracks,omitempty"`
	Albums    []Album    `json:"albums,omitempty"`
	Artists   []Artist   `json:"artists,omitempty"`
	Playlists []Playlist `json:"playlists,omitempty"`
	Shows     []Show     `json:"shows,omitempty"`
	Stations  []Station  `json:"stations,omitempty"`
	// Stats shows the source's formatted figures as a row of cards.
	Stats []Stat `json:"stats,omitempty"`
	// Bars compares values on a scale shared only by this section.
	Bars  []Bar  `json:"bars,omitempty"`
	Links []Link `json:"links,omitempty"`
	// Columns lays the section's Links out in this many columns, one row when
	// it covers them all. Zero fits as many columns as the row holds.
	Columns int `json:"columns,omitempty"`
	// Circles lays Links out as a row of round icon entries, like a launcher.
	Circles bool `json:"circles,omitempty"`
	// Input asks for text on this page, above what the section lists.
	Input *Input `json:"input,omitempty"`
	// MorePage is the Browse page with the rest of it, if there is one.
	MorePage string `json:"morePage,omitempty"`
	// Empty is what the section says while it holds nothing, such as "No
	// public playlists". Without it, an empty section shows only its title.
	Empty string `json:"empty,omitempty"`
	// Pager lays the section's cards out in pages as wide as the row, one page
	// showing at a time: the pointer turns them, or Left and Right do.
	Pager bool `json:"pager,omitempty"`
	// NextPage is the page holding the next batch of a pager's cards, asked
	// for once the last page of them shows.
	NextPage string `json:"nextPage,omitempty"`
	// ResetPager lets a source expire its cursor and start a fresh first batch.
	ResetPager bool `json:"resetPager,omitempty"`
	// OneRow shows only the first row of the section's cards, as many as the
	// row holds, and leaves the rest to MorePage.
	OneRow bool `json:"oneRow,omitempty"`
	// PageTitle heads the page of the section's songs that its feature card
	// opens, such as "Daily Song Picks" for a card titled "Daily Picks".
	// Without it, the page takes Title.
	PageTitle string `json:"pageTitle,omitempty"`
	// Subtitle follows the count of songs on that page, such as "Picked for
	// your taste, new every day at 6:00".
	Subtitle string `json:"subtitle,omitempty"`
}

// Stat is a figure formatted by the source, with an optional note below it.
type Stat struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Hint  string `json:"hint,omitempty"`
	// Kind groups a figure, such as "song" or "artist" in a weekly report, so
	// the app can place it without reading a localized label.
	Kind string `json:"kind,omitempty"`
}

// Bar is one labelled measurement in a section's horizontal chart.
type Bar struct {
	Label string `json:"label"`
	// Value sets the fill width; Text is displayed verbatim, independently of Value.
	Value float64 `json:"value"`
	Text  string  `json:"text,omitempty"`
}

// Link opens another Browse page.
type Link struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	ImageURL string `json:"imageUrl,omitempty"`
	Page     string `json:"page"`
	Active   bool   `json:"active,omitempty"`
}

// NavItem is an entry of the sidebar: a Browse page of the source's own, by
// Page, or one of the app's, by Builtin.
type NavItem struct {
	Title string `json:"title"`
	Page  string `json:"page,omitempty"`
	// Builtin is home, liked, savedAlbums, stations or shows. One the source
	// can't do doesn't show.
	Builtin string `json:"builtin,omitempty"`
	// Icon names one of the app's: home, note, album, artist, playlist, radio,
	// podcast, chart, calendar, heart, search or star.
	Icon string `json:"icon,omitempty"`
}

// Stream is audio the app plays itself: what a source of PlaybackStream
// answers for a track.
type Stream struct {
	// Platform 是经客户端选定并成功核验的候选平台，不是服务响应标签。
	Platform string `json:"platform,omitempty"`
	// 来自冻结候选，供成功交接后记录版本；不能直接信任解析服务响应。
	PlaybackID string            `json:"playbackID,omitempty"`
	URL        string            `json:"url"`
	Type       string            `json:"type"` // mp3, flac, ogg, wav, m4a or aac
	Quality    string            `json:"quality,omitempty"`
	Preview    bool              `json:"preview,omitempty"`
	BitRate    int               `json:"bitRate,omitempty"`
	SampleRate int               `json:"sampleRate,omitempty"`
	Size       int64             `json:"size,omitempty"`
	Peak       float64           `json:"peak,omitempty"`
	Gain       float64           `json:"gain,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	// 仅在本机取流时加入，不能进入播放地址、缓存元数据或分享请求。
	PrivateQuery string `json:"-"`
}

func (s *Stream) IsPreview() bool {
	quality := strings.TrimSpace(s.Quality)
	return s.Preview || strings.EqualFold(quality, "preview") || strings.EqualFold(quality, "trial")
}

// Lyrics are a track's words: as LRC, the simple way, or as timed Lines, which
// can time each word, and are used if there are any.
type Lyrics struct {
	Provider            string      `json:"provider,omitempty"`
	TranslationProvider string      `json:"translationProvider,omitempty"`
	LRC                 string      `json:"lrc,omitempty"`
	Translation         string      `json:"translation,omitempty"` // LRC too
	Lines               []LyricLine `json:"lines,omitempty"`
}

// LyricLine is a line of timed lyrics, in milliseconds from the track's start.
type LyricLine struct {
	Start            int64        `json:"start"`
	End              int64        `json:"end,omitempty"`
	Text             string       `json:"text,omitempty"` // its words joined, if left out
	Translation      string       `json:"translation,omitempty"`
	IsChorus         bool         `json:"isChorus,omitempty"`
	AgentID          string       `json:"agentId,omitempty"`
	SongPart         string       `json:"songPart,omitempty"`
	Romanization     string       `json:"romanization,omitempty"`
	BackgroundVocals []LyricVocal `json:"backgroundVocals,omitempty"`
	Words            []LyricWord  `json:"words,omitempty"`
}

type LyricVocal struct {
	Text        string      `json:"text"`
	Start       int64       `json:"start"`
	End         int64       `json:"end"`
	AgentID     string      `json:"agentId,omitempty"`
	Translation string      `json:"translation,omitempty"`
	Words       []LyricWord `json:"words,omitempty"`
}

// LyricWord is a word of a line, as it's sung.
type LyricWord struct {
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	Text  string `json:"text"`
}

// Device is somewhere a source of PlaybackRemote can play.
type Device struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active,omitempty"`
}

// RemoteState is what a source of PlaybackRemote is playing.
type RemoteState struct {
	Playing  bool   `json:"playing"`
	TrackID  string `json:"trackId,omitempty"`
	Position int64  `json:"position"` // milliseconds
	Duration int64  `json:"duration"` // milliseconds
	Volume   int    `json:"volume"`   // 0 to 100
	Device   string `json:"device,omitempty"`
}

// Playback is how a source's tracks get heard.
type Playback string

const (
	// PlaybackStream sources give audio for the app to play.
	PlaybackStream Playback = "stream"
	// PlaybackRemote sources play elsewhere, in their own app, and the app
	// only tells them what to do.
	PlaybackRemote Playback = "remote"
)

// A Setting is something a plugin asks the listener for, such as an API key.
type Setting struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Help  string `json:"help,omitempty"`
	// Link is where to get the value.
	Link string `json:"link,omitempty"`
	// Type is text (also the default), password, boolean or select. Unknown
	// types remain editable as text, so older and newer manifests can coexist.
	// Values are still strings: boolean writes "true"/"false"; select writes
	// an option's Value. No defaults or migrations are applied to storage.
	Type    string          `json:"type,omitempty"`
	Options []SettingOption `json:"options,omitempty"`
}

// SettingOption separates a select's persisted value from its translated label.
type SettingOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Info is how a source introduces itself.
type Info struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Version  string    `json:"version,omitempty"`
	Playback Playback  `json:"playback"`
	Settings []Setting `json:"settings,omitempty"`
	// Navigation is the sidebar while the source is active, in this order. With
	// none, the sidebar has an entry for each of the app's pages the source can do.
	Navigation []NavItem `json:"navigation,omitempty"`
}

var (
	// ErrSignIn says the listener has to sign in for this.
	ErrSignIn = errors.New("sign in first")
	// ErrSetup says a setting the source needs is missing.
	ErrSetup = errors.New("the plugin needs setting up")
	// ErrUnavailable says the track can't be played.
	ErrUnavailable = errors.New("not available")
	// ErrUnsupported says the source doesn't do this.
	ErrUnsupported = errors.New("not supported by this source")
)

// Fail is an error of a kind above, with what the source said of it, for the
// listener: what to fill in, or what to install. Reason gives it back.
func Fail(kind error, reason string) error {
	if reason == "" {
		return kind
	}
	return &failure{kind, reason}
}

type failure struct {
	kind   error
	reason string
}

func (f *failure) Error() string { return f.kind.Error() + ": " + f.reason }
func (f *failure) Unwrap() error { return f.kind }

// Reason is what the source said of why err happened, if it said anything.
func Reason(err error) string {
	var f *failure
	if errors.As(err, &f) {
		return f.reason
	}
	return ""
}

// Qualities are the levels of audio the listener can ask a source for, worst
// first. A source may have others, or none, and answers what it has.
var Qualities = []string{"standard", "high", "lossless"}

// SignInPrompt is what a source wants shown while the listener signs in.
type SignInPrompt struct {
	// QR is what to show as a QR code, for signing in from a phone.
	QR string `json:"qr,omitempty"`
	// Text says what to do, or how it's going.
	Text string `json:"text,omitempty"`
}

// A Prompter is a source that has something to show while signing in.
type Prompter interface {
	OnSignInPrompt(show func(SignInPrompt))
}

// A Recorder is a source that wants to know what's played, for its Recent.
// A source that keeps that itself, as a service does, needn't be one.
type Recorder interface {
	Played(track Track)
}

// A PlayReporter is a source that wants to know how a play ended, to report
// it to its service: how much of the track was heard, and whether it ran out.
type PlayReporter interface {
	// Stopped tells the source how a play ended: heard is what it actually
	// played, position where it stood at the end.
	Stopped(track Track, heard, duration, position time.Duration, finished bool)
}

// A PlayProgress is a source that wants the position while a track plays, not
// only when it ends: for keeping a service's resume point up to date.
type PlayProgress interface {
	Progress(track Track, position time.Duration)
}

// Source is where music comes from. Everything but Info and Can may take a
// while and is called off the main thread. A source that doesn't do something
// answers ErrUnsupported, and Can says so beforehand for the views to leave it
// out.
type Source interface {
	Info() Info
	// Can reports whether the source does what's named, by the name of its
	// plugin's function, such as "lyrics" or "like". It answers at once, on
	// the main thread, without starting anything.
	Can(what string) bool

	Setting(key string) string
	SetSetting(key, value string) error

	SignIn() (*Account, error)
	SignOut() error
	Account() (*Account, error)

	Search(query string, kind SearchKind, offset int) (*SearchResult, error)
	// Suggest says what a search being typed may be after.
	Suggest(query string) ([]string, error)
	// Playlists lists those the listener made and those they saved.
	Playlists() ([]Playlist, error)
	Playlist(id string) (*Playlist, error)
	Album(id string) (*AlbumPage, error)
	Artist(id string) (*ArtistPage, error)
	Liked(offset int) (*Page, error)
	Recent() ([]Track, error)

	// Home is what the Home page shows, for a source that makes up its own.
	Home() (*Browse, error)
	// Browse is any other page it makes up.
	Browse(page string) (*Browse, error)

	IsLiked(ids []string) (map[string]bool, error)
	Like(id string, on bool) error
	// LikeEpisode likes an episode of a podcast, which not every source that
	// likes songs can: a service's liked songs may take none.
	LikeEpisode(id string, on bool) error

	CreatePlaylist(name string) (*Playlist, error)
	RenamePlaylist(id, name string) error
	DeletePlaylist(id string) error
	AddToPlaylist(id string, trackIDs []string) error
	RemoveFromPlaylist(id string, trackIDs []string) error
	// MovePlaylistTrack moves the track at index from to index to.
	MovePlaylistTrack(id string, from, to int) error
	// SavePlaylist saves someone else's playlist, or lets it go.
	SavePlaylist(id string, on bool) error

	FollowArtist(id string, on bool) error
	SaveAlbum(id string, on bool) error
	SavedAlbums(offset int) (*AlbumList, error)

	// Shows lists the podcasts the listener subscribes to.
	Shows() ([]Show, error)
	Show(id string, offset int) (*ShowPage, error)
	SubscribeShow(id string, on bool) error

	Stations() ([]Station, error)
	// StationNext answers the next tracks of a station.
	StationNext(id string) ([]Track, error)
	// Similar answers songs like the one with id, in the source's own order.
	// The app leaves the song itself and any it has twice out.
	Similar(id string) ([]Track, error)

	Comments(trackID string, offset int) (*CommentPage, error)
	LikeComment(trackID, commentID string, on bool) error
	PostComment(trackID, text string) (*Comment, error)

	Lyrics(id string) (*Lyrics, error)

	// Stream answers audio for a track, of PlaybackStream sources.
	Stream(id, quality string) (*Stream, error)

	// The rest is of PlaybackRemote sources.
	RemotePlay(ids []string, start int, position int64) error
	RemotePause() error
	RemoteResume() error
	RemoteSeek(position int64) error
	RemoteVolume(percent int) error
	RemoteState() (*RemoteState, error)
	RemoteDevices() ([]Device, error)
	RemoteUse(deviceID string) error
}

// PlaylistOrder 是音源一次读到的完整顺序，Tracks 只包含调用者未缓存的曲目。
type PlaylistOrder struct {
	IDs      []string `json:"ids"`
	Tracks   []Track  `json:"tracks"`
	Revision string   `json:"revision,omitempty"`
}

type PlaylistOrderSource interface {
	PlaylistOrder(id string, known []string, liked bool) (*PlaylistOrder, error)
}

// PlaylistPager is a source that can load a long playlist's songs a page at a
// time after Playlist answered its first page. The page's More says whether
// another follows. A source without it gives every song it has in Playlist.
type PlaylistPager interface {
	PlaylistTracks(id string, offset int) (*Page, error)
}

// A ResourceCommenter is a source whose albums, playlists and shows have
// comments of their own, of the kind named: album, playlist or show.
type ResourceCommenter interface {
	CommentsOf(kind, id string, offset int) (*CommentPage, error)
	LikeCommentOf(kind, id, commentID string, on bool) error
	PostCommentOf(kind, id, text string) (*Comment, error)
}

// An AlternativeFinder is a source that can point at other versions of a
// track it can't play, such as a live or cover version.
type AlternativeFinder interface {
	Alternatives(id string) ([]Track, error)
}

// A HotSearcher is a source that says what people are searching for now, for
// the search field to offer while its query is empty.
type HotSearcher interface {
	HotSearches() ([]string, error)
}

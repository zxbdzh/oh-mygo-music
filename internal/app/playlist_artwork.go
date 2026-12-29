package app

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"strings"

	"mygo-music/internal/music"
)

// 网易云同一张图会切换 CDN 节点和尺寸。只存比对标记，不把原始查询参数写入缓存。
func playlistArtKey(raw string) string {
	if raw == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(playlistArtIdentity(raw))))
}

func playlistArtIdentity(raw string) string {
	if strings.HasPrefix(raw, "https://p") || strings.HasPrefix(raw, "http://p") {
		if u, err := url.Parse(raw); err == nil && neteaseImageHost.MatchString(u.Host) {
			return u.Path
		}
	}
	return raw
}

// 摘要没有标注封面来源。仅在封面能与曲目专辑图对应时跟随首曲，独立封面沿用云端。
func (row *playlistMembership) checkCover(raw string, previous *playlistMembership) {
	row.CoverKey, row.AutoCover = playlistArtKey(raw), false
	if raw == "" {
		return
	}
	// 删除首曲后，摘要可能仍是旧图。保持已确认的关联，直到云端更换封面。
	if previous != nil && previous.AutoCover && previous.CoverKey == row.CoverKey {
		row.AutoCover = true
		return
	}
	identity := playlistArtIdentity(raw)
	for i := range row.Tracks {
		if playlistArtIdentity(row.Tracks[i].Album.ImageURL) == identity {
			row.AutoCover = true
			return
		}
	}
}

// 各入口只替换展示副本。详情未载入时仍可使用该账号已缓存的云端曲序。
func (lib *library) playlistDisplay(pl *music.Playlist) *music.Playlist {
	if lib.listener() == "" || lib.accountUnknown() || lib.signedOut() {
		return pl
	}
	display := *pl
	var tracks []music.Track
	if lib.neteaseLikedPlaylist(pl.ID) {
		tracks = lib.likedList
	} else {
		summary := lib.playlistSummary(pl.ID)
		if summary == nil {
			return pl
		}
		display.ImageURL = summary.ImageURL
		if row := lib.membership(pl.ID); row.hasTracks() {
			if display.ImageURL == "" || row.AutoCover && row.CoverKey == playlistArtKey(display.ImageURL) {
				tracks = row.Tracks
				if row.complete() && len(tracks) == 0 {
					display.ImageURL = ""
				}
			}
		} else if display.ImageURL == "" {
			tracks = pl.Tracks
			if detail := lib.playlists[pl.ID]; detail != nil {
				tracks = detail.Tracks
			}
			display.ImageURL = pl.ImageURL
		}
	}
	if len(tracks) > 0 {
		first := tracks[0]
		if (first.Source == "" || first.Source == lib.id) && strings.TrimSpace(first.Album.ImageURL) != "" {
			display.ImageURL = first.Album.ImageURL
		}
	}
	display.TrackCount = lib.playlistCount(pl)
	return &display
}

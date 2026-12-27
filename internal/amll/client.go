package amll

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mygo-music/internal/music"
)

const endpoint = "https://api.amll.dev/v1/lyrics/"

var ErrRateLimited = errors.New("AMLL rate limit")

type song struct {
	ID          int64    `json:"id"`
	MusicNames  []string `json:"musicNames"`
	ArtistNames []string `json:"artistNames"`
	AlbumNames  []string `json:"albumNames"`
	Lyrics      string   `json:"lyrics"`
}

func request(ctx context.Context, path string, data any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "OhMyGoMusic (zxbdzh/oh-mygo-music)")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return ErrRateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("AMLL: HTTP %d", resp.StatusCode)
	}
	const limit = 2 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if len(body) > limit {
		return errors.New("AMLL response too large")
	}
	result := struct {
		Status int `json:"status"`
		Data   any `json:"data"`
	}{Data: data}
	if err := json.Unmarshal(body, &result); err != nil {
		return err
	}
	if result.Status != http.StatusOK || result.Data == nil {
		return errors.New("invalid AMLL response")
	}
	return nil
}

// 搜索只返回元数据。选中后按不可变的词库 ID 获取，避免同一平台歌曲的不同版本串词。
func Search(ctx context.Context, query string) ([]music.Track, error) {
	var page struct{ Items []song }
	if err := request(ctx, "search?pageSize=30&q="+url.QueryEscape(query), &page); err != nil {
		return nil, err
	}
	if page.Items == nil {
		return nil, errors.New("missing AMLL items")
	}
	var tracks []music.Track
	for _, item := range page.Items {
		if item.ID <= 0 || len(item.MusicNames) == 0 {
			continue
		}
		track := music.Track{ID: strconv.FormatInt(item.ID, 10), Name: item.MusicNames[0]}
		track.Album.Name = strings.Join(item.AlbumNames, " / ")
		for _, artist := range item.ArtistNames {
			track.Artists = append(track.Artists, music.Artist{Name: artist})
		}
		tracks = append(tracks, track)
	}
	return tracks, nil
}

func Lyrics(ctx context.Context, id string) (*music.Lyrics, error) {
	var item song
	if err := request(ctx, "get?id="+url.QueryEscape(id), &item); err != nil {
		return nil, err
	}
	if item.ID <= 0 || strconv.FormatInt(item.ID, 10) != id {
		return nil, errors.New("unexpected AMLL lyric ID")
	}
	return parse(item.Lyrics)
}

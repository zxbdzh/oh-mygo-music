package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"

	"mygo-music/internal/plugin"
)

func fetchCommunityPage(query string, page int) (*plugin.CommunityPage, error) {
	got, err := plugin.Community(query, page)
	root, pathErr := mygo.App.Path(mygo.PathCache)
	if pathErr != nil || root == "" {
		return got, err
	}
	return cachedCommunity(filepath.Join(root, "plugin-market"), query, page, got), err
}

// 固定保留市场和最近一次搜索的分页，不保存搜索词、私有仓库或安装授权。
type marketPage struct {
	Query [32]byte
	plugin.CommunityPage
}

func cachedCommunity(dir, query string, page int, live *plugin.CommunityPage) *plugin.CommunityPage {
	key := sha256.Sum256([]byte(query))
	name := "all"
	if query != "" {
		name = "search"
	}
	path := func(n int) string { return filepath.Join(dir, fmt.Sprintf("%s-%d.json", name, n)) }
	if live != nil {
		saved := marketPage{Query: key}
		saved.More = live.More
		for _, l := range live.Listings {
			if !l.Private {
				saved.Listings = append(saved.Listings, l)
			}
		}
		data, err := json.Marshal(saved)
		if err == nil {
			err = atomicWrite(path(page), data)
		}
		if err != nil {
			log.Printf("saving plugin market: %v", err)
		}
		return live
	}
	// 请求失败时一次带回已缓存的连续页面，避免离线滚动时每页都等网络超时。
	var result plugin.CommunityPage
	for n := page; n <= 1+1000/plugin.CommunityPerPage; n++ {
		f, err := os.Open(path(n))
		if err != nil {
			break
		}
		var saved marketPage
		err = json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&saved)
		f.Close()
		if err != nil || saved.Query != key || len(saved.Listings) > plugin.CommunityPerPage {
			break
		}
		for _, l := range saved.Listings {
			if repo, err := plugin.ParseRepo(l.Repo); err == nil && repo == l.Repo &&
				l.URL == "https://github.com/"+repo &&
				(l.Avatar == "" || strings.HasPrefix(l.Avatar, "https://avatars.githubusercontent.com/")) {
				result.Listings = append(result.Listings, l)
			}
		}
		if !saved.More {
			break
		}
	}
	if len(result.Listings) == 0 {
		return nil
	}
	return &result
}

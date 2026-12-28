package plugin

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
)

// Topic is the topic on GitHub that the README asks plugins to have, which is
// how others find them: the website's plugins page lists them, and the app's
// Plugins page.
const Topic = "mygo-music-plugin"

// Listing is a plugin someone published: a public repository with the topic.
type Listing struct {
	Repo        string // owner/repo, to install it from
	Name        string // the repository's name, without the app's in front
	Owner       string
	Avatar      string // the owner's picture
	Description string
	URL         string // its page on GitHub
	Stars       int
	Private     bool `json:"-"`
}

// CommunityPerPage is how many plugins a page of Community has.
const CommunityPerPage = 30

// communityLimit is how far GitHub's search goes: its first thousand results.
const communityLimit = 1000

// CommunityPage is a page of the plugins on GitHub, and whether there are more.
type CommunityPage struct {
	Listings []Listing
	More     bool
}

// Community lists the plugins on GitHub that query finds, by their names and
// what they say of themselves, or all of them without one: the most starred
// first, as the website does, CommunityPerPage at a time from page 1. GitHub's
// search allows few requests without the listener's token.
func Community(query string, page int) (*CommunityPage, error) {
	return community(query, page, CommunityPerPage)
}

// 登录过 gh 也要为公开插件加速。启动检查可能早于打开市场，按需补查公开目录，
// 只在本地匹配仓库名，未收录的仓库仍走带凭据的官方 API。
var publicRepos = new(sync.Map)
var loadCatalog = sync.OnceFunc(loadPublicRepos)

func loadPublicRepos() {
	const perPage = 100
	for page := 1; ; page++ {
		result, err := community("", page, perPage)
		if err != nil || !result.More {
			return
		}
	}
}

func publicPlugin(repo string) bool {
	key := strings.ToLower(repo)
	if _, ok := publicRepos.Load(key); !ok {
		loadCatalog()
	}
	_, ok := publicRepos.Load(key)
	return ok
}

func community(query string, page, perPage int) (*CommunityPage, error) {
	type search struct {
		Total int `json:"total_count"`
		Items []struct {
			Private     bool   `json:"private"`
			FullName    string `json:"full_name"`
			Name        string `json:"name"`
			Description string `json:"description"`
			HTMLURL     string `json:"html_url"`
			Stars       int    `json:"stargazers_count"`
			Owner       struct {
				Login  string `json:"login"`
				Avatar string `json:"avatar_url"`
			} `json:"owner"`
		} `json:"items"`
	}
	q := strings.TrimSpace(strings.TrimSpace(query) + " topic:" + Topic + " archived:false")
	path := fmt.Sprintf("/search/repositories?q=%s&sort=stars&per_page=%d&page=%d", url.QueryEscape(q), perPage, max(page, 1))
	answer, err := githubGet(path, false, func(a search, mirror bool) bool {
		if a.Items == nil {
			return false
		}
		for _, r := range a.Items {
			if !repoName.MatchString(r.FullName) || strings.Contains(r.FullName, "..") {
				return false
			}
			if mirror && (r.HTMLURL != "https://github.com/"+r.FullName ||
				(r.Owner.Avatar != "" && !strings.HasPrefix(r.Owner.Avatar, "https://avatars.githubusercontent.com/"))) {
				return false
			}
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	list := make([]Listing, 0, len(answer.Items))
	for _, r := range answer.Items {
		if !r.Private {
			publicRepos.Store(strings.ToLower(r.FullName), true)
		}
		list = append(list, Listing{
			Repo:        r.FullName,
			Name:        ShortName(r.Name),
			Owner:       r.Owner.Login,
			Avatar:      r.Owner.Avatar,
			Description: r.Description,
			URL:         r.HTMLURL,
			Stars:       r.Stars,
			Private:     r.Private,
		})
	}
	seen := max(page, 1) * perPage
	more := len(list) == perPage && seen < min(answer.Total, communityLimit)
	return &CommunityPage{Listings: list, More: more}, nil
}

var appPrefix = regexp.MustCompile(`(?i)^mygo-music-(plugin-)?`)

// ShortName is a plugin's name without the app's in front, as repositories tend
// to be named: mygo-music-youtube-music is "youtube-music".
func ShortName(name string) string {
	if s := appPrefix.ReplaceAllString(name, ""); s != "" {
		return s
	}
	return name
}

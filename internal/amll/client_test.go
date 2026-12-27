package amll

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"mygo-music/internal/lyrics"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// 搜索结果的 53 位 ID 必须原样取回对应的逐字版本，不能按歌名再猜一次。
func TestAMLLSearchAndPreview(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
		status := 200
		var body string
		switch r.URL.String() {
		case endpoint + "search?pageSize=30&q=A+%26+B":
			body = `{"status":200,"data":{"items":[{"id":8123456789123456,"musicNames":["Test"],"artistNames":["A","B"],"albumNames":["Live"]}]}}`
		case endpoint + "get?id=8123456789123456":
			body = `{"status":200,"data":{"id":8123456789123456,"lyrics":"<tt><body><div><p begin='1.2' end='3'><span begin='1.23' end='2'>one</span> <span begin='2.1' dur='500ms'>two</span></p></div></body></tt>"}}`
		default:
			status = 429
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	ctx := context.Background()
	tracks, err := Search(ctx, "A & B")
	if err != nil || len(tracks) != 1 || tracks[0].Album.Name != "Live" || len(tracks[0].Artists) != 2 {
		t.Fatal(tracks, err)
	}
	got, err := Lyrics(ctx, tracks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	lines := lyrics.FromSource(got)
	if len(lines) != 1 || lines[0].Text != "one two" || !lines[0].WordsSource || lines[0].Words[1].End != 2600*time.Millisecond || lines[0].End != 3*time.Second {
		t.Fatal(lines)
	}
	if _, err = Search(ctx, "retry"); !errors.Is(err, ErrRateLimited) {
		t.Fatal(err)
	}
}

// 译文、音译、和声与注音不应被拼进主唱的逐字文本。
func TestAMLLVocals(t *testing.T) {
	got, err := parse(`<tt xmlns:ttm="metadata" xmlns:i="itunes"><head><metadata><iTunesMetadata><translations><translation><text for="L1">first</text></translation></translations></iTunesMetadata></metadata></head>
 <body><div i:song-part="Chorus"><p i:key="L1" ttm:agent="v2" begin="01:02.01" end="00:01:05.5"><span begin="62.010s" end="63s">a<span ruby="text">skip</span></span><span ttm:role="x-roman">ah</span><span ttm:role="x-bg" ttm:agent="v1"><span begin="63" end="64">b</span><span ttm:role="x-translation">second</span></span></p></div></body></tt>`)
	if err != nil {
		t.Fatal(err)
	}
	line := lyrics.FromSource(got)[0]
	if line.Text != "a" || line.At != 62010*time.Millisecond || line.AgentID != "v2" || !line.IsChorus || line.Translation != "first" || line.Romanization != "ah" || len(line.BackgroundVocals) != 1 {
		t.Fatal(line)
	}
	if bg := line.BackgroundVocals[0]; bg.AgentID != "v1" || bg.Translation != "second" || bg.Words[0].End != 64000 {
		t.Fatal(bg)
	}
	punct, err := parse(`<p begin="0" end="1">(<span begin="0" end="1">one</span>)</p>`)
	if err != nil || punct.Lines[0].Words[0].Text != "(one)" {
		t.Fatal(punct, err)
	}
	for _, bad := range []string{"<tt>", "<tt/>", "<p begin='2' end='1'>bad</p>", "<p begin='-2' end='4'>bad</p>"} {
		if _, err := parse(bad); err == nil {
			t.Fatal(bad)
		}
	}
}

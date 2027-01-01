package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"mygo-music/internal/lyrics"
	"mygo-music/internal/music"
)

const shareServiceTokenKeyPrefix = "online-share-token-"

var getShareServiceSecret = func(key string) ([]byte, error) {
	return mygo.Secrets.Get(key)
}

var setShareServiceSecret = func(key string, value []byte) error {
	return mygo.Secrets.Set(key, value)
}

var deleteShareServiceSecret = func(key string) error {
	return mygo.Secrets.Delete(key)
}

func saveShareServiceToken(serverURL, token string) error {
	key := shareTokenKey(serverURL)
	if key == "" {
		return errors.New("enter a valid share service address before saving its token")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("enter the share service token")
	}
	return setShareServiceSecret(key, []byte(token))
}

func loadShareServiceToken(serverURL string) (string, error) {
	key := shareTokenKey(serverURL)
	if key == "" {
		return "", errors.New("enter a valid share service address")
	}
	token, err := getShareServiceSecret(key)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(token)) == "" {
		return "", errors.New("the saved share service token is empty")
	}
	return string(token), nil
}

type shareMetadata struct {
	AlbumTracks         []albumTrack      `json:"albumTracks,omitempty"`
	Title               string            `json:"title"`
	Artists             string            `json:"artists"`
	SourceID            string            `json:"sourceId"`
	AccountID           string            `json:"accountId,omitempty"`
	TrackID             string            `json:"trackId"`
	PlaybackID          string            `json:"playbackId,omitempty"`
	Quality             string            `json:"quality"`
	Template            string            `json:"template"`
	CardSquare          bool              `json:"cardSquare"`
	CardLayout          *shareCardLayout  `json:"cardLayout,omitempty"`
	FadeInMs            int               `json:"fadeInMs,omitempty"`
	FadeOutMs           int               `json:"fadeOutMs,omitempty"`
	Mode                string            `json:"mode"`
	DurationMs          int64             `json:"durationMs"`
	Lyrics              []shareLyricLine  `json:"lyrics"`
	SelectedLineIndexes []int             `json:"selectedLineIndexes"`
	HotComments         []shareHotComment `json:"hotComments,omitempty"`
	ClipStartMs         int64             `json:"clipStartMs"`
	ClipEndMs           int64             `json:"clipEndMs"`
	SourceURL           string            `json:"sourceUrl,omitempty"`
	CoverHash           string            `json:"coverHash,omitempty"`
	// 直链代下字段只进创建请求；分享快照、复用哈希和幂等键都不包含它们。
	AudioURL     string            `json:"audioUrl,omitempty"`
	AudioType    string            `json:"audioType,omitempty"`
	AudioHeaders map[string]string `json:"audioHeaders,omitempty"`
	// 舞台外观随作品一起上传，分享页才能复现听众调好的样子。
	StageStyle      string          `json:"stageStyle,omitempty"`
	StageAppearance string          `json:"stageAppearance,omitempty"`
	StageTheme      json.RawMessage `json:"stageTheme,omitempty"`
	StageBg         string          `json:"stageBg,omitempty"`
	StageTuning     json.RawMessage `json:"stageTuning,omitempty"`
	StageBgTuning   json.RawMessage `json:"stageBgTuning,omitempty"`
}

type shareLyricLine struct {
	Text        string           `json:"text"`
	Translation string           `json:"translation,omitempty"`
	AtMs        int64            `json:"atMs"`
	EndMs       int64            `json:"endMs"`
	Words       []shareLyricWord `json:"words,omitempty"`
	StageEndMs  int64            `json:"stageEndMs,omitempty"`
}

type shareLyricWord struct {
	Text    string `json:"text"`
	StartMs int64  `json:"startMs"`
	EndMs   int64  `json:"endMs"`
}

type shareHotComment struct {
	Text   string `json:"text"`
	Author string `json:"author"`
	Likes  int    `json:"likes"`
}

func (metadata shareMetadata) MarshalJSON() ([]byte, error) {
	type snapshot shareMetadata
	if metadata.Lyrics == nil {
		metadata.Lyrics = []shareLyricLine{}
	}
	if metadata.SelectedLineIndexes == nil {
		metadata.SelectedLineIndexes = []int{}
	}
	var start, end *int64
	// 零是合法片段起点；整曲则不能携带任何片段字段。
	if metadata.Mode == "clip" {
		start, end = &metadata.ClipStartMs, &metadata.ClipEndMs
	} else {
		metadata.FadeInMs, metadata.FadeOutMs = 0, 0
	}
	return json.Marshal(struct {
		snapshot
		Start *int64 `json:"clipStartMs,omitempty"`
		End   *int64 `json:"clipEndMs,omitempty"`
	}{snapshot(metadata), start, end})
}

// shareRemoteAudio 是交给服务端代下的短时效直链，不含账号凭据。
type shareRemoteAudio struct {
	URL     string
	Type    string
	Headers map[string]string
}

// 服务端只接收取流必需的头；出现其他头（尤其是 Cookie、Authorization）就整条回退上传。
var shareRemoteHeaderNames = map[string]bool{
	"referer": true, "user-agent": true, "origin": true, "accept": true, "accept-language": true,
}

var shareRemoteAudioTypes = map[string]bool{
	"mp3": true, "flac": true, "ogg": true, "wav": true, "m4a": true, "aac": true,
}

// shareRemoteAudioFromStream 判断一次解析结果能否安全地交给服务端代下。
func shareRemoteAudioFromStream(track music.Track, stream *music.Stream) *shareRemoteAudio {
	if stream == nil || stream.PrivateQuery != "" || strings.TrimSpace(stream.URL) == "" {
		return nil
	}
	parsed, err := url.Parse(stream.URL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return nil
	}
	// 录音身份不一致时不能换版本代下，否则片段边界和歌词会对不上。
	if track.PlaybackID != "" && track.PlaybackID != stream.PlaybackID {
		return nil
	}
	kind := strings.ToLower(stream.Type)
	if !shareRemoteAudioTypes[kind] {
		return nil
	}
	headers := make(map[string]string, len(stream.Headers))
	for name, value := range stream.Headers {
		key := strings.ToLower(name)
		if !shareRemoteHeaderNames[key] {
			return nil
		}
		if strings.TrimSpace(value) != "" {
			headers[key] = value
		}
	}
	return &shareRemoteAudio{URL: stream.URL, Type: kind, Headers: headers}
}

type shareResult struct {
	ID              string `json:"id"`
	Status          string `json:"status"`
	URL             string `json:"url,omitempty"`
	Expires         string `json:"expiresAt,omitempty"`
	Error           string `json:"error,omitempty"`
	CompletedTracks int    `json:"completedTracks,omitempty"`
	reused          bool   // 仅描述本次查询命中，不是服务端返回的字段。
}

func (r *shareResult) gone() bool { return r.Status == "revoked" || r.Status == "expired" }

type shareListItem struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Artists    string `json:"artists"`
	Mode       string `json:"mode"`
	Template   string `json:"template"`
	Status     string `json:"status"`
	URL        string `json:"url,omitempty"`
	Expires    string `json:"expiresAt,omitempty"`
	LastOpened string `json:"lastOpenedAt,omitempty"`
	Error      string `json:"error,omitempty"`
}

type shareClient struct {
	baseURL string
	token   string
	http    *http.Client
}

type shareServiceError struct {
	Status int
	Code   string
}

func (e *shareServiceError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("share service returned HTTP %d", e.Status)
	}
	return fmt.Sprintf("share service: %s", e.Code)
}

// 只补发临时故障。HTTP 客户端会把证书、跳转等永久错误也包装成 net.Error。
func retryableShareError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var response *shareServiceError
	if errors.As(err, &response) {
		switch response.Status {
		case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
			http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
		return false
	}
	var op *net.OpError
	var timeout net.Error
	return errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) ||
		errors.As(err, &op) || errors.As(err, &timeout) && timeout.Timeout()
}

func shareFailureStatus(err error, fallback string) string {
	switch {
	case errors.Is(err, errAlbumVersion):
		return T("Update the share service to share albums.")
	case errors.Is(err, errShareCardVersion):
		return T("Card layout not confirmed. Update the share service or use the original link.")
	case errors.Is(err, errShareUnavailable):
		return T("Share is no longer available. Retry to prepare it again.")
	case errors.Is(err, context.Canceled):
		return T("Online sharing cancelled")
	}
	var network net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network) && network.Timeout() {
		return T("Share service timed out. Retry when the connection is stable.")
	}
	var service *shareServiceError
	if errors.As(err, &service) {
		switch service.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return T("Share service access denied. Check the address and token in Settings.")
		case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusRequestEntityTooLarge:
			return T("Share details were rejected. Open to edit before retrying.")
		case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return T("Share service is busy or unavailable. Try again shortly.")
		}
	}
	return fallback
}

func normalizeShareServerURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Hostname() == "" {
		return "", errors.New("enter a valid share service address")
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && shareURLIsLoopback(parsed.Hostname())) {
		return "", errors.New("share service must use HTTPS, except on localhost")
	}
	if parsed.User != nil || parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("enter the share service origin without credentials, path, or query")
	}
	parsed.Path = ""
	return strings.TrimRight(parsed.String(), "/"), nil
}

func shareURLIsLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func newShareClient(baseURL, token string, client *http.Client) (*shareClient, error) {
	origin, err := normalizeShareServerURL(baseURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("save the share service token in Settings first")
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &shareClient{baseURL: origin, token: token, http: client}, nil
}

func (a *app) shareClientForSettings() (*shareClient, error) {
	key := shareTokenKey(a.settings.ShareServerURL)
	if key == "" {
		return nil, errors.New("set a valid share service address in Settings first")
	}

	token := ""
	if a.shareTokenTempKey == key {
		token = a.shareTokenTemp
	}
	if token == "" {
		var err error
		token, err = loadShareServiceToken(a.settings.ShareServerURL)
		if err != nil {
			return nil, err
		}
	}
	return newShareClient(a.settings.ShareServerURL, token, defaultShareHTTPClient())
}

func (c *shareClient) create(
	ctx context.Context,
	idempotencyKey string,
	metadata shareMetadata,
	cover []byte,
	coverType string,
	remote *shareRemoteAudio,
	prepareAudio func(context.Context) (string, error),
	onProgress func(written, total int64),
) (*shareResult, error) {
	// JSON 的 null 不是空数组；无歌词整曲也必须满足服务端快照契约。
	if metadata.Lyrics == nil {
		metadata.Lyrics = []shareLyricLine{}
	}
	if metadata.SelectedLineIndexes == nil {
		metadata.SelectedLineIndexes = []int{}
	}
	if len(cover) > 0 {
		metadata.CoverHash = fmt.Sprintf("%x", sha256.Sum256(cover))
	}
	// 只在这里附加直链；调用方留存的 metadata 仍是可复用的稳定快照。
	if remote != nil {
		metadata.AudioURL, metadata.AudioType, metadata.AudioHeaders = remote.URL, remote.Type, remote.Headers
	}
	body, err := json.Marshal(metadata)
	if err != nil {
		return nil, fmt.Errorf("encode share details: %w", err)
	}
	response, err := c.request(ctx, http.MethodPost, "/api/shares", bytes.NewReader(body), int64(len(body)),
		"application/json", map[string]string{"Idempotency-Key": idempotencyKey})
	if err != nil {
		return nil, err
	}
	if err := checkShareResponse(response, metadata); err != nil {
		return nil, err
	}
	var result shareResult
	if err := decodeShareResponse(response, &result); err != nil {
		return nil, err
	}
	if (len(metadata.AlbumTracks) > 0 && result.Status == "uploading") || result.Status == "ready" || result.Status == "processing" {
		return &result, nil
	}
	if result.gone() {
		return &result, &shareServiceError{Status: http.StatusGone, Code: result.Status}
	}
	if result.Status != "awaiting_upload" && result.Status != "failed" && result.Status != "fetching" {
		return &result, fmt.Errorf("share service returned an unsupported status: %s", result.Status)
	}

	if len(cover) > 0 {
		// 封面可选：服务端可能已经进入处理阶段而拒绝封面，不能因此让整次发布失败。
		if coverResponse, coverErr := c.request(ctx, http.MethodPut, path.Join("/api/shares", result.ID, "cover"),
			bytes.NewReader(cover), int64(len(cover)), coverType, nil); coverErr == nil {
			_ = decodeShareResponse(coverResponse, nil)
		}
	}
	if len(metadata.AlbumTracks) > 0 || result.Status == "fetching" {
		// 服务端正在按直链下载，音频不再经过客户端。
		return &result, nil
	}

	uploaded, err := c.uploadAudioFor(ctx, result.ID, prepareAudio, onProgress)
	if err != nil {
		return &result, err
	}
	return uploaded, nil
}

// uploadAudioFor 先按当前设置准备音频，再交给服务端；回退上传和首次上传共用。
func (c *shareClient) uploadAudioFor(
	ctx context.Context, id string, prepare func(context.Context) (string, error),
	onProgress func(written, total int64),
) (*shareResult, error) {
	if prepare == nil {
		return nil, errors.New("no prepared audio is available for upload")
	}
	audioPath, err := prepare(ctx)
	if err != nil {
		return nil, err
	}
	return c.uploadAudioFile(ctx, path.Join("/api/shares", id, "audio"), audioPath, onProgress)
}

func (c *shareClient) uploadAudioFile(
	ctx context.Context, route, audioPath string, onProgress func(written, total int64),
) (*shareResult, error) {
	audio, err := os.Open(audioPath)
	if err != nil {
		return nil, fmt.Errorf("open prepared audio: %w", err)
	}
	defer audio.Close()
	info, err := audio.Stat()
	if err != nil {
		return nil, fmt.Errorf("read prepared audio: %w", err)
	}
	var body io.Reader = audio
	if onProgress != nil && info.Size() > 0 {
		body = &shareProgressReader{reader: audio, total: info.Size(), report: onProgress}
	}
	response, err := c.request(ctx, http.MethodPut, route,
		body, info.Size(), shareMediaType(audioPath), nil)
	if err != nil {
		return nil, err
	}
	var result shareResult
	if err := decodeShareResponse(response, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// shareProgressReader 按已读字节回报上传进度；回调由调用方节流。
type shareProgressReader struct {
	reader  io.Reader
	total   int64
	written int64
	report  func(written, total int64)
}

func (r *shareProgressReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 {
		r.written += int64(n)
		r.report(r.written, r.total)
	}
	return n, err
}

func (c *shareClient) get(ctx context.Context, id string) (*shareResult, error) {
	return c.status(ctx, id, false)
}

func (c *shareClient) status(ctx context.Context, id string, requireLayout bool) (*shareResult, error) {
	response, err := c.request(ctx, http.MethodGet, path.Join("/api/shares", id), nil, 0, "", nil)
	if err != nil {
		return nil, err
	}
	if err := checkCardResponse(response, requireLayout); err != nil {
		return nil, err
	}
	var result shareResult
	if err := decodeShareResponse(response, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *shareClient) reuse(ctx context.Context, metadata shareMetadata, cover []byte) (*shareResult, error) {
	if len(cover) > 0 {
		metadata.CoverHash = fmt.Sprintf("%x", sha256.Sum256(cover))
	}
	body, err := json.Marshal(metadata)
	if err != nil {
		return nil, fmt.Errorf("encode share details: %w", err)
	}
	// NAS 上冷启动和弱网都可能让第一次查询超时；给足时间，失败由调用方决定是否重试。
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	response, err := c.request(ctx, http.MethodPost, "/api/shares/reuse", bytes.NewReader(body), int64(len(body)), "application/json", nil)
	if err != nil {
		return nil, err
	}
	// 老请求可在没有复用接口时新建，带公开排版的请求不能把缺少回执当作未命中。
	if err := checkShareResponse(response, metadata); err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusNoContent || response.StatusCode == http.StatusNotFound {
		response.Body.Close()
		return nil, nil
	}
	var result shareResult
	if err := decodeShareResponse(response, &result); err != nil {
		return nil, err
	}
	if result.Status != "ready" || result.ID == "" || result.URL == "" || result.CompletedTracks != len(metadata.AlbumTracks) {
		return nil, errors.New("share service returned an invalid reusable share")
	}
	result.reused = true
	return &result, nil
}

func (c *shareClient) list(ctx context.Context) ([]shareListItem, error) {
	response, err := c.request(ctx, http.MethodGet, "/api/shares", nil, 0, "", nil)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, 64*1024)).Decode(&failure)
		return nil, &shareServiceError{Status: response.StatusCode, Code: failure.Error}
	}
	var result struct {
		Shares []shareListItem `json:"shares"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1024*1024)).Decode(&result); err != nil {
		return nil, fmt.Errorf("read share list: %w", err)
	}
	return result.Shares, nil
}

func (c *shareClient) revoke(ctx context.Context, id string) error {
	response, err := c.request(ctx, http.MethodDelete, path.Join("/api/shares", id), nil, 0, "", nil)
	if err != nil {
		return err
	}
	return decodeShareResponse(response, nil)
}

func (c *shareClient) request(
	ctx context.Context,
	method, route string,
	body io.Reader,
	contentLength int64,
	contentType string,
	headers map[string]string,
) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+route, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	// 桌面请求也须声明服务自身的来源，才能通过公网服务的跨站校验。
	request.Header.Set("Origin", c.baseURL)
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	if body != nil {
		request.ContentLength = contentLength
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, err
	}
	return response, nil
}

var errShareCardVersion = errors.New("share service did not confirm the card layout")

var errAlbumVersion = errors.New("album sharing not supported")

func checkShareResponse(r *http.Response, metadata shareMetadata) error {
	// 旧服务可能忽略未知字段，必须明确确认专辑协议后才能上传第一首。
	if len(metadata.AlbumTracks) > 0 && r.Header.Get("X-MyGo-Album") != "1" &&
		(r.StatusCode/100 == 2 || r.StatusCode == 400 || r.StatusCode == 404 || r.StatusCode == 422) {
		r.Body.Close()
		return errAlbumVersion
	}
	return checkCardResponse(r, metadata.CardLayout != nil)
}
func checkCardResponse(r *http.Response, required bool) error {
	if required && r.Header.Get("X-MyGo-Card-Layout") != "1" &&
		(r.StatusCode/100 == 2 || r.StatusCode == http.StatusNotFound || r.StatusCode == http.StatusBadRequest || r.StatusCode == http.StatusUnprocessableEntity) {
		r.Body.Close()
		return errShareCardVersion
	}
	return nil
}

func decodeShareResponse(response *http.Response, result any) error {
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, 64*1024)).Decode(&failure)
		return &shareServiceError{Status: response.StatusCode, Code: failure.Error}
	}
	if result == nil || response.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, response.Body)
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1024*1024)).Decode(result); err != nil {
		return fmt.Errorf("read share service response: %w", err)
	}
	return nil
}

func shareMediaType(audioPath string) string {
	switch strings.ToLower(path.Ext(audioPath)) {
	case ".aac":
		return "audio/aac"
	case ".flac":
		return "audio/flac"
	case ".m4a":
		return "audio/mp4"
	case ".ogg":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	default:
		return "audio/mpeg"
	}
}

func newShareIdempotencyKey() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

func shareTokenKey(serverURL string) string {
	origin, err := normalizeShareServerURL(serverURL)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(origin))
	return shareServiceTokenKeyPrefix + hex.EncodeToString(sum[:16])
}

func shareClipRange(lines []lyrics.Line, selected map[int]bool, duration time.Duration, reliableTiming bool) (time.Duration, time.Duration, bool) {
	if duration <= 0 || !reliableTiming {
		return 0, 0, false
	}
	indexes := make([]int, 0, len(selected))
	for index, on := range selected {
		if !on {
			continue
		}
		if index < 0 || index >= len(lines) {
			return 0, 0, false
		}
		line := lines[index]
		if strings.TrimSpace(line.Text) == "" || !line.AtSource || line.At < 0 || line.At >= duration {
			return 0, 0, false
		}
		end := lyricSourceEnd(lines, index, duration)
		if end <= line.At {
			return 0, 0, false
		}
		indexes = append(indexes, index)
	}
	if len(indexes) == 0 {
		return 0, 0, false
	}
	sort.Ints(indexes)
	first := lines[indexes[0]]
	start := max(0*time.Second, first.At-time.Second)
	end := min(duration, lyricSourceEnd(lines, indexes[len(indexes)-1], duration)+time.Second)
	if end <= start {
		return 0, 0, false
	}
	return start, end, true
}

func lyricSourceEnd(lines []lyrics.Line, index int, duration time.Duration) time.Duration {
	line := lines[index]
	if line.EndSource && line.End > line.At {
		return line.End
	}
	for next := index + 1; next < len(lines); next++ {
		if lines[next].AtSource && lines[next].At > line.At {
			return lines[next].At
		}
	}
	return duration
}

func defaultShareHTTPClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Minute}
}

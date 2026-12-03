package plugin

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
	"github.com/mmyysnd/CineSail/internal/schedule"
)

func shortHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:6])
}

// Providers 按顺序列出提供某个扩展点的运行中插件的标识。
func (m *Manager) Providers(point string) []string {
	ids := []string{}
	if m == nil {
		return ids
	}
	for _, u := range m.providers(point) {
		ids = append(ids, u.id)
	}
	return ids
}

func decode[T any](raw json.RawMessage) (*T, error) {
	if raw == nil {
		return nil, nil
	}
	out := new(T)
	if err := json.Unmarshal(raw, out); err != nil {
		return nil, callError("exception", "the result does not have the expected shape")
	}
	return out, nil
}

// ---- 媒体识别 ----

// Guess 是文件名识别的结果，也是插件可以改写的字段。
type Guess struct {
	Title        string            `json:"title,omitempty"`
	Year         int               `json:"year,omitempty"`
	Season       *int              `json:"season,omitempty"`
	Episode      *int              `json:"episode,omitempty"`
	EpisodeEnd   *int              `json:"episodeEnd,omitempty"`
	VersionLabel string            `json:"versionLabel,omitempty"`
	ExternalIDs  map[string]string `json:"externalIds,omitempty"`
}

// AnalyzeRequest 见 plugin-spec 8.1。
type AnalyzeRequest struct {
	LibraryKind      string `json:"libraryKind"`
	FileName         string `json:"fileName"`
	FolderName       string `json:"folderName"`
	ParentFolderName string `json:"parentFolderName,omitempty"`
	Guess            Guess  `json:"guess"`
}

// Analyze 按顺序询问媒体识别插件，采用第一个非空的结果；没有结果或全部出错时返回 nil。
func (m *Manager) Analyze(ctx context.Context, req AnalyzeRequest) *Guess {
	return m.analyze(ctx, m.providers(Analyzer), req)
}

// AnalyzeWith 与 Analyze 相同，但只按给出的先后询问这几个插件（分类单独选用刮削插件时）。
// 不在运行中、或不提供媒体识别的标识直接跳过。
func (m *Manager) AnalyzeWith(ctx context.Context, ids []string, req AnalyzeRequest) *Guess {
	units := make([]*unit, 0, len(ids))
	for _, id := range ids {
		if u := m.running(id); u != nil && u.manifest.Has(Analyzer) {
			units = append(units, u)
		}
	}
	return m.analyze(ctx, units, req)
}

func (m *Manager) analyze(ctx context.Context, units []*unit, req AnalyzeRequest) *Guess {
	req.Guess.ExternalIDs = nil
	for _, u := range units {
		raw, err := m.call(ctx, u, Analyzer, []string{"analyzer", "identify"}, req)
		if err != nil || raw == nil {
			continue
		}
		if guess, err := decode[Guess](raw); err == nil && guess != nil {
			guess.Title = limit(strings.TrimSpace(guess.Title), 300)
			guess.VersionLabel = limit(strings.TrimSpace(guess.VersionLabel), 100)
			guess.ExternalIDs = cleanIDs(guess.ExternalIDs)
			if guess.Year < 1870 || guess.Year > 2200 {
				guess.Year = 0
			}
			return guess
		}
	}
	return nil
}

func limit(text string, n int) string {
	if runes := []rune(text); len(runes) > n {
		return string(runes[:n])
	}
	return text
}

func cleanIDs(ids map[string]string) map[string]string {
	out := map[string]string{}
	for key, value := range ids {
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		if key != "" && value != "" && len(key) <= 32 && len(value) <= 128 && len(out) < 20 {
			out[key] = value
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ---- 元数据与海报 ----

// SeriesRef 是季与分集所属的剧集。
type SeriesRef struct {
	Title       string            `json:"title"`
	Year        int               `json:"year,omitempty"`
	ExternalIDs map[string]string `json:"externalIds"`
}

// MetadataRequest 见 plugin-spec 8.2。
type MetadataRequest struct {
	Type          string            `json:"type"`
	Title         string            `json:"title"`
	OriginalTitle string            `json:"originalTitle,omitempty"`
	Year          int               `json:"year,omitempty"`
	ExternalIDs   map[string]string `json:"externalIds"`
	Language      string            `json:"language"`
	Series        *SeriesRef        `json:"series,omitempty"`
	SeasonNumber  *int              `json:"seasonNumber,omitempty"`
	EpisodeNumber *int              `json:"episodeNumber,omitempty"`
	FileName      string            `json:"fileName,omitempty"`
	// Need 只在询问海报插件时给出。
	Need []string `json:"need,omitempty"`
}

// Person 是一位演职员。
type Person struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Role  string `json:"role,omitempty"`
	Order int    `json:"order,omitempty"`
	Image string `json:"image,omitempty"`
}

// Metadata 是元数据插件返回的资料。
type Metadata struct {
	Title          string            `json:"title,omitempty"`
	OriginalTitle  string            `json:"originalTitle,omitempty"`
	SortTitle      string            `json:"sortTitle,omitempty"`
	Year           int               `json:"year,omitempty"`
	Premiered      string            `json:"premiered,omitempty"`
	Overview       string            `json:"overview,omitempty"`
	Tagline        string            `json:"tagline,omitempty"`
	Rating         float64           `json:"rating,omitempty"`
	ContentRating  string            `json:"contentRating,omitempty"`
	RuntimeMinutes float64           `json:"runtimeMinutes,omitempty"`
	Genres         []string          `json:"genres,omitempty"`
	Studios        []string          `json:"studios,omitempty"`
	Countries      []string          `json:"countries,omitempty"`
	Collection     string            `json:"collection,omitempty"`
	Status         string            `json:"status,omitempty"`
	ExternalIDs    map[string]string `json:"externalIds,omitempty"`
	People         []Person          `json:"people,omitempty"`
	Images         struct {
		Poster   string `json:"poster,omitempty"`
		Backdrop string `json:"backdrop,omitempty"`
		Thumb    string `json:"thumb,omitempty"`
		Logo     string `json:"logo,omitempty"`
	} `json:"images"`
}

func cleanList(list []string, n int) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, value := range list {
		value = limit(strings.TrimSpace(value), 100)
		if value != "" && !seen[strings.ToLower(value)] && len(out) < n {
			seen[strings.ToLower(value)] = true
			out = append(out, value)
		}
	}
	return out
}

func validDate(text string) bool {
	_, err := time.Parse("2006-01-02", text)
	return err == nil
}

// Lookup 询问一个元数据插件。没有匹配时返回 nil, nil。
// 对同一插件的元数据调用串行执行并限速（每秒最多 4 次）。
func (m *Manager) Lookup(ctx context.Context, pluginID string, req MetadataRequest) (*Metadata, error) {
	u := m.running(pluginID)
	if u == nil || !u.manifest.Has(MetadataX) {
		return nil, ErrUnavailable
	}
	if req.ExternalIDs == nil {
		req.ExternalIDs = map[string]string{}
	}
	req.Need = nil
	u.metaMu.Lock()
	defer u.metaMu.Unlock()
	if wait := 250*time.Millisecond - time.Since(u.lastAsk); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	raw, err := m.call(ctx, u, MetadataX, []string{"metadata", "lookup"}, req)
	u.lastAsk = time.Now()
	if err != nil {
		return nil, err
	}
	meta, err := decode[Metadata](raw)
	if err != nil || meta == nil {
		return nil, err
	}
	meta.Title, meta.OriginalTitle, meta.SortTitle = limit(strings.TrimSpace(meta.Title), 300), limit(strings.TrimSpace(meta.OriginalTitle), 300), limit(strings.TrimSpace(meta.SortTitle), 300)
	meta.Overview, meta.Tagline = limit(strings.TrimSpace(meta.Overview), 10000), limit(strings.TrimSpace(meta.Tagline), 500)
	meta.ContentRating, meta.Collection = limit(strings.TrimSpace(meta.ContentRating), 32), limit(strings.TrimSpace(meta.Collection), 300)
	if meta.Year < 1870 || meta.Year > 2200 {
		meta.Year = 0
	}
	if !validDate(meta.Premiered) {
		meta.Premiered = ""
	}
	if !(meta.Rating > 0 && meta.Rating <= 10) {
		meta.Rating = 0
	}
	if !(meta.RuntimeMinutes > 0 && meta.RuntimeMinutes < 100000) {
		meta.RuntimeMinutes = 0
	}
	if meta.Status != "continuing" && meta.Status != "ended" {
		meta.Status = ""
	}
	meta.Genres, meta.Studios, meta.Countries = cleanList(meta.Genres, 20), cleanList(meta.Studios, 20), cleanList(meta.Countries, 20)
	meta.ExternalIDs = cleanIDs(meta.ExternalIDs)
	people := []Person{}
	for _, person := range meta.People {
		person.Name, person.Role = limit(strings.TrimSpace(person.Name), 200), limit(strings.TrimSpace(person.Role), 200)
		if person.Name == "" || !containsString([]string{"actor", "director", "writer"}, person.Kind) || len(people) >= 60 {
			continue
		}
		people = append(people, person)
	}
	meta.People = people
	return meta, nil
}

// Image 是海报插件给出的一张候选图片。
type Image struct {
	URL string `json:"url"`
}

// ArtworkResult 按种类给出候选图片，每一种按顺序取第一张能下载的。
type ArtworkResult struct {
	Poster   []Image `json:"poster,omitempty"`
	Backdrop []Image `json:"backdrop,omitempty"`
	Thumb    []Image `json:"thumb,omitempty"`
	Logo     []Image `json:"logo,omitempty"`
}

// LookupArtwork 询问一个海报插件。
func (m *Manager) LookupArtwork(ctx context.Context, pluginID string, req MetadataRequest) (*ArtworkResult, error) {
	u := m.running(pluginID)
	if u == nil || !u.manifest.Has(Artwork) {
		return nil, ErrUnavailable
	}
	if req.ExternalIDs == nil {
		req.ExternalIDs = map[string]string{}
	}
	if req.Need == nil {
		req.Need = []string{}
	}
	raw, err := m.call(ctx, u, Artwork, []string{"artwork", "lookup"}, req)
	if err != nil {
		return nil, err
	}
	return decode[ArtworkResult](raw)
}

// Download 由宿主代插件取回一个文件（图片、字幕）：地址的主机必须在该插件的联网许可之内。
func (m *Manager) Download(ctx context.Context, pluginID, address string, maxBytes int64) ([]byte, error) {
	u := m.running(pluginID)
	if u == nil {
		return nil, ErrUnavailable
	}
	result, err := u.fetch(ctx, address, fetchOptions{Method: http.MethodGet, Timeout: maxFetchWait, MaxBytes: maxBytes})
	if err != nil {
		return nil, err
	}
	if result.Status < 200 || result.Status > 299 {
		return nil, &netError{"E_NETWORK", "the server answered with an error"}
	}
	return result.Body, nil
}

// ---- 播放解析 ----

// Resolved 是解析插件给出的可播放地址。
type Resolved struct {
	URL          string            `json:"url"`
	Type         string            `json:"type,omitempty"`
	Headers      map[string]string `json:"headers,omitempty"`
	ExpiresInSec int               `json:"expiresInSec,omitempty"`
	Container    string            `json:"container,omitempty"`
	DurationMs   int64             `json:"durationMs,omitempty"`
	SizeBytes    int64             `json:"sizeBytes,omitempty"`
}

var (
	// ErrUnclaimed 表示没有运行中的解析插件认领这个地址。
	ErrUnclaimed = errors.New("no resolver plugin claims this link")
	// ErrResolveFailed 表示认领的插件都没能解析出地址。
	ErrResolveFailed = errors.New("resolver plugins could not resolve this link")
)

// Claimed 表示有运行中的解析插件认领这个地址。只比较清单的声明，不执行插件代码。
func (m *Manager) Claimed(target string) bool {
	if m == nil {
		return false
	}
	for _, u := range m.providers(Resolver) {
		if u.manifest.Claims(target) {
			return true
		}
	}
	return false
}

func validHeader(name, value string) bool {
	if name == "" || len(name) > 64 || len(value) > 4096 || strings.ContainsAny(value, "\r\n\x00") {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	switch strings.ToLower(name) {
	case "host", "content-length", "transfer-encoding", "connection", "range", "if-range", "accept-encoding":
		return false
	}
	return true
}

// Resolve 在认领该地址的插件中按顺序询问，采用第一个成功的结果。
func (m *Manager) Resolve(ctx context.Context, target, userAgent string, proxied bool) (*Resolved, error) {
	if m == nil {
		return nil, ErrUnclaimed
	}
	claimed := false
	request := map[string]any{"url": target, "userAgent": userAgent, "proxied": proxied}
	for _, u := range m.providers(Resolver) {
		if !u.manifest.Claims(target) {
			continue
		}
		claimed = true
		raw, err := m.call(ctx, u, Resolver, []string{"resolver", "resolve"}, request)
		if err != nil || raw == nil {
			continue
		}
		result, err := decode[Resolved](raw)
		if err != nil || result == nil {
			continue
		}
		parsed, err := url.Parse(strings.TrimSpace(result.URL))
		if err != nil || parsed.Host == "" || !containsString([]string{"http", "https", "rtmp", "rtmps", "rtsp"}, strings.ToLower(parsed.Scheme)) {
			m.account(u, Resolver, callError("exception", "resolver returned an address that cannot be played"))
			continue
		}
		result.URL = parsed.String()
		if !containsString([]string{"", "file", "hls", "live"}, result.Type) {
			result.Type = ""
		}
		headers := map[string]string{}
		for name, value := range result.Headers {
			if validHeader(name, value) && len(headers) < 20 {
				headers[name] = value
			}
		}
		result.Headers = headers
		if result.ExpiresInSec <= 0 {
			result.ExpiresInSec = 300
		}
		result.ExpiresInSec = min(result.ExpiresInSec, 86400)
		result.Container = strings.ToLower(limit(result.Container, 16))
		if result.DurationMs < 0 {
			result.DurationMs = 0
		}
		return result, nil
	}
	if !claimed {
		return nil, ErrUnclaimed
	}
	return nil, ErrResolveFailed
}

// ---- 字幕 ----

// SubtitleQuery 见 plugin-spec 8.5。
type SubtitleQuery struct {
	Type          string            `json:"type"`
	Title         string            `json:"title"`
	OriginalTitle string            `json:"originalTitle,omitempty"`
	Year          int               `json:"year,omitempty"`
	SeriesTitle   string            `json:"seriesTitle,omitempty"`
	SeasonNumber  *int              `json:"seasonNumber,omitempty"`
	EpisodeNumber *int              `json:"episodeNumber,omitempty"`
	ExternalIDs   map[string]string `json:"externalIds"`
	Languages     []string          `json:"languages"`
	File          struct {
		Name       string `json:"name"`
		SizeBytes  int64  `json:"sizeBytes,omitempty"`
		DurationMs int64  `json:"durationMs,omitempty"`
	} `json:"file"`
}

// SubtitleHit 是给浏览器的一条候选：只有不透明的 key，候选内容留在服务端。
type SubtitleHit struct {
	Key      string   `json:"key"`
	Plugin   Text     `json:"plugin"`
	Language string   `json:"language"`
	Title    string   `json:"title"`
	Format   string   `json:"format"`
	Score    *float64 `json:"score,omitempty"`
}

type candidate struct {
	scope    string
	pluginID string
	raw      json.RawMessage
	language string
	title    string
	format   string
	expires  time.Time
}

type searchState struct {
	searchMu   sync.Mutex
	candidates map[string]candidate
}

const (
	candidateLife = 30 * time.Minute
	maxCandidates = 4000
	// MaxSubtitleBytes 是单个字幕的上限。
	MaxSubtitleBytes = 10 << 20
)

var subtitleFormats = []string{"srt", "ass", "ssa", "vtt"}

func languageRank(languages []string, language string) int {
	base := func(tag string) string {
		tag = strings.ToLower(tag)
		if at := strings.IndexAny(tag, "-_"); at > 0 {
			return tag[:at]
		}
		return tag
	}
	for i, wanted := range languages {
		if strings.EqualFold(wanted, language) {
			return i * 2
		}
	}
	for i, wanted := range languages {
		if base(wanted) == base(language) {
			return i*2 + 1
		}
	}
	return len(languages) * 2
}

// SearchSubtitles 询问全部字幕插件并合并结果：按语言优先级、再按匹配程度排序。
// scope 是播放会话，候选只在这个会话里有效。
func (m *Manager) SearchSubtitles(ctx context.Context, scope string, query SubtitleQuery) []SubtitleHit {
	if query.ExternalIDs == nil {
		query.ExternalIDs = map[string]string{}
	}
	type found struct {
		hit  SubtitleHit
		keep candidate
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	all := []found{}
	for _, u := range m.providers(Subtitles) {
		wg.Go(func() {
			raw, err := m.call(ctx, u, Subtitles, []string{"subtitles", "search"}, query)
			if err != nil || raw == nil {
				return
			}
			var list []json.RawMessage
			if json.Unmarshal(raw, &list) != nil {
				m.account(u, Subtitles, callError("exception", "subtitles.search must return an array"))
				return
			}
			for i, item := range list {
				var c struct {
					ID       string          `json:"id"`
					Language string          `json:"language"`
					Title    string          `json:"title"`
					Format   string          `json:"format"`
					Score    *float64        `json:"score"`
					Data     json.RawMessage `json:"data"`
				}
				if i >= 100 || json.Unmarshal(item, &c) != nil || c.ID == "" || !containsString(subtitleFormats, c.Format) || len(c.Data) > 4096 {
					continue
				}
				token := make([]byte, 16)
				_, _ = rand.Read(token)
				hit := SubtitleHit{Key: hex.EncodeToString(token), Plugin: u.manifest.Name, Language: limit(c.Language, 35), Title: limit(strings.TrimSpace(c.Title), 300), Format: c.Format}
				if c.Score != nil && *c.Score >= 0 && *c.Score <= 100 {
					hit.Score = c.Score
				}
				mu.Lock()
				all = append(all, found{hit, candidate{scope: scope, pluginID: u.id, raw: item, language: hit.Language, title: hit.Title, format: c.Format}})
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	score := func(hit SubtitleHit) float64 {
		if hit.Score == nil {
			return -1
		}
		return *hit.Score
	}
	sort.SliceStable(all, func(i, j int) bool {
		a, b := languageRank(query.Languages, all[i].hit.Language), languageRank(query.Languages, all[j].hit.Language)
		if a != b {
			return a < b
		}
		return score(all[i].hit) > score(all[j].hit)
	})
	if len(all) > 200 {
		all = all[:200]
	}
	now := time.Now()
	hits := []SubtitleHit{}
	m.searchMu.Lock()
	if m.candidates == nil {
		m.candidates = map[string]candidate{}
	}
	for key, c := range m.candidates {
		if now.After(c.expires) || c.scope == scope || len(m.candidates) > maxCandidates {
			delete(m.candidates, key)
		}
	}
	for _, f := range all {
		f.keep.expires = now.Add(candidateLife)
		m.candidates[f.hit.Key] = f.keep
		hits = append(hits, f.hit)
	}
	m.searchMu.Unlock()
	return hits
}

// Subtitle 是下载好的一份字幕。
type Subtitle struct {
	PluginID string
	Language string
	Title    string
	Format   string
	Content  []byte
}

// ErrCandidateGone 表示候选不存在、已过期或不属于这个播放会话。
var ErrCandidateGone = errors.New("subtitle candidate is no longer available")

// DownloadSubtitle 让给出该候选的插件下载字幕。
func (m *Manager) DownloadSubtitle(ctx context.Context, scope, key string) (*Subtitle, error) {
	m.searchMu.Lock()
	c, ok := m.candidates[key]
	m.searchMu.Unlock()
	if !ok || c.scope != scope || time.Now().After(c.expires) {
		return nil, ErrCandidateGone
	}
	u := m.running(c.pluginID)
	if u == nil {
		return nil, ErrUnavailable
	}
	raw, err := m.call(ctx, u, Subtitles, []string{"subtitles", "download"}, c.raw)
	if err != nil {
		return nil, err
	}
	var result struct {
		Content *string `json:"content"`
		Format  string  `json:"format"`
		URL     string  `json:"url"`
	}
	if raw == nil || json.Unmarshal(raw, &result) != nil {
		return nil, callError("exception", "subtitles.download returned nothing")
	}
	out := &Subtitle{PluginID: c.pluginID, Language: c.language, Title: c.title, Format: c.format}
	if containsString(subtitleFormats, result.Format) {
		out.Format = result.Format
	}
	switch {
	case result.Content != nil:
		out.Content = []byte(*result.Content)
	case result.URL != "":
		if out.Content, err = m.Download(ctx, c.pluginID, result.URL, MaxSubtitleBytes); err != nil {
			m.account(u, Subtitles, err)
			return nil, err
		}
	default:
		return nil, callError("exception", "subtitles.download returned nothing")
	}
	if len(out.Content) == 0 || len(out.Content) > MaxSubtitleBytes || !looksLikeText(out.Content) {
		err := callError("exception", "the downloaded subtitle is not a text subtitle")
		m.account(u, Subtitles, err)
		return nil, err
	}
	return out, nil
}

// looksLikeText 排除压缩包等二进制内容：纯文本字幕要么是合法的 UTF-8，要么带 UTF-16 的标记，要么不含空字节。
func looksLikeText(data []byte) bool {
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) || bytes.HasPrefix(data, []byte("Rar!")) || bytes.HasPrefix(data, []byte("7z\xbc\xaf")) || bytes.HasPrefix(data, []byte("\x1f\x8b")) {
		return false
	}
	if bytes.HasPrefix(data, []byte("\xff\xfe")) || bytes.HasPrefix(data, []byte("\xfe\xff")) {
		return true
	}
	head := data[:min(len(data), 4096)]
	return utf8.Valid(data) && !bytes.ContainsRune(head, 0) || !bytes.ContainsRune(head, 0)
}

// ---- 服务端方法 ----

// Caller 是调用 rpc 的访问者。
type Caller struct {
	UserID *int64 `json:"userId"`
	Role   string `json:"role"`
}

// ErrNoMethod 表示插件没有这个服务端方法。
var ErrNoMethod = errors.New("plugin has no such rpc method")

// RPC 调用插件导出的一个服务端方法。
func (m *Manager) RPC(ctx context.Context, id, method string, params json.RawMessage, caller Caller) (json.RawMessage, error) {
	u := m.running(id)
	if u == nil {
		return nil, ErrNotFound
	}
	if !methodPattern.MatchString(method) {
		return nil, ErrNoMethod
	}
	if len(params) == 0 {
		params = json.RawMessage("null")
	}
	raw, err := m.call(ctx, u, "rpc", []string{"rpc", method}, params, caller)
	var ce *CallError
	if errors.As(err, &ce) && strings.HasSuffix(ce.Message, "is not exported as a function") {
		return nil, ErrNoMethod
	}
	if raw == nil && err == nil {
		raw = json.RawMessage("null")
	}
	return raw, err
}

// ---- 事件 ----

type event struct {
	name string
	data map[string]any
}

type eventQueue struct {
	mu     sync.Mutex
	items  []event
	wake   chan struct{}
	closed bool
}

func newEventQueue() *eventQueue { return &eventQueue{wake: make(chan struct{}, 1)} }

func (q *eventQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
}

// Emit 把一个站内事件放进队列，由后台按发生顺序投递给订阅了它的插件。
// 事件是通知：队列超过 1000 个时丢弃最早的，重启时未投递的丢失。
func (m *Manager) Emit(name string, data map[string]any) {
	if m == nil {
		return
	}
	q := m.events
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	q.items = append(q.items, event{name, data})
	if len(q.items) > 1000 {
		q.items = q.items[len(q.items)-1000:]
	}
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) deliver() {
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-m.events.wake:
		}
		for m.ctx.Err() == nil {
			m.events.mu.Lock()
			if len(m.events.items) == 0 {
				m.events.mu.Unlock()
				break
			}
			next := m.events.items[0]
			m.events.items = m.events.items[1:]
			m.events.mu.Unlock()
			for _, r := range m.ordered() {
				m.mu.RLock()
				u, running := r.unit, r.status == StatusRunning
				m.mu.RUnlock()
				if running && u != nil && containsString(u.manifest.Events, next.name) {
					_, _ = m.call(m.ctx, u, "events", []string{"events", next.name}, next.data)
				}
			}
		}
	}
}

// ---- 定时任务 ----

func (m *Manager) taskRunner(pluginID, taskID string) func(context.Context) (map[string]any, bool, error) {
	return func(ctx context.Context) (map[string]any, bool, error) {
		u := m.running(pluginID)
		if u == nil {
			return map[string]any{}, true, nil
		}
		detail := map[string]any{}
		if m.opts.Scheduler != nil {
			if state, ok := m.opts.Scheduler.State(taskName(pluginID, taskID)); ok {
				if at, ok := state.LastDetail["successAt"].(float64); ok && at > 0 {
					detail["successAt"] = at
				}
			}
		}
		trigger := "schedule"
		if schedule.Manual(ctx) {
			trigger = "manual"
		}
		build := argument(func(inst *instance) goja.Value {
			obj := inst.vm.NewObject()
			_ = obj.Set("trigger", trigger)
			if at, ok := detail["successAt"]; ok {
				_ = obj.Set("lastRunAt", at)
			}
			_ = obj.Set("shouldStop", func(goja.FunctionCall) goja.Value {
				return inst.vm.ToValue(inst.now == nil || inst.now.ctx.Err() != nil || ctx.Err() != nil)
			})
			return obj
		})
		raw, err := m.call(ctx, u, Task, []string{"tasks", taskID}, build)
		if err != nil {
			detail["message"] = err.Error()
			return detail, false, err
		}
		var result struct {
			Message string `json:"message"`
		}
		if raw != nil {
			_ = json.Unmarshal(raw, &result)
		}
		detail["successAt"] = float64(time.Now().Unix())
		if result.Message != "" {
			detail["message"] = limit(result.Message, 500)
		}
		return detail, false, nil
	}
}

// RunTask 立即在后台执行插件声明的一个定时任务。
func (m *Manager) RunTask(id, taskID string) error {
	r := m.find(id)
	if r == nil {
		return ErrNotFound
	}
	declared := false
	for _, task := range r.manifest.Tasks {
		declared = declared || task.ID == taskID
	}
	if !declared {
		return ErrNotFound
	}
	if m.running(id) == nil || m.opts.Scheduler == nil {
		return ErrUnavailable
	}
	_, err := m.opts.Scheduler.Trigger(taskName(id, taskID))
	if errors.Is(err, schedule.ErrUnknown) {
		return ErrUnavailable
	}
	return err
}

// ---- 浏览器端文件 ----

// ServeHTTP 提供 /plugins/<id>/web/… 与 /plugins/<id>/icon。文件只从插件自己的目录里取。
func (m *Manager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	id, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/plugins/"), "/")
	rec := m.find(id)
	if rec == nil {
		http.NotFound(w, r)
		return
	}
	var name string
	switch {
	case rest == "icon" && rec.manifest.Icon != "":
		name = rec.manifest.Icon
	case strings.HasPrefix(rest, "web/") && rec.manifest.Web != nil && m.running(id) != nil:
		name = rest
	default:
		http.NotFound(w, r)
		return
	}
	if !cleanRelative(name) || path.Clean(name) != name {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(rec.dir, filepath.FromSlash(name))
	info, err := os.Lstat(full)
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	kind := map[string]string{".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".json": "application/json", ".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp", ".gif": "image/gif", ".woff2": "font/woff2"}[strings.ToLower(filepath.Ext(name))]
	if kind == "" {
		if kind = mime.TypeByExtension(filepath.Ext(name)); kind == "" || strings.HasPrefix(kind, "text/html") {
			kind = "application/octet-stream"
		}
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Query().Get("v") != "" && !rec.dev {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, "", info.ModTime(), file)
}

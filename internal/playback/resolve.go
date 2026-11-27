package playback

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/media"
	"github.com/mmyysnd/CineSail/internal/plugin"
)

// 插件接入播放的三处（docs/07-playback.md 5.6、第 7 节）：
//   - 播放解析：.strm 里不是可以直接播放的地址时，由认领它的解析插件换成真实地址；
//   - 在线搜索字幕：候选留在服务端，下载的字幕只写数据目录；
//   - 事件：开始与结束播放时通知订阅了事件的插件。
// 解析出的地址由服务端记在会话里，浏览器传来的任何地址一概不认。

// origin 记着一个由插件解析出来的片源是从哪儿来的，地址失效时据此重新解析。
type origin struct {
	file      library.PlayFile
	userAgent string
	proxied   bool
}

type resolvedEntry struct {
	result  plugin.Resolved
	info    *media.Info
	expires time.Time
}

type resolveCache struct {
	mu      sync.Mutex
	entries map[string]resolvedEntry
}

func resolveKey(file library.PlayFile, userAgent string, proxied bool) string {
	key := strconv.FormatInt(file.ID, 10) + "\x00" + file.Fingerprint + "\x00" + file.Target + "\x00" + strconv.FormatBool(proxied)
	if !proxied {
		// 浏览器直连时，许多直链与请求者的 User-Agent 绑定。
		key += "\x00" + userAgent
	}
	return key
}

// resolve 取得一个 .strm 目标的真实地址：没过期的结果直接用，否则询问解析插件。
// fresh 为真时不用缓存（地址刚刚被上游拒绝，或者上一次播放失败）。
func (s *Service) resolve(ctx context.Context, file library.PlayFile, userAgent string, proxied, fresh bool) (resolvedEntry, error) {
	// 插件停用后立即失效：先确认还有运行中的插件认领这个地址，再看缓存。
	if s.Plugins == nil || !s.Plugins.Claimed(file.Target) {
		return resolvedEntry{}, playError(422, "unresolvable", "this link needs a resolver plugin")
	}
	key := resolveKey(file, userAgent, proxied)
	now := s.now()
	s.resolved.mu.Lock()
	entry, ok := s.resolved.entries[key]
	for other, cached := range s.resolved.entries {
		if !cached.expires.After(now) {
			delete(s.resolved.entries, other)
		}
	}
	s.resolved.mu.Unlock()
	if ok && !fresh && entry.expires.After(now) {
		return entry, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	result, err := s.Plugins.Resolve(ctx, file.Target, userAgent, proxied)
	switch {
	case errors.Is(err, plugin.ErrUnclaimed):
		return resolvedEntry{}, playError(422, "unresolvable", "this link needs a resolver plugin")
	case err != nil:
		return resolvedEntry{}, playError(502, "resolver_failed", "the resolver plugin could not provide a playable address")
	}
	entry = resolvedEntry{result: *result, expires: now.Add(time.Duration(result.ExpiresInSec) * time.Second)}
	// 不需要附带请求头的普通文件地址：探测一次，播放决策才有依据。结果只留在内存里。
	if len(result.Headers) == 0 && resolvedKind(*result) == "http" && s.prober.Available() {
		probeCtx, stop := context.WithTimeout(ctx, 15*time.Second)
		info, probeErr := s.probes.run(probeCtx, "resolved:"+key, func(ctx context.Context) (media.Info, error) {
			release, err := s.ProbeBudget.AcquireProbe(ctx)
			if err != nil {
				return media.Info{}, err
			}
			defer release()
			return s.prober.ProbeRemote(ctx, result.URL)
		})
		stop()
		if probeErr == nil && info.VideoCodec != "" {
			entry.info = &info
		}
	}
	s.resolved.mu.Lock()
	if s.resolved.entries == nil {
		s.resolved.entries = map[string]resolvedEntry{}
	}
	if len(s.resolved.entries) < 2000 {
		s.resolved.entries[key] = entry
	}
	s.resolved.mu.Unlock()
	return entry, nil
}

// resolvedKind 把解析结果归到 .strm 目标的三种类型里：http / hls / live。
func resolvedKind(result plugin.Resolved) string {
	switch result.Type {
	case "hls", "live":
		return result.Type
	case "file":
		return "http"
	}
	parsed, err := url.Parse(result.URL)
	if err != nil {
		return "http"
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return "live"
	}
	if strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8") {
		return "hls"
	}
	return "http"
}

// useResolved 把解析结果并进这次播放：之后的流程与普通的远端片源相同。
func (s *Service) useResolved(src *source, file *library.PlayFile, entry resolvedEntry, userAgent string, proxied bool) {
	if src.origin == nil {
		src.origin = &origin{file: *file, userAgent: userAgent}
	}
	src.origin.proxied = proxied
	src.remote, src.target, src.headers = true, entry.result.URL, entry.result.Headers
	file.TargetKind = resolvedKind(entry.result)
	if info := entry.info; info != nil {
		file.Container, file.VideoCodec, file.BitDepth, file.HDR = info.Container, info.VideoCodec, info.BitDepth, info.HDR
		file.DurationMs, file.Width, file.Height, file.FPS, file.Bitrate = info.DurationMs, info.Width, info.Height, info.FPS, info.Bitrate
		file.AudioCodec, file.Channels, file.Streams, file.Probed = info.AudioCodec, info.AudioChannels, info.Streams, true
	}
	if file.Container == "" {
		file.Container = entry.result.Container
	}
	if file.DurationMs == 0 {
		file.DurationMs = entry.result.DurationMs
	}
}

// headerLines 把解析插件要求的请求头写成 FFmpeg 的 -headers 参数。
func headerLines(headers map[string]string) string {
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		b.WriteString(name + ": " + headers[name] + "\r\n")
	}
	return b.String()
}

func (src source) applyHeaders(req *http.Request) {
	for name, value := range src.headers {
		req.Header.Set(name, value)
	}
}

// expiredStatus 是"地址多半已经失效"的回答：值得重新解析一次。
func expiredStatus(code int) bool {
	return code == http.StatusUnauthorized || code == http.StatusForbidden || code == http.StatusNotFound || code == http.StatusGone
}

// reresolve 在上游拒绝了解析出的地址之后重新解析一次，并把新地址记进会话。
func (s *Service) reresolve(ctx context.Context, id string, src source) (source, bool) {
	if src.origin == nil {
		return src, false
	}
	entry, err := s.resolve(ctx, src.origin.file, src.origin.userAgent, src.origin.proxied, true)
	if err != nil || entry.result.URL == src.target && maps.Equal(entry.result.Headers, src.headers) {
		return src, false
	}
	src.target, src.headers = entry.result.URL, entry.result.Headers
	s.mu.Lock()
	if sess := s.sessions[id]; sess != nil && sess.src.revision == src.revision && sess.src.origin != nil {
		sess.src.target, sess.src.headers = src.target, src.headers
	}
	s.mu.Unlock()
	return src, true
}

// ---- 事件 ----

func (s *Service) emit(name string, sess *session, extra map[string]any) {
	if s.Plugins == nil {
		return
	}
	data := map[string]any{"itemId": sess.itemID, "type": sess.itemType, "title": sess.title, "userId": nil}
	if sess.owner.UserID != 0 {
		data["userId"] = sess.owner.UserID
	}
	for key, value := range extra {
		data[key] = value
	}
	s.Plugins.Emit(name, data)
}

func (s *Service) emitStopped(sess *session) {
	duration := sess.src.durationMs
	played := sess.ended || duration > 0 && sess.positionMs*10 >= duration*9
	s.emit("playback.stopped", sess, map[string]any{"positionMs": sess.positionMs, "durationMs": duration, "played": played})
}

// ---- 在线搜索字幕 ----

func subtitleUnavailable() error {
	return playError(404, "not_found", "online subtitle search is not available")
}

// canSearchSubtitles：已登录，且至少有一个字幕插件在运行。访客不能使用。
func (s *Service) canSearchSubtitles(owner Owner) bool {
	return owner.UserID != 0 && s.Plugins != nil && s.Plugins.Has(plugin.Subtitles)
}

// SearchSubtitles 为会话正在播放的文件在线搜索字幕。候选内容留在服务端，浏览器只拿到不透明的 key。
func (s *Service) SearchSubtitles(ctx context.Context, owner Owner, id string, languages []string) ([]plugin.SubtitleHit, error) {
	src, err := s.touch(owner, id)
	if err != nil {
		return nil, err
	}
	if !s.canSearchSubtitles(owner) {
		return nil, subtitleUnavailable()
	}
	clean := []string{}
	for _, language := range languages {
		if language = strings.TrimSpace(language); language != "" && len(language) <= 16 && len(clean) < 8 {
			clean = append(clean, language)
		}
	}
	if len(clean) == 0 && s.Settings != nil {
		clean = []string{"zh-Hans", "en"}
		if s.Settings.GetString("site.language") == "en" {
			clean = []string{"en", "zh-Hans"}
		}
	}
	query := plugin.SubtitleQuery{ExternalIDs: map[string]string{}, Languages: clean}
	var ids, path string
	var seriesID sql.NullInt64
	var season, episode sql.NullInt64
	var size int64
	err = s.Catalog.Database.Read.QueryRowContext(ctx, `SELECT i.type,i.title,coalesce(i.original_title,''),coalesce(i.year,0),coalesce(i.external_ids,''),i.series_id,i.season_number,i.episode_number,f.path,f.size,coalesce(f.duration_ms,0)
		FROM media_files f JOIN items i ON i.id=f.item_id WHERE f.id=?`, src.fileID).Scan(&query.Type, &query.Title, &query.OriginalTitle, &query.Year, &ids, &seriesID, &season, &episode, &path, &size, &query.File.DurationMs)
	if err != nil {
		return nil, subtitleUnavailable()
	}
	_ = json.Unmarshal([]byte(ids), &query.ExternalIDs)
	if query.ExternalIDs == nil {
		query.ExternalIDs = map[string]string{}
	}
	query.File.Name = filepath.Base(path)
	if !strings.EqualFold(filepath.Ext(path), ".strm") {
		query.File.SizeBytes = size
	}
	if query.Type == "episode" {
		if season.Valid {
			n := int(season.Int64)
			query.SeasonNumber = &n
		}
		if episode.Valid {
			n := int(episode.Int64)
			query.EpisodeNumber = &n
		}
		if seriesID.Valid {
			_ = s.Catalog.Database.Read.QueryRowContext(ctx, "SELECT title FROM items WHERE id=?", seriesID.Int64).Scan(&query.SeriesTitle)
		}
	} else {
		// 普通视频没有可比对的资料，按电影的样子询问。
		query.Type = "movie"
	}
	return s.Plugins.SearchSubtitles(ctx, id, query), nil
}

// DownloadSubtitle 下载选中的候选，保存到数据目录，登记为这个文件的外挂字幕，并加进当前会话的字幕列表。
// 网站不往媒体文件夹里写任何东西。
func (s *Service) DownloadSubtitle(ctx context.Context, owner Owner, id, key string) (SubtitleInfo, error) {
	src, err := s.touch(owner, id)
	if err != nil {
		return SubtitleInfo{}, err
	}
	if !s.canSearchSubtitles(owner) {
		return SubtitleInfo{}, subtitleUnavailable()
	}
	downloaded, err := s.Plugins.DownloadSubtitle(ctx, id, key)
	if errors.Is(err, plugin.ErrCandidateGone) {
		return SubtitleInfo{}, playError(404, "not_found", "this subtitle is no longer available, search again")
	}
	if err != nil {
		return SubtitleInfo{}, playError(502, "subtitle_failed", "the subtitle could not be downloaded")
	}
	dir := filepath.Join(s.Catalog.Database.DataDir, "metadata", "subtitles", strconv.FormatInt(src.fileID, 10))
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return SubtitleInfo{}, err
	}
	path := filepath.Join(dir, cacheHash(downloaded.PluginID+"\x00"+downloaded.Language+"\x00"+downloaded.Title+"\x00"+string(downloaded.Content))+"."+downloaded.Format)
	temp := path + ".tmp"
	if err = os.WriteFile(temp, downloaded.Content, 0o600); err != nil {
		return SubtitleInfo{}, err
	}
	if err = os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return SubtitleInfo{}, err
	}
	var language any
	if downloaded.Language != "" {
		language = downloaded.Language
	}
	var subID int64
	err = s.Catalog.Database.Write.QueryRowContext(ctx, `INSERT INTO subtitles(media_file_id,path,format,language,title,source) VALUES(?,?,?,?,?,?)
		ON CONFLICT(media_file_id,path) DO UPDATE SET format=excluded.format,language=excluded.language,title=excluded.title,source=excluded.source RETURNING id`,
		src.fileID, path, downloaded.Format, language, downloaded.Title, "plugin:"+downloaded.PluginID).Scan(&subID)
	if err != nil {
		return SubtitleInfo{}, err
	}
	sub := library.PlaySubtitle{ID: subID, Path: path, Format: downloaded.Format, Language: downloaded.Language, Title: downloaded.Title}
	ref := "x:" + strconv.FormatInt(subID, 10)
	s.mu.Lock()
	if sess := s.sessions[id]; sess != nil && sess.src.fileID == src.fileID {
		// 会话里的字幕表可能正被流请求读着：换一张新表，不改旧的。
		next := make(map[string]library.PlaySubtitle, len(sess.src.subtitles)+1)
		for existing, value := range sess.src.subtitles {
			next[existing] = value
		}
		next[ref] = sub
		sess.src.subtitles = next
	}
	s.mu.Unlock()
	return SubtitleInfo{
		SubtitleTrack: library.SubtitleTrack{Ref: ref, Language: sub.Language, Title: sub.Title, Format: sub.Format, Text: true, External: true},
		URL:           "/api/stream/" + id + "/subtitles/" + ref + ".vtt?v=" + subtitleVersion(sub),
	}, nil
}

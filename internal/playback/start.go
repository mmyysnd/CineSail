package playback

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/media"
	"github.com/mmyysnd/CineSail/internal/transcode"
)

// Prefs 是播放器记在本机的语言偏好。
type Prefs struct {
	AudioLang    string `json:"audioLang"`
	SubtitleLang string `json:"subtitleLang"`
	Quality      string `json:"quality"`
}

// StartRequest 是 POST /api/playback/start 的请求体。
type StartRequest struct {
	ItemID     int64        `json:"itemId"`
	VersionID  int64        `json:"versionId"`
	StartMs    *int64       `json:"startMs"`
	AudioIndex *int         `json:"audioIndex"`
	Subtitle   string       `json:"subtitle"`
	Quality    string       `json:"quality"`
	FailedMode string       `json:"failedMode"`
	Prefs      Prefs        `json:"prefs"`
	Caps       Capabilities `json:"caps"`
}

// SwitchRequest 是 POST /api/playback/:sid/switch 的请求体：没给的项目保持不变。
type SwitchRequest struct {
	VersionID  int64        `json:"versionId"`
	Prefs      Prefs        `json:"prefs"` // 换版本时按本机语言偏好重新选轨
	AudioIndex *int         `json:"audioIndex"`
	Subtitle   string       `json:"subtitle"`
	Quality    string       `json:"quality"`
	PositionMs int64        `json:"positionMs"`
	Caps       Capabilities `json:"caps"`
	FailedMode string       `json:"failedMode"`
}

// Caller 是一次播放请求的来历。
type Caller struct {
	Owner     Owner
	Viewer    library.Viewer
	Policy    auth.Policy
	UserAgent string
	// Secure 表示站点是通过 HTTPS 访问的：这时浏览器不肯直连 HTTP 的远端地址。
	Secure bool
}

// Stream 是交给播放器的流。
type Stream struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// PictureInfo 是画面规格。
type PictureInfo struct {
	Codec  string `json:"codec"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	HDR    string `json:"hdr"`
}

// NextInfo 是下一集。
type NextInfo struct {
	ItemID int64  `json:"itemId"`
	Title  string `json:"title"`
}

// ItemInfo 是播放器顶部栏与加载层要显示的条目信息。
type ItemInfo struct {
	ID       int64       `json:"id"`
	Type     string      `json:"type"`
	Title    string      `json:"title"`
	Subtitle string      `json:"subtitle,omitempty"`
	Year     int         `json:"year,omitempty"`
	Art      library.Art `json:"art"`
	SeriesID int64       `json:"seriesId,omitempty"`
	Season   int         `json:"season,omitempty"`
	Next     *NextInfo   `json:"next,omitempty"`
	// 以下三项给浏览器端插件用（plugin-spec 9.3）：集号、分集自己的标题、各资料站的编号。
	Episode      int               `json:"episode,omitempty"`
	EpisodeTitle string            `json:"episodeTitle,omitempty"`
	ExternalIDs  map[string]string `json:"externalIds"`
}

// AudioInfo 是音轨列表与选中的那一条。
type AudioInfo struct {
	Index  int                  `json:"index"`
	Tracks []library.AudioTrack `json:"tracks"`
}

// SubtitleInfo 是一条字幕；能直接交给播放器的带着地址。
type SubtitleInfo struct {
	library.SubtitleTrack
	URL string `json:"url,omitempty"`
}

// SubtitlesInfo 是字幕列表与选中的那一条。
type SubtitlesInfo struct {
	Selected string         `json:"selected"`
	Burned   bool           `json:"burned"`
	Dropped  bool           `json:"dropped,omitempty"`
	Tracks   []SubtitleInfo `json:"tracks"`
}

// VersionInfo 是条目的一个版本。
type VersionInfo struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
}

// QualityInfo 是一个画质档位。
type QualityInfo struct {
	ID        string `json:"id"`
	Available bool   `json:"available"`
}

// Info 是建立或切换播放会话后的响应。
type Info struct {
	SessionID      string        `json:"sessionId"`
	Mode           string        `json:"mode"`
	Remote         bool          `json:"remote"`
	Proxied        bool          `json:"proxied"`
	Live           bool          `json:"live"`
	Stream         Stream        `json:"stream"`
	DurationMs     int64         `json:"durationMs,omitempty"`
	StartMs        int64         `json:"startMs"`
	VersionID      int64         `json:"versionId"`
	Quality        string        `json:"quality"`
	Item           ItemInfo      `json:"item"`
	Video          *PictureInfo  `json:"video,omitempty"`
	Source         *PictureInfo  `json:"source,omitempty"`
	Audio          AudioInfo     `json:"audio"`
	Subtitles      SubtitlesInfo `json:"subtitles"`
	SubtitleSearch bool          `json:"subtitleSearch"`
	Versions       []VersionInfo `json:"versions"`
	Qualities      []QualityInfo `json:"qualities"`
	HeartbeatSec   int           `json:"heartbeatSec"`
}

func playError(status int, code, message string) error {
	return &httpx.APIError{Status: status, Code: code, Message: message}
}

func badRequest(message string) error { return playError(400, "bad_request", message) }

func engineUnavailable(need Mode) error {
	return &httpx.APIError{Status: 503, Code: "ffmpeg_missing", Message: "this playback needs server-side processing that is not available", Detail: map[string]any{"need": need.String()}}
}

var (
	qualities             = []string{"", "auto", "original", "1080p", "720p", "480p"}
	directRemoteContainer = []string{"mp4", "webm"}
	graphicSubtitleCodecs = []string{"hdmv_pgs_subtitle", "dvd_subtitle", "dvb_subtitle", "pgssub", "dvdsub", "dvbsub"}
)

// plan 是一次决策的全部结果，据此建立或更新会话。
type plan struct {
	info Info
	src  source
	mode Mode
	live bool
	sub  string
}

// Start 建立一个播放会话。条目不可见与不存在一样是 404。
func (s *Service) Start(ctx context.Context, caller Caller, req StartRequest) (info Info, resultErr error) {
	if req.ItemID <= 0 || req.VersionID < 0 || !slices.Contains(qualities, req.Quality) || len(req.Subtitle) > 64 {
		return Info{}, badRequest("invalid playback request")
	}
	if req.StartMs != nil && (*req.StartMs < 0 || *req.StartMs > maxPositionMs) {
		return Info{}, badRequest("invalid start position")
	}
	choice := Choice{Quality: req.Quality}
	if choice.Quality == "" && caller.Policy.VideoTranscode && slices.Contains(qualities, req.Prefs.Quality) {
		choice.Quality = req.Prefs.Quality
	}
	if req.FailedMode != "" {
		mode, ok := parseMode(req.FailedMode)
		if !ok || mode == Video {
			return Info{}, badRequest("invalid failedMode")
		}
		choice.FailedMode, choice.HasFailed = mode, true
	}
	item, err := s.Catalog.PlayItem(ctx, caller.Viewer, req.ItemID)
	if err != nil {
		return Info{}, err
	}
	defer func() { s.recordFailure(ctx, item.Card.Title, resultErr) }()
	position := item.PositionMs
	if req.StartMs != nil {
		position = *req.StartMs
	}
	p, err := s.decide(ctx, caller, item, selection{versionID: req.VersionID, audioIndex: req.AudioIndex, subtitle: req.Subtitle, prefs: req.Prefs, caps: req.Caps.Normalize(), choice: choice, position: position})
	if err != nil {
		return Info{}, err
	}
	// 起始位置：请求里给了就用它，否则是上次看到的地方；离结尾不足 60 秒的从头开始。
	start := position
	if p.live || req.StartMs == nil && p.src.durationMs > 0 && p.src.durationMs-start < minimumMs {
		start = 0
	} else if p.src.durationMs > 0 {
		start = min(start, p.src.durationMs)
	}
	p.info.StartMs = start

	id, err := newSessionID()
	if err != nil {
		return Info{}, err
	}
	p.src.revision = 1
	if p.mode != Direct {
		p.src.job, err = s.engine.Configure(ctx, id, p.src.spec, start)
		if err != nil {
			return Info{}, err
		}
	}
	s.mu.Lock()
	if err = s.checkLimits(caller, "", p.src.proxied); err != nil {
		s.mu.Unlock()
		if p.src.job != nil {
			s.engine.Stop(id)
		}
		return Info{}, err
	}
	now := s.now()
	lifetime, cancelSource := context.WithCancel(context.Background())
	p.src.lifetime = lifetime
	sess := &session{id: id, owner: caller.Owner, itemID: item.Card.ID, itemType: item.Card.Type, title: item.Card.Title, live: p.live, mode: p.mode, src: p.src, createdAt: now, lastActive: now, positionMs: start, subtitleRef: p.sub, lastWrite: now}
	sess.cancelSource = cancelSource
	sess.device, sess.client = describeClient(caller.UserAgent)
	sess.view = describe(p.info)
	if choice.HasFailed {
		sess.retries = 1
	}
	s.sessions[id] = sess
	first := len(s.sessions) == 1
	var choiceWrite []pendingWrite
	if req.AudioIndex != nil || req.VersionID != 0 || req.Subtitle != "" {
		if w, ok := choiceWriteOf(sess); ok {
			choiceWrite = append(choiceWrite, w)
		}
	}
	s.mu.Unlock()
	if first {
		s.wakeWatch()
	}
	s.flush(ctx, choiceWrite)
	s.emit("playback.started", sess, map[string]any{"mode": p.mode.String(), "remote": p.src.remote})
	slog.Info("playback started", "item", item.Card.ID, "mode", p.mode.String(), "remote", p.src.remote, "proxied", p.src.proxied, "user", caller.Owner.UserID)
	return s.address(p.info, id, p.src), nil
}

// Switch 在同一个会话里更换版本、音轨、字幕或画质：重新决策并返回新的流地址。决策不通过时会话保持原样。
func (s *Service) Switch(ctx context.Context, caller Caller, id string, req SwitchRequest) (info Info, resultErr error) {
	if req.VersionID < 0 || !slices.Contains(qualities, req.Quality) || len(req.Subtitle) > 64 || req.PositionMs < 0 || req.PositionMs > maxPositionMs {
		return Info{}, badRequest("invalid playback request")
	}
	s.mu.Lock()
	sess, err := s.find(caller.Owner, id)
	if err != nil {
		s.mu.Unlock()
		return Info{}, err
	}
	s.mu.Unlock()
	sess.switchMu.Lock()
	defer sess.switchMu.Unlock()
	s.mu.Lock()
	sess, err = s.find(caller.Owner, id)
	if err != nil {
		s.mu.Unlock()
		return Info{}, err
	}
	itemID, current, currentSub := sess.itemID, sess.src, sess.subtitleRef
	choice := Choice{Quality: req.Quality}
	if choice.Quality == "" {
		choice.Quality = current.quality
	}
	if req.FailedMode != "" {
		previous, ok := parseMode(req.FailedMode)
		if !ok || previous != sess.mode || previous == Video || sess.retries >= 2 {
			s.mu.Unlock()
			return Info{}, badRequest("invalid playback retry")
		}
		choice.FailedMode, choice.HasFailed = previous, true
	}
	s.mu.Unlock()

	item, err := s.Catalog.PlayItem(ctx, caller.Viewer, itemID)
	if err != nil {
		s.endWhere(func(candidate *session) bool { return candidate.id == id })
		return Info{}, sessionNotFound()
	}
	defer func() { s.recordFailure(ctx, item.Card.Title, resultErr) }()
	sel := selection{versionID: req.VersionID, audioIndex: req.AudioIndex, subtitle: req.Subtitle, caps: req.Caps.Normalize(), choice: choice, position: req.PositionMs}
	if sel.versionID == 0 || sel.versionID == current.fileID {
		sel.versionID = current.fileID
		// 版本没换时，没提到的音轨沿用现在的。
		if sel.audioIndex == nil && current.audioIndex >= 0 {
			index := current.audioIndex
			sel.audioIndex = &index
		}
		if sel.subtitle == "" {
			sel.subtitle = currentSub
		}
	} else {
		sel.prefs = req.Prefs
	}
	p, err := s.decide(ctx, caller, item, sel)
	if err != nil {
		return Info{}, err
	}
	p.info.StartMs = req.PositionMs
	if p.live {
		p.info.StartMs = 0
	} else if p.src.durationMs > 0 {
		p.info.StartMs = min(p.info.StartMs, p.src.durationMs)
	}
	p.src.revision = current.revision
	if p.mode != Direct {
		if current.job != nil && current.spec == p.src.spec && !choice.HasFailed {
			p.src.job = current.job
		} else if p.src.job, err = s.engine.Configure(ctx, id, p.src.spec, p.info.StartMs); err != nil {
			return Info{}, err
		}
	}

	s.mu.Lock()
	sess, err = s.find(caller.Owner, id)
	if err != nil {
		s.mu.Unlock()
		if p.src.job != nil {
			s.engine.Stop(id)
		}
		return Info{}, err
	}
	if p.src.proxied && s.proxying(id) >= s.proxyLimit() {
		s.mu.Unlock()
		return Info{}, playError(503, "busy", "proxy concurrency limit reached")
	}
	if current.fileID != p.src.fileID || current.path != p.src.path || current.cacheKey != p.src.cacheKey || current.target != p.src.target || current.proxied != p.src.proxied || current.hls != p.src.hls || current.job != p.src.job {
		if sess.cancelSource != nil {
			sess.cancelSource()
		}
		p.src.lifetime, sess.cancelSource = context.WithCancel(context.Background())
		p.src.revision++
	} else {
		p.src.lifetime = current.lifetime
	}
	choiceChanged := current.fileID != p.src.fileID || current.audioIndex != p.src.audioIndex || currentSub != p.sub
	sess.src, sess.mode, sess.live, sess.subtitleRef = p.src, p.mode, p.live, p.sub
	sess.view = describe(p.info)
	sess.positionMs, sess.dirty, sess.failure = p.info.StartMs, true, ""
	if choice.HasFailed {
		sess.retries++
	}
	var choiceWrite []pendingWrite
	if choiceChanged {
		if w, ok := choiceWriteOf(sess); ok {
			choiceWrite = append(choiceWrite, w)
		}
	}
	s.mu.Unlock()
	if current.job != nil && p.src.job == nil {
		s.engine.Stop(id)
	}
	s.flush(ctx, choiceWrite)
	return s.address(p.info, id, p.src), nil
}

func (s *Service) checkLimits(caller Caller, except string, proxied bool) error {
	if s.closed {
		return playError(503, "busy", "server is shutting down")
	}
	if limit := caller.Policy.MaxStreams; limit > 0 && s.active(caller.Owner, except) >= limit {
		return playError(429, "stream_limit", "too many concurrent playback sessions")
	}
	if proxied && s.proxying(except) >= s.proxyLimit() {
		return playError(503, "busy", "proxy concurrency limit reached")
	}
	return nil
}

func (s *Service) proxyLimit() int {
	if s.Settings == nil {
		return 8
	}
	return max(s.Settings.GetInt("network.proxy_concurrency"), 1)
}

// address 把会话 id 填进响应里的各个站内地址。
func (s *Service) address(info Info, id string, src source) Info {
	base := "/api/stream/" + id
	info.SessionID = id
	switch {
	case src.job != nil:
		info.Stream.URL = base + "/hls/" + src.job.ID() + "/index.m3u8"
	case !src.remote:
		info.Stream.URL = base + "/file"
	case src.proxied && src.hls:
		info.Stream.URL = base + "/proxy/hls/index.m3u8"
		if src.revision > 1 {
			info.Stream.URL += "?v=" + strconv.FormatUint(src.revision, 10)
		}
	case src.proxied:
		info.Stream.URL = base + "/proxy"
	default:
		info.Stream.URL = src.target
	}
	for i := range info.Subtitles.Tracks {
		track := &info.Subtitles.Tracks[i]
		if _, ok := src.subtitles[track.Ref]; ok {
			track.URL = base + "/subtitles/" + track.Ref + ".vtt?v=" + subtitleVersion(src.subtitles[track.Ref])
		} else if _, ok := src.embedded[track.Ref]; ok {
			track.URL = base + "/subtitles/" + track.Ref + ".vtt?v=" + cacheHash(src.cacheKey)
		}
	}
	return info
}

// selection 是一次决策的输入。
type selection struct {
	versionID  int64
	audioIndex *int
	subtitle   string
	prefs      Prefs
	caps       Capabilities
	choice     Choice
	position   int64
}

// pickFile 选出要播放的版本：指定的 → 上次用的 → 默认版本 → 第一个。
func pickFile(item library.PlayItem, versionID int64) (library.PlayFile, error) {
	if len(item.Files) == 0 {
		return library.PlayFile{}, playError(404, "source_missing", "this item has no playable file")
	}
	if versionID != 0 {
		for _, f := range item.Files {
			if f.ID == versionID {
				return f, nil
			}
		}
		return library.PlayFile{}, badRequest("unknown version")
	}
	for _, f := range item.Files {
		if f.ID == item.LastFileID {
			return f, nil
		}
	}
	for _, f := range item.Files {
		if f.IsDefault {
			return f, nil
		}
	}
	return item.Files[0], nil
}

func (s *Service) LocalSourceReady(ctx context.Context, viewer library.Viewer, itemID, versionID int64) (bool, error) {
	item, err := s.Catalog.PlayItem(ctx, viewer, itemID)
	if err != nil {
		return false, err
	}
	file, err := pickFile(item, versionID)
	if err != nil {
		return false, playError(404, "not_found", "local media not found")
	}
	path := file.Path
	if file.IsStrm {
		if file.TargetKind != "local" {
			return false, playError(404, "not_found", "local media not found")
		}
		path = file.Target
	}
	_, err = readableFile(path)
	return err == nil, nil
}

func readableFile(path string) (os.FileInfo, error) {
	stat, err := os.Stat(path)
	if err == nil && stat.Mode().IsRegular() {
		file, err := os.Open(path)
		if err == nil {
			_ = file.Close()
			return stat, nil
		}
	}
	return nil, playError(404, "source_missing", "media file is missing or unreadable")
}

func audioStreams(f library.PlayFile) []media.Stream {
	list := []media.Stream{}
	for _, stream := range f.Streams {
		if stream.Type == "audio" {
			list = append(list, stream)
		}
	}
	return list
}

// defaultAudio 是浏览器在原文件里会播的那一条音轨：标记为默认的，否则第一条。
func defaultAudio(tracks []media.Stream) int {
	for _, t := range tracks {
		if t.Default {
			return t.Index
		}
	}
	if len(tracks) > 0 {
		return tracks[0].Index
	}
	return -1
}

// preferredTrack 与详情页 utils/language.ts 同序。不可选的轨道由 language 返回空串。
func preferredTrack[T any](tracks []T, preference string, language func(T) string) *T {
	want, wantVariant := media.ParseLanguageTag(preference)
	if want == "" {
		return nil
	}
	var generic, fallback *T
	for i, track := range tracks {
		primary, variant := media.ParseLanguageTag(language(track))
		if primary != want {
			continue
		}
		if wantVariant == "" || variant == wantVariant {
			return &tracks[i]
		}
		if variant == "" {
			generic = cmp.Or(generic, &tracks[i])
		}
		fallback = cmp.Or(fallback, &tracks[i])
	}
	return cmp.Or(generic, fallback)
}

// decide 完成从"条目 + 选择"到"怎么播"的全部判断，不改动任何会话。
func (s *Service) decide(ctx context.Context, caller Caller, item library.PlayItem, sel selection) (plan, error) {
	file, err := pickFile(item, sel.versionID)
	if err != nil {
		return plan{}, err
	}
	src := source{fileID: file.ID, fingerprint: file.Fingerprint, audioIndex: -1, subtitles: map[string]library.PlaySubtitle{}, embedded: map[string]media.Stream{}, quality: sel.choice.Quality}
	if src.quality == "" {
		src.quality = "auto"
	}
	switch {
	case !file.IsStrm:
		src.path = file.Path
	case file.TargetKind == "local":
		src.path = file.Target
	case file.TargetKind == "http", file.TargetKind == "hls", file.TargetKind == "live":
		src.remote, src.target = true, file.Target
		if !file.Probed && s.prober.Available() {
			if err := s.probeRemote(ctx, &file); err != nil && ctx.Err() != nil {
				return plan{}, ctx.Err()
			}
		}
	default:
		// 不是可以直接播放的地址：由认领它的"播放解析"插件换成真实地址（见 resolve.go）。
		entry, err := s.resolve(ctx, file, caller.UserAgent, caller.Policy.Proxy, sel.choice.HasFailed)
		if err != nil {
			return plan{}, err
		}
		s.useResolved(&src, &file, entry, caller.UserAgent, caller.Policy.Proxy)
	}
	facts := Source{Kind: "file", Remote: src.remote, Container: file.Container, VideoCodec: file.VideoCodec, BitDepth: file.BitDepth, HDR: file.HDR, Width: file.Width, Height: file.Height, Bitrate: file.Bitrate, AudioCodec: file.AudioCodec, AudioIsDefault: true}
	src.durationMs = file.DurationMs
	live := src.remote && (file.TargetKind == "live" || file.Probed && file.DurationMs == 0)
	src.hls = src.remote && (file.TargetKind == "hls" || file.Container == "hls")
	if src.hls {
		facts.Kind = "hls"
	} else if live {
		facts.Kind = "live"
	}
	if src.remote && facts.Kind == "file" && sel.position > 0 {
		supported, probeErr := s.remoteRange(ctx, src)
		facts.NoRange = probeErr == nil && !supported
	}
	if !src.remote {
		stat, err := readableFile(src.path)
		if err != nil {
			return plan{}, err
		}
		src.cacheKey = strconv.FormatInt(file.ID, 10) + ":" + file.Fingerprint + ":" + strconv.FormatInt(stat.Size(), 10) + ":" + strconv.FormatInt(stat.ModTime().UnixNano(), 10)
		if facts.Container == "" {
			facts.Container = containerFromName(src.path)
		}
	} else if facts.Container == "" && facts.Kind == "file" {
		if parsed, err := url.Parse(src.target); err == nil {
			facts.Container = containerFromName(parsed.Path)
		}
		// 认不出的扩展名不代表播不了：远端片源先按能直接播放来试。
		if !slices.Contains(directRemoteContainer, facts.Container) {
			facts.Container = ""
		}
	}
	if facts.Container == "webm" && (strings.EqualFold(filepath.Ext(src.path), ".mkv") || src.remote && remoteExtension(src.target) == ".mkv") {
		facts.Container = "mkv"
	}
	src.contentType = contentType(facts.Container)

	// 音轨：请求里指定的必须照办；自动选的（上次的选择、语言偏好）如果让播放过不了决策，就退回默认音轨。
	tracks := audioStreams(file)
	fallback := defaultAudio(tracks)
	chosen, explicit := fallback, false
	find := func(index int) bool {
		for _, t := range tracks {
			if t.Index == index {
				return true
			}
		}
		return false
	}
	switch {
	case sel.audioIndex != nil:
		if !find(*sel.audioIndex) {
			return plan{}, badRequest("unknown audio track")
		}
		chosen, explicit = *sel.audioIndex, true
	case item.LastFileID == file.ID && item.LastAudio >= 0 && find(item.LastAudio):
		chosen = item.LastAudio
	case sel.prefs.AudioLang != "":
		if track := preferredTrack(tracks, sel.prefs.AudioLang, func(t media.Stream) string { return t.Language }); track != nil {
			chosen = track.Index
		}
	}

	// 字幕：指定的 → 这个条目上次的选择 → 语言偏好（含"关闭"）→ 标记为默认的外挂字幕 → 关闭。
	info := Info{Remote: src.remote, Live: live, DurationMs: file.DurationMs, VersionID: file.ID, Quality: src.quality, HeartbeatSec: heartbeatSeconds, Versions: []VersionInfo{}, Qualities: []QualityInfo{{ID: "original", Available: true}}}
	if caller.Policy.VideoTranscode {
		info.Qualities = []QualityInfo{{ID: "auto", Available: true}, {ID: "original", Available: true}}
		for _, quality := range []string{"1080p", "720p", "480p"} {
			info.Qualities = append(info.Qualities, QualityInfo{ID: quality, Available: file.Height == 0 || qualityHeights[quality] <= file.Height})
		}
	}
	info.Subtitles.Tracks = []SubtitleInfo{}
	graphic := map[string]bool{}
	for _, stream := range file.Streams {
		if stream.Type == "subtitle" && !(src.remote && stream.Text) && (stream.Text || slices.Contains(graphicSubtitleCodecs, stream.Codec)) {
			ref := "e:" + strconv.Itoa(stream.Index)
			graphic[ref] = !stream.Text
			if stream.Text && s.prober != nil && s.prober.FFmpeg != "" {
				src.embedded[ref] = stream
			}
			info.Subtitles.Tracks = append(info.Subtitles.Tracks, SubtitleInfo{SubtitleTrack: library.SubtitleTrack{Ref: ref, Language: stream.Language, Title: stream.Title, Format: stream.Codec, Text: stream.Text, IsDefault: stream.Default, Forced: stream.Forced}})
		}
	}
	defaultExternal := "off"
	for _, sub := range file.Subtitles {
		ref := "x:" + strconv.FormatInt(sub.ID, 10)
		if sub.IsDefault && defaultExternal == "off" {
			defaultExternal = ref
		}
		src.subtitles[ref] = sub
		info.Subtitles.Tracks = append(info.Subtitles.Tracks, SubtitleInfo{SubtitleTrack: library.SubtitleTrack{Ref: ref, Language: sub.Language, Title: sub.Title, Format: sub.Format, Text: true, IsDefault: sub.IsDefault, Forced: sub.Forced, External: true}})
	}
	usable := func(ref string) bool {
		_, external := src.subtitles[ref]
		_, embedded := src.embedded[ref]
		return external || embedded || graphic[ref]
	}
	subtitle, subtitleExplicit := "off", false
	switch {
	case sel.subtitle == "off":
		subtitleExplicit = true
	case sel.subtitle != "":
		if _, listed := graphic[sel.subtitle]; !listed && !usable(sel.subtitle) {
			return plan{}, badRequest("unknown subtitle")
		}
		subtitle, subtitleExplicit = sel.subtitle, true
	case item.LastSubRef == "off":
	case item.LastSubRef != "" && item.LastFileID == file.ID && usable(item.LastSubRef):
		subtitle = item.LastSubRef
	case sel.prefs.SubtitleLang == "off":
	default:
		preferred := preferredTrack(info.Subtitles.Tracks, sel.prefs.SubtitleLang, func(sub SubtitleInfo) string {
			if usable(sub.Ref) {
				return sub.Language
			}
			return ""
		})
		subtitle = defaultExternal
		if preferred != nil {
			subtitle = preferred.Ref
		}
	}
	if subtitleExplicit && subtitle != "off" && !usable(subtitle) {
		return plan{}, engineUnavailable(Remux)
	}

	decideWith := func(audio int) (Decision, error) {
		f := facts
		for _, t := range tracks {
			if t.Index == audio {
				f.AudioCodec = t.Codec
			}
		}
		f.AudioIsDefault = audio == fallback
		choice := sel.choice
		choice.GraphicSubtitle = graphic[subtitle]
		return Decide(f, sel.caps, caller.Policy, choice)
	}
	decision, err := decideWith(chosen)
	if !explicit && chosen != fallback && (err != nil || decision.Mode != Direct) {
		baseline, fallbackErr := decideWith(fallback)
		if fallbackErr == nil && (err != nil || decision.Mode > baseline.Mode) {
			chosen, decision, err = fallback, baseline, nil
		}
	}
	if err != nil {
		return plan{}, err
	}
	if decision.SubtitleDropped {
		subtitle = "off"
	}
	info.Subtitles.Dropped, info.Subtitles.Burned = decision.SubtitleDropped, graphic[subtitle]
	src.audioIndex = chosen

	if decision.Mode != Direct {
		// 远端片源直接播放失败后再来：先分清是地址本身不通，还是确实需要服务器处理。
		if src.remote && file.TargetKind != "live" && sel.choice.HasFailed {
			if _, err := s.remoteRange(ctx, src); err != nil {
				return plan{}, err
			}
		}
		// 解析时说的是"浏览器直连"，实际要经由服务器：按服务器访问的条件重新解析一次。
		if src.origin != nil && !src.origin.proxied {
			entry, err := s.resolve(ctx, src.origin.file, caller.UserAgent, true, false)
			if err != nil {
				return plan{}, err
			}
			src.origin.proxied = true
			src.target, src.headers = entry.result.URL, entry.result.Headers
		}
		if s.engine == nil || s.prober == nil || s.prober.FFmpeg == "" {
			return plan{}, engineUnavailable(decision.Mode)
		}
		input := src.path
		if src.remote {
			input = src.target
		}
		spec := transcode.Spec{Input: input, Mode: decision.Mode.String(), Quality: src.quality, Remote: src.remote, Headers: headerLines(src.headers), Live: live, Fingerprint: src.cacheKey, VideoCodec: file.VideoCodec, HDR: file.HDR, BitDepth: file.BitDepth, Width: file.Width, Height: file.Height, MaxWidth: sel.caps.MaxWidth, MaxHeight: sel.caps.MaxHeight, AudioIndex: chosen, Channels: file.Channels, FPS: file.FPS, Bitrate: file.Bitrate, DurationMs: file.DurationMs, MaxBitrateKbps: caller.Policy.MaxBitrateKbps, SubtitleIndex: -1}
		ordinal := 0
		for _, track := range file.Streams {
			if track.Type != "video" {
				continue
			}
			if !spec.HasVideoIndex || track.Default {
				spec.VideoIndex, spec.VideoOrdinal, spec.HasVideoIndex = track.Index, ordinal, true
			}
			if track.Default {
				break
			}
			ordinal++
		}
		for _, track := range tracks {
			if track.Index == chosen {
				spec.Channels = track.Channels
			}
		}
		if info.Subtitles.Burned {
			spec.SubtitleIndex, _ = strconv.Atoi(strings.TrimPrefix(subtitle, "e:"))
		}
		src.spec = spec
	} else if src.remote {
		parsed, err := url.Parse(src.target)
		if err != nil || parsed.Host == "" {
			return plan{}, playError(502, "source_unreachable", "remote address is not usable")
		}
		src.proxied = caller.Policy.Proxy
		// 必须附带请求头的地址只能由服务器去访问，浏览器无法直连。
		if !src.proxied && len(src.headers) > 0 {
			return plan{}, playError(403, "proxy_required", "this source can only be played through the server relay")
		}
		// 站点走 HTTPS 而远端是 HTTP：浏览器会拦下直连，只能经服务器中继。
		if !src.proxied && caller.Secure && strings.EqualFold(parsed.Scheme, "http") {
			return plan{}, playError(403, "proxy_required", "this source can only be played through the server relay")
		}
	}

	info.Mode, info.Proxied = decision.Mode.String(), src.proxied
	info.Stream.Type = "file"
	if facts.Kind == "hls" || decision.Mode != Direct {
		info.Stream.Type = "hls"
	}
	if file.VideoCodec != "" {
		picture := PictureInfo{Codec: file.VideoCodec, Width: file.Width, Height: file.Height, HDR: file.HDR}
		delivered := picture
		if decision.Mode == Video {
			delivered.Codec, delivered.HDR = "h264", ""
			delivered.Width, delivered.Height = transcode.OutputSize(src.spec)
		}
		info.Source, info.Video = &picture, &delivered
	}
	info.Audio = AudioInfo{Index: chosen, Tracks: []library.AudioTrack{}}
	for _, t := range tracks {
		info.Audio.Tracks = append(info.Audio.Tracks, library.AudioTrack{Index: t.Index, Codec: t.Codec, Channels: t.Channels, Language: t.Language, Title: t.Title, IsDefault: t.Default, Atmos: t.Atmos})
	}
	info.Subtitles.Selected = subtitle
	for _, f := range item.Files {
		info.Versions = append(info.Versions, VersionInfo{ID: f.ID, Label: f.Label})
	}
	info.Item = describeItem(item)
	info.SubtitleSearch = s.canSearchSubtitles(caller.Owner)
	return plan{info: info, src: src, mode: decision.Mode, live: live, sub: subtitle}, nil
}

// describeItem 生成播放器里显示的标题与副标题。分集的标题是剧集名，副标题是"S1 E3　分集标题"，写法与原型一致。
func describeItem(item library.PlayItem) ItemInfo {
	card := item.Card
	info := ItemInfo{ID: card.ID, Type: card.Type, Title: card.Title, Year: card.Year, Art: card.Art, ExternalIDs: item.ExternalIDs}
	if info.ExternalIDs == nil {
		info.ExternalIDs = map[string]string{}
	}
	if card.Type == "episode" && card.Series != nil {
		info.Episode, info.EpisodeTitle = card.Series.Episode, card.Title
		info.Title, info.SeriesID, info.Season = card.Series.Title, card.Series.ID, card.Series.Season
		info.Subtitle = library.EpisodeLabel(card.Series.Season, card.Series.Episode)
		if card.Title != "" {
			info.Subtitle += "　" + card.Title
		}
	}
	if next := item.NextEpisode; next != nil {
		title := library.EpisodeLabel(next.Season, next.Episode)
		if next.Title != "" {
			title += "　" + next.Title
		}
		info.Next = &NextInfo{ItemID: next.ItemID, Title: title}
	}
	return info
}

// containerFromName 在没有探测结果时按扩展名猜容器。
func containerFromName(name string) string {
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(name), ".")) {
	case "mp4", "m4v", "mov":
		return "mp4"
	case "webm":
		return "webm"
	case "mkv":
		return "mkv"
	case "avi":
		return "avi"
	case "ts", "m2ts":
		return "ts"
	case "":
		return ""
	}
	return "other"
}

func contentType(container string) string {
	switch container {
	case "mp4", "m4v", "mov":
		return "video/mp4"
	case "webm":
		return "video/webm"
	}
	return "application/octet-stream"
}

// remoteRange 用一次很小的范围请求确认远端地址是否可达及是否支持按范围读取。地址来自服务端保存的 .strm，不来自浏览器。
func (s *Service) remoteRange(ctx context.Context, src source) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.target, nil)
	if err != nil {
		return false, playError(502, "source_unreachable", "remote address is not usable")
	}
	src.applyHeaders(req)
	req.Header.Set("Range", "bytes=0-0")
	resp, err := s.upstream.Do(req)
	if err != nil {
		return false, playError(502, "source_unreachable", "remote source did not respond")
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return false, playError(502, "source_unreachable", "remote source answered with an error")
	}
	return resp.StatusCode == http.StatusPartialContent, nil
}

func remoteExtension(target string) string {
	parsed, err := url.Parse(target)
	if err != nil {
		return ""
	}
	return strings.ToLower(filepath.Ext(parsed.Path))
}

func (s *Service) probeRemote(ctx context.Context, file *library.PlayFile) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	snapshot := *file
	key := strconv.FormatInt(file.ID, 10) + ":" + file.Fingerprint + ":" + file.Target
	info, err := s.probes.run(ctx, key, func(ctx context.Context) (media.Info, error) {
		release, err := s.ProbeBudget.AcquireProbe(ctx)
		if err != nil {
			return media.Info{}, err
		}
		defer release()
		result, err := s.prober.ProbeRemote(ctx, snapshot.Target)
		if err == nil && result.VideoCodec != "" {
			err = s.Catalog.SaveRemoteProbe(ctx, snapshot, result)
		}
		return result, err
	})
	if err == nil && info.VideoCodec != "" {
		applyProbeInfo(file, info)
	}
	return err
}

func applyProbeInfo(file *library.PlayFile, info media.Info) {
	file.Container, file.VideoCodec, file.BitDepth, file.HDR = info.Container, info.VideoCodec, info.BitDepth, info.HDR
	file.DurationMs, file.Width, file.Height, file.FPS, file.Bitrate = info.DurationMs, info.Width, info.Height, info.FPS, info.Bitrate
	file.AudioCodec, file.Channels, file.Streams, file.Probed = info.AudioCodec, info.AudioChannels, info.Streams, true
}

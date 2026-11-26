package playback

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/media"
)

// Prefs 是播放器记在本机的语言偏好。
type Prefs struct {
	AudioLang    string `json:"audioLang"`
	SubtitleLang string `json:"subtitleLang"`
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
	AudioIndex *int         `json:"audioIndex"`
	Subtitle   string       `json:"subtitle"`
	Quality    string       `json:"quality"`
	PositionMs int64        `json:"positionMs"`
	Caps       Capabilities `json:"caps"`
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

// Info 是建立或切换会话后的响应，结构见 docs/05-api.md 第 9 节。
type Info struct {
	SessionID      string        `json:"sessionId"`
	Mode           string        `json:"mode"`
	Remote         bool          `json:"remote"`
	Proxied        bool          `json:"proxied"`
	Live           bool          `json:"live"`
	Stream         Stream        `json:"stream"`
	DurationMs     int64         `json:"durationMs,omitempty"`
	StartMs        int64         `json:"startMs"`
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

// engineUnavailable 是"这个视频要由服务器处理才能播，而服务器现在处理不了"。
// 重新封装、转码与远端 HLS 的中继由后续阶段的转码引擎提供；在那之前一律如实拒绝，不凑合播放。
func engineUnavailable(need Mode) error {
	return &httpx.APIError{Status: 503, Code: "ffmpeg_missing", Message: "this playback needs server-side processing that is not available", Detail: map[string]any{"need": need.String()}}
}

var qualities = []string{"", "auto", "original", "1080p", "720p", "480p"}

// plan 是一次决策的全部结果，据此建立或更新会话。
type plan struct {
	info Info
	src  source
	mode Mode
	live bool
	sub  string
}

// Start 建立一个播放会话。条目不可见与不存在一样是 404。
func (s *Service) Start(ctx context.Context, caller Caller, req StartRequest) (Info, error) {
	if req.ItemID <= 0 || req.VersionID < 0 || !known(qualities, req.Quality) || len(req.Subtitle) > 64 {
		return Info{}, badRequest("invalid playback request")
	}
	if req.StartMs != nil && (*req.StartMs < 0 || *req.StartMs > maxPositionMs) {
		return Info{}, badRequest("invalid start position")
	}
	choice := Choice{Quality: req.Quality}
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
	p, err := s.decide(ctx, caller, item, selection{versionID: req.VersionID, audioIndex: req.AudioIndex, subtitle: req.Subtitle, prefs: req.Prefs, caps: req.Caps.Normalize(), choice: choice})
	if err != nil {
		return Info{}, err
	}
	// 起始位置：请求里给了就用它，否则是上次看到的地方；离结尾不足 60 秒的从头开始。
	start := item.PositionMs
	if req.StartMs != nil {
		start = *req.StartMs
	}
	if p.live || p.src.durationMs > 0 && p.src.durationMs-start < minimumMs {
		start = 0
	}
	p.info.StartMs = start

	id, err := newSessionID()
	if err != nil {
		return Info{}, err
	}
	s.mu.Lock()
	if limit := caller.Policy.MaxStreams; limit > 0 && s.active(caller.Owner, "") >= limit {
		s.mu.Unlock()
		return Info{}, playError(429, "stream_limit", "too many concurrent playback sessions")
	}
	if p.src.proxied && s.proxying("") >= s.proxyLimit() {
		s.mu.Unlock()
		return Info{}, playError(503, "busy", "proxy concurrency limit reached")
	}
	now := s.now()
	sess := &session{id: id, owner: caller.Owner, itemID: item.Card.ID, live: p.live, mode: p.mode, src: p.src, createdAt: now, lastActive: now, positionMs: start, subtitleRef: p.sub, lastWrite: now}
	sess.device, sess.client = describeClient(caller.UserAgent)
	s.sessions[id] = sess
	s.mu.Unlock()
	slog.Info("playback started", "item", item.Card.ID, "mode", p.mode.String(), "remote", p.src.remote, "proxied", p.src.proxied, "user", caller.Owner.UserID)
	return s.address(p.info, id, p.src), nil
}

// Switch 在同一个会话里更换版本、音轨、字幕或画质：重新决策并返回新的流地址。决策不通过时会话保持原样。
func (s *Service) Switch(ctx context.Context, caller Caller, id string, req SwitchRequest) (Info, error) {
	if req.VersionID < 0 || !known(qualities, req.Quality) || len(req.Subtitle) > 64 || req.PositionMs < 0 || req.PositionMs > maxPositionMs {
		return Info{}, badRequest("invalid playback request")
	}
	s.mu.Lock()
	sess, err := s.find(caller.Owner, id)
	if err != nil {
		s.mu.Unlock()
		return Info{}, err
	}
	itemID, current := sess.itemID, sess.src
	currentSub := sess.subtitleRef
	s.mu.Unlock()

	item, err := s.Catalog.PlayItem(ctx, caller.Viewer, itemID)
	if err != nil {
		s.endWhere(func(candidate *session) bool { return candidate.id == id })
		return Info{}, sessionNotFound()
	}
	sel := selection{versionID: req.VersionID, audioIndex: req.AudioIndex, subtitle: req.Subtitle, caps: req.Caps.Normalize(), choice: Choice{Quality: req.Quality}}
	if sel.versionID == 0 {
		sel.versionID = current.fileID
		// 版本没换时，没提到的音轨沿用现在的。
		if sel.audioIndex == nil && current.audioIndex >= 0 {
			index := current.audioIndex
			sel.audioIndex = &index
		}
	}
	if sel.subtitle == "" {
		sel.subtitle = currentSub
	}
	p, err := s.decide(ctx, caller, item, sel)
	if err != nil {
		return Info{}, err
	}
	p.info.StartMs = req.PositionMs

	s.mu.Lock()
	sess, err = s.find(caller.Owner, id)
	if err != nil {
		s.mu.Unlock()
		return Info{}, err
	}
	if p.src.proxied && s.proxying(id) >= s.proxyLimit() {
		s.mu.Unlock()
		return Info{}, playError(503, "busy", "proxy concurrency limit reached")
	}
	sess.src, sess.mode, sess.live, sess.subtitleRef = p.src, p.mode, p.live, p.sub
	sess.positionMs, sess.dirty = req.PositionMs, true
	s.mu.Unlock()
	return s.address(p.info, id, p.src), nil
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
	case !src.remote:
		info.Stream.URL = base + "/file"
	case src.proxied:
		info.Stream.URL = base + "/proxy"
	default:
		info.Stream.URL = src.target
	}
	for i := range info.Subtitles.Tracks {
		track := &info.Subtitles.Tracks[i]
		if _, ok := src.subtitles[track.Ref]; ok {
			track.URL = base + "/subtitles/" + track.Ref + ".vtt?v=" + subtitleVersion(src.subtitles[track.Ref])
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

func sameLanguage(a, b string) bool {
	base := func(tag string) string {
		tag = strings.ToLower(tag)
		if at := strings.IndexAny(tag, "-_"); at > 0 {
			tag = tag[:at]
		}
		return tag
	}
	return a != "" && b != "" && base(a) == base(b)
}

// decide 完成从"条目 + 选择"到"怎么播"的全部判断，不改动任何会话。
func (s *Service) decide(ctx context.Context, caller Caller, item library.PlayItem, sel selection) (plan, error) {
	file, err := pickFile(item, sel.versionID)
	if err != nil {
		return plan{}, err
	}
	src := source{fileID: file.ID, fingerprint: file.Fingerprint, durationMs: file.DurationMs, audioIndex: -1, subtitles: map[string]library.PlaySubtitle{}}
	facts := Source{Kind: "file", Container: file.Container, VideoCodec: file.VideoCodec, BitDepth: file.BitDepth, HDR: file.HDR, Width: file.Width, Height: file.Height, Bitrate: file.Bitrate, AudioIsDefault: true}
	live := false
	switch {
	case !file.IsStrm:
		src.path = file.Path
	case file.TargetKind == "local":
		src.path = file.Target
	case file.TargetKind == "http", file.TargetKind == "hls", file.TargetKind == "live":
		src.remote, src.target = true, file.Target
		facts.Remote = true
		if file.TargetKind != "http" {
			facts.Kind = file.TargetKind
		}
		live = file.TargetKind == "live"
	default:
		// 不是可以直接播放的地址：要由"播放解析"插件处理，现在没有插件认领它。
		return plan{}, playError(422, "unresolvable", "this link needs a resolver plugin")
	}
	if !src.remote {
		stat, err := os.Stat(src.path)
		if err != nil || !stat.Mode().IsRegular() {
			return plan{}, playError(404, "source_missing", "media file is missing or unreadable")
		}
		probe, err := os.Open(src.path)
		if err != nil {
			return plan{}, playError(404, "source_missing", "media file is missing or unreadable")
		}
		_ = probe.Close()
		if facts.Container == "" {
			facts.Container = containerFromName(src.path)
		}
	} else if facts.Container == "" && facts.Kind == "file" {
		if parsed, err := url.Parse(src.target); err == nil {
			facts.Container = containerFromName(parsed.Path)
		}
		// 认不出的扩展名不代表播不了：远端片源先按能直接播放来试。
		if !known([]string{"mp4", "webm"}, facts.Container) {
			facts.Container = ""
		}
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
		for _, t := range tracks {
			if sameLanguage(t.Language, sel.prefs.AudioLang) {
				chosen = t.Index
				break
			}
		}
	}

	// 字幕：指定的 → 这个条目上次的选择 → 语言偏好（含"关闭"）→ 标记为默认的外挂字幕 → 关闭。
	info := Info{Remote: src.remote, Live: live, DurationMs: file.DurationMs, HeartbeatSec: heartbeatSeconds, Versions: []VersionInfo{}, Qualities: []QualityInfo{{ID: "original", Available: true}}}
	info.Subtitles.Tracks = []SubtitleInfo{}
	graphic := map[string]bool{}
	for _, stream := range file.Streams {
		if stream.Type == "subtitle" {
			ref := "e:" + strconv.Itoa(stream.Index)
			graphic[ref] = !stream.Text
			info.Subtitles.Tracks = append(info.Subtitles.Tracks, SubtitleInfo{SubtitleTrack: library.SubtitleTrack{Ref: ref, Language: stream.Language, Title: stream.Title, Format: stream.Codec, Text: stream.Text, IsDefault: stream.Default, Forced: stream.Forced}})
		}
	}
	for _, sub := range file.Subtitles {
		ref := "x:" + strconv.FormatInt(sub.ID, 10)
		src.subtitles[ref] = sub
		info.Subtitles.Tracks = append(info.Subtitles.Tracks, SubtitleInfo{SubtitleTrack: library.SubtitleTrack{Ref: ref, Language: sub.Language, Title: sub.Title, Format: sub.Format, Text: true, IsDefault: sub.IsDefault, Forced: sub.Forced, External: true}})
	}
	usable := func(ref string) bool {
		_, external := src.subtitles[ref]
		return external || graphic[ref]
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
	case item.LastSubRef != "" && item.LastFileID == file.ID && usable(item.LastSubRef) && !graphic[item.LastSubRef]:
		subtitle = item.LastSubRef
	case sel.prefs.SubtitleLang == "off":
	default:
		for _, sub := range file.Subtitles {
			ref := "x:" + strconv.FormatInt(sub.ID, 10)
			if sel.prefs.SubtitleLang != "" && sameLanguage(sub.Language, sel.prefs.SubtitleLang) {
				subtitle = ref
				break
			}
			if sel.prefs.SubtitleLang == "" && sub.IsDefault && subtitle == "off" {
				subtitle = ref
			}
		}
	}
	// 内嵌的文本字幕要先由服务器提取出来才能显示，这一步由转码引擎提供；自动选不到它，指定它时如实拒绝。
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
		// 自动选中的音轨不该让本来能播的视频播不了。
		chosen = fallback
		decision, err = decideWith(chosen)
	}
	if err != nil {
		return plan{}, err
	}
	if decision.SubtitleDropped {
		subtitle = "off"
	}
	src.audioIndex = chosen

	if decision.Mode != Direct {
		// 远端片源直接播放失败后再来：先分清是地址本身不通，还是确实需要服务器处理。
		if src.remote && sel.choice.HasFailed {
			if err := s.reachable(ctx, src.target); err != nil {
				return plan{}, err
			}
		}
		return plan{}, engineUnavailable(decision.Mode)
	}
	if src.remote {
		parsed, err := url.Parse(src.target)
		if err != nil || parsed.Host == "" {
			return plan{}, playError(502, "source_unreachable", "remote address is not usable")
		}
		src.proxied = caller.Policy.Proxy
		// 站点走 HTTPS 而远端是 HTTP：浏览器会拦下直连，只能经服务器中继。
		if !src.proxied && caller.Secure && strings.EqualFold(parsed.Scheme, "http") {
			return plan{}, playError(403, "proxy_required", "this source can only be played through the server relay")
		}
		// 远端 HLS 经服务器中继要改写播放列表，同样由后续阶段提供。
		if src.proxied && facts.Kind == "hls" {
			return plan{}, engineUnavailable(Remux)
		}
	}

	info.Mode, info.Proxied = decision.Mode.String(), src.proxied
	info.Stream.Type = "file"
	if facts.Kind == "hls" {
		info.Stream.Type = "hls"
	}
	if file.VideoCodec != "" {
		picture := PictureInfo{Codec: file.VideoCodec, Width: file.Width, Height: file.Height, HDR: file.HDR}
		delivered := picture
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
	return plan{info: info, src: src, mode: decision.Mode, live: live, sub: subtitle}, nil
}

// describeItem 生成播放器里显示的标题与副标题。分集的标题是剧集名，副标题是"S1 E3　分集标题"，写法与原型一致。
func describeItem(item library.PlayItem) ItemInfo {
	card := item.Card
	info := ItemInfo{ID: card.ID, Type: card.Type, Title: card.Title, Year: card.Year, Art: card.Art}
	if card.Type == "episode" && card.Series != nil {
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

// reachable 用一次很小的范围请求确认远端地址还通不通。地址来自服务端保存的 .strm，不来自浏览器。
func (s *Service) reachable(ctx context.Context, target string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return playError(502, "source_unreachable", "remote address is not usable")
	}
	req.Header.Set("Range", "bytes=0-0")
	resp, err := s.upstream.Do(req)
	if err != nil {
		return playError(502, "source_unreachable", "remote source did not respond")
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return playError(502, "source_unreachable", "remote source answered with an error")
	}
	return nil
}

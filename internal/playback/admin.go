package playback

import (
	"sort"
	"time"

	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/transcode"
)

// display 是后台"正在播放"要显示的内容，在建立或切换会话时从决策结果里记下。
type display struct {
	title    string
	subtitle string
	art      library.Art
	source   *PictureInfo
	video    *PictureInfo
	audio    *AudioBrief
}

// AudioBrief 是正在播放的那条音轨。
type AudioBrief struct {
	Codec    string `json:"codec"`
	Channels int    `json:"channels"`
}

// SessionInfo 是给后台"正在播放"看的一次播放。里面没有文件路径与远端地址。
type SessionInfo struct {
	ID string `json:"id"`
	// UserID 为 0 表示访客；接口层据此补上账户名。
	UserID   int64  `json:"-"`
	ItemID   int64  `json:"itemId"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Poster   string `json:"poster,omitempty"`
	// Mode 是播放方式：direct / remux / audio / video。
	Mode    string `json:"mode"`
	Remote  bool   `json:"remote"`
	Proxied bool   `json:"proxied"`
	Live    bool   `json:"live"`
	Device  string `json:"device,omitempty"`
	Client  string `json:"client,omitempty"`
	IP      string `json:"ip"`
	// PositionMs 与 DurationMs 是播放进度；直播与还不知道时长的片源没有时长。
	PositionMs int64 `json:"positionMs"`
	DurationMs int64 `json:"durationMs,omitempty"`
	Paused     bool  `json:"paused"`
	StartedAt  int64 `json:"startedAt"`
	// Source 是片源的画面规格，Video 是实际送到浏览器的；不转码时两者相同。
	Source *PictureInfo `json:"source,omitempty"`
	Video  *PictureInfo `json:"video,omitempty"`
	Audio  *AudioBrief  `json:"audio,omitempty"`
}

func describe(info Info) display {
	view := display{title: info.Item.Title, subtitle: info.Item.Subtitle, art: info.Item.Art, source: info.Source, video: info.Video}
	for _, track := range info.Audio.Tracks {
		if track.Index == info.Audio.Index {
			view.audio = &AudioBrief{Codec: track.Codec, Channels: track.Channels}
			break
		}
	}
	return view
}

// Sessions 返回此刻正在播放的会话（最近 90 秒内有心跳或流请求的），先开始的在前。
func (s *Service) Sessions() []SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	edge := s.now().Add(-activeWindow)
	list := make([]SessionInfo, 0, len(s.sessions))
	for _, sess := range s.sessions {
		if sess.lastActive.Before(edge) {
			continue
		}
		info := SessionInfo{ID: sess.id, UserID: sess.owner.UserID, ItemID: sess.itemID, Title: sess.view.title, Subtitle: sess.view.subtitle,
			Mode: sess.mode.String(), Remote: sess.src.remote, Proxied: sess.src.proxied, Live: sess.live, Device: sess.device, Client: sess.client, IP: sess.owner.IP,
			PositionMs: sess.positionMs, DurationMs: sess.src.durationMs, Paused: sess.paused, StartedAt: sess.createdAt.Unix(),
			Source: sess.view.source, Video: sess.view.video, Audio: sess.view.audio}
		info.Poster = sess.view.art.Poster
		if info.Poster == "" {
			info.Poster = sess.view.art.Thumb
		}
		list = append(list, info)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].StartedAt != list[j].StartedAt {
			return list[i].StartedAt < list[j].StartedAt
		}
		return list[i].ID < list[j].ID
	})
	return list
}

// Active 表示此刻有人正在播放。数据库整理这类重活据此避让。
func (s *Service) Active() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	edge := s.now().Add(-activeWindow)
	for _, sess := range s.sessions {
		if !sess.lastActive.Before(edge) {
			return true
		}
	}
	return false
}

// endedSession 记着一个被管理员结束的会话：它的播放器再来报到时要得到明确的答复，而不是当成会话过期悄悄重建。
type endedSession struct {
	owner Owner
	at    time.Time
}

func sessionTerminated() error {
	return &httpx.APIError{Status: 410, Code: "session_terminated", Message: "playback session was ended by an administrator"}
}

// Terminate 由管理员结束一个播放会话：保存进度、停掉转码并删除工作目录。会话不存在时返回假。
func (s *Service) Terminate(id string) bool {
	s.mu.Lock()
	sess := s.sessions[id]
	if sess == nil {
		s.mu.Unlock()
		return false
	}
	if s.terminated == nil {
		s.terminated = map[string]endedSession{}
	}
	s.terminated[id] = endedSession{owner: sess.owner, at: s.now()}
	s.mu.Unlock()
	s.endWhere(func(candidate *session) bool { return candidate.id == id })
	return true
}

// EndUser 结束一个账户的全部播放：账户被停用、删除或重置密码时调用。进度照常保存。
func (s *Service) EndUser(userID int64) {
	if userID == 0 {
		return
	}
	s.endWhere(func(candidate *session) bool { return candidate.owner.UserID == userID })
}

// Hardware 返回硬件加速的检测结果。没有转码引擎时（测试里）按"没有 FFmpeg"处理。
func (s *Service) Hardware() transcode.HardwareInfo {
	if s.engine == nil {
		return transcode.HardwareInfo{Ready: true, Detected: []string{}, Active: "software", AutoVideoLimit: 1}
	}
	return s.engine.HardwareInfo()
}

// FFmpeg 返回找到的 ffmpeg 可执行文件路径；没有找到时为空。
func (s *Service) FFmpeg() string {
	if s.prober == nil {
		return ""
	}
	return s.prober.FFmpeg
}

// TranscodeStats 返回转码任务数、上限、编码方式与缓存占用。没有转码引擎时（测试里）全部为零。
func (s *Service) TranscodeStats() transcode.Stats {
	if s.engine == nil {
		return transcode.Stats{Hardware: "software"}
	}
	return s.engine.Stats()
}

// SweepCache 删除没有对应播放会话的转码目录，返回删掉的目录数与腾出的字节数。
func (s *Service) SweepCache() (int, int64, error) {
	if s.engine == nil {
		return 0, 0, nil
	}
	return s.engine.Sweep()
}

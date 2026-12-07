package playback

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/media"
	"github.com/mmyysnd/CineSail/internal/plugin"
	"github.com/mmyysnd/CineSail/internal/settings"
	"github.com/mmyysnd/CineSail/internal/transcode"
)

// 会话与进度的时间规则。
const (
	heartbeatSeconds = 10
	// activeWindow 内没有心跳也没有流请求的会话不再算"正在播放"，也不占同时播放数。
	activeWindow = 90 * time.Second
	// idleLifetime 之后会话被销毁。
	idleLifetime = 10 * time.Minute
	// writeInterval 是同一会话两次写进度之间的最短间隔。
	writeInterval = 10 * time.Second
	// minimumMs 既是"值得保存的续播位置"的下限，也是"算看过"的累计观看时长下限。
	minimumMs = 60_000
	// maxPositionMs 给上报的位置设一个上限，免得离谱的数字进数据库。
	maxPositionMs = 72 * 3600 * 1000
)

// Owner 是发起请求的人：登录用户按账户认，访客按匿名 Cookie cs_guest 认。
type Owner struct {
	UserID int64
	// Guest 是访客的 cs_guest；登录用户为空。
	Guest string
	IP    string
}

// source 是一个会话实际播放的内容。路径与远端地址只留在服务端。
type source struct {
	fileID      int64
	path        string // 本地文件的路径（直出用）
	target      string // 远端地址（代理或直连用）
	remote      bool
	proxied     bool
	contentType string
	fingerprint string
	durationMs  int64
	audioIndex  int
	subtitles   map[string]library.PlaySubtitle
	embedded    map[string]media.Stream
	cacheKey    string
	quality     string
	hls         bool
	revision    uint64
	job         *transcode.Job
	spec        transcode.Spec
	lifetime    context.Context
	// headers 是访问 target 必须附带的请求头；origin 不为空表示 target 是解析插件给出的。
	headers map[string]string
	origin  *origin
}

// session 是一次播放。只存在于内存里，重启即清空。
type session struct {
	switchMu     sync.Mutex
	cancelSource context.CancelFunc
	id           string
	owner        Owner
	itemID       int64
	itemType     string
	title        string
	live         bool
	mode         Mode
	src          source
	device       string
	client       string
	// view 是后台"正在播放"要显示的内容。
	view display
	// failure 是最近一次远端片源出的问题。
	failure string
	retries int

	createdAt  time.Time
	lastActive time.Time
	// 进度
	positionMs  int64
	paused      bool
	ended       bool
	reportedAt  time.Time // 上一次心跳的时间
	watchedMs   int64     // 本次会话累计观看的时长
	lastWrite   time.Time
	counted     bool // 这次会话已经计过一次播放
	subtitleRef string
	dirty       bool // 有还没写库的进度
	remember    bool
}

// Service 管理播放会话，并提供直接播放、代理与字幕。
type Service struct {
	Catalog  *library.Service
	Settings *settings.Store
	// Plugins 是插件宿主；为 nil 时与没有插件时完全一样。
	Plugins  *plugin.Manager
	resolved resolveCache

	mu       sync.Mutex
	sessions map[string]*session
	// terminated 是最近被管理员结束的会话，过了 idleLifetime 就忘掉。
	terminated    map[string]endedSession
	now           func() time.Time
	upstream      *http.Client
	stop          chan struct{}
	watchChanged  chan struct{}
	stopOnce      sync.Once
	unsubscribe   func()
	maintenance   sync.WaitGroup
	closed        bool
	engine        *transcode.Engine
	prober        *media.Prober
	cacheDir      string
	probes        flights[media.Info]
	extractions   flights[struct{}]
	ProbeBudget   *media.WorkBudget
	subtitleSlots chan struct{}
	relayKeyOnce  sync.Once
	relayKey      cipher.AEAD
	relayKeyErr   error
}

// New 建立播放服务并启动看护：定期销毁长时间没有活动的会话。
func New(catalog *library.Service, store *settings.Store) *Service {
	s := &Service{Catalog: catalog, Settings: store, sessions: map[string]*session{}, now: time.Now, upstream: newUpstream(), stop: make(chan struct{}), watchChanged: make(chan struct{}, 1), ProbeBudget: &media.WorkBudget{}, subtitleSlots: make(chan struct{}, 2)}
	if store != nil {
		// 访客观看一关，所有访客的播放立刻终止。
		s.unsubscribe = store.Subscribe(func(key string) {
			if key == "access.guest" && !store.GetBool("access.guest") {
				s.endWhere(func(sess *session) bool { return sess.owner.UserID == 0 })
			}
		})
	}
	s.maintenance.Go(s.watch)
	return s
}

func (s *Service) wakeWatch() {
	select {
	case s.watchChanged <- struct{}{}:
	default:
	}
}

func (s *Service) watch() {
	for {
		s.mu.Lock()
		var oldest time.Time
		for _, sess := range s.sessions {
			if oldest.IsZero() || sess.lastActive.Before(oldest) {
				oldest = sess.lastActive
			}
		}
		for _, ended := range s.terminated {
			if oldest.IsZero() || ended.at.Before(oldest) {
				oldest = ended.at
			}
		}
		var deadline <-chan time.Time
		if !oldest.IsZero() {
			deadline = time.After(oldest.Add(idleLifetime).Sub(s.now()))
		}
		s.mu.Unlock()
		select {
		case <-s.stop:
			return
		case <-s.watchChanged:
		case <-deadline:
			s.sweep()
		}
	}
}

// sweep 销毁超过 idleLifetime 没有任何活动的会话，销毁前把进度写进数据库。
func (s *Service) sweep() {
	deadline := s.now().Add(-idleLifetime)
	s.endWhere(func(sess *session) bool { return !sess.lastActive.After(deadline) })
	s.mu.Lock()
	for id, ended := range s.terminated {
		if !ended.at.After(deadline) {
			delete(s.terminated, id)
		}
	}
	s.mu.Unlock()
}

// endWhere 结束符合条件的会话。
func (s *Service) endWhere(match func(*session) bool) {
	s.mu.Lock()
	var writes []pendingWrite
	var jobs []string
	for id, sess := range s.sessions {
		if match(sess) {
			if w, ok := s.progressOf(sess, true); ok {
				writes = append(writes, w)
			}
			delete(s.sessions, id)
			s.emitStopped(sess)
			if sess.cancelSource != nil {
				sess.cancelSource()
			}
			if sess.src.job != nil {
				jobs = append(jobs, id)
			}
		}
	}
	s.mu.Unlock()
	var stopping sync.WaitGroup
	for _, id := range jobs {
		stopping.Go(func() { s.engine.Stop(id) })
	}
	stopping.Wait()
	s.flush(context.Background(), writes)
}

// Close 在程序退出时调用：停止看护，结束全部会话并保存进度。
func (s *Service) Close() {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		close(s.stop)
		if s.unsubscribe != nil {
			s.unsubscribe()
		}
		s.endWhere(func(*session) bool { return true })
		if s.engine != nil {
			s.engine.Close()
		}
		s.maintenance.Wait()
		s.upstream.CloseIdleConnections()
	})
}

func newSessionID() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func sessionNotFound() error {
	return &httpx.APIError{Status: 404, Code: "not_found", Message: "playback session not found"}
}

// owns 判断请求者是不是会话的所有者。别人的会话与不存在的会话表现相同。
func (sess *session) owns(owner Owner) bool {
	if sess.owner.UserID != 0 || owner.UserID != 0 {
		return sess.owner.UserID == owner.UserID
	}
	return sess.owner.Guest != "" && subtle.ConstantTimeCompare([]byte(sess.owner.Guest), []byte(owner.Guest)) == 1
}

// find 取出请求者自己的会话并记一次活动。调用时必须持有锁。
func (s *Service) find(owner Owner, id string) (*session, error) {
	sess := s.sessions[id]
	if sess == nil {
		// 被管理员结束的会话：只告诉它原来的主人。
		if ended, ok := s.terminated[id]; ok && (&session{owner: ended.owner}).owns(owner) {
			return nil, sessionTerminated()
		}
		return nil, sessionNotFound()
	}
	if !sess.owns(owner) {
		return nil, sessionNotFound()
	}
	if s.now().Sub(sess.lastActive) > idleLifetime {
		return nil, sessionNotFound()
	}
	sess.lastActive = s.now()
	return sess, nil
}

// active 数出一个人此刻正在播放的会话数（不含 except）。访客按来源 IP 数。
func (s *Service) active(owner Owner, except string) int {
	edge := s.now().Add(-activeWindow)
	count := 0
	for id, sess := range s.sessions {
		if id == except || sess.lastActive.Before(edge) {
			continue
		}
		if owner.UserID != 0 && sess.owner.UserID == owner.UserID || owner.UserID == 0 && sess.owner.UserID == 0 && sess.owner.IP == owner.IP {
			count++
		}
	}
	return count
}

// proxying 数出此刻经服务器中继的会话数（不含 except）。
func (s *Service) proxying(except string) int {
	edge := s.now().Add(-activeWindow)
	count := 0
	for id, sess := range s.sessions {
		if id != except && sess.src.proxied && !sess.lastActive.Before(edge) {
			count++
		}
	}
	return count
}

// pendingWrite 是一次要写进数据库的进度。
type pendingWrite struct {
	userID, itemID int64
	progress       library.Progress
}

// choiceWriteOf 生成只保存轨道选择的写库任务（不写进度或观看历史）。调用时必须持有锁。
func choiceWriteOf(sess *session) (pendingWrite, bool) {
	if sess.owner.UserID == 0 || sess.live {
		return pendingWrite{}, false
	}
	sess.remember = false
	return pendingWrite{
		userID: sess.owner.UserID,
		itemID: sess.itemID,
		progress: library.Progress{
			ChoicesOnly: true,
			FileID:      sess.src.fileID,
			AudioIndex:  sess.src.audioIndex,
			SubtitleRef: sess.subtitleRef,
		},
	}, true
}

// progressOf 按进度规则算出这个会话此刻该写什么；第二个返回值为假表示什么都不该写。
// 调用时必须持有锁。final 表示会话正在结束。
//
// 只对登录用户、非直播内容生效。播放到结尾或位置达到 90% 即算看完；
// 否则位置不足 60 秒时不保存续播位置，本次累计观看也不足 60 秒时连观看历史都不记；其余情况保存位置。
func (s *Service) progressOf(sess *session, final bool) (pendingWrite, bool) {
	if sess.owner.UserID == 0 || sess.live || !sess.dirty && !sess.remember {
		return pendingWrite{}, false
	}
	sess.dirty = false
	remember := sess.remember
	sess.remember = false
	sess.lastWrite = s.now()
	p := library.Progress{DurationMs: sess.src.durationMs, FileID: sess.src.fileID, AudioIndex: sess.src.audioIndex, SubtitleRef: sess.subtitleRef}
	switch {
	case sess.ended || sess.src.durationMs > 0 && sess.positionMs*10 >= sess.src.durationMs*9:
		p.Played, p.CountPlay = true, !sess.counted
		sess.counted = true
	case sess.positionMs < minimumMs:
		if sess.watchedMs < minimumMs {
			p.ChoicesOnly = true
			return pendingWrite{userID: sess.owner.UserID, itemID: sess.itemID, progress: p}, remember
		}
	default:
		p.PositionMs = sess.positionMs
	}
	return pendingWrite{userID: sess.owner.UserID, itemID: sess.itemID, progress: p}, true
}

func (s *Service) flush(ctx context.Context, writes []pendingWrite) {
	for _, w := range writes {
		if err := s.Catalog.SaveProgress(ctx, w.userID, w.itemID, w.progress); err != nil {
			slog.Warn("save playback progress", "err", err)
		}
	}
}

// Report 是一次进度上报。
type Report struct {
	PositionMs int64
	Paused     bool
	Ended      bool
	// DurationMs 由播放器给出，只在服务端还不知道时长时采用（远端片源首次播放前没有媒体信息）。
	DurationMs int64
	// Subtitle 是此刻选着的字幕（ref 或 "off"）；为空表示没有变化。
	Subtitle string
}

// Progress 记录一次心跳：维持会话，并按规则保存进度。visible 用来复查条目此刻是否还看得到——
// 分类被收回后，下一次心跳就结束这个会话。
func (s *Service) Progress(ctx context.Context, owner Owner, id string, report Report, visible func(itemID int64) (bool, error)) error {
	s.mu.Lock()
	sess, err := s.find(owner, id)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	itemID := sess.itemID
	s.mu.Unlock()
	if visible != nil {
		ok, err := visible(itemID)
		if err != nil {
			return err
		}
		if !ok {
			s.endWhere(func(candidate *session) bool { return candidate.id == id })
			return sessionNotFound()
		}
	}
	s.mu.Lock()
	sess, err = s.find(owner, id)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	now := s.now()
	prevSub := sess.subtitleRef
	s.apply(sess, report, now)
	subChanged := sess.subtitleRef != prevSub
	src, position := sess.src, sess.positionMs
	var writes []pendingWrite
	// 写库做节流：同一会话最多每 10 秒一次；暂停、播完时立即写。
	// 播放中刚切换字幕但尚未到进度写入时机时，先仅保存轨道选择，避免立刻返回详情页时读到旧选择。
	if report.Paused || report.Ended || now.Sub(sess.lastWrite) >= writeInterval {
		if w, ok := s.progressOf(sess, false); ok {
			writes = append(writes, w)
		}
	} else if subChanged {
		if w, ok := choiceWriteOf(sess); ok {
			writes = append(writes, w)
		}
	}
	s.mu.Unlock()
	if src.job != nil {
		src.job.Heartbeat(position, report.Paused)
	}
	s.flush(ctx, writes)
	err = src.localError()
	s.recordStreamError(id, src.revision, err)
	return err
}

// apply 把一次上报记到会话上。调用时必须持有锁。
func (s *Service) apply(sess *session, report Report, now time.Time) {
	// 累计观看时长按两次心跳之间的实际时间算，只算上一次心跳时正在播放的那一段；
	// 隔得太久（页面被挂起）的不算，免得把离开的时间算成看过。
	if !sess.reportedAt.IsZero() && !sess.paused {
		if gap := now.Sub(sess.reportedAt); gap > 0 && gap <= 3*heartbeatSeconds*time.Second {
			sess.watchedMs += gap.Milliseconds()
		}
	}
	sess.reportedAt = now
	if sess.src.durationMs == 0 && report.DurationMs > 0 && report.DurationMs <= maxPositionMs {
		sess.src.durationMs = report.DurationMs
	}
	position := min(max(report.PositionMs, 0), maxPositionMs)
	if sess.src.durationMs > 0 {
		position = min(position, sess.src.durationMs)
	}
	sess.positionMs = position
	sess.paused = report.Paused
	// 播完以后又拖回去接着看，就不再是"播完"的状态。
	sess.ended = report.Ended
	if report.Subtitle != "" {
		_, external := sess.src.subtitles[report.Subtitle]
		_, embedded := sess.src.embedded[report.Subtitle]
		if external || embedded || report.Subtitle == "off" {
			sess.remember = sess.remember || sess.subtitleRef != report.Subtitle
			sess.subtitleRef = report.Subtitle
		}
	}
	sess.dirty = true
}

// Stop 结束会话并立即保存进度。
func (s *Service) Stop(ctx context.Context, owner Owner, id string, report Report) error {
	s.mu.Lock()
	sess, err := s.find(owner, id)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	// 结束时只带来最后的位置：是否暂停、是否播完沿用上一次心跳的状态。
	report.Paused, report.Ended = sess.paused, sess.ended || report.Ended
	s.apply(sess, report, s.now())
	var writes []pendingWrite
	if w, ok := s.progressOf(sess, true); ok {
		writes = append(writes, w)
	}
	delete(s.sessions, id)
	s.emitStopped(sess)
	if sess.cancelSource != nil {
		sess.cancelSource()
	}
	s.mu.Unlock()
	if sess.src.job != nil {
		s.engine.Stop(id)
	}
	s.flush(ctx, writes)
	return nil
}

// touch 在流请求到来时取出会话里的片源，并把会话记为活动。
func (s *Service) touch(owner Owner, id string) (source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, err := s.find(owner, id)
	if err != nil {
		return source{}, err
	}
	return sess.src, nil
}

// describeClient 从 User-Agent 归纳出设备与浏览器的名称，供后台"正在播放"显示。
func describeClient(userAgent string) (device, browser string) {
	ua := strings.ToLower(userAgent)
	has := func(text string) bool { return strings.Contains(ua, text) }
	switch {
	case has("iphone"):
		device = "iPhone"
	case has("ipad"):
		device = "iPad"
	case has("android"):
		device = "Android"
	case has("windows"):
		device = "Windows"
	case has("mac os x"), has("macintosh"):
		device = "Mac"
	case has("cros"):
		device = "ChromeOS"
	case has("linux"):
		device = "Linux"
	}
	switch {
	case has("edg/"), has("edga/"), has("edgios/"):
		browser = "Edge"
	case has("opr/"), has("opera"):
		browser = "Opera"
	case has("firefox/"), has("fxios/"):
		browser = "Firefox"
	case has("chrome/"), has("crios/"), has("chromium/"):
		browser = "Chrome"
	case has("safari/"):
		browser = "Safari"
	}
	return device, browser
}

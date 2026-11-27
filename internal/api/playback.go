package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/playback"
)

// 播放接口都是"浏览"级别：能看这个条目的人就能播放它。流地址另外按播放会话校验归属——
// 别人的会话与不存在的会话表现相同。
func (s *Server) registerPlayback(router *httpx.Router) {
	router.Handle("GET /api/items/{id}/source-status", httpx.Browse, s.localSourceStatus)
	router.Handle("POST /api/playback/start", httpx.Browse, s.playbackStart)
	router.Handle("POST /api/playback/{sid}/switch", httpx.Browse, s.playbackSwitch)
	router.Handle("POST /api/playback/{sid}/progress", httpx.Browse, s.playbackProgress)
	router.Handle("POST /api/playback/{sid}/stop", httpx.Browse, s.playbackStop)
	router.Handle("GET /api/stream/{sid}/file", httpx.Browse, s.streamFile)
	router.Handle("GET /api/stream/{sid}/proxy", httpx.Browse, s.streamProxy)
	router.Handle("GET /api/stream/{sid}/proxy/hls/{name}", httpx.Browse, s.streamRelayHLS)
	router.Handle("GET /api/stream/{sid}/hls/{generation}/{name}", httpx.Browse, s.streamHLS)
	router.Handle("GET /api/stream/{sid}/status", httpx.Browse, s.streamStatus)
	router.Handle("GET /api/stream/{sid}/subtitles/{name}", httpx.Browse, s.streamSubtitle)
}

func (s *Server) localSourceStatus(w http.ResponseWriter, r *http.Request) {
	viewer, itemID, ok := s.browsing(w, r, "id")
	if !ok {
		return
	}
	var versionID int64
	if raw := r.URL.Query().Get("versionId"); raw != "" {
		var err error
		versionID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || versionID <= 0 {
			badQuery(w, "versionId")
			return
		}
	}
	ready, err := s.Playback.LocalSourceReady(r.Context(), viewer, itemID, versionID)
	respond(w, map[string]bool{"ready": ready}, err)
}

// playbackOwner 认出请求者：登录用户按账户，访客按匿名 Cookie。create 为真时给还没有 Cookie 的访客发一个。
func (s *Server) playbackOwner(w http.ResponseWriter, r *http.Request, create bool) (playback.Owner, error) {
	owner := playback.Owner{IP: httpx.Client(r).IP}
	if u := auth.UserFromRequest(r); u != nil {
		owner.UserID = u.ID
		return owner, nil
	}
	if create {
		token, err := auth.EnsureGuestCookie(w, r)
		owner.Guest = token
		return owner, err
	}
	if cookie, err := r.Cookie("cs_guest"); err == nil {
		owner.Guest = cookie.Value
	}
	return owner, nil
}

// playbackCaller 汇总一次播放请求的来历：是谁、看得到哪些分类、播放设置允许什么。
func (s *Server) playbackCaller(w http.ResponseWriter, r *http.Request) (playback.Caller, error) {
	userID, admin, policy, err := s.viewerPolicy(r)
	if err != nil {
		return playback.Caller{}, err
	}
	viewer, err := s.catalog.Viewer(r.Context(), userID, admin, policy)
	if err != nil {
		return playback.Caller{}, err
	}
	owner, err := s.playbackOwner(w, r, true)
	if err != nil {
		return playback.Caller{}, err
	}
	return playback.Caller{Owner: owner, Viewer: viewer, Policy: policy, UserAgent: r.UserAgent(), Secure: httpx.Client(r).Proto == "https"}, nil
}

func (s *Server) playbackStart(w http.ResponseWriter, r *http.Request) {
	var req playback.StartRequest
	if !decode(w, r, &req) {
		return
	}
	caller, err := s.playbackCaller(w, r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	info, err := s.Playback.Start(r.Context(), caller, req)
	respond(w, info, err)
}

func (s *Server) playbackSwitch(w http.ResponseWriter, r *http.Request) {
	var req playback.SwitchRequest
	if !decode(w, r, &req) {
		return
	}
	caller, err := s.playbackCaller(w, r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	info, err := s.Playback.Switch(r.Context(), caller, r.PathValue("sid"), req)
	respond(w, info, err)
}

// progressBody 是进度上报的请求体。
type progressBody struct {
	PositionMs int64  `json:"positionMs"`
	Paused     bool   `json:"paused"`
	Ended      bool   `json:"ended"`
	DurationMs int64  `json:"durationMs"`
	Subtitle   string `json:"subtitle"`
}

// decodeReport 读进度上报。离开页面时浏览器用 sendBeacon 发出，内容类型是 text/plain，内容同样是 JSON。
func decodeReport(w http.ResponseWriter, r *http.Request) (playback.Report, bool) {
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	if mediaType != "application/json" && mediaType != "text/plain" {
		httpx.WriteError(w, 400, "bad_request", "JSON content required")
		return playback.Report{}, false
	}
	var body progressBody
	if !decodeJSON(w, r, &body, true) {
		return playback.Report{}, false
	}
	if body.PositionMs < 0 || body.DurationMs < 0 || len(body.Subtitle) > 64 {
		httpx.WriteError(w, 400, "bad_request", "invalid progress")
		return playback.Report{}, false
	}
	return playback.Report{PositionMs: body.PositionMs, Paused: body.Paused, Ended: body.Ended, DurationMs: body.DurationMs, Subtitle: body.Subtitle}, true
}

func (s *Server) playbackProgress(w http.ResponseWriter, r *http.Request) {
	report, ok := decodeReport(w, r)
	if !ok {
		return
	}
	owner, err := s.playbackOwner(w, r, false)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	// 每次心跳都复查条目此刻是否还看得到：分类被收回后，播放随即停止。
	visible := func(itemID int64) (bool, error) {
		viewer, err := s.viewer(r)
		if err != nil {
			return false, err
		}
		return s.catalog.CanSee(r.Context(), viewer, itemID)
	}
	done(w, s.Playback.Progress(r.Context(), owner, r.PathValue("sid"), report, visible))
}

func (s *Server) playbackStop(w http.ResponseWriter, r *http.Request) {
	report, ok := decodeReport(w, r)
	if !ok {
		return
	}
	owner, err := s.playbackOwner(w, r, false)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	done(w, s.Playback.Stop(r.Context(), owner, r.PathValue("sid"), report))
}

// stream 包装三个流接口：认出请求者，交给播放服务；出错时输出统一的错误响应。
func (s *Server) stream(w http.ResponseWriter, r *http.Request, serve func(playback.Owner, string) error) {
	owner, err := s.playbackOwner(w, r, false)
	if err == nil {
		err = serve(owner, r.PathValue("sid"))
	}
	if err != nil {
		httpx.ErrorResponse(w, err)
	}
}

func (s *Server) streamFile(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, func(owner playback.Owner, sid string) error { return s.Playback.ServeFile(w, r, owner, sid) })
}

func (s *Server) streamProxy(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, func(owner playback.Owner, sid string) error { return s.Playback.ServeProxy(w, r, owner, sid) })
}

func (s *Server) streamRelayHLS(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, func(owner playback.Owner, sid string) error {
		return s.Playback.ServeRelayHLS(w, r, owner, sid, r.PathValue("name"))
	})
}

func (s *Server) streamHLS(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, func(owner playback.Owner, sid string) error {
		return s.Playback.ServeHLS(w, r, owner, sid, r.PathValue("generation"), r.PathValue("name"))
	})
}

func (s *Server) streamStatus(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, func(owner playback.Owner, sid string) error {
		status, err := s.Playback.Status(owner, sid)
		if err == nil {
			w.Header().Set("Cache-Control", "no-store")
			httpx.WriteJSON(w, http.StatusOK, status)
		}
		return err
	})
}

func (s *Server) streamSubtitle(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, func(owner playback.Owner, sid string) error {
		return s.Playback.ServeSubtitle(w, r, owner, sid, r.PathValue("name"))
	})
}

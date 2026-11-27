package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/mmyysnd/CineSail/internal/activity"
	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/playback"
	"github.com/mmyysnd/CineSail/internal/sysinfo"
	"github.com/mmyysnd/CineSail/internal/tasks"
)

// 概览页一次取多少：最近活动 8 条、最近入库 12 个（见 docs/05-api.md 第 10.1 节）。
const (
	overviewActivity = 8
	overviewRecent   = 12
)

func (s *Server) registerConsole(router *httpx.Router) {
	router.Handle("GET /api/console/overview", httpx.Admin, s.overview)
	router.Handle("GET /api/console/overview/live", httpx.Admin, s.overviewLive)
	router.Handle("GET /api/console/activity", httpx.Admin, s.activityLog)
	router.Handle("DELETE /api/console/playback/{sid}", httpx.Admin, s.terminatePlayback)
	router.Handle("POST /api/console/tasks/{name}/run", httpx.Admin, s.runTask)
}

// record 写一条活动；写不成只记进程日志，不影响正在做的事。
func (s *Server) record(ctx context.Context, level, event string, params map[string]any, userID int64) {
	if err := s.Activity.Record(ctx, level, event, params, userID); err != nil {
		slog.Warn("record activity", "event", event, "err", err)
	}
}

// activityEntries 读一页活动，并把参数里的分类编号换成现在的名称（分类已移除时没有名称）。
func (s *Server) activityEntries(ctx context.Context, offset, limit int) ([]activity.Entry, int, error) {
	entries, total, err := s.Activity.List(ctx, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	var names map[int64]string
	for i := range entries {
		id, ok := entries[i].Params["libraryId"].(float64)
		if !ok {
			continue
		}
		if names == nil {
			if names, err = s.catalog.Names(ctx); err != nil {
				return nil, 0, err
			}
		}
		if name, found := names[int64(id)]; found {
			entries[i].Params["libraryName"] = name
		}
	}
	return entries, total, nil
}

func (s *Server) taskStates() []tasks.State {
	if s.Tasks == nil {
		return []tasks.State{}
	}
	return s.Tasks.States()
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	totals, err := s.catalog.Totals(ctx, time.Now())
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	libraries, err := s.catalog.List(ctx)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	entries, _, err := s.activityEntries(ctx, 0, overviewActivity)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	recent, err := s.catalog.RecentlyAdded(ctx, overviewRecent)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{
		"version": s.Version, "startedAt": s.Started.Unix(),
		"stats": totals, "libraries": libraries, "tasks": s.taskStates(), "activity": entries, "recent": recent,
	})
}

// sessionUser 是正在播放的人。访客没有这一项。
type sessionUser struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

type liveSession struct {
	playback.SessionInfo
	User *sessionUser `json:"user,omitempty"`
}

// liveSessions 给正在播放的会话补上账户名。
func (s *Server) liveSessions(ctx context.Context) ([]liveSession, error) {
	sessions := s.Playback.Sessions()
	list := make([]liveSession, len(sessions))
	ids := []string{}
	seen := map[int64]bool{}
	for i, info := range sessions {
		list[i].SessionInfo = info
		if info.UserID > 0 && !seen[info.UserID] {
			seen[info.UserID] = true
			ids = append(ids, "?")
		}
	}
	if len(ids) == 0 {
		return list, nil
	}
	args := make([]any, 0, len(seen))
	for id := range seen {
		args = append(args, id)
	}
	rows, err := s.Database.Read.QueryContext(ctx, "SELECT id,username,display_name FROM users WHERE id IN ("+strings.Join(ids, ",")+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := map[int64]*sessionUser{}
	for rows.Next() {
		user := &sessionUser{}
		if err = rows.Scan(&user.ID, &user.Username, &user.DisplayName); err != nil {
			return nil, err
		}
		users[user.ID] = user
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for i := range list {
		list[i].User = users[list[i].UserID]
	}
	return list, nil
}

// overviewLive 是概览页每 3 秒取一次的实时部分。取它的同时也让系统状态采样继续进行：
// 没有人再来取，60 秒后采样自己停下。
func (s *Server) overviewLive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sessions, err := s.liveSessions(ctx)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	scans, err := s.catalog.ScanStates(ctx)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	cacheDir := s.Deploy.CacheDir
	if cacheDir == "" {
		cacheDir = filepath.Join(s.dataDir(), "cache")
	}
	dataFree, dataErr := s.diskFree(s.dataDir())
	cacheFree, cacheErr := s.diskFree(cacheDir)
	latest, err := s.Activity.LatestID(ctx)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{
		"sessions": sessions, "system": s.System.Status(), "transcode": s.Playback.TranscodeStats(), "scans": scans, "tasks": s.taskStates(),
		"dataDiskLow": dataErr == nil && dataFree < sysinfo.MinDataFree, "cacheDiskLow": cacheErr == nil && cacheFree < sysinfo.MinCacheFree,
		"latestActivityId": latest,
	})
}

func (s *Server) activityLog(w http.ResponseWriter, r *http.Request) {
	offset, limit, ok := pageQuery(w, r)
	if !ok {
		return
	}
	entries, total, err := s.activityEntries(r.Context(), offset, limit)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": entries, "total": total})
}

func (s *Server) terminatePlayback(w http.ResponseWriter, r *http.Request) {
	if !s.Playback.Terminate(r.PathValue("sid")) {
		notFound(w, r)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) runTask(w http.ResponseWriter, r *http.Request) {
	if s.Tasks == nil {
		notFound(w, r)
		return
	}
	state, err := s.Tasks.Trigger(r.PathValue("name"))
	switch {
	case errors.Is(err, tasks.ErrUnknown):
		notFound(w, r)
	case errors.Is(err, tasks.ErrRunning):
		httpx.WriteError(w, 409, "conflict", "task is already running")
	case err != nil:
		httpx.ErrorResponse(w, err)
	default:
		httpx.WriteJSON(w, 200, state)
	}
}

// actor 是发起这次操作的账户编号，记在活动里。
func actor(r *http.Request) int64 {
	if user := auth.UserFromRequest(r); user != nil {
		return user.ID
	}
	return 0
}

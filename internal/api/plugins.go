package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/plugin"
	"github.com/mmyysnd/CineSail/internal/schedule"
)

// 插件管理只有管理员能用（docs/05-api.md 10.4）。浏览器端插件用到的三个接口是"浏览"级别：
// 调用自己的服务端方法、取公开配置与文案；在线搜索字幕另外要求已登录。
const pluginUploadPath = "/api/console/plugins"

func (s *Server) registerPlugins(router *httpx.Router) {
	router.Handle("GET /api/console/plugins", httpx.Admin, s.pluginList)
	router.Handle("POST /api/console/plugins", httpx.Admin, s.pluginUpload)
	router.Handle("PUT /api/console/plugins/order", httpx.Admin, s.pluginOrder)
	router.Handle("GET /api/console/plugins/{id}", httpx.Admin, s.pluginDetail)
	router.Handle("PUT /api/console/plugins/{id}/enabled", httpx.Admin, s.pluginEnable)
	router.Handle("PUT /api/console/plugins/{id}/config", httpx.Admin, s.pluginConfig)
	router.Handle("POST /api/console/plugins/{id}/test", httpx.Admin, s.pluginTest)
	router.Handle("POST /api/console/plugins/{id}/tasks/{task}/run", httpx.Admin, s.pluginTask)
	router.Handle("DELETE /api/console/plugins/{id}", httpx.Admin, s.pluginRemove)
	router.Handle("GET /api/plugins/{id}/context", httpx.Browse, s.pluginContext)
	router.Handle("POST /api/plugins/{id}/rpc/{method}", httpx.Browse, s.pluginRPC)
	router.Handle("POST /api/playback/{sid}/subtitles/search", httpx.User, s.subtitleSearch)
	router.Handle("POST /api/playback/{sid}/subtitles/download", httpx.User, s.subtitleDownload)
}

// plugins 返回插件宿主；没有配置时（测试里）插件接口一律按"没有这个插件"回答。
func (s *Server) plugins(w http.ResponseWriter) *plugin.Manager {
	if s.Plugins == nil {
		httpx.WriteError(w, 404, "not_found", "not found")
	}
	return s.Plugins
}

func pluginError(w http.ResponseWriter, err error) {
	var invalid *plugin.PackageError
	var exists *plugin.ExistsError
	switch {
	case errors.As(err, &invalid):
		// 原因是给插件作者看的英文短句，界面原样显示在"无法安装"的说明里。
		httpx.ErrorResponse(w, &httpx.APIError{Status: 422, Code: "plugin_invalid", Message: invalid.Reason})
	case errors.As(err, &exists):
		httpx.ErrorResponse(w, &httpx.APIError{Status: 409, Code: "plugin_exists", Message: "this plugin is already installed", Detail: map[string]any{"id": exists.ID, "current": exists.Current, "next": exists.Next}})
	case errors.Is(err, plugin.ErrDevPlugin):
		httpx.WriteError(w, 409, "plugin_dev", "this plugin is loaded from the development folder")
	case errors.Is(err, plugin.ErrNotFound), errors.Is(err, plugin.ErrNoMethod):
		httpx.WriteError(w, 404, "not_found", "not found")
	case errors.Is(err, plugin.ErrUnavailable):
		httpx.WriteError(w, 409, "plugin_not_running", "the plugin is not running")
	case errors.Is(err, schedule.ErrRunning):
		httpx.WriteError(w, 409, "task_running", "the task is already running")
	default:
		httpx.ErrorResponse(w, err)
	}
}

func (s *Server) pluginList(w http.ResponseWriter, _ *http.Request) {
	m := s.plugins(w)
	if m == nil {
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"plugins": m.List(), "apiVersion": plugin.APIVersion})
}

func (s *Server) pluginDetail(w http.ResponseWriter, r *http.Request) {
	m := s.plugins(w)
	if m == nil {
		return
	}
	full, err := m.Get(r.PathValue("id"))
	if err != nil {
		pluginError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, full)
}

// pluginUpload 接收一个插件包。只做校验与解包，不执行包里的任何代码；装好后默认停用。
// 同标识的插件已经装着时先回答"已存在"，界面向管理员确认后带上 replace 再传一次。
func (s *Server) pluginUpload(w http.ResponseWriter, r *http.Request) {
	m := s.plugins(w)
	if m == nil {
		return
	}
	reader, err := r.MultipartReader()
	if err != nil {
		httpx.WriteError(w, 400, "bad_request", "multipart upload required")
		return
	}
	var data []byte
	replace := r.URL.Query().Get("replace") == "1"
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			tooLarge(w, err)
			return
		}
		if part.FormName() != "file" || data != nil {
			_ = part.Close()
			continue
		}
		data, err = io.ReadAll(io.LimitReader(part, plugin.MaxPackageBytes+1))
		_ = part.Close()
		if err != nil {
			tooLarge(w, err)
			return
		}
	}
	if data == nil {
		httpx.WriteError(w, 400, "bad_request", "file is required")
		return
	}
	if len(data) > plugin.MaxPackageBytes {
		httpx.WriteError(w, 413, "too_large", "plugin package is larger than 20 MB")
		return
	}
	info, err := m.Install(r.Context(), data, replace)
	if err != nil {
		pluginError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, info)
}

func tooLarge(w http.ResponseWriter, err error) {
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		httpx.WriteError(w, 413, "too_large", "plugin package is larger than 20 MB")
		return
	}
	httpx.WriteError(w, 400, "bad_request", "upload could not be read")
}

func (s *Server) pluginEnable(w http.ResponseWriter, r *http.Request) {
	m := s.plugins(w)
	if m == nil {
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Enabled == nil {
		httpx.WriteError(w, 400, "bad_request", "enabled is required")
		return
	}
	info, err := m.SetEnabled(r.Context(), r.PathValue("id"), *req.Enabled)
	if err != nil {
		pluginError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, info)
}

type pluginValues struct {
	Values map[string]any `json:"values"`
}

// pluginConfig 保存配置并立即生效。机密项传 null 或不传表示不修改，传空字符串表示清除。
// 校验没通过时不保存，回答里说明哪一项有问题。
func (s *Server) pluginConfig(w http.ResponseWriter, r *http.Request) {
	m := s.plugins(w)
	if m == nil {
		return
	}
	var req pluginValues
	if !decode(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	result, err := m.SaveConfig(r.Context(), id, req.Values)
	if err != nil {
		pluginError(w, err)
		return
	}
	out := map[string]any{"result": result}
	if result.OK {
		if full, err := m.Get(id); err == nil {
			out["plugin"] = full
		}
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Server) pluginTest(w http.ResponseWriter, r *http.Request) {
	m := s.plugins(w)
	if m == nil {
		return
	}
	var req pluginValues
	if !decode(w, r, &req) {
		return
	}
	result, err := m.TestConfig(r.Context(), r.PathValue("id"), req.Values)
	if err != nil {
		pluginError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, result)
}

func (s *Server) pluginTask(w http.ResponseWriter, r *http.Request) {
	m := s.plugins(w)
	if m == nil {
		return
	}
	if err := m.RunTask(r.PathValue("id"), r.PathValue("task")); err != nil {
		pluginError(w, err)
		return
	}
	w.WriteHeader(202)
}

func (s *Server) pluginOrder(w http.ResponseWriter, r *http.Request) {
	m := s.plugins(w)
	if m == nil {
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := m.Reorder(r.Context(), req.IDs); err != nil {
		if errors.Is(err, plugin.ErrBadOrder) {
			httpx.WriteError(w, 400, "bad_request", "ids must list every installed plugin exactly once")
			return
		}
		pluginError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"plugins": m.List()})
}

func (s *Server) pluginRemove(w http.ResponseWriter, r *http.Request) {
	m := s.plugins(w)
	if m == nil {
		return
	}
	if err := m.Uninstall(r.Context(), r.PathValue("id")); err != nil {
		pluginError(w, err)
		return
	}
	w.WriteHeader(204)
}

// pluginContext 给浏览器端插件它需要的内容：标记为公开的配置项与插件自己的文案。机密配置永远不在其中。
func (s *Server) pluginContext(w http.ResponseWriter, r *http.Request) {
	m := s.plugins(w)
	if m == nil {
		return
	}
	context, err := m.Context(r.PathValue("id"))
	if err != nil {
		pluginError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	httpx.WriteJSON(w, 200, context)
}

// pluginRPC 让浏览器端插件调用它自己的服务端方法。每个访问者每分钟最多 120 次。
func (s *Server) pluginRPC(w http.ResponseWriter, r *http.Request) {
	m := s.plugins(w)
	if m == nil {
		return
	}
	caller := plugin.Caller{Role: "guest"}
	key := "ip:" + httpx.Client(r).IP
	if u := auth.UserFromRequest(r); u != nil {
		id := u.ID
		caller.UserID, caller.Role = &id, u.Role
		key = "user:" + strconv.FormatInt(u.ID, 10)
	}
	if retry := s.rpcLimit.Allow(key, 120, time.Minute); retry > 0 {
		httpx.ErrorResponse(w, &httpx.APIError{Status: 429, Code: "rate_limited", Message: "too many plugin calls", RetryAfter: retry})
		return
	}
	var req struct {
		Params json.RawMessage `json:"params"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}
	result, err := m.RPC(r.Context(), r.PathValue("id"), r.PathValue("method"), req.Params, caller)
	var failure *plugin.CallError
	switch {
	case errors.As(err, &failure):
		// 插件自己抛出的错误：说明文字交还给它的浏览器端代码。
		message, _, _ := strings.Cut(failure.Message, "\n")
		httpx.ErrorResponse(w, &httpx.APIError{Status: 502, Code: "plugin_error", Message: message, Detail: map[string]any{"reason": failure.Code}})
	case err != nil:
		pluginError(w, err)
	default:
		httpx.WriteJSON(w, 200, map[string]any{"result": result})
	}
}

func (s *Server) subtitleSearch(w http.ResponseWriter, r *http.Request) {
	owner, err := s.playbackOwner(w, r, false)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	var req struct {
		Languages []string `json:"languages"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}
	if retry := s.rpcLimit.Allow("subs:"+strconv.FormatInt(owner.UserID, 10), 20, time.Minute); retry > 0 {
		httpx.ErrorResponse(w, &httpx.APIError{Status: 429, Code: "rate_limited", Message: "too many subtitle searches", RetryAfter: retry})
		return
	}
	results, err := s.Playback.SearchSubtitles(r.Context(), owner, r.PathValue("sid"), req.Languages)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"results": results})
}

func (s *Server) subtitleDownload(w http.ResponseWriter, r *http.Request) {
	owner, err := s.playbackOwner(w, r, false)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	var req struct {
		Key string `json:"key"`
	}
	if !decode(w, r, &req) {
		return
	}
	track, err := s.Playback.DownloadSubtitle(r.Context(), owner, r.PathValue("sid"), req.Key)
	respond(w, track, err)
}

// Package api 解析请求、调用领域服务并输出统一 JSON 响应。
package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/mmyysnd/CineSail/internal/activity"
	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/images"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/playback"
	"github.com/mmyysnd/CineSail/internal/plugin"
	"github.com/mmyysnd/CineSail/internal/settings"
	"github.com/mmyysnd/CineSail/internal/setup"
	"github.com/mmyysnd/CineSail/internal/sysinfo"
	"github.com/mmyysnd/CineSail/internal/tasks"
)

// Server 提供接口需要的领域服务。
type Server struct {
	Database  *db.DB
	Settings  *settings.Store
	Auth      *auth.Service
	Setup     *setup.Service
	Version   string
	Libraries *library.Service
	Images    *images.Service
	// Playback 管理播放会话；没有配置时（测试里）在第一次建立路由时自动创建。
	Playback *playback.Service
	// Tasks 是自动维护的调度器；没有配置时（测试里）概览里没有维护任务。
	Tasks *tasks.Scheduler
	// System 按需采样系统状态；没有配置时在建立路由时自动创建。
	System *sysinfo.Sampler
	// Activity 是活动日志；没有配置时在建立路由时自动创建。
	Activity *activity.Store
	// Deploy 是部署参数（端口、目录），设置页只读显示；PluginAPI 是插件接口版本。
	Deploy    Deploy
	PluginAPI int
	// Plugins 是插件宿主；没有配置时（测试里）没有任何插件。
	Plugins  *plugin.Manager
	rpcLimit *auth.Limiter
	// UpdateURL 是检查更新查询的地址；为空时用 UpdateSource（测试里换成本地地址）。
	UpdateURL string
	// Started 是程序启动的时间，概览据此显示已运行多久。
	Started    time.Time
	setupLimit *auth.Limiter
	hitLimit   *auth.Limiter
	ffmpegSeen ffmpegCache
	diskFree   func(string) (uint64, error)
	backupLock sync.Mutex
	// catalog 负责前台的条目查询；没有配置分类管理服务时（测试里）只用数据库即可工作。
	catalog *library.Service
}

// Router 为每条接口强制指定级别，在任何业务入口前检查初始化标记。
func (s *Server) Router() *httpx.Router {
	s.setupLimit = auth.NewLimiter()
	s.hitLimit = auth.NewLimiter()
	s.rpcLimit = auth.NewLimiter()
	s.catalog = s.Libraries
	if s.catalog == nil {
		s.catalog = &library.Service{Database: s.Database}
	}
	if s.Playback == nil {
		s.Playback = playback.New(s.catalog, s.Settings)
	}
	if s.System == nil {
		s.System = sysinfo.NewSampler()
	}
	if s.diskFree == nil {
		s.diskFree = sysinfo.DiskFree
	}
	if s.Activity == nil {
		s.Activity = activity.New(s.Database)
	}
	if s.Started.IsZero() {
		s.Started = time.Now()
	}
	router := httpx.NewRouter(func(level httpx.Access, w http.ResponseWriter, r *http.Request) bool {
		path := r.URL.Path
		if path != "/api/health" {
			done, err := s.Setup.Done(r.Context())
			if err != nil {
				httpx.ErrorResponse(w, err)
				return false
			}
			isSetup := path == "/api/setup" || strings.HasPrefix(path, "/api/setup/")
			if done && isSetup {
				httpx.WriteError(w, 403, "setup_closed", "setup is permanently closed")
				return false
			}
			if !done && path != "/api/bootstrap" && !isSetup {
				httpx.WriteError(w, 403, "forbidden", "setup required")
				return false
			}
			if isSetup {
				if retry := s.setupLimit.Allow(httpx.Client(r).IP, 10, time.Minute); retry > 0 {
					httpx.ErrorResponse(w, &httpx.APIError{Status: 429, Code: "rate_limited", Message: "too many setup requests", RetryAfter: retry})
					return false
				}
			}
		}
		return httpx.Authorize(level, w, r) && limitBody(w, r)
	})
	router.Handle("GET /api/health", httpx.Public, health)
	router.Handle("GET /api/bootstrap", httpx.Public, s.bootstrap)
	router.Handle("GET /api/setup/browse", httpx.Public, s.browse)
	router.Handle("POST /api/setup/check-path", httpx.Public, s.checkPath)
	router.Handle("POST /api/setup", httpx.Public, s.completeSetup)
	router.Handle("/api/setup", httpx.Public, notFound)
	router.Handle("/api/setup/", httpx.Public, notFound)
	router.Handle("POST /api/auth/login", httpx.Public, s.login)
	router.Handle("POST /api/auth/register", httpx.Public, s.register)
	router.Handle("POST /api/auth/logout", httpx.User, s.logout)
	router.Handle("POST /api/auth/password", httpx.User, s.password)
	s.registerLibraries(router)
	s.registerBrowse(router)
	s.registerSearch(router)
	s.registerImages(router)
	s.registerWall(router)
	s.registerPlayback(router)
	s.registerConsole(router)
	s.registerUsers(router)
	s.registerSettings(router)
	s.registerPlugins(router)
	router.Handle("/api/", httpx.Public, notFound)
	return router
}

func health(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteError(w, http.StatusNotFound, "not_found", "not found")
}

const maxJSONBody = 1 << 20

func limitBody(w http.ResponseWriter, r *http.Request) bool {
	if r.Body == nil || r.Body == http.NoBody {
		return true
	}
	// 插件包上传是唯一的大请求：上限 20 MB（另留一点给表单的边界与字段）。
	if r.Method == http.MethodPost && r.URL.Path == pluginUploadPath {
		limit := int64(plugin.MaxPackageBytes + 64<<10)
		if r.ContentLength > limit {
			httpx.WriteError(w, 413, "too_large", "plugin package is larger than 20 MB")
			return false
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		return true
	}
	if r.ContentLength > maxJSONBody {
		httpx.WriteError(w, 413, "too_large", "request too large")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	if r.ContentLength < 0 {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return invalidBody(w, err)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	return true
}

func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	if mediaType := strings.Split(r.Header.Get("Content-Type"), ";")[0]; !strings.EqualFold(strings.TrimSpace(mediaType), "application/json") {
		httpx.WriteError(w, 400, "bad_request", "JSON content type required")
		return false
	}
	return decodeJSON(w, r, value, false)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, value any, allowEmpty bool) bool {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	err := decoder.Decode(value)
	if allowEmpty && errors.Is(err, io.EOF) {
		return true
	}
	if err == nil {
		var extra any
		err = decoder.Decode(&extra)
		if errors.Is(err, io.EOF) {
			return true
		}
	}
	return invalidBody(w, err)
}

func invalidBody(w http.ResponseWriter, err error) bool {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		httpx.WriteError(w, 413, "too_large", "request too large")
	} else {
		httpx.WriteError(w, 400, "bad_request", "invalid JSON request")
	}
	return false
}

func (s *Server) bootstrap(w http.ResponseWriter, r *http.Request) {
	done, err := s.Setup.Done(r.Context())
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	u := auth.UserFromRequest(r)
	identity := httpx.RequestIdentity(r)
	canBrowse := done && identity.CanBrowse && !identity.MustChangePassword
	libraries := []library.Ref{}
	if canBrowse {
		viewer, err := s.viewer(r)
		if err != nil {
			httpx.ErrorResponse(w, err)
			return
		}
		libraries = viewer.Libraries
	}
	// 浏览器端插件只交给能浏览网站的访问者。
	plugins := []plugin.BrowserPlugin{}
	if canBrowse {
		plugins = s.Plugins.Browser()
	}
	httpx.WriteJSON(w, 200, map[string]any{"setupDone": done, "site": map[string]any{"name": s.Settings.GetString("site.name"), "language": s.Settings.GetString("site.language"), "theme": s.Settings.GetString("site.theme"), "version": s.Version}, "access": map[string]bool{"guest": s.Settings.GetBool("access.guest"), "registration": s.Settings.GetBool("access.registration")}, "user": u, "canBrowse": canBrowse, "libraries": libraries, "plugins": plugins})
}

func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	result, err := setup.Browse(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, result)
}
func (s *Server) checkPath(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if !decode(w, r, &req) {
		return
	}
	result, err := setup.CheckPath(r.Context(), req.Path)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, result)
}
func (s *Server) completeSetup(w http.ResponseWriter, r *http.Request) {
	var req setup.Request
	if !decode(w, r, &req) {
		return
	}
	session, err := s.Setup.Complete(r.Context(), req, httpx.Client(r).IP, r.UserAgent())
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	auth.SetSessionCookie(w, r, session)
	user, err := s.Auth.User(r.Context(), session.UserID)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"setupDone": true, "user": user})
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Remember bool   `json:"remember"`
	}
	if !decode(w, r, &req) {
		return
	}
	u, session, err := s.Auth.Login(r.Context(), strings.TrimSpace(req.Username), req.Password, req.Remember, httpx.Client(r).IP, r.UserAgent())
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	auth.SetSessionCookie(w, r, session)
	httpx.WriteJSON(w, 200, map[string]any{"user": u})
}
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
		Password    string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	u, session, err := s.Auth.Register(r.Context(), strings.TrimSpace(req.Username), strings.TrimSpace(req.DisplayName), req.Password, httpx.Client(r).IP, r.UserAgent())
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	auth.SetSessionCookie(w, r, session)
	httpx.WriteJSON(w, 200, map[string]any{"user": u})
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	session := auth.SessionFromRequest(r)
	if session == nil {
		httpx.WriteError(w, 401, "unauthorized", "authentication required")
		return
	}
	if err := s.Auth.Logout(r.Context(), session.ID); err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	auth.ClearSessionCookie(w, r)
	w.WriteHeader(204)
}
func (s *Server) password(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"current"`
		Next    string `json:"next"`
	}
	if !decode(w, r, &req) {
		return
	}
	session := auth.SessionFromRequest(r)
	if session == nil {
		httpx.WriteError(w, 401, "unauthorized", "authentication required")
		return
	}
	if err := s.Auth.ChangePassword(r.Context(), session.UserID, session.ID, req.Current, req.Next); err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	w.WriteHeader(204)
}

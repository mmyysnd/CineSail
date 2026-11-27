package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/media"
	"github.com/mmyysnd/CineSail/internal/settings"
	"github.com/mmyysnd/CineSail/internal/sysinfo"
)

// Deploy 是部署时决定、运行中不能改的参数；后台只读显示。
type Deploy struct {
	Port     int
	DataDir  string
	CacheDir string
}

// UpdateSource 是"检查更新"查询的地址：GitHub 上最新的正式发行版。
const UpdateSource = "https://api.github.com/repos/mmyysnd/CineSail/releases/latest"

// minBackupFree：数据目录所在磁盘剩余空间不足这个数时不做备份（与自动备份相同）。
const minBackupFree = 200 << 20

// editableSettings 是后台设置页可以修改的设置，以及各自属于哪个模块（活动记录里写"改了哪一块"）。
// 初始化标记、访客播放设置、检查更新的结果不在这里：它们各有自己的入口。
var editableSettings = map[string]string{
	"site.name": "site", "site.language": "site", "site.theme": "site",
	"access.guest": "access", "access.registration": "access", "access.session_days": "access",
	"transcode.hwaccel": "transcode", "transcode.max_video": "transcode", "transcode.cache_limit_gb": "transcode", "transcode.idle_release": "transcode",
	"network.proxy_concurrency": "network", "network.trusted_proxies": "network",
	"backup.enabled": "maintenance", "backup.time": "maintenance", "backup.keep": "maintenance",
	"history.retention_days": "maintenance", "scan.daily_time": "maintenance",
}

// 设置与维护的管理接口，见 docs/05-api.md 第 10.5 节。
func (s *Server) registerSettings(router *httpx.Router) {
	router.Handle("GET /api/console/settings", httpx.Admin, s.getSettings)
	router.Handle("PATCH /api/console/settings", httpx.Admin, s.patchSettings)
	router.Handle("GET /api/console/about", httpx.Admin, s.about)
	router.Handle("POST /api/console/update-check", httpx.Admin, s.updateCheck)
	router.Handle("GET /api/console/backups", httpx.Admin, s.listBackups)
	router.Handle("POST /api/console/backups", httpx.Admin, s.createBackup)
}

func absolute(path string) string {
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

func (s *Server) dataDir() string {
	if s.Deploy.DataDir != "" {
		return absolute(s.Deploy.DataDir)
	}
	return absolute(s.Database.DataDir)
}

func (s *Server) settingsBody(r *http.Request) map[string]any {
	values := map[string]json.RawMessage{}
	for key := range editableSettings {
		values[key] = s.Settings.Get(key)
	}
	client := httpx.Client(r)
	return map[string]any{
		"values": values,
		"info": map[string]any{
			"port": s.Deploy.Port, "dataDir": s.dataDir(), "cacheDir": absolute(s.Deploy.CacheDir), "backupDir": filepath.Join(s.dataDir(), "backups"),
			"hardware": s.Playback.Hardware(),
			// 本次请求被识别成什么：管理员据此确认反向代理配置正确。
			"client": map[string]any{"ip": client.IP, "proto": client.Proto, "viaProxy": forwardedByProxy(r, client)},
		},
	}
}

// forwardedByProxy 判断这次请求是不是真的由受信任的反向代理转来的：对端在受信任名单里，并且带着转发头。
// 在服务器本机直接打开不算——127.0.0.1 默认就在名单里，但它没有经过谁转发。
func forwardedByProxy(r *http.Request, client httpx.ClientInfo) bool {
	if !client.TrustedProxy {
		return false
	}
	for _, name := range []string{"X-Forwarded-For", "X-Real-IP", "Forwarded", "X-Forwarded-Proto", "X-Forwarded-Host"} {
		if r.Header.Get(name) != "" {
			return true
		}
	}
	return false
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, 200, s.settingsBody(r))
}

// applySettings 校验并保存一组设置，记下活动。失败时已经写好响应并返回假。
func (s *Server) applySettings(w http.ResponseWriter, r *http.Request, values map[string]any) bool {
	changed, err := s.Settings.Update(r.Context(), values)
	var invalid *settings.InvalidError
	if errors.As(err, &invalid) {
		fields := map[string]string{}
		for _, key := range invalid.Keys {
			fields[key] = "invalid"
		}
		httpx.ErrorResponse(w, &httpx.APIError{Status: 400, Code: "validation", Message: "invalid settings", Fields: fields})
		return false
	}
	if err != nil {
		httpx.ErrorResponse(w, err)
		return false
	}
	seen := map[string]bool{}
	sections := []string{}
	for _, key := range changed {
		switch key {
		case "access.guest":
			// 访客观看的开关单独记一条，写明是开了还是关了。
			s.record(r.Context(), "info", "guest.changed", map[string]any{"enabled": s.Settings.GetBool("access.guest")}, actor(r))
		case "guest.policy":
			if !seen["guest"] {
				seen["guest"] = true
				sections = append(sections, "guest")
			}
		default:
			if section := editableSettings[key]; section != "" && !seen[section] {
				seen[section] = true
				sections = append(sections, section)
			}
		}
	}
	if len(sections) > 0 {
		sort.Strings(sections)
		s.record(r.Context(), "info", "settings.changed", map[string]any{"sections": sections}, actor(r))
	}
	return true
}

func (s *Server) patchSettings(w http.ResponseWriter, r *http.Request) {
	var req map[string]json.RawMessage
	if !decode(w, r, &req) {
		return
	}
	if len(req) == 0 {
		httpx.WriteError(w, 400, "bad_request", "no settings given")
		return
	}
	values := make(map[string]any, len(req))
	fields := map[string]string{}
	for key, raw := range req {
		if _, ok := editableSettings[key]; !ok {
			fields[key] = "unknown"
			continue
		}
		values[key] = raw
	}
	if len(fields) > 0 {
		httpx.ErrorResponse(w, &httpx.APIError{Status: 400, Code: "validation", Message: "invalid settings", Fields: fields})
		return
	}
	if !s.applySettings(w, r, values) {
		return
	}
	httpx.WriteJSON(w, 200, s.settingsBody(r))
}

// ── 关于

// ffmpegInfo 是"关于"里 FFmpeg 的一行。
type ffmpegInfo struct {
	Found   bool   `json:"found"`
	Version string `json:"version,omitempty"`
	Path    string `json:"path,omitempty"`
	// Outdated 表示版本低于 6.1：照常使用，但提醒管理员升级。
	Outdated bool `json:"outdated"`
}

// ffmpegCache 记着查过的 FFmpeg 版本：路径不变就不必每次打开设置页都启动一次进程。
type ffmpegCache struct {
	mu   sync.Mutex
	path string
	info ffmpegInfo
	done bool
}

var versionNumbers = regexp.MustCompile(`^[^0-9]*([0-9]+)(?:\.([0-9]+))?(?:\.([0-9]+))?`)

// versionParts 取出版本号开头的三段数字（"v7.1.1-Jellyfin" → 7,1,1）；认不出时 ok 为假。
func versionParts(version string) (parts [3]int, ok bool) {
	match := versionNumbers.FindStringSubmatch(strings.TrimSpace(version))
	if match == nil {
		return parts, false
	}
	for i := range parts {
		if match[i+1] != "" {
			n, err := strconv.Atoi(match[i+1])
			if err != nil {
				return parts, false
			}
			parts[i] = n
		}
	}
	return parts, true
}

// newerVersion 判断 latest 是否比 current 新。认不出的版本号一律不算新。
func newerVersion(latest, current string) bool {
	a, okA := versionParts(latest)
	b, okB := versionParts(current)
	if !okA || !okB {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func (s *Server) ffmpeg(ctx context.Context) ffmpegInfo {
	path := s.Playback.FFmpeg()
	s.ffmpegSeen.mu.Lock()
	defer s.ffmpegSeen.mu.Unlock()
	if s.ffmpegSeen.done && s.ffmpegSeen.path == path {
		return s.ffmpegSeen.info
	}
	info := ffmpegInfo{}
	if path != "" {
		info.Found, info.Path = true, path
		probe, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if version, err := media.FFmpegVersion(probe, path); err == nil {
			info.Version = version
			// 以日期命名的开发版认不出主版本号，不提醒。
			if parts, ok := versionParts(version); ok && parts[0] < 1000 {
				info.Outdated = parts[0] < 6 || parts[0] == 6 && parts[1] < 1
			}
		} else if ctx.Err() != nil {
			return info
		}
	}
	s.ffmpegSeen.path, s.ffmpegSeen.info, s.ffmpegSeen.done = path, info, true
	return info
}

// updateResult 是一次检查更新的结果，也是保存在 update.last_check 里的内容。
type updateResult struct {
	Current string `json:"current"`
	// Latest 为空表示仓库里还没有正式发行版。
	Latest    string `json:"latest"`
	HasUpdate bool   `json:"hasUpdate"`
	URL       string `json:"url,omitempty"`
	CheckedAt int64  `json:"checkedAt"`
}

func (s *Server) lastUpdateCheck() *updateResult {
	var result updateResult
	if raw := s.Settings.Get("update.last_check"); len(raw) == 0 || json.Unmarshal(raw, &result) != nil || result.CheckedAt == 0 {
		return nil
	}
	// 程序升级之后，按现在的版本重新判断上一次查到的结果。
	result.Current = s.Version
	result.HasUpdate = newerVersion(result.Latest, s.Version)
	return &result
}

func (s *Server) about(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, 200, map[string]any{
		"version": s.Version, "pluginApi": s.PluginAPI, "ffmpeg": s.ffmpeg(r.Context()),
		"dataDir": s.dataDir(), "cacheDir": absolute(s.Deploy.CacheDir),
		"platform": runtime.GOOS + "/" + runtime.GOARCH, "update": s.lastUpdateCheck(),
	})
}

func updateUnreachable() error {
	return &httpx.APIError{Status: 502, Code: "update_unreachable", Message: "cannot reach the update server"}
}

// updateCheck 只在管理员点击"检查更新"时执行：程序从不主动联网。只读取最新版本号，不下载、不升级。
func (s *Server) updateCheck(w http.ResponseWriter, r *http.Request) {
	source := s.UpdateURL
	if source == "" {
		source = UpdateSource
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "CineSail")
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		httpx.ErrorResponse(w, updateUnreachable())
		return
	}
	defer response.Body.Close()
	result := updateResult{Current: s.Version, CheckedAt: time.Now().Unix()}
	switch {
	case response.StatusCode == http.StatusNotFound:
		// 仓库里还没有正式发行版。
	case response.StatusCode != http.StatusOK:
		httpx.ErrorResponse(w, updateUnreachable())
		return
	default:
		var release struct {
			TagName string `json:"tag_name"`
			HTMLURL string `json:"html_url"`
		}
		if err = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&release); err != nil {
			httpx.ErrorResponse(w, updateUnreachable())
			return
		}
		if _, ok := versionParts(release.TagName); !ok || len(release.TagName) > 64 {
			httpx.ErrorResponse(w, updateUnreachable())
			return
		}
		result.Latest = strings.TrimPrefix(release.TagName, "v")
		result.HasUpdate = newerVersion(result.Latest, s.Version)
		// 只保留指向发行页面的 https 地址。
		if strings.HasPrefix(release.HTMLURL, "https://github.com/") && len(release.HTMLURL) <= 300 {
			result.URL = release.HTMLURL
		}
	}
	if err = s.Settings.Set(r.Context(), "update.last_check", result); err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, result)
}

// ── 备份

func (s *Server) backupsBody() (map[string]any, error) {
	files, err := s.Database.Backups()
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": files, "total": len(files), "dir": filepath.Join(s.dataDir(), "backups")}, nil
}

func (s *Server) listBackups(w http.ResponseWriter, _ *http.Request) {
	body, err := s.backupsBody()
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, body)
}

// createBackup 立即做一份手动备份。手动备份不参与自动备份的份数计算，自己最多保留 5 份。
func (s *Server) createBackup(w http.ResponseWriter, r *http.Request) {
	if !s.backupLock.TryLock() {
		httpx.WriteError(w, 409, "conflict", "a backup is already running")
		return
	}
	defer s.backupLock.Unlock()
	if free, err := sysinfo.DiskFree(s.Database.DataDir); err == nil && free < minBackupFree {
		httpx.ErrorResponse(w, &httpx.APIError{Status: 507, Code: "disk_low", Message: "not enough space on the data volume"})
		return
	}
	path, err := s.Database.Backup(r.Context(), "", "manual")
	if err != nil && path == "" {
		httpx.ErrorResponse(w, fmt.Errorf("manual backup: %w", err))
		return
	}
	body, err := s.backupsBody()
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	body["created"] = filepath.Base(path)
	httpx.WriteJSON(w, 200, body)
}

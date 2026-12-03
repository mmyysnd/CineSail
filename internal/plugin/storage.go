package plugin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 存储配额，见 plugin-spec 5.3。
const (
	storageQuota    = 10 << 20
	storageMaxValue = 256 << 10
)

type storageError struct{ code, message string }

func (e *storageError) Error() string { return e.message }

func (m *Manager) storageGet(ctx context.Context, id, key string) (string, bool, error) {
	var value string
	err := m.opts.Database.Read.QueryRowContext(ctx, "SELECT value FROM plugin_storage WHERE plugin_id=? AND key=? AND (expires_at IS NULL OR expires_at>?)", id, key, time.Now().Unix()).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return value, err == nil, err
}

func (m *Manager) storageSet(ctx context.Context, id, key, value string, expires int64) error {
	if len(value) > storageMaxValue {
		return &storageError{"E_TOO_LARGE", "a stored value cannot exceed 256 KB"}
	}
	tx, err := m.opts.Database.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	usage := func() (int64, error) {
		var used int64
		err := tx.QueryRowContext(ctx, "SELECT coalesce(sum(length(CAST(key AS BLOB))+length(CAST(value AS BLOB))),0) FROM plugin_storage WHERE plugin_id=? AND key<>?", id, key).Scan(&used)
		return used, err
	}
	need := int64(len(key) + len(value))
	used, err := usage()
	if err != nil {
		return err
	}
	if used+need > storageQuota {
		// 先清掉已经过期的；缓存写入时再从最早过期的开始腾地方。
		if _, err = tx.ExecContext(ctx, "DELETE FROM plugin_storage WHERE plugin_id=? AND expires_at IS NOT NULL AND expires_at<=?", id, now); err != nil {
			return err
		}
		if used, err = usage(); err != nil {
			return err
		}
		for expires > 0 && used+need > storageQuota {
			result, err := tx.ExecContext(ctx, "DELETE FROM plugin_storage WHERE plugin_id=? AND key IN (SELECT key FROM plugin_storage WHERE plugin_id=? AND expires_at IS NOT NULL AND key<>? ORDER BY expires_at LIMIT 20)", id, id, key)
			if err != nil {
				return err
			}
			if n, _ := result.RowsAffected(); n == 0 {
				break
			}
			if used, err = usage(); err != nil {
				return err
			}
		}
		if used+need > storageQuota {
			return &storageError{"E_QUOTA", "the plugin's 10 MB storage quota is full"}
		}
	}
	var expiry any
	if expires > 0 {
		expiry = expires
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO plugin_storage(plugin_id,key,value,expires_at) VALUES(?,?,?,?) ON CONFLICT(plugin_id,key) DO UPDATE SET value=excluded.value,expires_at=excluded.expires_at", id, key, value, expiry); err != nil {
		return err
	}
	return tx.Commit()
}

func (m *Manager) storageDelete(ctx context.Context, id, key string) error {
	_, err := m.opts.Database.Write.ExecContext(ctx, "DELETE FROM plugin_storage WHERE plugin_id=? AND key=?", id, key)
	return err
}

// ClearCache 清掉这些插件放在 cs.cache 里的全部内容，cs.storage 里的不动。
// 管理员"重新读取全部信息"时使用：缓存着的查询结果不清掉，重新刮削拿到的还是旧答案。
func (m *Manager) ClearCache(ctx context.Context, ids []string) error {
	if m == nil {
		return nil
	}
	for _, id := range ids {
		if _, err := m.opts.Database.Write.ExecContext(ctx, "DELETE FROM plugin_storage WHERE plugin_id=? AND substr(key,1,2)='c:'", id); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) storageKeys(ctx context.Context, id, prefix string) ([]string, error) {
	rows, err := m.opts.Database.Read.QueryContext(ctx, "SELECT key FROM plugin_storage WHERE plugin_id=? AND substr(key,1,?)=? AND expires_at IS NULL ORDER BY key", id, len([]rune(prefix)), prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []string{}
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, strings.TrimPrefix(key, "s:"))
	}
	return keys, rows.Err()
}

// ---- cs.library ----

// LibraryItem 是插件能看到的条目信息：没有文件路径，没有任何用户数据。
type LibraryItem struct {
	ID            int64             `json:"id"`
	Type          string            `json:"type"`
	LibraryID     int64             `json:"libraryId"`
	Title         string            `json:"title"`
	OriginalTitle string            `json:"originalTitle,omitempty"`
	Year          int               `json:"year,omitempty"`
	ExternalIDs   map[string]string `json:"externalIds"`
	SeriesID      int64             `json:"seriesId,omitempty"`
	SeasonNumber  *int              `json:"seasonNumber,omitempty"`
	EpisodeNumber *int              `json:"episodeNumber,omitempty"`
	HasPoster     bool              `json:"hasPoster"`
	HasBackdrop   bool              `json:"hasBackdrop"`
	HasOverview   bool              `json:"hasOverview"`
}

type libraryQuery struct {
	LibraryID int64  `json:"libraryId"`
	Type      string `json:"type"`
	Missing   string `json:"missing"`
	Offset    int    `json:"offset"`
	Limit     int    `json:"limit"`
}

const libraryColumns = "id,type,library_id,title,coalesce(original_title,''),coalesce(year,0),coalesce(external_ids,''),coalesce(series_id,0),season_number,episode_number,coalesce(poster,'')<>'',coalesce(backdrop,'')<>'',coalesce(overview,'')<>''"

type scanner interface{ Scan(...any) error }

func scanLibraryItem(row scanner) (*LibraryItem, error) {
	item := &LibraryItem{ExternalIDs: map[string]string{}}
	var ids string
	var season, episode sql.NullInt64
	if err := row.Scan(&item.ID, &item.Type, &item.LibraryID, &item.Title, &item.OriginalTitle, &item.Year, &ids, &item.SeriesID, &season, &episode, &item.HasPoster, &item.HasBackdrop, &item.HasOverview); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(ids), &item.ExternalIDs)
	if item.ExternalIDs == nil {
		item.ExternalIDs = map[string]string{}
	}
	if season.Valid && (item.Type == "season" || item.Type == "episode") {
		n := int(season.Int64)
		item.SeasonNumber = &n
	}
	if episode.Valid && item.Type == "episode" {
		n := int(episode.Int64)
		item.EpisodeNumber = &n
	}
	return item, nil
}

func (m *Manager) libraryItem(ctx context.Context, id int64) (*LibraryItem, error) {
	item, err := scanLibraryItem(m.opts.Database.Read.QueryRowContext(ctx, "SELECT "+libraryColumns+" FROM items WHERE id=? AND missing_since IS NULL", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return item, err
}

func (m *Manager) libraryList(ctx context.Context, q libraryQuery) ([]*LibraryItem, int, error) {
	where, args := []string{"missing_since IS NULL"}, []any{}
	if q.LibraryID != 0 {
		where, args = append(where, "library_id=?"), append(args, q.LibraryID)
	}
	if q.Type != "" {
		if !containsString([]string{"movie", "series", "episode", "video"}, q.Type) {
			return nil, 0, &storageError{"E_INVALID", "unknown item type"}
		}
		where, args = append(where, "type=?"), append(args, q.Type)
	}
	switch q.Missing {
	case "":
	case "poster", "backdrop", "overview":
		where = append(where, "coalesce("+q.Missing+",'')=''")
	case "externalIds":
		where = append(where, "coalesce(external_ids,'') IN ('','{}','null')")
	default:
		return nil, 0, &storageError{"E_INVALID", "unknown value for missing"}
	}
	if q.Offset < 0 || q.Limit < 0 {
		return nil, 0, &storageError{"E_INVALID", "offset and limit cannot be negative"}
	}
	if q.Limit == 0 || q.Limit > 200 {
		q.Limit = 200
	}
	condition := strings.Join(where, " AND ")
	var total int
	if err := m.opts.Database.Read.QueryRowContext(ctx, "SELECT count(*) FROM items WHERE "+condition, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := m.opts.Database.Read.QueryContext(ctx, "SELECT "+libraryColumns+" FROM items WHERE "+condition+" ORDER BY id LIMIT ? OFFSET ?", append(args, q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []*LibraryItem{}
	for rows.Next() {
		item, err := scanLibraryItem(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}

// ---- 给后台与浏览器的信息 ----

// Info 是插件卡片上的内容。
type Info struct {
	ID          string   `json:"id"`
	Name        Text     `json:"name"`
	Version     string   `json:"version"`
	Description Text     `json:"description,omitempty"`
	Author      string   `json:"author,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	Provides    []string `json:"provides"`
	Enabled     bool     `json:"enabled"`
	Status      string   `json:"status"`
	Detail      *Detail  `json:"detail,omitempty"`
	// LastError 是最近一次调用失败的说明（插件仍在运行时显示在卡片上）。
	LastError   string `json:"lastError,omitempty"`
	LastErrorAt int64  `json:"lastErrorAt,omitempty"`
	Dev         bool   `json:"dev"`
	HasConfig   bool   `json:"hasConfig"`
	InstalledAt int64  `json:"installedAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

// NetworkRule 是"此插件可以访问"里的一行。
type NetworkRule struct {
	// Kind 取 host / wildcard / config / any。
	Kind string `json:"kind"`
	Host string `json:"host,omitempty"`
	// Key 是 config 规则对应的配置项。
	Key string `json:"key,omitempty"`
}

// TaskInfo 是插件声明的一个定时任务及其状态。
type TaskInfo struct {
	ID             string       `json:"id"`
	Name           Text         `json:"name"`
	Schedule       TaskSchedule `json:"schedule"`
	Running        bool         `json:"running"`
	LastStartedAt  int64        `json:"lastStartedAt,omitempty"`
	LastFinishedAt int64        `json:"lastFinishedAt,omitempty"`
	LastStatus     string       `json:"lastStatus,omitempty"`
	Message        string       `json:"message,omitempty"`
	NextRunAt      int64        `json:"nextRunAt,omitempty"`
}

// Full 是插件抽屉里的全部内容。机密配置项的值不返回，只说明是否已设置。
type Full struct {
	Info
	APIVersion    int             `json:"apiVersion"`
	MinAppVersion string          `json:"minAppVersion,omitempty"`
	Homepage      string          `json:"homepage,omitempty"`
	License       string          `json:"license,omitempty"`
	Fields        []Field         `json:"fields"`
	Values        map[string]any  `json:"values"`
	Secrets       map[string]bool `json:"secrets"`
	CanTest       bool            `json:"canTest"`
	Network       []NetworkRule   `json:"network"`
	Library       bool            `json:"library"`
	Events        []string        `json:"events"`
	Tasks         []TaskInfo      `json:"tasks"`
	Readme        string          `json:"readme,omitempty"`
}

func (m *Manager) info(r *record) Info {
	m.mu.RLock()
	defer m.mu.RUnlock()
	info := Info{ID: r.id, Name: r.manifest.Name, Version: r.manifest.Version, Description: r.manifest.Description, Author: r.manifest.Author, Provides: r.manifest.Provides, Enabled: r.enabled, Status: r.status, Dev: r.dev, HasConfig: len(r.manifest.Config) > 0, InstalledAt: r.installed, UpdatedAt: r.updated}
	if r.detail.Code != "" {
		detail := r.detail
		info.Detail = &detail
	}
	if r.status == StatusRunning && r.lastError != "" {
		info.LastError, info.LastErrorAt = r.lastError, r.lastErrAt
	}
	if r.manifest.Icon != "" {
		info.Icon = "/plugins/" + r.id + "/icon?v=" + url.QueryEscape(r.manifest.Version)
	}
	return info
}

// List 按顺序返回全部已安装的插件。
func (m *Manager) List() []Info {
	list := []Info{}
	for _, r := range m.ordered() {
		list = append(list, m.info(r))
	}
	return list
}

func (m *Manager) find(id string) *record {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.plugins[id]
}

// canValidate 确认插件是否导出了 validateConfig。安装时不执行代码，所以在第一次需要知道时才加载一次。
func (m *Manager) canValidate(r *record) bool {
	m.mu.RLock()
	known := r.validates
	m.mu.RUnlock()
	if known != nil {
		return *known
	}
	if ok, _ := r.manifest.Compatible(m.version); !ok {
		return false
	}
	u, validates, problem := m.build(r, r.config)
	if problem != nil || validates == nil {
		return false
	}
	u.close()
	m.mu.Lock()
	r.validates = validates
	m.mu.Unlock()
	return *validates
}

// Get 返回一个插件的详情。
func (m *Manager) Get(id string) (Full, error) {
	r := m.find(id)
	if r == nil {
		return Full{}, ErrNotFound
	}
	canTest := m.canValidate(r)
	full := Full{Info: m.info(r), APIVersion: r.manifest.APIVersion, MinAppVersion: r.manifest.MinAppVersion, Homepage: r.manifest.Homepage, License: r.manifest.License, Fields: r.manifest.Config, Values: map[string]any{}, Secrets: map[string]bool{}, CanTest: canTest, Network: []NetworkRule{}, Library: r.manifest.Permissions.Library, Events: r.manifest.Events, Tasks: []TaskInfo{}}
	if full.Fields == nil {
		full.Fields = []Field{}
	}
	if full.Events == nil {
		full.Events = []string{}
	}
	m.mu.RLock()
	config := r.config
	m.mu.RUnlock()
	for _, f := range r.manifest.Config {
		value, ok := config[f.Key]
		if f.Type == "password" {
			full.Secrets[f.Key] = ok && !blank(value)
			continue
		}
		if ok {
			full.Values[f.Key] = value
		}
	}
	for _, rule := range r.manifest.Permissions.Network {
		switch {
		case rule == "*":
			full.Network = append(full.Network, NetworkRule{Kind: "any"})
		case strings.HasPrefix(rule, "config:"):
			key := strings.TrimPrefix(rule, "config:")
			entry := NetworkRule{Kind: "config", Key: key}
			if value, _ := r.manifest.Effective(config)[key].(string); value != "" {
				if !strings.Contains(value, "://") {
					value = "http://" + value
				}
				if parsed, err := url.Parse(value); err == nil {
					entry.Host = parsed.Hostname()
				}
			}
			full.Network = append(full.Network, entry)
		case strings.HasPrefix(rule, "*."):
			full.Network = append(full.Network, NetworkRule{Kind: "wildcard", Host: rule})
		default:
			full.Network = append(full.Network, NetworkRule{Kind: "host", Host: rule})
		}
	}
	for _, task := range r.manifest.Tasks {
		entry := TaskInfo{ID: task.ID, Name: task.Name, Schedule: task.Schedule}
		if m.opts.Scheduler != nil {
			if state, ok := m.opts.Scheduler.State(taskName(r.id, task.ID)); ok {
				entry.Running, entry.LastStartedAt, entry.LastFinishedAt, entry.LastStatus, entry.NextRunAt = state.Running, state.LastStartedAt, state.LastFinishedAt, state.LastStatus, state.NextRunAt
				if message, _ := state.LastDetail["message"].(string); message != "" {
					entry.Message = message
				}
			}
		}
		full.Tasks = append(full.Tasks, entry)
	}
	for _, name := range []string{"README.md", "readme.md", "README.txt", "README"} {
		if raw, err := os.ReadFile(filepath.Join(r.dir, name)); err == nil {
			text := []rune(strings.ToValidUTF8(string(raw), ""))
			if len(text) > 20000 {
				text = text[:20000]
			}
			full.Readme = string(text)
			break
		}
	}
	return full, nil
}

// Validation 是配置校验的结果（plugin-spec 第 10 节）。Fields 的键是配置项的 key。
type Validation struct {
	OK      bool              `json:"ok"`
	Message string            `json:"message,omitempty"`
	Fields  map[string]string `json:"fields,omitempty"`
	// Codes 是宿主自己发现的问题（类型不对、超出范围、太长），界面按代码翻译。
	Codes map[string]string `json:"codes,omitempty"`
}

// merge 把提交的值并进已保存的配置：机密项传 nil 或不传表示不修改；清单里已不存在的项丢弃。
func (r *record) merge(values map[string]any) (map[string]any, map[string]string) {
	next, problems := map[string]any{}, map[string]string{}
	for i := range r.manifest.Config {
		f := &r.manifest.Config[i]
		value, given := values[f.Key]
		if !given || value == nil {
			if old, ok := r.config[f.Key]; ok && (f.Type == "password" || !given) {
				next[f.Key] = old
			}
			continue
		}
		if s, ok := value.(string); ok && s == "" && f.Type != "select" {
			continue
		}
		clean, err := f.coerce(value)
		if err != nil {
			problems[f.Key] = err.Error()
			continue
		}
		next[f.Key] = clean
	}
	return next, problems
}

// check 用给定的配置调用插件的 validateConfig；插件没有导出它时直接通过。
func (m *Manager) check(ctx context.Context, r *record, config map[string]any) Validation {
	if !m.canValidate(r) {
		return Validation{OK: true}
	}
	u, _, problem := m.build(r, config)
	if problem != nil {
		return Validation{OK: false, Codes: map[string]string{"": problem.Code}, Message: problem.Message}
	}
	defer u.close()
	raw, err := m.call(ctx, u, "validateConfig", []string{"validateConfig"}, u.config)
	if err != nil {
		return Validation{OK: false, Codes: map[string]string{"": "validate_failed"}, Message: err.Error()}
	}
	result := Validation{}
	if raw == nil || json.Unmarshal(raw, &result) != nil {
		return Validation{OK: false, Codes: map[string]string{"": "validate_failed"}}
	}
	result.Codes = nil
	result.Message = u.diagnostic(result.Message, 500)
	for key, message := range result.Fields {
		if r.manifest.Field(key) == nil {
			delete(result.Fields, key)
		} else {
			result.Fields[key] = u.diagnostic(message, 500)
		}
	}
	return result
}

// TestConfig 用还没保存的配置调用插件的配置校验。
func (m *Manager) TestConfig(ctx context.Context, id string, values map[string]any) (Validation, error) {
	r := m.find(id)
	if r == nil {
		return Validation{}, ErrNotFound
	}
	m.mu.RLock()
	next, problems := r.merge(values)
	m.mu.RUnlock()
	if len(problems) > 0 {
		return Validation{OK: false, Codes: problems}, nil
	}
	if missing := r.manifest.MissingRequired(next); len(missing) > 0 {
		codes := map[string]string{}
		for _, key := range missing {
			codes[key] = "required"
		}
		return Validation{OK: false, Codes: codes}, nil
	}
	return m.check(ctx, r, next), nil
}

// SaveConfig 保存配置并立即生效。校验不通过时不保存。
func (m *Manager) SaveConfig(ctx context.Context, id string, values map[string]any) (Validation, error) {
	m.change.Lock()
	defer m.change.Unlock()
	r := m.find(id)
	if r == nil {
		return Validation{}, ErrNotFound
	}
	m.mu.RLock()
	next, problems := r.merge(values)
	m.mu.RUnlock()
	if len(problems) > 0 {
		return Validation{OK: false, Codes: problems}, nil
	}
	// 必填项没填齐时照样可以保存（状态是"需要配置"），这时没有可校验的完整配置。
	if len(r.manifest.MissingRequired(next)) == 0 {
		if result := m.check(ctx, r, next); !result.OK {
			return result, nil
		}
	}
	m.mu.Lock()
	r.config, r.updated = next, time.Now().Unix()
	m.mu.Unlock()
	m.forgetLookups(ctx, r.id)
	m.apply(ctx, r, true)
	return Validation{OK: true}, nil
}

// BrowserPlugin 是 Bootstrap.plugins 里的一项。
type BrowserPlugin struct {
	ID      string   `json:"id"`
	Version string   `json:"version"`
	Entry   string   `json:"entry"`
	Scopes  []string `json:"scopes"`
}

// Browser 列出需要在浏览器加载的插件（运行中、带浏览器端入口），按顺序。
func (m *Manager) Browser() []BrowserPlugin {
	list := []BrowserPlugin{}
	if m == nil {
		return list
	}
	for _, r := range m.ordered() {
		m.mu.RLock()
		running, stamp := r.status == StatusRunning, r.stamp
		m.mu.RUnlock()
		if !running || r.manifest.Web == nil {
			continue
		}
		version := r.manifest.Version
		if r.dev {
			// 开发目录里的文件一变，地址里的版本参数跟着变。
			version += "-" + shortHash(stamp)
		}
		list = append(list, BrowserPlugin{ID: r.id, Version: r.manifest.Version, Entry: "/plugins/" + r.id + "/" + r.manifest.Web.Entry + "?v=" + url.QueryEscape(version), Scopes: []string{"player"}})
	}
	return list
}

// BrowserContext 是浏览器端代码需要的内容：公开的配置项与插件自己的文案。
type BrowserContext struct {
	Config  map[string]any               `json:"config"`
	Locales map[string]map[string]string `json:"locales"`
}

// Context 返回一个运行中插件给浏览器的内容；机密配置永远不在其中。
func (m *Manager) Context(id string) (BrowserContext, error) {
	u := m.running(id)
	if u == nil || u.manifest.Web == nil {
		return BrowserContext{}, ErrNotFound
	}
	out := BrowserContext{Config: map[string]any{}, Locales: u.locales}
	for _, f := range u.manifest.Config {
		if value, ok := u.config[f.Key]; ok && f.Public && f.Type != "password" {
			out.Config[f.Key] = value
		}
	}
	return out, nil
}

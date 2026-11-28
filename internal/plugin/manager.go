package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mmyysnd/CineSail/internal/activity"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/schedule"
	"github.com/mmyysnd/CineSail/internal/settings"
)

// 插件状态，见 plugin-spec 第 11 节。
const (
	StatusRunning      = "running"
	StatusDisabled     = "disabled"
	StatusNeedsSetup   = "needs_setup"
	StatusIncompatible = "incompatible"
	StatusError        = "error"
)

// 自动停用：10 分钟内连续失败 20 次。
const (
	failureLimit  = 20
	failureWindow = 10 * time.Minute
)

var (
	// ErrNotFound 表示没有这个插件。
	ErrNotFound = errors.New("plugin not found")
	// ErrDevPlugin 表示以开发目录方式加载的插件不能在界面上卸载或被上传的包替换。
	ErrDevPlugin = errors.New("plugin is loaded from the development directory")
)

// ExistsError 表示同标识的插件已经安装，需要确认后才替换。
type ExistsError struct {
	ID, Current, Next string
	Name              Text
}

func (e *ExistsError) Error() string { return "plugin already installed" }

// Detail 说明插件为什么处于现在的状态；Code 由界面翻译，Message 是插件自己给出的原文。
type Detail struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

// Scheduler 是插件宿主用到的调度器功能，由 internal/tasks 实现。
type Scheduler interface {
	Register(name string, when schedule.Schedule, run func(context.Context) (map[string]any, bool, error))
	Unregister(name string)
	State(name string) (schedule.State, bool)
	Trigger(name string) (schedule.State, error)
}

// Options 是插件宿主用到的服务。Scheduler、Activity、Settings 可以为空（测试里）。
type Options struct {
	Database  *db.DB
	Settings  *settings.Store
	Activity  *activity.Store
	Scheduler Scheduler
	Version   string
	// DevDir 是 CINESAIL_PLUGIN_DEV 指向的开发目录，为空表示不使用。
	DevDir string
}

type record struct {
	id        string
	manifest  *Manifest
	raw       []byte
	enabled   bool
	status    string
	detail    Detail
	config    map[string]any
	position  int
	installed int64
	updated   int64
	dev       bool
	dir       string
	// stamp 是开发目录里文件的修改时间摘要，变了就重新加载。
	stamp string

	unit      *unit
	failures  []time.Time
	lastError string
	lastErrAt int64
	// validates：插件是否导出了 validateConfig；nil 表示还没有确认过。
	validates *bool
}

// Manager 是插件宿主：安装与状态、运行实例、扩展点调度。
type Manager struct {
	opts      Options
	version   string
	dir       string
	transport *http.Transport

	// Refresh 由扫描器提供：对一个条目重新执行"元数据 + 海报"流程（cs.library.refresh）。
	Refresh func(itemID int64)
	// Changed 在某个扩展点的运行中插件有变化时调用（启用、停用、改配置、调整顺序、升级、卸载）。
	Changed func(points []string)

	mu      sync.RWMutex
	plugins map[string]*record
	// change 串行化安装、启用、配置等管理操作。
	change sync.Mutex

	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup
	events *eventQueue
	searchState
}

// Open 读出已安装的插件并启动其中已启用的。
func Open(ctx context.Context, opts Options) (*Manager, error) {
	m := &Manager{opts: opts, version: opts.Version, dir: filepath.Join(opts.Database.DataDir, "plugins"), transport: guardedTransport(), plugins: map[string]*record{}}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.events = newEventQueue()
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return nil, fmt.Errorf("create plugin directory: %w", err)
	}
	rows, err := opts.Database.Read.QueryContext(ctx, "SELECT id,manifest,enabled,status,coalesce(status_detail,''),config,position,installed_at,updated_at FROM plugins ORDER BY position,id")
	if err != nil {
		return nil, fmt.Errorf("read plugins: %w", err)
	}
	for rows.Next() {
		r := &record{}
		var raw, config, detail string
		if err = rows.Scan(&r.id, &raw, &r.enabled, &r.status, &detail, &config, &r.position, &r.installed, &r.updated); err != nil {
			break
		}
		r.raw, r.dir, r.config = []byte(raw), filepath.Join(m.dir, r.id), map[string]any{}
		_ = json.Unmarshal([]byte(config), &r.config)
		_ = json.Unmarshal([]byte(detail), &r.detail)
		manifest, parseErr := ParseManifest(r.raw)
		if parseErr != nil {
			slog.Warn("stored plugin manifest is not valid", "plugin", r.id, "err", parseErr)
			continue
		}
		r.manifest = manifest
		m.plugins[r.id] = r
	}
	_ = rows.Close()
	if err != nil {
		return nil, fmt.Errorf("read plugins: %w", err)
	}
	m.change.Lock()
	if opts.DevDir != "" {
		m.syncDev(ctx)
	}
	for _, r := range m.ordered() {
		m.apply(ctx, r, false)
	}
	m.change.Unlock()
	m.work.Go(m.deliver)
	if opts.DevDir != "" {
		m.work.Go(m.watchDev)
	}
	return m, nil
}

// Close 停止全部插件并等后台工作退出。
func (m *Manager) Close() {
	m.cancel()
	m.events.close()
	m.mu.Lock()
	for _, r := range m.plugins {
		if r.unit != nil {
			r.unit.close()
			r.unit = nil
		}
	}
	m.mu.Unlock()
	m.work.Wait()
}

func (m *Manager) locale() string {
	if m.opts.Settings != nil {
		if language := m.opts.Settings.GetString("site.language"); language != "" {
			return language
		}
	}
	return "en"
}

func (m *Manager) ordered() []*record {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := make([]*record, 0, len(m.plugins))
	for _, r := range m.plugins {
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].position != list[j].position {
			return list[i].position < list[j].position
		}
		return list[i].id < list[j].id
	})
	return list
}

func (m *Manager) record(level, kind string, r *record, extra map[string]any) {
	if m.opts.Activity == nil {
		return
	}
	params := map[string]any{"id": r.id, "name": r.manifest.Name.In(m.locale())}
	for k, v := range extra {
		params[k] = v
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.opts.Activity.Record(ctx, level, kind, params, 0); err != nil {
		slog.Warn("record plugin activity", "err", err)
	}
}

func (m *Manager) save(ctx context.Context, r *record) error {
	config, _ := json.Marshal(r.config)
	detail := ""
	if r.detail.Code != "" {
		raw, _ := json.Marshal(r.detail)
		detail = string(raw)
	}
	_, err := m.opts.Database.Write.ExecContext(ctx, `INSERT INTO plugins(id,version,api_version,manifest,enabled,status,status_detail,config,position,installed_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET version=excluded.version,api_version=excluded.api_version,manifest=excluded.manifest,enabled=excluded.enabled,status=excluded.status,status_detail=excluded.status_detail,config=excluded.config,position=excluded.position,updated_at=excluded.updated_at`,
		r.id, r.manifest.Version, r.manifest.APIVersion, string(r.raw), r.enabled, r.status, detail, string(config), r.position, r.installed, r.updated)
	return err
}

// load 读出插件目录里运行时需要的文件。
func (r *record) load() (source []byte, locales map[string]map[string]string, err error) {
	locales = map[string]map[string]string{}
	if r.manifest.NeedsServer() {
		if source, err = os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(r.manifest.MainFile()))); err != nil {
			return nil, nil, err
		}
	}
	entries, _ := os.ReadDir(filepath.Join(r.dir, "locales"))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		raw, readErr := os.ReadFile(filepath.Join(r.dir, "locales", name))
		if readErr != nil {
			continue
		}
		if table, parseErr := parseLocale(raw); parseErr == nil {
			locales[strings.TrimSuffix(name, ".json")] = table
		}
	}
	return source, locales, nil
}

// build 按当前文件与给定配置建立运行状态，并检查导出的内容与清单的声明一致。
func (m *Manager) build(r *record, config map[string]any) (*unit, *bool, *Detail) {
	source, locales, err := r.load()
	if err != nil {
		return nil, nil, &Detail{Code: "files_missing"}
	}
	u, err := newUnit(m, r.id, r.manifest, source, locales, r.manifest.Effective(config), r.dev)
	if err != nil {
		return nil, nil, &Detail{Code: "load_failed", Message: err.Error()}
	}
	if u.program == nil {
		return u, new(bool), nil
	}
	inst, err := u.newInstance()
	if err != nil {
		u.close()
		return nil, nil, &Detail{Code: "load_failed", Message: err.Error()}
	}
	missing := func(path ...string) *Detail {
		if _, _, ok := inst.lookup(path...); ok {
			return nil
		}
		return &Detail{Code: "export_missing", Message: strings.Join(path, ".")}
	}
	for _, path := range r.manifest.requiredExports() {
		if detail := missing(path...); detail != nil {
			u.close()
			return nil, nil, detail
		}
	}
	_, _, validates := inst.lookup("validateConfig")
	u.give(inst)
	return u, &validates, nil
}

func taskName(pluginID, taskID string) string { return "plugin:" + pluginID + ":" + taskID }

func scheduleOf(s TaskSchedule) schedule.Schedule {
	switch {
	case s.Daily != "":
		return schedule.Schedule{Every: "day", Time: s.Daily}
	case s.Weekly != "":
		day, clock, _ := strings.Cut(s.Weekly, " ")
		weekday := map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}[day]
		return schedule.Schedule{Every: "week", Time: clock, Weekday: &weekday}
	}
	return schedule.Schedule{Every: "interval", IntervalSec: int64(s.Interval() / time.Second)}
}

// apply 按记录的开关、配置与文件重新确定插件的状态，并启动或停止它。调用方必须持有 m.change。
// announce 为真时记活动日志（管理员的操作）；启动时的恢复不记。
func (m *Manager) apply(ctx context.Context, r *record, announce bool) {
	m.mu.Lock()
	old := r.unit
	wasRunning := r.status == StatusRunning && old != nil
	previous := r.status
	r.unit = nil
	m.mu.Unlock()
	if old != nil {
		old.close()
	}
	if m.opts.Scheduler != nil {
		for _, task := range r.manifest.Tasks {
			m.opts.Scheduler.Unregister(taskName(r.id, task.ID))
		}
	}

	status, detail := StatusDisabled, Detail{}
	var u *unit
	var validates *bool
	autoDisabled := !r.enabled && previous == StatusError && r.detail.Code == "auto_disabled"
	if ok, reason := r.manifest.Compatible(m.version); !ok {
		status, detail = StatusIncompatible, Detail{Code: reason}
	} else if autoDisabled {
		status, detail = StatusError, r.detail
	} else if r.enabled {
		if missing := r.manifest.MissingRequired(r.config); len(missing) > 0 {
			status, detail = StatusNeedsSetup, Detail{Code: "missing_config"}
		} else if built, v, problem := m.build(r, r.config); problem != nil {
			status, detail = StatusError, *problem
		} else {
			status, u, validates = StatusRunning, built, v
		}
	}
	m.mu.Lock()
	r.status, r.detail, r.unit = status, detail, u
	if validates != nil {
		r.validates = validates
	}
	if status == StatusRunning {
		r.failures = nil
	}
	m.mu.Unlock()
	if err := m.save(ctx, r); err != nil {
		slog.Warn("save plugin state", "plugin", r.id, "err", err)
	}
	if status == StatusRunning && m.opts.Scheduler != nil {
		for _, task := range r.manifest.Tasks {
			m.opts.Scheduler.Register(taskName(r.id, task.ID), scheduleOf(task.Schedule), m.taskRunner(r.id, task.ID))
		}
	}
	if announce && status == StatusError && detail.Code != "auto_disabled" {
		m.record("error", "plugin.error", r, map[string]any{"reason": detail.Code})
	}
	if (wasRunning || status == StatusRunning) && m.Changed != nil {
		m.Changed(append([]string(nil), r.manifest.Provides...))
	}
}

// running 返回运行中的插件的运行状态。
func (m *Manager) running(id string) *unit {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if r := m.plugins[id]; r != nil && r.status == StatusRunning {
		return r.unit
	}
	return nil
}

// providers 按管理员排的顺序列出提供某个扩展点的运行中插件。
func (m *Manager) providers(point string) []*unit {
	list := []*unit{}
	for _, r := range m.ordered() {
		m.mu.RLock()
		u, status := r.unit, r.status
		m.mu.RUnlock()
		if status == StatusRunning && u != nil && r.manifest.Has(point) {
			list = append(list, u)
		}
	}
	return list
}

// forgetLookups 清掉"这个插件对哪些条目问过、有没有结果"的记录。
// 设置改了或换了版本之后，之前"没找到"的答案不再作数，下一轮补资料时要重新问。
func (m *Manager) forgetLookups(ctx context.Context, id string) {
	if _, err := m.opts.Database.Write.ExecContext(ctx, "DELETE FROM plugin_lookups WHERE plugin_id=?", id); err != nil {
		slog.Warn("forget plugin lookups", "plugin", id, "err", err)
	}
}

// Has 表示某个扩展点此刻有运行中的插件。
func (m *Manager) Has(point string) bool {
	if m == nil {
		return false
	}
	return len(m.providers(point)) > 0
}

// call 调用一个运行中插件的导出函数，并把结果计入它的连续失败次数。
func (m *Manager) call(ctx context.Context, u *unit, kind string, path []string, args ...any) (json.RawMessage, error) {
	result, err := u.invoke(ctx, kind, path, args...)
	// rpc 与配置校验由访问者或管理员的输入触发，不计入自动停用。
	if kind != "rpc" && kind != "validateConfig" {
		m.account(u, kind, err)
	} else if err != nil {
		slog.Warn("plugin call failed", "plugin", u.id, "point", kind, "err", err)
	}
	return result, err
}

func (m *Manager) account(u *unit, kind string, err error) {
	var ce *CallError
	if err != nil && errors.As(err, &ce) && (ce.Code == "busy" || ce.Code == "stopped" || ce.Code == "unavailable") {
		return
	}
	m.mu.Lock()
	r := m.plugins[u.id]
	if r == nil || r.unit != u {
		m.mu.Unlock()
		return
	}
	if err == nil {
		r.failures = nil
		m.mu.Unlock()
		return
	}
	now := time.Now()
	r.lastError, r.lastErrAt = err.Error(), now.Unix()
	r.failures = append(r.failures, now)
	if len(r.failures) > failureLimit {
		r.failures = r.failures[len(r.failures)-failureLimit:]
	}
	trip := len(r.failures) >= failureLimit && now.Sub(r.failures[0]) <= failureWindow
	m.mu.Unlock()
	slog.Warn("plugin call failed", "plugin", u.id, "point", kind, "err", err)
	if trip {
		m.work.Go(func() { m.autoDisable(u) })
	}
}

func (m *Manager) autoDisable(u *unit) {
	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	r := m.plugins[u.id]
	if r == nil || r.unit != u {
		m.mu.Unlock()
		return
	}
	r.enabled, r.status = false, StatusError
	r.detail = Detail{Code: "auto_disabled", Message: r.lastError}
	r.updated = time.Now().Unix()
	m.mu.Unlock()
	m.apply(context.Background(), r, false)
	slog.Error("plugin disabled after repeated failures", "plugin", r.id)
	m.record("error", "plugin.error", r, map[string]any{"reason": "auto_disabled"})
}

// Install 校验并安装一个插件包；同标识已存在时，replace 为假返回 *ExistsError 供确认。
// 安装不执行任何插件代码；新安装的插件处于停用状态。升级保留配置、存储与开关。
func (m *Manager) Install(ctx context.Context, data []byte, replace bool) (Info, error) {
	pkg, err := ReadZip(data)
	if err != nil {
		return Info{}, err
	}
	m.change.Lock()
	defer m.change.Unlock()
	id := pkg.Manifest.ID
	m.mu.RLock()
	existing := m.plugins[id]
	count := len(m.plugins)
	m.mu.RUnlock()
	if existing != nil && existing.dev {
		return Info{}, ErrDevPlugin
	}
	if existing != nil && !replace {
		return Info{}, &ExistsError{ID: id, Current: existing.manifest.Version, Next: pkg.Manifest.Version, Name: existing.manifest.Name}
	}
	// 先解到临时目录，再整体换上：中途失败不会留下半个插件。
	staging, err := os.MkdirTemp(m.dir, ".install-")
	if err != nil {
		return Info{}, err
	}
	defer os.RemoveAll(staging)
	if err = pkg.Extract(staging); err != nil {
		return Info{}, err
	}
	target := filepath.Join(m.dir, id)
	if existing != nil {
		m.mu.Lock()
		old := existing.unit
		existing.unit = nil
		m.mu.Unlock()
		if old != nil {
			old.close()
		}
	}
	if err = os.RemoveAll(target); err != nil {
		return Info{}, err
	}
	if err = os.Rename(staging, target); err != nil {
		return Info{}, err
	}
	now := time.Now().Unix()
	r := existing
	if r == nil {
		r = &record{id: id, config: map[string]any{}, position: count, installed: now, dir: target, status: StatusDisabled}
		for _, other := range m.ordered() {
			r.position = max(r.position, other.position+1)
		}
	}
	m.mu.Lock()
	wasRunning := r.status == StatusRunning
	r.manifest, r.raw, r.updated, r.validates = pkg.Manifest, pkg.Raw, now, nil
	r.lastError, r.lastErrAt, r.failures = "", 0, nil
	if r.status == StatusError {
		// 换了新版本：之前的故障记录不再适用，按开关重新确定状态。
		r.status = StatusDisabled
	}
	m.plugins[id] = r
	m.mu.Unlock()
	if wasRunning && m.Changed != nil {
		// 旧实例已经随文件替换停掉，这里让依赖方先知道。
		m.Changed(append([]string(nil), r.manifest.Provides...))
	}
	m.forgetLookups(ctx, id)
	m.apply(ctx, r, true)
	m.record("info", "plugin.installed", r, map[string]any{"version": r.manifest.Version, "upgrade": existing != nil})
	return m.info(r), nil
}

// SetEnabled 启用或停用一个插件，立即生效。
func (m *Manager) SetEnabled(ctx context.Context, id string, enabled bool) (Info, error) {
	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	r := m.plugins[id]
	if r == nil {
		m.mu.Unlock()
		return Info{}, ErrNotFound
	}
	changed := r.enabled != enabled || r.status == StatusError
	r.enabled, r.updated = enabled, time.Now().Unix()
	if r.status == StatusError {
		r.status, r.detail = StatusDisabled, Detail{}
	}
	m.mu.Unlock()
	m.apply(ctx, r, true)
	if changed {
		kind := "plugin.disabled"
		if enabled {
			kind = "plugin.enabled"
		}
		m.record("info", kind, r, nil)
	}
	return m.info(r), nil
}

// Reorder 调整插件的先后顺序（即同类插件的优先级）。ids 必须恰好是全部已安装的插件。
func (m *Manager) Reorder(ctx context.Context, ids []string) error {
	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	if len(ids) != len(m.plugins) {
		m.mu.Unlock()
		return ErrBadOrder
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if m.plugins[id] == nil || seen[id] {
			m.mu.Unlock()
			return ErrBadOrder
		}
		seen[id] = true
	}
	points := map[string]bool{}
	for position, id := range ids {
		r := m.plugins[id]
		if r.position != position && r.status == StatusRunning {
			for _, p := range r.manifest.Provides {
				points[p] = true
			}
		}
		r.position = position
	}
	m.mu.Unlock()
	tx, err := m.opts.Database.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for position, id := range ids {
		if _, err = tx.ExecContext(ctx, "UPDATE plugins SET position=? WHERE id=?", position, id); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if len(points) > 0 && m.Changed != nil {
		list := []string{}
		for p := range points {
			list = append(list, p)
		}
		m.Changed(list)
	}
	return nil
}

// Uninstall 删除插件的文件、配置与全部存储数据。它已经写进片库的资料、图片与字幕保留。
func (m *Manager) Uninstall(ctx context.Context, id string) error {
	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	r := m.plugins[id]
	if r == nil {
		m.mu.Unlock()
		return ErrNotFound
	}
	if r.dev {
		m.mu.Unlock()
		return ErrDevPlugin
	}
	r.enabled = false
	m.mu.Unlock()
	m.apply(ctx, r, false)
	return m.forget(ctx, r, true)
}

func (m *Manager) forget(ctx context.Context, r *record, removeFiles bool) error {
	tx, err := m.opts.Database.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, query := range []string{"DELETE FROM plugin_storage WHERE plugin_id=?", "DELETE FROM plugin_lookups WHERE plugin_id=?", "DELETE FROM plugins WHERE id=?"} {
		if _, err = tx.ExecContext(ctx, query, r.id); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM task_state WHERE substr(name,1,?)=?", len("plugin:"+r.id+":"), "plugin:"+r.id+":"); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.plugins, r.id)
	m.mu.Unlock()
	if removeFiles {
		if err = os.RemoveAll(r.dir); err != nil {
			slog.Warn("remove plugin files", "plugin", r.id, "err", err)
		}
		m.record("info", "plugin.removed", r, nil)
	}
	return nil
}

// ---- 开发目录模式 ----

func dirStamp(dir string) string {
	var b strings.Builder
	_ = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "node_modules") && path != dir {
			return filepath.SkipDir
		}
		if info, statErr := entry.Info(); statErr == nil && !entry.IsDir() {
			fmt.Fprintf(&b, "%s:%d:%d;", path, info.Size(), info.ModTime().UnixNano())
		}
		return nil
	})
	return b.String()
}

// syncDev 让开发目录里的每个子文件夹都作为一个插件出现；调用方必须持有 m.change。
func (m *Manager) syncDev(ctx context.Context) {
	entries, err := os.ReadDir(m.opts.DevDir)
	if err != nil {
		slog.Warn("plugin development directory is not readable", "err", err)
		return
	}
	present := map[string]bool{}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(m.opts.DevDir, entry.Name())
		stamp := dirStamp(dir)
		m.mu.RLock()
		var known *record
		for _, r := range m.plugins {
			if r.dev && r.dir == dir {
				known = r
			}
		}
		m.mu.RUnlock()
		if known != nil {
			present[known.id] = true
			if known.stamp == stamp {
				continue
			}
		}
		pkg, err := ReadDir(dir)
		if err != nil {
			slog.Warn("development plugin is not valid", "dir", dir, "err", err)
			if known != nil {
				m.mu.Lock()
				known.stamp = stamp
				old := known.unit
				known.unit, known.status, known.detail = nil, StatusError, Detail{Code: "load_failed", Message: err.Error()}
				m.mu.Unlock()
				if old != nil {
					old.close()
				}
			}
			continue
		}
		id := pkg.Manifest.ID
		present[id] = true
		m.mu.Lock()
		r := m.plugins[id]
		now := time.Now().Unix()
		if r == nil {
			r = &record{id: id, config: map[string]any{}, position: len(m.plugins), installed: now, status: StatusDisabled}
			m.plugins[id] = r
		}
		if r.status == StatusError && r.detail.Code == "load_failed" {
			r.status = StatusDisabled
		}
		r.manifest, r.raw, r.dev, r.dir, r.stamp, r.updated, r.validates = pkg.Manifest, pkg.Raw, true, dir, stamp, now, nil
		m.mu.Unlock()
		slog.Info("development plugin loaded", "plugin", id, "dir", dir)
		m.apply(ctx, r, false)
	}
}

func (m *Manager) watchDev() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
			m.change.Lock()
			m.syncDev(m.ctx)
			m.change.Unlock()
		}
	}
}

// ErrBadOrder 表示排序请求没有把每个已安装的插件恰好列出一次。
var ErrBadOrder = errors.New("ids must list every installed plugin exactly once")

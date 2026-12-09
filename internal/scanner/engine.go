package scanner

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"runtime"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/mmyysnd/CineSail/internal/activity"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/media"
	"github.com/mmyysnd/CineSail/internal/plugin"
	"github.com/mmyysnd/CineSail/internal/settings"
	"github.com/mmyysnd/CineSail/internal/sysinfo"
)

// Options separates production delays from deterministic integration tests.
type Options struct {
	FFmpeg        string
	DisableMedia  bool
	Debounce      time.Duration
	StartupDelay  time.Duration
	ProtectedDirs []string
	// Transcoding is supplied by the playback stage to reduce background work.
	Transcoding func() bool
	ProbeBudget *media.WorkBudget
	Changed     func(int64)
	// Plugins 是插件宿主；为 nil 时扫描与没有插件时完全一样。
	Plugins *plugin.Manager
	// InvalidateImages 清掉由这些图片文件派生出的缩略图缓存；为 nil 时跳过。
	// 完全重新读取删掉插件此前下载的图片后调用。
	InvalidateImages func(context.Context, []string) error
}

// Report is persisted after each completed scan; warnings never expose targets.
type Report struct {
	DurationMs int64     `json:"durationMs"`
	Added      int       `json:"added"`
	Updated    int       `json:"updated"`
	Removed    int       `json:"removed"`
	Warnings   []Warning `json:"warnings"`
}

// ScrapeProgress 是扫描结束后在后台进行的刮削（向元数据与海报插件要资料）的进度。
// 只存在于内存里；发布之后不再修改，每次变化都换一个新的。
type ScrapeProgress struct {
	// State 取 queued（已经排队，还没轮到）或 running。
	State     string `json:"state"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
}

// Progress exists only in memory and is safe to poll while scanning.
type Progress struct {
	Phase            string `json:"phase"`
	Completed        int    `json:"completed"`
	Total            int    `json:"total"`
	WatchUnavailable bool   `json:"watchUnavailable,omitempty"`
	// Scrape 不为空表示这个分类的刮削在排队或正在进行。它与扫描阶段无关：
	// 扫描已经结束、状态回到空闲之后，刮削往往还要进行一阵。
	Scrape *ScrapeProgress `json:"scrape,omitempty"`
}
type runningScan struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Engine owns read-only scans and event-driven scheduling. All worker contexts
// are passed into goroutines, rather than retained beyond their lifetimes.
type Engine struct {
	database   *db.DB
	settings   *settings.Store
	options    Options
	prober     *media.Prober
	mu         sync.Mutex
	triggerMu  sync.Mutex
	workMu     sync.Mutex
	pending    map[int64]bool
	dirty      map[int64]map[string]bool
	suspended  map[int64]bool
	active     map[int64]runningScan
	progress   map[int64]Progress
	spaceMu    sync.Mutex
	spaceNext  time.Time
	spaceLow   bool
	free       func(string) (uint64, error)
	spaceRetry time.Duration
	wake       chan struct{}
	watcher    *fsnotify.Watcher
	watched    map[string]map[int64]bool
	stop       context.CancelFunc
	wg         sync.WaitGroup

	analysisMu sync.Mutex
	analysis   map[analysisKey]analysis
	enrichMu   sync.Mutex
	enrichJobs []enrichJob
	// enrichRuns 是正在执行的分类补资料任务；rescraping 记着正在完全重新读取的分类。
	enrichRuns []*enrichRun
	rescraping map[int64]bool
	enrichWake chan struct{}
}

// NewEngine does no background work until Start is called.
func NewEngine(database *db.DB, store *settings.Store, options Options) *Engine {
	if options.Debounce <= 0 {
		options.Debounce = 30 * time.Second
	}
	if options.StartupDelay <= 0 {
		options.StartupDelay = 60 * time.Second
	}
	return &Engine{
		database: database, settings: store, options: options, prober: media.NewProber(options.FFmpeg),
		pending: map[int64]bool{}, dirty: map[int64]map[string]bool{}, suspended: map[int64]bool{},
		active: map[int64]runningScan{}, progress: map[int64]Progress{}, rescraping: map[int64]bool{},
		wake: make(chan struct{}, 1), enrichWake: make(chan struct{}, 1),
		watched: map[string]map[int64]bool{}, free: sysinfo.DiskFree, spaceRetry: 30 * time.Second,
	}
}

// Start restores interrupted scans and watches before accepting file changes.
func (e *Engine) Start(ctx context.Context) error {
	if _, err := e.database.Write.ExecContext(ctx, "UPDATE libraries SET scan_state='idle' WHERE scan_state='scanning'"); err != nil {
		return err
	}
	workerCtx, cancel := context.WithCancel(ctx)
	e.mu.Lock()
	if e.stop != nil {
		e.mu.Unlock()
		cancel()
		return errors.New("scanner already started")
	}
	e.stop = cancel
	e.mu.Unlock()
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		slog.Warn("file watcher unavailable", "err", err)
	} else {
		e.watcher = watcher
	}
	ids, err := e.libraryIDs(ctx, "")
	var queued []int64
	if err == nil {
		queued, err = e.libraryIDs(ctx, "WHERE scan_state='queued'")
	}
	if err != nil {
		cancel()
		if e.watcher != nil {
			_ = e.watcher.Close()
		}
		return err
	}
	for _, id := range ids {
		if err = e.Reconfigure(ctx, id); err != nil {
			slog.Warn("configure library watcher", "library", id, "err", err)
		}
	}
	for _, id := range queued {
		e.PublishQueued(id)
	}
	e.wg.Add(4)
	go func() { defer e.wg.Done(); e.enricher(workerCtx) }()
	go func() { defer e.wg.Done(); e.worker(workerCtx) }()
	go func() { defer e.wg.Done(); e.schedule(workerCtx) }()
	go func() { defer e.wg.Done(); e.events(workerCtx) }()
	return nil
}

// Close cancels subprocesses and waits for transactional writes before DB close.
func (e *Engine) Close() {
	e.mu.Lock()
	stop := e.stop
	e.mu.Unlock()
	if stop != nil {
		stop()
	}
	if e.watcher != nil {
		_ = e.watcher.Close()
	}
	e.wg.Wait()
}

// Queue coalesces repeated triggers, retaining a requested full scan.
func (e *Engine) Queue(ctx context.Context, id int64, full bool) error {
	return e.privateQueue(ctx, id, full, nil)
}

func (e *Engine) queueDirectories(ctx context.Context, id int64, dirs []string) error {
	return e.privateQueue(ctx, id, false, dirs)
}

func (e *Engine) privateQueue(ctx context.Context, id int64, full bool, dirs []string) error {
	// Serialize trigger changes without holding mu across database writes: an
	// active scan can hold the write transaction while reporting progress via mu.
	e.triggerMu.Lock()
	defer e.triggerMu.Unlock()
	var exists int
	if err := e.database.Read.QueryRowContext(ctx, "SELECT count(*) FROM libraries WHERE id=?", id).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return sql.ErrNoRows
	}
	e.mu.Lock()
	if e.suspended[id] {
		e.mu.Unlock()
		return nil
	}
	_, active := e.active[id]
	e.mu.Unlock()
	if !active {
		if _, err := e.database.Write.ExecContext(ctx, "UPDATE libraries SET scan_state=CASE WHEN scan_state='scanning' THEN scan_state ELSE 'queued' END WHERE id=?", id); err != nil {
			return err
		}
	}
	// Publish work only after queued is written, so a very fast worker cannot
	// complete and then have its idle state overwritten by an old queue write.
	e.publish(id, full, dirs, false)
	return nil
}

func (e *Engine) PublishQueued(id int64) {
	e.triggerMu.Lock()
	defer e.triggerMu.Unlock()
	e.publish(id, false, nil, true)
}

func (e *Engine) publish(id int64, full bool, dirs []string, resume bool) {
	e.mu.Lock()
	if resume {
		delete(e.suspended, id)
	}
	_, alreadyPending := e.pending[id]
	if len(dirs) == 0 || full || e.pending[id] {
		delete(e.dirty, id)
	} else if !alreadyPending || e.dirty[id] != nil {
		if e.dirty[id] == nil {
			e.dirty[id] = map[string]bool{}
		}
		for _, dir := range dirs {
			e.dirty[id][dir] = true
		}
	}
	e.pending[id] = e.pending[id] || full
	e.mu.Unlock()
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// QueueAll is also used immediately after the one-way initialization commits.
func (e *Engine) QueueAll(ctx context.Context) error {
	ids, err := e.libraryIDs(ctx, "")
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err = e.reconfigure(ctx, id, false); err != nil {
			slog.Warn("configure watcher", "library", id, "err", err)
		}
		if err = e.Queue(ctx, id, false); err != nil {
			return err
		}
	}
	return nil
}

// Cancel waits for an active scan and detaches watches before category deletion.
// 这个分类排着队或正在进行的刮削也一并停下：文件夹或读取方式变了，接下来的扫描会重新安排。
func (e *Engine) Cancel(ctx context.Context, id int64) error {
	e.triggerMu.Lock()
	defer e.triggerMu.Unlock()
	e.mu.Lock()
	e.suspended[id] = true
	delete(e.pending, id)
	delete(e.dirty, id)
	job, ok := e.active[id]
	e.removeWatchesLocked(id)
	e.mu.Unlock()
	if ok {
		job.cancel()
		select {
		case <-job.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := e.stopEnrich(ctx, id); err != nil {
		return err
	}
	_, err := e.database.Write.ExecContext(ctx, "UPDATE libraries SET scan_state='idle' WHERE id=?", id)
	return err
}

// Status returns a defensive value for administrator polling.
func (e *Engine) Status(id int64) any { e.mu.Lock(); defer e.mu.Unlock(); return e.progress[id] }
func (e *Engine) Forget(id int64) {
	e.mu.Lock()
	delete(e.suspended, id)
	delete(e.progress, id)
	e.mu.Unlock()
	e.forgetAnalysis(id)
}
func (e *Engine) phase(id int64, phase string, completed, total int) {
	e.mu.Lock()
	progress := e.progress[id]
	progress.Phase, progress.Completed, progress.Total = phase, completed, total
	e.progress[id] = progress
	e.mu.Unlock()
}

func (e *Engine) waitForSpace(ctx context.Context, id int64) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		e.spaceMu.Lock()
		now := time.Now()
		announce := false
		if !now.Before(e.spaceNext) {
			free, err := e.free(e.database.DataDir)
			low := err == nil && free < sysinfo.MinDataFree
			announce = low && !e.spaceLow
			e.spaceLow, e.spaceNext = low, now.Add(time.Second)
			if low {
				e.spaceNext = now.Add(e.spaceRetry)
			}
		}
		low, next := e.spaceLow, e.spaceNext
		e.spaceMu.Unlock()
		if !low {
			return nil
		}
		e.phase(id, "disk_low", 0, 0)
		if announce {
			slog.Error("data disk low; pausing library scan", "library", id)
			_ = activity.New(e.database).Record(ctx, "error", "disk.low", map[string]any{"target": "data"}, 0)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Until(next)):
		}
	}
}
func (e *Engine) libraryIDs(ctx context.Context, condition string) ([]int64, error) {
	rows, err := e.database.Read.QueryContext(ctx, "SELECT id FROM libraries "+condition+" ORDER BY position,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
func (e *Engine) libraryFolders(ctx context.Context, id int64) ([]string, error) {
	rows, err := e.database.Read.QueryContext(ctx, "SELECT path FROM library_folders WHERE library_id=? ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roots := []string{}
	for rows.Next() {
		var root string
		if err = rows.Scan(&root); err != nil {
			return nil, err
		}
		roots = append(roots, root)
	}
	return roots, rows.Err()
}

func (e *Engine) waitWhileTranscoding(ctx context.Context) error {
	for e.options.Transcoding != nil && e.options.Transcoding() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return ctx.Err()
}

func (e *Engine) worker(ctx context.Context) {
	const maxBackoff = 30 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.wake:
		}
		backoff := time.Second
		for {
			e.mu.Lock()
			empty := len(e.pending) == 0
			e.mu.Unlock()
			if empty {
				break
			}
			ordered, orderErr := e.libraryIDs(ctx, "")
			if orderErr != nil {
				if ctx.Err() != nil || errors.Is(orderErr, sql.ErrConnDone) {
					return
				}
				slog.Warn("load library order", "err", orderErr)
				select {
				case <-ctx.Done():
					return
				case <-time.After(backoff):
				}
				backoff = min(backoff*2, maxBackoff)
				continue
			}
			backoff = time.Second
			ranks := make(map[int64]int, len(ordered))
			for rank, id := range ordered {
				ranks[id] = rank
			}
			e.mu.Lock()
			ids := slices.Collect(maps.Keys(e.pending))
			if len(ids) == 0 {
				e.mu.Unlock()
				break
			}
			sort.Slice(ids, func(i, j int) bool {
				if ranks[ids[i]] != ranks[ids[j]] {
					return ranks[ids[i]] < ranks[ids[j]]
				}
				return ids[i] < ids[j]
			})
			id := ids[0]
			full := e.pending[id]
			scopes := slices.Sorted(maps.Keys(e.dirty[id]))
			delete(e.pending, id)
			delete(e.dirty, id)
			scanCtx, cancel := context.WithCancel(ctx)
			job := runningScan{cancel, make(chan struct{})}
			e.active[id] = job
			e.mu.Unlock()
			err := e.runScan(scanCtx, id, full, scopes)
			retry := db.IsBusy(err) && scanCtx.Err() == nil
			if !retry && err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, sql.ErrNoRows) {
				slog.Warn("library scan failed", "library", id, "err", err)
				_ = activity.New(e.database).Record(ctx, "warn", "scan.failed", map[string]any{"libraryId": id}, 0)
			}
			refresh := scanCtx.Err() == nil
			cancel()
			e.mu.Lock()
			delete(e.active, id)
			if retry && !e.suspended[id] {
				e.pending[id] = e.pending[id] || full
				delete(e.dirty, id)
			}
			close(job.done)
			e.mu.Unlock()
			if ctx.Err() != nil {
				return
			}
			if retry {
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
				continue
			}
			if refresh {
				_ = e.reconfigure(ctx, id, false)
			}
		}
	}
}

func (e *Engine) runScan(ctx context.Context, id int64, full bool, scopes []string) (err error) {
	defer func() {
		if cause := recover(); cause != nil {
			err = fmt.Errorf("scanner panic: %v", cause)
		}
	}()
	_, err = e.scan(ctx, id, full, scopes)
	return err
}
func (e *Engine) schedule(ctx context.Context) {
	startup := time.NewTimer(e.options.StartupDelay)
	defer startup.Stop()
	for {
		now := time.Now()
		next := nextDaily(now, e.settings.GetString("scan.daily_time"))
		daily := time.NewTimer(time.Until(next))
		changed := make(chan struct{}, 1)
		unsubscribe := e.settings.Subscribe(func(key string) {
			if key == "scan.daily_time" {
				select {
				case changed <- struct{}{}:
				default:
				}
			}
		})
		select {
		case <-ctx.Done():
			unsubscribe()
			daily.Stop()
			return
		case <-changed:
		case <-startup.C:
			_ = e.QueueAll(ctx)
		case <-daily.C:
			ids, err := e.libraryIDs(ctx, "WHERE daily_scan=1")
			if err == nil {
				for _, id := range ids {
					_ = e.Queue(ctx, id, false)
				}
			}
		}
		unsubscribe()
		daily.Stop()
	}
}
func nextDaily(now time.Time, clock string) time.Time {
	var h, m int
	_, _ = fmt.Sscanf(clock, "%d:%d", &h, &m)
	next := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// Probe concurrency is bounded across files. A single scan worker avoids
// unrelated categories competing for the serialized SQLite writer.
func (e *Engine) probeLimit() int {
	if runtime.GOMAXPROCS(0) == 1 || (e.options.Transcoding != nil && e.options.Transcoding()) {
		return 1
	}
	return 2
}

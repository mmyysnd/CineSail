package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mmyysnd/CineSail/internal/activity"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/schedule"
	"github.com/mmyysnd/CineSail/internal/settings"
	"github.com/mmyysnd/CineSail/internal/sysinfo"
)

// 任务名：同时是 task_state 表的主键和接口里的名字。
const (
	CacheCleanup   = "cache_cleanup"
	DBBackup       = "db_backup"
	SessionCleanup = "session_cleanup"
	MediaCheck     = "media_check"
	DBOptimize     = "db_optimize"
)

// 任务调度的时间间隔与时限。
const (
	// catchUpDelay：启动时发现错过了计划时间，这么久之后补跑一次。
	catchUpDelay = 5 * time.Minute
	diskRetry    = 30 * time.Second
	// deferInterval 与 deferLimit：有人在播放时推迟的间隔，以及最多推迟多久。
	deferInterval = 30 * time.Minute
	deferLimit    = 24 * time.Hour
	// runTimeout 是单个任务的时限。
	runTimeout = 30 * time.Minute
	// idleWait 是没有任何任务可安排时的休眠时长；设置一变会被提前唤醒。
	idleWait = 24 * time.Hour
)

var (
	// ErrUnknown 表示没有这个名字的任务。
	ErrUnknown = schedule.ErrUnknown
	// ErrRunning 表示这个任务正在执行：手动与定时互斥，同一时间只运行一个实例。
	ErrRunning = schedule.ErrRunning
)

// Playback 是调度器要向播放服务了解和托付的事。
type Playback interface {
	// Active 表示此刻有人正在播放。
	Active() bool
	// SweepCache 删除没有对应播放会话的转码目录，返回删掉的目录数与腾出的字节数。
	SweepCache() (int, int64, error)
}

// Catalog 是调度器托付给片库服务的事。
type Catalog interface {
	PurgeMissing(ctx context.Context, before time.Time) (library.Purged, error)
	UnreadableFolders(ctx context.Context) ([]library.FolderRef, error)
}

// Options 是调度器用到的服务。Playback 与 Catalog 可以为空（对应的步骤跳过）。
type Options struct {
	Database *db.DB
	Settings *settings.Store
	Activity *activity.Store
	CacheDir string
	Playback Playback
	Catalog  Catalog
	// Now 与 DiskFree 只在测试里替换。
	Now      func() time.Time
	DiskFree func(string) (uint64, error)
}

// Schedule 与 State 的定义在 internal/schedule。
type (
	Schedule = schedule.Schedule
	State    = schedule.State
)

type task struct {
	name     string
	schedule func() Schedule
	enabled  func() bool
	// run 返回执行明细；skipped 表示这一次因故没有做（例如磁盘空间不足）。
	run func(context.Context) (detail map[string]any, skipped bool, err error)
	// defers：有人在播放时推迟。
	defers bool
	// external：插件声明的任务。不出现在自动维护的列表里，失败也不记"自动维护执行失败"。
	external bool

	// lock 保证同一时间只有一个实例在跑。
	lock sync.Mutex

	// 以下字段由 Scheduler.mu 保护。
	state    State
	due      time.Time // 下一次该执行的时间；零值表示不安排
	planned  time.Time // 这一次原定的时间，用来算已经推迟了多久
	deferred bool
	running  bool
	waitDisk bool
}

// Scheduler 按各任务的下一次执行时间休眠，没有定时轮询。
type Scheduler struct {
	opts  Options
	tasks []*task

	mu          sync.Mutex
	ctx         context.Context
	cancel      context.CancelFunc
	wake        chan struct{}
	work        sync.WaitGroup
	unsubscribe func()
	started     bool
	closed      bool
}

func intPtr(n int) *int { return &n }

// New 建立调度器并登记五个维护任务；Start 之后才开始按计划执行。
func New(opts Options) *Scheduler {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.DiskFree == nil {
		opts.DiskFree = sysinfo.DiskFree
	}
	s := &Scheduler{opts: opts, wake: make(chan struct{}, 1)}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	always := func() bool { return true }
	fixed := func(schedule Schedule) func() Schedule { return func() Schedule { return schedule } }
	s.tasks = []*task{
		{name: CacheCleanup, schedule: fixed(Schedule{Every: "hour"}), enabled: always, run: s.cacheCleanup},
		{name: DBBackup, schedule: func() Schedule { return Schedule{Every: "day", Time: s.backupTime()} }, enabled: s.backupEnabled, run: s.backup},
		{name: SessionCleanup, schedule: fixed(Schedule{Every: "day", Time: "04:10"}), enabled: always, run: s.sessionCleanup},
		{name: MediaCheck, schedule: fixed(Schedule{Every: "week", Time: "03:30", Weekday: intPtr(int(time.Sunday))}), enabled: always, run: s.mediaCheck},
		{name: DBOptimize, schedule: fixed(Schedule{Every: "month", Time: "04:30", Day: intPtr(1)}), enabled: always, run: s.optimize, defers: true},
	}
	for _, t := range s.tasks {
		t.state.Name = t.name
	}
	return s
}

func (s *Scheduler) backupTime() string {
	if s.opts.Settings != nil {
		if value := s.opts.Settings.GetString("backup.time"); value != "" {
			return value
		}
	}
	return "04:00"
}

func (s *Scheduler) backupEnabled() bool {
	return s.opts.Settings == nil || s.opts.Settings.GetBool("backup.enabled")
}

func (s *Scheduler) backupKeep() int {
	keep := 7
	if s.opts.Settings != nil {
		if n := s.opts.Settings.GetInt("backup.keep"); n > 0 {
			keep = n
		}
	}
	return keep
}

// clock 把 HH:MM 拆成时与分；写法不对时按 0 点算（设置在保存时已经校验过）。
func clock(value string) (hour, minute int) {
	h, m, ok := strings.Cut(value, ":")
	if !ok {
		return 0, 0
	}
	hour, errH := strconv.Atoi(h)
	minute, errM := strconv.Atoi(m)
	if errH != nil || errM != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, 0
	}
	return hour, minute
}

// next 返回 after 之后的第一个计划时间，按 after 所在的时区算。
func next(schedule Schedule, after time.Time) time.Time {
	hour, minute := clock(schedule.Time)
	y, m, d := after.Date()
	loc := after.Location()
	var at time.Time
	switch schedule.Every {
	case "interval":
		return after.Add(time.Duration(max(schedule.IntervalSec, 60)) * time.Second)
	case "hour":
		at = time.Date(y, m, d, after.Hour()+1, 0, 0, 0, loc)
		if !at.After(after) {
			// 时钟回拨的那一个小时里，按间隔算。
			at = after.Add(time.Hour)
		}
	case "day":
		at = time.Date(y, m, d, hour, minute, 0, 0, loc)
		if !at.After(after) {
			at = time.Date(y, m, d+1, hour, minute, 0, 0, loc)
		}
	case "week":
		weekday := 0
		if schedule.Weekday != nil {
			weekday = *schedule.Weekday
		}
		ahead := (weekday - int(after.Weekday()) + 7) % 7
		at = time.Date(y, m, d+ahead, hour, minute, 0, 0, loc)
		if !at.After(after) {
			at = time.Date(y, m, d+ahead+7, hour, minute, 0, 0, loc)
		}
	default:
		day := 1
		if schedule.Day != nil {
			day = *schedule.Day
		}
		at = time.Date(y, m, day, hour, minute, 0, 0, loc)
		if !at.After(after) {
			at = time.Date(y, m+1, day, hour, minute, 0, 0, loc)
		}
	}
	return at
}

// Start 读出上次的执行记录、排好每个任务的下一次时间并开始按计划执行。
//
// 补跑：上次记下的计划时间已经过去（服务当时没在运行），启动 5 分钟后补跑一次；
// 清理转码缓存在启动时立即执行一次。从没安排过的任务（全新安装）没有错过什么，按正常周期开始。
func (s *Scheduler) Start(ctx context.Context) error {
	if err := s.arm(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("scheduler has closed")
	}
	stop := context.AfterFunc(ctx, s.cancel)
	s.unsubscribe = func() { stop() }
	if s.opts.Settings != nil {
		unsubscribe := s.opts.Settings.Subscribe(func(key string) {
			if key == "backup.time" || key == "backup.enabled" {
				s.rearm(DBBackup)
			}
		})
		s.unsubscribe = func() { stop(); unsubscribe() }
	}
	s.work.Go(s.loop)
	return nil
}

// arm 读出上次的执行记录并排好每个任务的下一次时间。
func (s *Scheduler) arm(ctx context.Context) error {
	saved, err := s.load(ctx)
	if err != nil {
		return err
	}
	now := s.opts.Now()
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return errors.New("scheduler already started")
	}
	s.started = true
	var persist []*task
	for _, t := range s.tasks {
		if state, ok := saved[t.name]; ok {
			t.state = state
		}
		missed := (t.state.NextRunAt > 0 && !time.Unix(t.state.NextRunAt, 0).After(now)) || t.state.LastStartedAt > t.state.LastFinishedAt
		switch {
		case !t.enabled():
			t.due = time.Time{}
		case t.name == CacheCleanup:
			t.due = now
		case skippedLowDisk(t):
			t.waitDisk = true
			t.due = now.Add(diskRetry)
		case missed:
			t.due = now.Add(catchUpDelay)
			t.planned = t.due
			continue
		default:
			t.due = next(t.schedule(), now)
		}
		t.planned = t.due
		persist = append(persist, t)
	}
	s.mu.Unlock()
	for _, t := range persist {
		s.saveNext(t)
	}
	return nil
}

// Close 停止调度并等正在执行的任务退出。
func (s *Scheduler) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	unsubscribe := s.unsubscribe
	s.mu.Unlock()
	if unsubscribe != nil {
		unsubscribe()
	}
	s.cancel()
	s.work.Wait()
}

func (s *Scheduler) loop() {
	for {
		wait := s.advance(s.ctx)
		timer := time.NewTimer(wait)
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return
		case <-s.wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// advance 把已经到时间的任务依次执行完（一次只跑一个），返回到下一个任务还要等多久。
func (s *Scheduler) advance(ctx context.Context) time.Duration {
	for ctx.Err() == nil {
		now := s.opts.Now()
		s.mu.Lock()
		var pick *task
		for _, t := range s.tasks {
			if !t.due.IsZero() && (pick == nil || t.due.Before(pick.due)) {
				pick = t
			}
		}
		if pick == nil {
			s.mu.Unlock()
			return idleWait
		}
		if pick.due.After(now) {
			wait := pick.due.Sub(now)
			s.mu.Unlock()
			return wait
		}
		planned, due, waitDisk := pick.planned, pick.due, pick.waitDisk
		s.mu.Unlock()
		if waitDisk && s.dataDiskLow() {
			s.mu.Lock()
			if pick.waitDisk && pick.due.Equal(due) {
				pick.due = now.Add(diskRetry)
			}
			s.mu.Unlock()
			continue
		}

		if pick.defers && s.opts.Playback != nil && now.Sub(planned) < deferLimit && s.opts.Playback.Active() {
			// 有人正在观看：过半小时再看，最多推迟一天。
			s.mu.Lock()
			pick.deferred = true
			pick.due = now.Add(deferInterval)
			s.mu.Unlock()
			s.saveNext(pick)
			continue
		}
		if pick.lock.TryLock() {
			s.execute(ctx, pick)
			pick.lock.Unlock()
		}
		if ctx.Err() != nil {
			return idleWait
		}
		// 手动执行正占着的话，这一轮不再重复，直接排下一个周期。
		s.reschedule(pick)
	}
	return idleWait
}

// reschedule 按周期排好任务的下一次时间。
func (s *Scheduler) reschedule(t *task) {
	now := s.opts.Now()
	s.mu.Lock()
	enabled := t.enabled()
	t.waitDisk = enabled && skippedLowDisk(t)
	if t.waitDisk {
		t.due = now.Add(diskRetry)
	} else if enabled {
		t.due = next(t.schedule(), now)
	} else {
		t.due = time.Time{}
	}
	t.planned = t.due
	t.deferred = false
	s.mu.Unlock()
	s.saveNext(t)
}

func skippedLowDisk(t *task) bool {
	return t != nil && t.name == DBBackup && t.state.LastStatus == "skipped" && t.state.LastDetail["reason"] == "disk_low"
}

// rearm 在周期或开关变了之后重新排时间，并唤醒调度循环。
func (s *Scheduler) rearm(name string) {
	if t := s.find(name); t != nil {
		s.reschedule(t)
	}
	s.notify()
}

func (s *Scheduler) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Scheduler) findLocked(name string) *task {
	for _, t := range s.tasks {
		if t.name == name {
			return t
		}
	}
	return nil
}

func (s *Scheduler) find(name string) *task {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.findLocked(name)
}

func (s *Scheduler) acquire(name string) (*task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.findLocked(name)
	if t == nil {
		return nil, ErrUnknown
	}
	if s.closed || !t.lock.TryLock() {
		return nil, ErrRunning
	}
	t.running = true
	s.work.Add(1)
	return t, nil
}

// Trigger 立即在后台执行一个任务并返回它此刻的状态；任务正在执行时返回 ErrRunning。
func (s *Scheduler) Trigger(name string) (State, error) {
	t, err := s.acquire(name)
	if err != nil {
		return State{}, err
	}
	go func() {
		defer s.work.Done()
		defer t.lock.Unlock()
		s.execute(schedule.WithManual(s.ctx), t)
		s.settle(t)
	}()
	return s.snapshot(t), nil
}

// Run 立即执行一个任务并等它结束。
func (s *Scheduler) Run(ctx context.Context, name string) (State, error) {
	t, err := s.acquire(name)
	if err != nil {
		return State{}, err
	}
	defer s.work.Done()
	defer t.lock.Unlock()
	ctx, cancel := context.WithCancel(schedule.WithManual(ctx))
	stop := context.AfterFunc(s.ctx, cancel)
	defer func() { stop(); cancel() }()
	s.execute(ctx, t)
	s.settle(t)
	return s.snapshot(t), nil
}

// settle 在手动执行之后调用：被推迟的任务既然已经做完，就回到正常周期。
func (s *Scheduler) settle(t *task) {
	s.mu.Lock()
	deferred := t.deferred || t.waitDisk || skippedLowDisk(t)
	s.mu.Unlock()
	if deferred {
		s.reschedule(t)
		s.notify()
	}
}

// execute 执行一次任务并记下开始、结束、结果与明细。调用方必须持有 t.lock。
func (s *Scheduler) execute(ctx context.Context, t *task) {
	started := s.opts.Now()
	s.mu.Lock()
	t.running = true
	t.state.LastStartedAt = started.Unix()
	s.mu.Unlock()
	s.write("INSERT INTO task_state(name,last_started_at) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET last_started_at=excluded.last_started_at,last_finished_at=NULL", t.name, started.Unix())

	runCtx, cancel := context.WithTimeout(ctx, runTimeout)
	detail, skipped, err := guarded(runCtx, t.run)
	cancel()
	if ctx.Err() != nil && err != nil {
		s.mu.Lock()
		t.running = false
		s.mu.Unlock()
		return
	}

	status := "ok"
	switch {
	case err != nil:
		status = "failed"
		slog.Error("maintenance task failed", "task", t.name, "err", err)
		if s.opts.Activity != nil && ctx.Err() == nil && !t.external {
			if recordErr := s.opts.Activity.Record(context.WithoutCancel(ctx), "error", "task.failed", map[string]any{"task": t.name}, 0); recordErr != nil {
				slog.Warn("record task failure", "err", recordErr)
			}
		}
	case skipped:
		status = "skipped"
	}
	if detail == nil {
		detail = map[string]any{}
	}
	raw, marshalErr := json.Marshal(detail)
	if marshalErr != nil {
		raw, detail = []byte("{}"), map[string]any{}
	}
	finished := s.opts.Now()
	s.mu.Lock()
	t.running = false
	t.state.LastFinishedAt = finished.Unix()
	t.state.LastStatus = status
	t.state.LastDetail = detail
	s.mu.Unlock()
	s.write("UPDATE task_state SET last_finished_at=?,last_status=?,last_detail=? WHERE name=?", finished.Unix(), status, string(raw), t.name)
}

// guarded 让任务里的意外崩溃只算一次失败，不拖垮整个程序。
func guarded(ctx context.Context, run func(context.Context) (map[string]any, bool, error)) (detail map[string]any, skipped bool, err error) {
	defer func() {
		if reason := recover(); reason != nil {
			err = fmt.Errorf("task panicked: %v", reason)
		}
	}()
	return run(ctx)
}

// write 记录任务状态。状态要在任务被取消（程序退出）时也写得进去，所以不用任务自己的上下文。
func (s *Scheduler) write(query string, args ...any) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := s.opts.Database.Write.ExecContext(ctx, query, args...); err != nil {
		slog.Warn("save maintenance task state", "err", err)
	}
}

func (s *Scheduler) saveNext(t *task) {
	s.mu.Lock()
	var due any
	if !t.due.IsZero() {
		due = t.due.Unix()
		t.state.NextRunAt = t.due.Unix()
	} else {
		t.state.NextRunAt = 0
	}
	s.mu.Unlock()
	s.write("INSERT INTO task_state(name,next_run_at) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET next_run_at=excluded.next_run_at", t.name, due)
}

func (s *Scheduler) load(ctx context.Context) (map[string]State, error) {
	rows, err := s.opts.Database.Read.QueryContext(ctx, "SELECT name,last_started_at,last_finished_at,last_status,last_detail,next_run_at FROM task_state")
	if err != nil {
		return nil, fmt.Errorf("read maintenance task state: %w", err)
	}
	defer rows.Close()
	saved := map[string]State{}
	for rows.Next() {
		var state State
		var started, finished, nextRun sql.NullInt64
		var status, detail sql.NullString
		if err = rows.Scan(&state.Name, &started, &finished, &status, &detail, &nextRun); err != nil {
			return nil, fmt.Errorf("read maintenance task state: %w", err)
		}
		state.LastStartedAt, state.LastFinishedAt, state.NextRunAt, state.LastStatus = started.Int64, finished.Int64, nextRun.Int64, status.String
		if detail.Valid && detail.String != "" {
			// 读不懂的明细当作没有，不影响任务本身。
			_ = json.Unmarshal([]byte(detail.String), &state.LastDetail)
		}
		saved[state.Name] = state
	}
	return saved, rows.Err()
}

func (s *Scheduler) snapshot(t *task) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := t.state
	state.Schedule = t.schedule()
	state.Enabled = t.enabled()
	state.Running = t.running
	state.Deferred = t.deferred
	state.NextRunAt = 0
	if !t.due.IsZero() {
		state.NextRunAt = t.due.Unix()
	}
	if t.name == DBBackup {
		state.Keep = s.backupKeep()
	}
	return state
}

// States 返回全部任务此刻的状态，顺序固定。
func (s *Scheduler) States() []State {
	s.mu.Lock()
	list := slices.Clone(s.tasks)
	s.mu.Unlock()
	states := make([]State, 0, len(list))
	for _, t := range list {
		if !t.external {
			states = append(states, s.snapshot(t))
		}
	}
	return states
}

// Manual 表示这一次执行是手动"立即执行"触发的，不是按计划。
func Manual(ctx context.Context) bool { return schedule.Manual(ctx) }

// Register 登记（或替换）一个外部任务——插件声明的定时任务。它与维护任务共用同一个调度循环：
// 同一时间只运行一个实例，手动与定时互斥，上次的执行记录保存在 task_state。
// 上次记下的计划时间已经过去时（服务当时没在运行），5 分钟后补跑一次。
func (s *Scheduler) Register(name string, schedule Schedule, run func(context.Context) (map[string]any, bool, error)) {
	t := &task{name: name, schedule: func() Schedule { return schedule }, enabled: func() bool { return true }, run: run, external: true}
	t.state.Name = name
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	saved, err := s.load(ctx)
	cancel()
	if err == nil {
		if state, ok := saved[name]; ok {
			t.state = state
		}
	}
	now := s.opts.Now()
	planned := time.Unix(t.state.NextRunAt, 0)
	switch {
	case t.state.NextRunAt > 0 && planned.After(now) && schedule.Every == "interval" && planned.Sub(now) <= time.Duration(schedule.IntervalSec)*time.Second:
		// 重启或重新启用后沿用原来的节拍，不从头计时。
		t.due = planned
	case t.state.NextRunAt > 0 && !planned.After(now):
		t.due = now.Add(catchUpDelay)
	default:
		t.due = next(schedule, now)
	}
	t.planned = t.due
	s.mu.Lock()
	s.tasks = append(slices.DeleteFunc(s.tasks, func(existing *task) bool { return existing.name == name }), t)
	s.mu.Unlock()
	s.saveNext(t)
	s.notify()
}

// Unregister 取消一个外部任务；它的执行记录留在 task_state 里。正在执行的那一次由调用方负责中断。
func (s *Scheduler) Unregister(name string) {
	s.mu.Lock()
	s.tasks = slices.DeleteFunc(s.tasks, func(existing *task) bool { return existing.name == name && existing.external })
	s.mu.Unlock()
	s.notify()
}

// State 返回一个任务此刻的状态（含外部任务）。
func (s *Scheduler) State(name string) (State, bool) {
	t := s.find(name)
	if t == nil {
		return State{}, false
	}
	return s.snapshot(t), true
}

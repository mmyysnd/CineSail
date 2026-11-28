package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/activity"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/settings"
)

// clockStub 是测试里可以拨动的时钟。
type clockStub struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clockStub) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clockStub) Set(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

type playbackStub struct {
	active atomic.Bool
	swept  atomic.Int32
}

func (p *playbackStub) Active() bool { return p.active.Load() }
func (p *playbackStub) SweepCache() (int, int64, error) {
	p.swept.Add(1)
	return 2, 4096, nil
}

type fixture struct {
	database *db.DB
	store    *settings.Store
	log      *activity.Store
	clock    *clockStub
	playback *playbackStub
	catalog  *library.Service
	cache    string
	*Scheduler
}

// 2026-03-10 是星期二。
var base = time.Date(2026, 3, 10, 12, 20, 0, 0, time.Local)

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	database, err := db.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store, err := settings.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{database: database, store: store, log: activity.New(database), clock: &clockStub{now: base}, playback: &playbackStub{}, cache: t.TempDir()}
	f.catalog = &library.Service{Database: database, CacheDir: f.cache}
	f.Scheduler = New(Options{Database: database, Settings: store, Activity: f.log, CacheDir: f.cache, Playback: f.playback, Catalog: f.catalog, Now: f.clock.Now})
	t.Cleanup(f.Close)
	return f
}

func (f *fixture) state(t *testing.T, name string) State {
	t.Helper()
	for _, state := range f.States() {
		if state.Name == name {
			return state
		}
	}
	t.Fatalf("no task %s", name)
	return State{}
}

func (f *fixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.database.Read.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *fixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.database.Write.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func TestNextRunTimes(t *testing.T) {
	at := func(month time.Month, day, hour, minute int) time.Time {
		return time.Date(2026, month, day, hour, minute, 0, 0, time.Local)
	}
	sunday, first := 0, 1
	cases := []struct {
		name     string
		schedule Schedule
		after    time.Time
		want     time.Time
	}{
		{"每小时：下一个整点", Schedule{Every: "hour"}, at(3, 10, 12, 20), at(3, 10, 13, 0)},
		{"每小时：整点时排到下一个小时", Schedule{Every: "hour"}, at(3, 10, 13, 0), at(3, 10, 14, 0)},
		{"每天：今天还没到", Schedule{Every: "day", Time: "23:30"}, at(3, 10, 12, 20), at(3, 10, 23, 30)},
		{"每天：今天已过", Schedule{Every: "day", Time: "04:00"}, at(3, 10, 12, 20), at(3, 11, 4, 0)},
		{"每天：正好到点时排到明天", Schedule{Every: "day", Time: "04:10"}, at(3, 10, 4, 10), at(3, 11, 4, 10)},
		{"每周日：周二排到本周日", Schedule{Every: "week", Time: "03:30", Weekday: &sunday}, at(3, 10, 12, 20), at(3, 15, 3, 30)},
		{"每周日：周日过了点排到下周日", Schedule{Every: "week", Time: "03:30", Weekday: &sunday}, at(3, 15, 9, 0), at(3, 22, 3, 30)},
		{"每周日：周日还没到点", Schedule{Every: "week", Time: "03:30", Weekday: &sunday}, at(3, 15, 1, 0), at(3, 15, 3, 30)},
		{"每月 1 日：排到下个月", Schedule{Every: "month", Time: "04:30", Day: &first}, at(3, 10, 12, 20), at(4, 1, 4, 30)},
		{"每月 1 日：当天还没到点", Schedule{Every: "month", Time: "04:30", Day: &first}, at(4, 1, 2, 0), at(4, 1, 4, 30)},
		{"每月 1 日：跨年", Schedule{Every: "month", Time: "04:30", Day: &first}, at(12, 20, 0, 0), time.Date(2027, 1, 1, 4, 30, 0, 0, time.Local)},
	}
	for _, c := range cases {
		if got := next(c.schedule, c.after); !got.Equal(c.want) {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestFirstStartPlansEveryTask(t *testing.T) {
	f := newFixture(t)
	if err := f.arm(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := map[string]time.Time{
		CacheCleanup:   base, // 启动时立即执行一次
		DBBackup:       time.Date(2026, 3, 11, 4, 0, 0, 0, time.Local),
		SessionCleanup: time.Date(2026, 3, 11, 4, 10, 0, 0, time.Local),
		MediaCheck:     time.Date(2026, 3, 15, 3, 30, 0, 0, time.Local),
		DBOptimize:     time.Date(2026, 4, 1, 4, 30, 0, 0, time.Local),
	}
	for name, at := range want {
		if got := f.state(t, name).NextRunAt; got != at.Unix() {
			t.Errorf("%s next run = %s, want %s", name, time.Unix(got, 0), at)
		}
		if saved := f.count(t, "SELECT coalesce(next_run_at,0) FROM task_state WHERE name=?", name); int64(saved) != at.Unix() {
			t.Errorf("%s saved next run = %d", name, saved)
		}
	}
	// 到点的只有清理转码缓存：执行一次，然后排到下一个整点。
	wait := f.advance(context.Background())
	if f.playback.swept.Load() != 1 {
		t.Fatalf("cache cleanup ran %d times", f.playback.swept.Load())
	}
	state := f.state(t, CacheCleanup)
	if state.LastStatus != "ok" || state.NextRunAt != time.Date(2026, 3, 10, 13, 0, 0, 0, time.Local).Unix() || wait != 40*time.Minute {
		t.Fatalf("after first run: %+v wait=%s", state, wait)
	}
	if state.LastDetail["transcodeDirs"] != 2 || state.LastStartedAt != base.Unix() || state.LastFinishedAt != base.Unix() {
		t.Fatalf("detail %+v", state)
	}
}

func TestMissedTasksCatchUpFiveMinutesAfterStart(t *testing.T) {
	f := newFixture(t)
	past := base.Add(-48 * time.Hour).Unix()
	future := base.Add(72 * time.Hour).Unix()
	f.exec(t, "INSERT INTO task_state(name,last_status,last_detail,next_run_at) VALUES(?,?,?,?),(?,?,?,?)",
		SessionCleanup, "ok", `{"sessions":3}`, past, MediaCheck, "failed", `{}`, future)
	if err := f.arm(context.Background()); err != nil {
		t.Fatal(err)
	}
	// 错过了计划时间的任务：启动 5 分钟后补跑。
	missed := f.state(t, SessionCleanup)
	if missed.NextRunAt != base.Add(5*time.Minute).Unix() || missed.LastStatus != "ok" || missed.LastDetail["sessions"] != float64(3) {
		t.Fatalf("missed task: %+v", missed)
	}
	// 没错过的按正常周期重新计算，不沿用旧记录里的时间。
	if state := f.state(t, MediaCheck); state.NextRunAt != time.Date(2026, 3, 15, 3, 30, 0, 0, time.Local).Unix() || state.LastStatus != "failed" {
		t.Fatalf("planned task: %+v", state)
	}
	f.advance(context.Background()) // 清理转码缓存
	f.clock.Set(base.Add(5 * time.Minute))
	f.advance(context.Background())
	done := f.state(t, SessionCleanup)
	if done.LastStartedAt != base.Add(5*time.Minute).Unix() || done.NextRunAt != time.Date(2026, 3, 11, 4, 10, 0, 0, time.Local).Unix() {
		t.Fatalf("after catch-up: %+v", done)
	}
}

func TestRebootDuringCatchUpDoesNotForgetMissedOrInterruptedTasks(t *testing.T) {
	f := newFixture(t)
	when := base.Unix()
	f.exec(t, "INSERT INTO task_state(name,next_run_at,last_started_at) VALUES(?,?,NULL),(?,?,?)", SessionCleanup, when-60, MediaCheck, when+86400, when-10)
	if err := f.arm(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.Close()
	f.clock.Set(base.Add(time.Minute))
	f.Scheduler = New(f.opts)
	t.Cleanup(f.Close)
	if err := f.arm(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{SessionCleanup, MediaCheck} {
		if due := f.state(t, name).NextRunAt; due != when+360 {
			t.Fatalf("second reboot forgot %s; due=%d", name, due)
		}
	}
	f.clock.Set(base.Add(6 * time.Minute))
	f.advance(t.Context())
	for _, name := range []string{SessionCleanup, MediaCheck} {
		state := f.state(t, name)
		if state.LastStatus != "ok" || state.LastFinishedAt != when+360 || state.NextRunAt <= state.LastFinishedAt {
			t.Fatalf("%s not recovered: %+v", name, state)
		}
	}
}

func TestLowDiskBackupResumesOnceWithoutBusyPollingOrDuplicateActivity(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	free := uint64(199 << 20)
	f.opts.DiskFree = func(string) (uint64, error) { return free, nil }
	f.exec(t, "INSERT INTO task_state(name,next_run_at) VALUES(?,?)", DBBackup, base.Add(-time.Hour).Unix())
	if err := f.arm(ctx); err != nil {
		t.Fatal(err)
	}
	f.clock.Set(base.Add(catchUpDelay))
	f.advance(ctx)
	paused := f.state(t, DBBackup)
	if paused.LastStatus != "skipped" || paused.NextRunAt != f.clock.Now().Add(diskRetry).Unix() {
		t.Fatalf("low-disk backup not postponed: %+v", paused)
	}
	for range 3 {
		f.clock.Set(f.clock.Now().Add(diskRetry))
		if wait := f.advance(ctx); wait != diskRetry || f.state(t, DBBackup).LastStartedAt != paused.LastStartedAt {
			t.Fatalf("unnecessary work while paused: %s %+v", wait, f.state(t, DBBackup))
		}
	}
	if len(listDir(t, filepath.Join(f.database.DataDir, "backups"))) != 0 || f.count(t, "SELECT count(*) FROM activity WHERE type='disk.low'") != 1 {
		t.Fatal("repeated writes while disk was low")
	}
	f.Close()
	f.Scheduler = New(f.opts)
	t.Cleanup(f.Close)
	if err := f.arm(ctx); err != nil {
		t.Fatal(err)
	}
	if f.state(t, DBBackup).NextRunAt != f.clock.Now().Add(diskRetry).Unix() {
		t.Fatal("reboot forgot paused backup")
	}
	if err := f.store.Set(ctx, "backup.enabled", false); err != nil {
		t.Fatal(err)
	}
	f.rearm(DBBackup)
	if f.state(t, DBBackup).NextRunAt != 0 {
		t.Fatal("disabled backup kept retrying")
	}
	if err := f.store.Set(ctx, "backup.enabled", true); err != nil {
		t.Fatal(err)
	}
	f.rearm(DBBackup)
	free = 200 << 20
	f.clock.Set(f.clock.Now().Add(diskRetry))
	f.advance(ctx)
	finished := f.state(t, DBBackup)
	if finished.LastStatus != "ok" || finished.NextRunAt != next(finished.Schedule, f.clock.Now()).Unix() || len(listDir(t, filepath.Join(f.database.DataDir, "backups"))) != 1 {
		t.Fatalf("backup did not resume: %+v", finished)
	}
}

func TestBackupScheduleFollowsSettings(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Set(ctx, "backup.time", "23:15"); err != nil {
		t.Fatal(err)
	}
	state := f.state(t, DBBackup)
	if state.NextRunAt != time.Date(2026, 3, 10, 23, 15, 0, 0, time.Local).Unix() || state.Schedule.Time != "23:15" || state.Keep != 7 || !state.Enabled {
		t.Fatalf("after changing time: %+v", state)
	}
	if err := f.store.Set(ctx, "backup.enabled", false); err != nil {
		t.Fatal(err)
	}
	if state = f.state(t, DBBackup); state.Enabled || state.NextRunAt != 0 {
		t.Fatalf("disabled backup still planned: %+v", state)
	}
	// 关掉自动备份后仍然可以手动执行。
	if state, err := f.Run(ctx, DBBackup); err != nil || state.LastStatus != "ok" || state.NextRunAt != 0 {
		t.Fatalf("manual backup: %+v %v", state, err)
	}
}

func TestManualAndScheduledRunsAreExclusive(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	entered, release := make(chan struct{}), make(chan struct{})
	var runs atomic.Int32
	target := f.find(SessionCleanup)
	target.run = func(context.Context) (map[string]any, bool, error) {
		runs.Add(1)
		entered <- struct{}{}
		<-release
		return map[string]any{"sessions": 1}, false, nil
	}
	if err := f.arm(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Trigger("nope"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("unknown task: %v", err)
	}
	state, err := f.Trigger(SessionCleanup)
	if err != nil || !state.Running {
		t.Fatalf("trigger: %+v %v", state, err)
	}
	<-entered
	if _, err = f.Trigger(SessionCleanup); !errors.Is(err, ErrRunning) {
		t.Fatalf("second trigger: %v", err)
	}
	if _, err = f.Run(ctx, SessionCleanup); !errors.Is(err, ErrRunning) {
		t.Fatalf("second run: %v", err)
	}
	// 手动执行还没结束时到了计划时间：这一轮不再重复，直接排下一个周期。
	f.advance(ctx) // 清理转码缓存
	f.clock.Set(time.Date(2026, 3, 11, 4, 10, 0, 0, time.Local))
	f.advance(ctx)
	if runs.Load() != 1 {
		t.Fatalf("task ran %d times while one instance was active", runs.Load())
	}
	if state = f.state(t, SessionCleanup); !state.Running || state.NextRunAt != time.Date(2026, 3, 12, 4, 10, 0, 0, time.Local).Unix() {
		t.Fatalf("while running: %+v", state)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for f.state(t, SessionCleanup).Running {
		if time.Now().After(deadline) {
			t.Fatal("task did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if state = f.state(t, SessionCleanup); state.LastStatus != "ok" || state.LastDetail["sessions"] != 1 {
		t.Fatalf("finished: %+v", state)
	}
}

func TestFailureIsRecordedAndRetriedNextCycle(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	fail := true
	f.find(MediaCheck).run = func(context.Context) (map[string]any, bool, error) {
		if fail {
			return nil, false, errors.New("boom")
		}
		return map[string]any{"items": 0}, false, nil
	}
	f.find(DBOptimize).run = func(context.Context) (map[string]any, bool, error) { panic("unexpected") }
	if err := f.arm(ctx); err != nil {
		t.Fatal(err)
	}
	state, err := f.Run(ctx, MediaCheck)
	if err != nil || state.LastStatus != "failed" {
		t.Fatalf("failed run: %+v %v", state, err)
	}
	if n := f.count(t, "SELECT count(*) FROM activity WHERE type='task.failed' AND level='error' AND params LIKE '%media_check%'"); n != 1 {
		t.Fatalf("task.failed activities = %d", n)
	}
	if saved := f.count(t, "SELECT count(*) FROM task_state WHERE name=? AND last_status='failed' AND last_finished_at IS NOT NULL", MediaCheck); saved != 1 {
		t.Fatal("failure not saved")
	}
	// 任务里的意外崩溃同样只算一次失败。
	if state, err = f.Run(ctx, DBOptimize); err != nil || state.LastStatus != "failed" {
		t.Fatalf("panicking run: %+v %v", state, err)
	}
	// 下个周期照常再试。
	fail = false
	f.advance(ctx)
	f.clock.Set(time.Date(2026, 3, 15, 3, 30, 0, 0, time.Local))
	f.advance(ctx)
	if state = f.state(t, MediaCheck); state.LastStatus != "ok" {
		t.Fatalf("retry: %+v", state)
	}
}

func TestOptimizeWaitsForPlaybackUpToADay(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var runs atomic.Int32
	f.find(DBOptimize).run = func(context.Context) (map[string]any, bool, error) {
		runs.Add(1)
		return nil, false, nil
	}
	if err := f.arm(ctx); err != nil {
		t.Fatal(err)
	}
	f.advance(ctx)
	due := time.Date(2026, 4, 1, 4, 30, 0, 0, time.Local)
	f.playback.active.Store(true)
	f.clock.Set(due)
	f.advance(ctx)
	state := f.state(t, DBOptimize)
	if runs.Load() != 0 || !state.Deferred || state.NextRunAt != due.Add(30*time.Minute).Unix() {
		t.Fatalf("not deferred: runs=%d %+v", runs.Load(), state)
	}
	// 其余任务不推迟。
	if other := f.state(t, SessionCleanup); other.Deferred || other.LastStatus != "ok" {
		t.Fatalf("other task affected: %+v", other)
	}
	// 一直有人在看：每 30 分钟再看一次，推迟满 24 小时后强制执行。
	f.clock.Set(due.Add(23*time.Hour + 30*time.Minute))
	f.advance(ctx)
	if runs.Load() != 0 {
		t.Fatal("ran before the limit")
	}
	f.clock.Set(due.Add(24 * time.Hour))
	f.advance(ctx)
	state = f.state(t, DBOptimize)
	if runs.Load() != 1 || state.Deferred || state.NextRunAt != time.Date(2026, 5, 1, 4, 30, 0, 0, time.Local).Unix() {
		t.Fatalf("not forced: runs=%d %+v", runs.Load(), state)
	}
	// 没人在看时到点就执行。
	f.playback.active.Store(false)
	f.clock.Set(time.Date(2026, 5, 1, 4, 30, 0, 0, time.Local))
	f.advance(ctx)
	if runs.Load() != 2 {
		t.Fatalf("idle run count = %d", runs.Load())
	}
}

func TestBackupKeepsOnlyRecentAutomaticCopies(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	dir := filepath.Join(f.database.DataDir, "backups")
	old := []string{"cinesail-20260101-040000.db", "cinesail-20260102-040000.db", "cinesail-20260102-040000-001.db", "cinesail-20260103-040000.db",
		"cinesail-20260104-040000.db", "cinesail-20260105-040000.db", "cinesail-20260106-040000.db", "cinesail-20260107-040000.db"}
	kept := []string{"cinesail-20260101-040000-manual.db", "cinesail-20260101-040000-pre-migrate.db", "notes.txt"}
	for _, name := range append(append([]string{}, old...), kept...) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	state, err := f.Run(ctx, DBBackup)
	if err != nil || state.LastStatus != "ok" {
		t.Fatalf("backup: %+v %v", state, err)
	}
	// 9 份自动备份留下最近 7 份：最早的两份被删掉。
	if state.LastDetail["removed"] != 2 || state.LastDetail["file"] == "" {
		t.Fatalf("detail %+v", state.LastDetail)
	}
	for _, name := range old[:2] {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s was kept", name)
		}
	}
	for _, name := range append(append([]string{}, old[2:]...), kept...) {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s was removed", name)
		}
	}
	// 新的那一份可以独立打开。
	fresh := filepath.Join(dir, state.LastDetail["file"].(string))
	if info, err := os.Stat(fresh); err != nil || info.Size() == 0 {
		t.Fatalf("new backup: %v", err)
	}

	// 数据目录所在磁盘快满时暂停自动备份，并记一条活动。
	f.opts.DiskFree = func(string) (uint64, error) { return 100 << 20, nil }
	before := len(listDir(t, dir))
	if state, err = f.Run(ctx, DBBackup); err != nil || state.LastStatus != "skipped" || state.LastDetail["reason"] != "disk_low" {
		t.Fatalf("low disk: %+v %v", state, err)
	}
	if len(listDir(t, dir)) != before || f.count(t, "SELECT count(*) FROM activity WHERE type='disk.low'") != 1 {
		t.Fatal("backup written on a full disk, or no activity recorded")
	}
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}

func TestSessionCleanup(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	now := base.UTC().Unix()
	f.exec(t, "INSERT INTO users(id,username,display_name,password_hash,role,policy,created_at) VALUES(1,'admin','Admin','x','admin','{}',0)")
	f.exec(t, "INSERT INTO sessions(id,user_id,persistent,created_at,expires_at,last_seen_at) VALUES('old',1,0,0,?,0),('live',1,0,0,?,0)", now-10, now+3600)
	f.exec(t, "INSERT INTO libraries(id,name,kind,position,created_at) VALUES(1,'电影','movie',0,0)")
	for id := 1; id <= 4; id++ {
		f.exec(t, "INSERT INTO items(id,library_id,type,path,title,sort_title,added_at,updated_at) VALUES(?,1,'movie',?,?,?,0,0)", id, "/m/"+string(rune('a'+id)), "片", "片")
	}
	day := int64(86400)
	// 1：很久以前看完的；2：很久以前看到一半的（还被收藏着）；3：最近看的；4：只有收藏。
	f.exec(t, "INSERT INTO user_data(user_id,item_id,position_ms,played,play_count,last_played_at,favorite,favorited_at) VALUES(1,1,5000,1,1,?,0,NULL),(1,2,90000,0,0,?,1,5),(1,3,70000,0,0,?,0,NULL),(1,4,0,0,0,NULL,1,6)",
		now-200*day, now-200*day, now-10*day)
	for i := range 1005 {
		f.exec(t, "INSERT INTO activity(ts,level,type,params) VALUES(?,'info','auth.login','{}')", i)
	}
	f.exec(t, "INSERT INTO plugins(id,version,api_version,manifest,status,position,installed_at,updated_at) VALUES('demo','1',1,'{}','running',0,0,0)")
	f.exec(t, "INSERT INTO plugin_storage(plugin_id,key,value,expires_at) VALUES('demo','gone','1',?),('demo','fresh','1',?),('demo','forever','1',NULL)", now-1, now+3600)
	f.exec(t, "INSERT INTO search_hits(item_id,hit_at,hits) VALUES(1,?,3),(1,?,2),(2,?,1)", now-30*day-1, now-30*day, now)

	// 观看历史默认永久保留。
	state, err := f.Run(ctx, SessionCleanup)
	if err != nil || state.LastStatus != "ok" {
		t.Fatalf("cleanup: %+v %v", state, err)
	}
	if state.LastDetail["sessions"] != int64(1) || state.LastDetail["history"] != 0 || state.LastDetail["activity"] != int64(5) || state.LastDetail["pluginData"] != int64(1) {
		t.Fatalf("detail %+v", state.LastDetail)
	}
	if state.LastDetail["searchHits"] != int64(1) || f.count(t, "SELECT sum(hits) FROM search_hits") != 3 {
		t.Fatalf("unexpected search hit retention: %+v", state.LastDetail)
	}
	if f.count(t, "SELECT count(*) FROM sessions") != 1 || f.count(t, "SELECT count(*) FROM activity") != 1000 || f.count(t, "SELECT min(ts) FROM activity") != 5 {
		t.Fatal("sessions or activity not trimmed")
	}
	if f.count(t, "SELECT count(*) FROM plugin_storage") != 2 || f.count(t, "SELECT count(*) FROM user_data WHERE last_played_at IS NOT NULL") != 3 {
		t.Fatal("plugin data or history changed unexpectedly")
	}

	if err = f.store.Set(ctx, "history.retention_days", 90); err != nil {
		t.Fatal(err)
	}
	if state, err = f.Run(ctx, SessionCleanup); err != nil || state.LastDetail["history"] != int64(2) {
		t.Fatalf("history cleanup: %+v %v", state, err)
	}
	// 过期的两条移出历史；看完的那条续播位置归零，没看完的保留位置；收藏与"已看"都不动。
	check := func(item int, want string) {
		t.Helper()
		var got string
		if err := f.database.Read.QueryRow("SELECT (last_played_at IS NOT NULL)||'/'||position_ms||'/'||played||'/'||favorite FROM user_data WHERE item_id=?", item).Scan(&got); err != nil || got != want {
			t.Errorf("item %d = %s (%v), want %s", item, got, err, want)
		}
	}
	check(1, "0/0/1/0")
	check(2, "0/90000/0/1")
	check(3, "1/70000/0/0")
	check(4, "0/0/0/1")
}

func TestMediaCheckPurgesLongMissingRecordsOnly(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	media := t.TempDir()
	movie := filepath.Join(media, "movie.mkv")
	if err := os.WriteFile(movie, []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(media, "gone")
	now := base.UTC().Unix()
	day := int64(86400)
	f.exec(t, "INSERT INTO users(id,username,display_name,password_hash,role,policy,created_at) VALUES(1,'admin','Admin','x','admin','{}',0)")
	f.exec(t, "INSERT INTO libraries(id,name,kind,position,created_at) VALUES(1,'电影','movie',0,0),(2,'剧集','series',1,0)")
	f.exec(t, "INSERT INTO library_folders(library_id,path) VALUES(1,?),(2,?)", media, gone)
	item := "INSERT INTO items(id,library_id,parent_id,series_id,type,path,title,sort_title,added_at,updated_at,missing_since) VALUES(?,?,?,?,?,?,'t','t',0,0,?)"
	f.exec(t, item, 1, 1, nil, nil, "movie", movie, nil)           // 还在
	f.exec(t, item, 2, 1, nil, nil, "movie", "/x/old", now-31*day) // 消失超过 30 天
	f.exec(t, item, 3, 1, nil, nil, "movie", "/x/new", now-29*day) // 消失不到 30 天
	f.exec(t, item, 10, 2, nil, nil, "series", "/s", now-40*day)   // 整部剧消失
	f.exec(t, item, 11, 2, 10, 10, "season", "/s/1", now-40*day)
	f.exec(t, item, 12, 2, 11, 10, "episode", "/s/1/e1", now-40*day)
	file := "INSERT INTO media_files(id,item_id,path,size,mtime,fingerprint,added_at,missing_since) VALUES(?,?,?,1,0,'f',0,?)"
	f.exec(t, file, 1, 1, movie, nil)
	f.exec(t, file, 2, 1, "/x/movie.1080p.mkv", now-45*day) // 条目还在，少掉的一个版本
	f.exec(t, file, 3, 2, "/x/old.mkv", now-31*day)
	f.exec(t, file, 4, 3, "/x/new.mkv", now-29*day)
	f.exec(t, file, 5, 12, "/s/1/e1.mkv", now-40*day)
	f.exec(t, "INSERT INTO user_data(user_id,item_id,position_ms,favorite,favorited_at,last_played_at) VALUES(1,1,1000,1,1,1),(1,2,1000,1,1,1),(1,3,1000,1,1,1),(1,12,1000,0,NULL,1)")
	// 数据目录里的生成物：1、3 还有对应的条目；2、12、99 没有了。名字不是编号的不归这里管。
	meta := filepath.Join(f.database.DataDir, "metadata")
	for _, dir := range []string{"items/1", "items/2", "items/3", "items/12", "items/99", "items/notes", "subtitles/1", "subtitles/3", "subtitles/77"} {
		if err := os.MkdirAll(filepath.Join(meta, dir), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(meta, dir, "thumb.jpg"), []byte("img"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	before := snapshot(t, media)

	state, err := f.Run(ctx, MediaCheck)
	if err != nil || state.LastStatus != "ok" {
		t.Fatalf("media check: %+v %v", state, err)
	}
	// 条目 2、10 被清掉（11、12 随 10 一起）；文件记录另清掉 2 号（3、5 号随条目一起）。
	if state.LastDetail["items"] != 2 || state.LastDetail["files"] != 1 || state.LastDetail["artifacts"] != 5 || state.LastDetail["folders"] != 1 {
		t.Fatalf("detail %+v", state.LastDetail)
	}
	if got := f.count(t, "SELECT count(*) FROM items"); got != 2 {
		t.Fatalf("items left = %d", got)
	}
	if f.count(t, "SELECT count(*) FROM items WHERE id IN (1,3)") != 2 || f.count(t, "SELECT count(*) FROM media_files WHERE id IN (1,4)") != 2 || f.count(t, "SELECT count(*) FROM media_files") != 2 {
		t.Fatal("wrong records purged")
	}
	// 进度与收藏随条目一起清掉；还在宽限期里的保留。
	if f.count(t, "SELECT count(*) FROM user_data") != 2 || f.count(t, "SELECT count(*) FROM user_data WHERE item_id IN (1,3)") != 2 {
		t.Fatal("user data not purged with the items")
	}
	for dir, want := range map[string]bool{"items/1": true, "items/3": true, "items/notes": true, "subtitles/1": true, "items/2": false, "items/12": false, "items/99": false, "subtitles/3": false, "subtitles/77": false} {
		_, err := os.Stat(filepath.Join(meta, dir))
		if exists := err == nil; exists != want {
			t.Errorf("metadata/%s exists=%v, want %v", dir, exists, want)
		}
	}
	// 读不到的分类文件夹记一条警告。
	if n := f.count(t, "SELECT count(*) FROM activity WHERE type='scan.folder_unavailable' AND level='warn' AND params LIKE '%\"libraryId\":2%'"); n != 1 {
		t.Fatalf("folder warnings = %d", n)
	}
	// 媒体文件夹里的东西一样都没动。
	if after := snapshot(t, media); after != before {
		t.Fatalf("media folder changed:\n%s\n%s", before, after)
	}
}

// snapshot 记下一个文件夹里每个文件的名字、大小与修改时间。
func snapshot(t *testing.T, root string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		lines = append(lines, path+"|"+info.ModTime().String()+"|"+info.Mode().String()+"|"+time.Duration(info.Size()).String())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

func TestCacheCleanupTrimsLeastRecentlyUsedFirst(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	write := func(name string, size int, age time.Duration) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, make([]byte, size), 0600); err != nil {
			t.Fatal(err)
		}
		when := now.Add(-age)
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
	}
	write("oldest.jpg", 400, 72*time.Hour)
	write("older/1.vtt", 300, 48*time.Hour) // 子文件夹算一项
	write("older/2.vtt", 100, 48*time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "older"), now.Add(-48*time.Hour), now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	write("recent.jpg", 300, time.Hour)
	write("newest.jpg", 200, time.Minute)
	write(".image-stale", 50, 3*time.Hour) // 意外中断剩下的临时文件
	write(".image-busy", 50, time.Minute)  // 正在写的临时文件
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}

	// 没超过上限：只清掉过期的临时文件。
	removed, freed, err := trimCache(context.Background(), dir, 2000, now)
	if err != nil || removed != 1 || freed != 50 || exists(".image-stale") || !exists(".image-busy") || !exists("oldest.jpg") {
		t.Fatalf("under limit: removed=%d freed=%d err=%v", removed, freed, err)
	}
	// 共 1300，上限 1000：从最久没用过的删起，删到 900 以下为止。
	removed, freed, err = trimCache(context.Background(), dir, 1000, now)
	if err != nil || removed != 1 || freed != 400 {
		t.Fatalf("over limit: removed=%d freed=%d err=%v", removed, freed, err)
	}
	if exists("oldest.jpg") || !exists("older/1.vtt") || !exists("recent.jpg") || !exists("newest.jpg") {
		t.Fatal("wrong entries trimmed")
	}
	// 剩 900，上限 300：再删两项（子文件夹整个删掉），最近用过的留下。
	removed, _, err = trimCache(context.Background(), dir, 300, now)
	if err != nil || removed != 2 || exists("older") || exists("recent.jpg") || !exists("newest.jpg") || !exists(".image-busy") {
		t.Fatalf("second trim: removed=%d err=%v", removed, err)
	}
	// 目录不存在时什么都不做。
	if removed, _, err = trimCache(context.Background(), filepath.Join(dir, "missing"), 1, now); err != nil || removed != 0 {
		t.Fatalf("missing dir: %d %v", removed, err)
	}
}

func TestCacheCleanupAndOptimizeRun(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, name := range []string{"images", "subtitles"} {
		if err := os.MkdirAll(filepath.Join(f.cache, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(f.cache, "images", "a.jpg"), []byte("img"), 0600); err != nil {
		t.Fatal(err)
	}
	state, err := f.Run(ctx, CacheCleanup)
	if err != nil || state.LastStatus != "ok" || state.LastDetail["transcodeDirs"] != 2 || state.LastDetail["images"] != 0 || state.LastDetail["freedBytes"] != int64(4096) {
		t.Fatalf("cache cleanup: %+v %v", state, err)
	}
	if _, err = os.Stat(filepath.Join(f.cache, "images", "a.jpg")); err != nil {
		t.Fatal("cache below the limit was trimmed")
	}

	// 数据库整理：空闲页超过两成时收回空间。
	f.exec(t, "CREATE TABLE filler(data TEXT)")
	for range 200 {
		f.exec(t, "INSERT INTO filler(data) VALUES(?)", strings.Repeat("x", 4000))
	}
	f.exec(t, "DROP TABLE filler")
	if state, err = f.Run(ctx, DBOptimize); err != nil || state.LastStatus != "ok" || state.LastDetail["vacuumed"] != true {
		t.Fatalf("optimize: %+v %v", state, err)
	}
	if state, err = f.Run(ctx, DBOptimize); err != nil || state.LastStatus != "ok" || state.LastDetail["vacuumed"] != false {
		t.Fatalf("second optimize: %+v %v", state, err)
	}
	if f.count(t, "SELECT count(*) FROM task_state WHERE last_status='ok' AND last_detail LIKE '%vacuumed%'") != 1 {
		t.Fatal("optimize result not saved")
	}
}

// 插件声明的任务：与维护任务共用调度循环，但不出现在自动维护的列表里；取消登记后不再执行。
func TestExternalTasksRunOnIntervalAndStayOutOfMaintenanceList(t *testing.T) {
	database, err := db.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s := New(Options{Database: database})
	if err = s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	before := len(s.States())
	ran := make(chan bool, 4)
	s.Register("plugin:a.b:refresh", Schedule{Every: "interval", IntervalSec: 3600}, func(ctx context.Context) (map[string]any, bool, error) {
		ran <- Manual(ctx)
		return map[string]any{"message": "done"}, false, nil
	})
	if len(s.States()) != before {
		t.Fatal("external task listed among maintenance tasks")
	}
	state, ok := s.State("plugin:a.b:refresh")
	if !ok || state.NextRunAt == 0 {
		t.Fatalf("external task not scheduled: %+v", state)
	}
	if _, err = s.Trigger("plugin:a.b:refresh"); err != nil {
		t.Fatal(err)
	}
	select {
	case manual := <-ran:
		if !manual {
			t.Fatal("a triggered run must be marked manual")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("external task did not run")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		state, _ = s.State("plugin:a.b:refresh")
		if state.LastStatus == "ok" && state.LastDetail["message"] == "done" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("state not recorded: %+v", state)
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.Unregister("plugin:a.b:refresh")
	if _, err = s.Trigger("plugin:a.b:refresh"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("unregistered task still runs: %v", err)
	}
}

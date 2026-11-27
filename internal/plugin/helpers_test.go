package plugin

import (
	"context"
	"net/netip"
	"sync"
	"time"

	"github.com/mmyysnd/CineSail/internal/schedule"
)

func mustAddr(text string) netip.Addr { return netip.MustParseAddr(text) }

// fakeScheduler 是测试里的调度器：只做"登记、取消、立即执行、查状态"。
// 真正的调度器在 internal/tasks，它对外部任务的处理在那边测试。
type fakeScheduler struct {
	mu    sync.Mutex
	runs  map[string]func(context.Context) (map[string]any, bool, error)
	state map[string]schedule.State
	work  sync.WaitGroup
}

func newFakeScheduler() *fakeScheduler {
	return &fakeScheduler{runs: map[string]func(context.Context) (map[string]any, bool, error){}, state: map[string]schedule.State{}}
}

func (f *fakeScheduler) Register(name string, when schedule.Schedule, run func(context.Context) (map[string]any, bool, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs[name] = run
	f.state[name] = schedule.State{Name: name, Schedule: when, Enabled: true, NextRunAt: time.Now().Add(time.Hour).Unix()}
}

func (f *fakeScheduler) Unregister(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.runs, name)
	delete(f.state, name)
}

func (f *fakeScheduler) State(name string) (schedule.State, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state, ok := f.state[name]
	return state, ok
}

func (f *fakeScheduler) Trigger(name string) (schedule.State, error) {
	f.mu.Lock()
	run, ok := f.runs[name]
	state := f.state[name]
	f.mu.Unlock()
	if !ok {
		return schedule.State{}, schedule.ErrUnknown
	}
	f.work.Go(func() {
		detail, _, err := run(schedule.WithManual(context.Background()))
		f.mu.Lock()
		defer f.mu.Unlock()
		if current, ok := f.state[name]; ok {
			current.LastStatus, current.LastDetail = "ok", detail
			if err != nil {
				current.LastStatus = "failed"
			}
			f.state[name] = current
		}
	})
	return state, nil
}

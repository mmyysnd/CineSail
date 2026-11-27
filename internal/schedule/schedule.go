// Package schedule 放定时任务的公共类型：调度器（internal/tasks）与插件宿主（internal/plugin）都用它，
// 这样两边互不引用。
package schedule

import (
	"context"
	"errors"
)

var (
	// ErrUnknown 表示没有这个名字的任务。
	ErrUnknown = errors.New("unknown maintenance task")
	// ErrRunning 表示这个任务正在执行：手动与定时互斥，同一时间只运行一个实例。
	ErrRunning = errors.New("maintenance task is already running")
)

// Schedule 是任务的周期，界面据此写出"每天 04:00"之类的说明。时间按服务器时区。
type Schedule struct {
	// Every 取 hour / day / week / month / interval。
	Every string `json:"every"`
	// Time 是 HH:MM；每小时执行的任务没有。
	Time string `json:"time,omitempty"`
	// Weekday 只用于 week：0 是周日。
	Weekday *int `json:"weekday,omitempty"`
	// Day 只用于 month：每月几日。
	Day *int `json:"day,omitempty"`
	// IntervalSec 只用于 interval：每隔多少秒（插件声明的任务用）。
	IntervalSec int64 `json:"intervalSec,omitempty"`
}

// State 是一个任务此刻的状态。
type State struct {
	Name     string   `json:"name"`
	Schedule Schedule `json:"schedule"`
	// Enabled 为假表示不按计划执行（自动备份被关掉了）；仍然可以手动执行。
	Enabled bool `json:"enabled"`
	Running bool `json:"running"`
	// Deferred 表示到了时间但有人正在观看，推迟了。
	Deferred       bool           `json:"deferred"`
	LastStartedAt  int64          `json:"lastStartedAt,omitempty"`
	LastFinishedAt int64          `json:"lastFinishedAt,omitempty"`
	LastStatus     string         `json:"lastStatus,omitempty"`
	LastDetail     map[string]any `json:"lastDetail,omitempty"`
	NextRunAt      int64          `json:"nextRunAt,omitempty"`
	// Keep 只有数据库备份有：保留多少份自动备份。
	Keep int `json:"keep,omitempty"`
}

// Run 是一个任务的执行函数：返回执行记录、是否跳过、错误。
type Run func(context.Context) (map[string]any, bool, error)

type manualKey struct{}

// WithManual 标记这一次执行是手动"立即执行"触发的。
func WithManual(ctx context.Context) context.Context {
	return context.WithValue(ctx, manualKey{}, true)
}

// Manual 表示这一次执行是手动"立即执行"触发的，不是按计划。
func Manual(ctx context.Context) bool {
	manual, _ := ctx.Value(manualKey{}).(bool)
	return manual
}

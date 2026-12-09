package auth

import (
	"math"
	"sync"
	"time"
)

type attempt struct {
	expires      time.Time
	count        int
	blockedUntil time.Time
}

// Limiter 的计数只存在内存，过期项在访问时清理，不创建后台协程。
type Limiter struct {
	mu        sync.Mutex
	entries   map[string]attempt
	now       func() time.Time
	nextSweep time.Time
}

const maxLimiterEntries = 10000

// NewLimiter 创建有过期清理和容量上限的内存计数器。
func NewLimiter() *Limiter { return &Limiter{entries: make(map[string]attempt), now: time.Now} }
func (l *Limiter) entry(key string, now time.Time) (attempt, bool) {
	if !now.Before(l.nextSweep) {
		for key, item := range l.entries {
			if !now.Before(item.expires) {
				delete(l.entries, key)
			}
		}
		l.nextSweep = now.Add(time.Minute)
	}
	item, found := l.entries[key]
	if found && !now.Before(item.expires) {
		delete(l.entries, key)
		return attempt{}, true
	}
	return item, found || len(l.entries) < maxLimiterEntries
}
func ceilSeconds(d time.Duration, floor int) int {
	return max(floor, int(math.Ceil(d.Seconds())))
}
func (l *Limiter) blocked(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	item, room := l.entry(key, now)
	if !room {
		return ceilSeconds(l.nextSweep.Sub(now), 1)
	}
	return ceilSeconds(item.blockedUntil.Sub(now), 0)
}
func (l *Limiter) failure(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	item, room := l.entry(key, now)
	if !room {
		return false
	}
	if item.expires.IsZero() {
		item.expires = now.Add(10 * time.Minute)
	}
	item.count++
	trigger := item.count == 10
	if trigger {
		item.blockedUntil = now.Add(15 * time.Minute)
		item.expires = item.blockedUntil
	}
	l.entries[key] = item
	return trigger
}
func (l *Limiter) clear(key string) { l.mu.Lock(); defer l.mu.Unlock(); delete(l.entries, key) }

// Allow 检查固定窗口限速，用于注册与初始化。
func (l *Limiter) Allow(key string, limit int, window time.Duration) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	item, room := l.entry(key, now)
	if !room {
		return ceilSeconds(l.nextSweep.Sub(now), 1)
	}
	if item.expires.IsZero() {
		item.expires = now.Add(window)
	}
	if item.count >= limit {
		return ceilSeconds(item.expires.Sub(now), 1)
	}
	item.count++
	l.entries[key] = item
	return 0
}

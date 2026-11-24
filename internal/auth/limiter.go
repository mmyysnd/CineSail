package auth

import (
	"math"
	"sync"
	"time"
)

type attempt struct {
	first        time.Time
	count        int
	blockedUntil time.Time
}

// Limiter 的计数只存在内存，过期项在访问时清理，不创建后台协程。
type Limiter struct {
	mu      sync.Mutex
	entries map[string]attempt
	now     func() time.Time
}

// NewLimiter 创建有过期清理和容量上限的内存计数器。
func NewLimiter() *Limiter { return &Limiter{entries: make(map[string]attempt), now: time.Now} }
func (l *Limiter) clean(now time.Time, window time.Duration) {
	for key, item := range l.entries {
		if now.After(item.first.Add(window)) && !now.Before(item.blockedUntil) {
			delete(l.entries, key)
		}
	}
	if len(l.entries) >= 10000 {
		var oldestKey string
		oldest := now
		for key, item := range l.entries {
			if item.first.Before(oldest) {
				oldestKey = key
				oldest = item.first
			}
		}
		delete(l.entries, oldestKey)
	}
}
func (l *Limiter) blocked(key string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.clean(now, time.Hour)
	return max(0, int(math.Ceil(l.entries[key].blockedUntil.Sub(now).Seconds())))
}
func (l *Limiter) failure(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.clean(now, 10*time.Minute)
	item := l.entries[key]
	if item.first.IsZero() || now.Sub(item.first) >= 10*time.Minute && !now.Before(item.blockedUntil) {
		item = attempt{first: now}
	}
	item.count++
	trigger := item.count == 10
	if trigger {
		item.blockedUntil = now.Add(15 * time.Minute)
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
	l.clean(now, window)
	item := l.entries[key]
	if item.first.IsZero() || now.Sub(item.first) >= window {
		item = attempt{first: now}
	}
	if item.count >= limit {
		return max(1, int(math.Ceil(item.first.Add(window).Sub(now).Seconds())))
	}
	item.count++
	l.entries[key] = item
	return 0
}

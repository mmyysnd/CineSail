package auth

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

func TestLimiterExpiresEachWindowIndependently(t *testing.T) {
	limiter := NewLimiter()
	now := time.Unix(1, 0)
	limiter.now = func() time.Time { return now }
	limiter.Allow("registration", 1, time.Hour)
	limiter.Allow("brief", 1, time.Minute)
	for range 10 {
		limiter.failure("login")
	}
	now = now.Add(11 * time.Minute)
	limiter.failure("another")
	if limiter.Allow("registration", 1, time.Hour) != 49*60 || limiter.blocked("login") != 4*60 {
		t.Fatal("a shorter window cleared an active counter")
	}
	if _, found := limiter.entries["brief"]; found {
		t.Fatal("expired counter retained")
	}
	for index := len(limiter.entries); index < maxLimiterEntries; index++ {
		limiter.Allow(strconv.Itoa(index), 1, time.Minute)
	}
	if limiter.Allow("overflow", 1, time.Minute) == 0 || len(limiter.entries) != maxLimiterEntries || limiter.blocked("login") == 0 {
		t.Fatal("full counter table lost its bound or an active lock")
	}
	now = now.Add(time.Hour)
	if limiter.Allow("new", 1, time.Minute) != 0 || len(limiter.entries) != 1 {
		t.Fatalf("stale entries after idle: %d", len(limiter.entries))
	}
}

func TestPasswordHashQueueHonorsCancellation(t *testing.T) {
	if cap(hashSlots) != 2 {
		t.Fatalf("hash slots = %d", cap(hashSlots))
	}
	for range cap(hashSlots) {
		hashSlots <- struct{}{}
		defer func() { <-hashSlots }()
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := HashPassword(ctx, "test-password"); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting for hash slot: %v", err)
	}
}

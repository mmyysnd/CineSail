package media

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestProbeBudgetYieldsToVideo(t *testing.T) {
	busy := false
	budget := &WorkBudget{VideoActive: func() bool { return busy }}
	acquire := func() func() {
		t.Helper()
		release, err := budget.AcquireProbe(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return release
	}
	blocked := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		if _, err := budget.AcquireProbe(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("probe unexpectedly admitted", err)
		}
	}
	first, second := acquire(), acquire()
	blocked()
	second()
	busy = true
	blocked()
	first()
	third := acquire()
	third()
	third()
	busy = false
	a, b := acquire(), acquire()
	blocked()
	a()
	b()
}

package media

import (
	"context"
	"sync"
	"time"
)

type WorkBudget struct {
	VideoActive func() bool
	mu          sync.Mutex
	active      int
	changed     chan struct{}
}

func (budget *WorkBudget) AcquireProbe(ctx context.Context) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		limit := 2
		if budget.VideoActive != nil && budget.VideoActive() {
			limit = 1
		}
		budget.mu.Lock()
		if budget.changed == nil {
			budget.changed = make(chan struct{})
		}
		if budget.active < limit {
			budget.active++
			budget.mu.Unlock()
			var once sync.Once
			return func() {
				once.Do(func() {
					budget.mu.Lock()
					budget.active--
					close(budget.changed)
					budget.changed = make(chan struct{})
					budget.mu.Unlock()
				})
			}, nil
		}
		changed := budget.changed
		budget.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		case <-time.After(250 * time.Millisecond):
		}
	}
}

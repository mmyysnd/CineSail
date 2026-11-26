package playback

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"

	"github.com/mmyysnd/CineSail/internal/activity"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/media"
	"github.com/mmyysnd/CineSail/internal/settings"
	"github.com/mmyysnd/CineSail/internal/transcode"
)

func Open(catalog *library.Service, store *settings.Store, configured string) (*Service, error) {
	prober := media.NewProber(configured)
	log := activity.New(catalog.Database)
	engine, err := transcode.New(catalog.CacheDir, prober.FFmpeg, store, func(key string) {
		if err := log.Record(context.Background(), "warn", key, nil, 0); err != nil {
			slog.Warn("record playback warning", "event", key, "err", err)
		}
	})
	if err != nil {
		return nil, err
	}
	engine.SetTimelineCache(catalog.LoadTimeline, catalog.SaveTimeline)
	s := New(catalog, store)
	s.engine, s.prober, s.cacheDir = engine, prober, filepath.Join(catalog.CacheDir, "subtitles")
	s.ProbeBudget = engine.ProbeBudget
	return s, nil
}

func (s *Service) VideoActive() bool { return s.engine != nil && s.engine.VideoActive() }

func (src source) requestContext(request context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(request)
	if src.lifetime == nil {
		return ctx, cancel
	}
	if src.lifetime.Err() != nil {
		cancel()
		return ctx, cancel
	}
	stop := context.AfterFunc(src.lifetime, cancel)
	return ctx, func() { stop(); cancel() }
}

func (s *Service) ServeHLS(w http.ResponseWriter, r *http.Request, owner Owner, id, generation, name string) error {
	src, err := s.touch(owner, id)
	if err != nil {
		return err
	}
	if src.job == nil || src.job.ID() != generation {
		return sessionNotFound()
	}
	ctx, cancel := src.requestContext(r.Context())
	defer cancel()
	err = src.job.Serve(w, r.WithContext(ctx), name)
	s.recordStreamError(id, src.revision, err)
	return err
}

func (s *Service) Status(owner Owner, id string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.find(owner, id)
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	if current.failure != "" {
		result["error"] = current.failure
	}
	return result, nil
}

func (s *Service) recordStreamError(id string, revision uint64, err error) {
	var failure *httpx.APIError
	if !errors.As(err, &failure) || failure.Status == http.StatusNotFound {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.sessions[id]; current != nil && current.src.revision == revision {
		current.failure = failure.Code
	}
}

type flight[T any] struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	value   T
	err     error
}

type flights[T any] struct {
	mu     sync.Mutex
	active map[string]*flight[T]
}

func (group *flights[T]) run(ctx context.Context, key string, work func(context.Context) (T, error)) (T, error) {
	group.mu.Lock()
	entry := group.active[key]
	if entry == nil {
		if group.active == nil {
			group.active = make(map[string]*flight[T])
		}
		jobCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		entry = &flight[T]{done: make(chan struct{}), cancel: cancel}
		group.active[key] = entry
		go func() {
			defer cancel()
			entry.value, entry.err = work(jobCtx)
			group.mu.Lock()
			if group.active[key] == entry {
				delete(group.active, key)
			}
			close(entry.done)
			group.mu.Unlock()
		}()
	}
	entry.waiters++
	group.mu.Unlock()
	select {
	case <-entry.done:
		return entry.value, entry.err
	case <-ctx.Done():
		group.mu.Lock()
		entry.waiters--
		if entry.waiters == 0 && group.active[key] == entry {
			delete(group.active, key)
			entry.cancel()
		}
		group.mu.Unlock()
		var empty T
		return empty, ctx.Err()
	}
}

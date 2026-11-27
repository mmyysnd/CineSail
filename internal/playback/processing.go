package playback

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"time"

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
	if err != nil && ctx.Err() == nil {
		if missing := src.localError(); missing != nil {
			err = missing
		}
	}
	s.recordStreamError(id, src.revision, err)
	return err
}

func (s *Service) Status(owner Owner, id string) (map[string]string, error) {
	src, err := s.touch(owner, id)
	if err != nil {
		return nil, err
	}
	missing := src.localError()
	if missing != nil {
		s.recordStreamError(id, src.revision, missing)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.find(owner, id)
	if err != nil {
		return nil, err
	}
	if current.src.revision == src.revision && current.failure == "source_missing" && missing == nil {
		current.failure = ""
	}
	result := map[string]string{}
	if current.failure != "" {
		result["error"] = current.failure
	}
	return result, nil
}

func (s *Service) recordStreamError(id string, revision uint64, err error) {
	var failure *httpx.APIError
	if !errors.As(err, &failure) || failure.Code == "not_found" {
		return
	}
	s.mu.Lock()
	current := s.sessions[id]
	if current == nil || current.src.revision != revision || current.failure == failure.Code {
		s.mu.Unlock()
		return
	}
	current.failure = failure.Code
	title := current.view.title
	s.mu.Unlock()
	s.recordFailure(context.Background(), title, err)
}

func (s *Service) recordFailure(ctx context.Context, title string, err error) {
	var failure *httpx.APIError
	if !errors.As(err, &failure) || s.Catalog == nil || s.Catalog.Database == nil {
		return
	}
	switch failure.Code {
	case "source_missing", "source_unreachable", "ffmpeg_missing", "transcode_failed", "unsupported", "unresolvable", "proxy_required", "transcode_required":
	default:
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := activity.New(s.Catalog.Database).Record(ctx, "warn", "playback.failed", map[string]any{"title": title, "reason": failure.Code}, 0); err != nil {
		slog.Warn("record playback failure", "reason", failure.Code, "err", err)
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
			defer func() {
				if recover() != nil {
					entry.err = playError(500, "transcode_failed", "media preparation failed")
					slog.Error("media preparation failed unexpectedly")
				}
				group.mu.Lock()
				if group.active[key] == entry {
					delete(group.active, key)
				}
				close(entry.done)
				group.mu.Unlock()
			}()
			entry.value, entry.err = work(jobCtx)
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

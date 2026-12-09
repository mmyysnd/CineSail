package transcode

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/media"
	"github.com/mmyysnd/CineSail/internal/plaindir"
	"github.com/mmyysnd/CineSail/internal/settings"
	"github.com/mmyysnd/CineSail/internal/sysinfo"
)

type Spec struct {
	VideoIndex, VideoOrdinal                           int
	HasVideoIndex                                      bool
	Input, Mode, Quality, VideoCodec, HDR, Fingerprint string
	// Headers 是访问远端输入必须附带的请求头（解析插件给出的），每行一个，以回车换行结尾。
	Headers                                       string
	Remote, Live                                  bool
	Width, Height, MaxWidth, MaxHeight            int
	AudioIndex, Channels, SubtitleIndex, BitDepth int
	MaxBitrateKbps                                int
	Bitrate, DurationMs                           int64
	FPS, SegmentSeconds                           float64
}

type Engine struct {
	root        string
	ffmpeg      string
	ffprobe     string
	ProbeBudget *media.WorkBudget
	pipeline    *Pipeline
	store       *settings.Store
	warn        func(string)
	free        func(string) (uint64, error)
	now         func() time.Time
	ctx         context.Context
	cancel      context.CancelFunc
	workers     sync.WaitGroup
	unsubscribe func()
	wake        chan struct{}

	mu          sync.Mutex
	jobs        map[string]*Job
	serial      uint64
	closed      bool
	lastDiskLog time.Time
	detecting   bool
	// sized 与 sizedAt 是上一次量到的缓存占用及其时间（见 Stats）。
	sized   int64
	sizedAt time.Time
	sizing  bool
	load    func(context.Context, string) []int64
	save    func(context.Context, string, []int64)
}

func failure(status int, code, message string) error {
	return &httpx.APIError{Status: status, Code: code, Message: message}
}

func unavailable() error { return failure(404, "not_found", "playback resource not found") }

func New(cacheDir, ffmpegPath string, store *settings.Store, warn func(string)) (*Engine, error) {
	if cacheDir == "" {
		return nil, errors.New("empty transcode cache path")
	}
	cache, err := filepath.Abs(cacheDir)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(cache, 0700); err != nil {
		return nil, err
	}
	if err = plainDirectory(cache); err != nil {
		return nil, err
	}
	cache, err = filepath.EvalSymlinks(cache)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(cache, "transcode")
	if ffmpegPath != "" && !filepath.IsAbs(ffmpegPath) {
		if executable, err := filepath.Abs(ffmpegPath); err == nil {
			if _, err := os.Stat(executable); err == nil {
				ffmpegPath = executable
			}
		}
	}
	if err = os.Mkdir(root, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	dir, err := plaindir.Open(root)
	if err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(dir.FS(), ".")
	for _, entry := range entries {
		if err == nil {
			err = dir.RemoveAll(entry.Name())
		}
	}
	_ = dir.Close()
	if err != nil {
		return nil, err
	}
	if warn == nil {
		warn = func(reason string) { slog.Warn("transcode", "reason", reason) }
	}
	ctx, cancel := context.WithCancel(context.Background())
	engine := &Engine{root: root, ffmpeg: ffmpegPath, ffprobe: media.NewProber(ffmpegPath).FFprobe, store: store, warn: warn, free: sysinfo.DiskFree, now: time.Now, ctx: ctx, cancel: cancel,
		wake: make(chan struct{}, 1), jobs: make(map[string]*Job), pipeline: NewPipeline(ffmpegPath, warn)}
	engine.ProbeBudget = &media.WorkBudget{VideoActive: engine.VideoActive}
	engine.workers.Go(engine.watch)
	engine.detect()
	if store != nil {
		engine.unsubscribe = store.Subscribe(func(key string) {
			if key == "transcode.hwaccel" {
				engine.detect()
			}
		})
	}
	return engine, nil
}

func plainDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return errors.New("transcode cache must be a real directory")
	}
	return nil
}

func (engine *Engine) detect() {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if !engine.closed && !engine.detecting && engine.ffmpeg != "" {
		engine.detecting = true
		engine.workers.Go(func() {
			defer func() {
				engine.mu.Lock()
				engine.detecting = false
				engine.mu.Unlock()
			}()
			engine.pipeline.Detect(engine.ctx)
		})
	}
}

func (engine *Engine) SetTimelineCache(load func(context.Context, string) []int64, save func(context.Context, string, []int64)) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	engine.load, engine.save = load, save
}

func validSID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, ch := range id {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}

func validMode(mode string) bool {
	return mode == "video" || mode == "audio" || mode == "remux"
}

func (engine *Engine) Configure(ctx context.Context, sid string, spec Spec, startMs int64) (*Job, error) {
	if !validSID(sid) || spec.Input == "" || !validMode(spec.Mode) {
		return nil, unavailable()
	}
	if engine.ffmpeg == "" {
		return nil, failure(503, "ffmpeg_missing", "FFmpeg is not available")
	}
	if !spec.Live && (spec.DurationMs <= 0 || spec.DurationMs > maxDurationMs) {
		return nil, failure(422, "unsupported", "cannot establish the playback timeline")
	}
	engine.mu.Lock()
	if engine.closed || ctx.Err() != nil {
		engine.mu.Unlock()
		return nil, unavailable()
	}
	previous := engine.jobs[sid]
	if err := engine.capacity(spec.Mode, previous); err != nil {
		engine.mu.Unlock()
		return nil, err
	}
	engine.serial++
	id := strconv.FormatUint(engine.serial, 36)
	parent := filepath.Join(engine.root, sid)
	err := plainDirectory(engine.root)
	if err == nil {
		err = os.Mkdir(parent, 0700)
		if errors.Is(err, fs.ErrExist) {
			err = plainDirectory(parent)
		}
	}
	dir := filepath.Join(parent, id)
	if err == nil {
		err = os.Mkdir(dir, 0700)
	}
	if err != nil {
		engine.mu.Unlock()
		return nil, err
	}
	job := &Job{engine: engine, sid: sid, id: id, dir: dir, spec: spec, pos: max(0, startMs), lastActive: engine.now(), load: engine.load, save: engine.save, handles: make(map[*os.File]struct{})}
	job.reserved.Store(true)
	engine.jobs[sid] = job
	engine.mu.Unlock()
	if previous != nil {
		previous.close()
	}
	select {
	case engine.wake <- struct{}{}:
	default:
	}
	return job, nil
}

func (engine *Engine) hardware() string {
	setting := "auto"
	if engine.store != nil {
		setting = engine.store.GetString("transcode.hwaccel")
	}
	return engine.pipeline.Hardware(setting)
}

func (engine *Engine) capacity(mode string, except *Job) error {
	limit := 8
	if mode == "video" {
		limit = engine.videoLimit()
	}
	for _, other := range engine.jobs {
		if other != except && other.reserved.Load() && (mode == "video") == (other.spec.Mode == "video") {
			limit--
		}
	}
	if limit <= 0 {
		return failure(503, "busy", "transcode concurrency limit reached")
	}
	free, err := engine.free(engine.root)
	if err != nil || free < sysinfo.MinCacheFree {
		if now := engine.now(); engine.lastDiskLog.IsZero() || now.Sub(engine.lastDiskLog) >= time.Hour {
			engine.lastDiskLog = now
			engine.warn("playback.cache_disk_low")
		}
		return failure(503, "busy", "not enough space on the transcode cache volume")
	}
	if engine.cacheFull() {
		for _, job := range engine.jobs {
			if job.reserved.Load() || !job.mu.TryLock() {
				continue
			}
			if !job.reserved.Load() && job.proc == nil {
				job.discard()
			}
			job.mu.Unlock()
		}
		if engine.cacheFull() {
			return failure(503, "busy", "transcode cache limit reached")
		}
	}
	return nil
}

func (engine *Engine) cacheFull() bool {
	limit := engine.cacheLimit()
	threshold := limit - limit/20
	var size int64
	err := filepath.WalkDir(engine.root, func(_ string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err == nil {
			size += info.Size()
			if size >= threshold {
				return fs.SkipAll
			}
		}
		return err
	})
	return err != nil || size >= threshold
}

func (engine *Engine) reserve(job *Job) error {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.closed || engine.jobs[job.sid] != job {
		return unavailable()
	}
	if !job.reserved.Load() {
		if err := engine.capacity(job.spec.Mode, job); err != nil {
			return err
		}
		job.reserved.Store(true)
	}
	return nil
}

func (engine *Engine) VideoActive() bool {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	for _, job := range engine.jobs {
		if job.spec.Mode == "video" && job.running.Load() {
			return true
		}
	}
	return false
}

func (engine *Engine) Stop(sid string) {
	engine.mu.Lock()
	job := engine.jobs[sid]
	delete(engine.jobs, sid)
	engine.mu.Unlock()
	if job != nil {
		job.close()
	}
}

func (engine *Engine) Close() {
	engine.mu.Lock()
	if engine.unsubscribe != nil {
		engine.unsubscribe()
		engine.unsubscribe = nil
	}
	engine.closed = true
	engine.cancel()
	jobs := engine.jobs
	engine.jobs = make(map[string]*Job)
	engine.mu.Unlock()
	var stopping sync.WaitGroup
	for _, job := range jobs {
		stopping.Go(job.close)
	}
	stopping.Wait()
	engine.workers.Wait()
}

func (engine *Engine) watch() {
	for {
		engine.mu.Lock()
		jobs := make([]*Job, 0, len(engine.jobs))
		for _, job := range engine.jobs {
			jobs = append(jobs, job)
		}
		engine.mu.Unlock()
		var tick <-chan time.Time
		if len(jobs) != 0 {
			tick = time.After(300 * time.Millisecond)
		}
		select {
		case <-engine.ctx.Done():
			return
		case <-engine.wake:
		case <-tick:
			for _, job := range jobs {
				job.maintain()
			}
		}
	}
}

type Job struct {
	engine   *Engine
	sid, id  string
	dir      string
	spec     Spec
	load     func(context.Context, string) []int64
	save     func(context.Context, string, []int64)
	reserved atomic.Bool
	running  atomic.Bool

	mu                    sync.Mutex
	handles               map[*os.File]struct{}
	line                  *timeline
	proc                  *Process
	first, frontier       int
	liveFloor, liveEdge   int
	liveEpoch, liveSerial int
	liveStarted           bool
	pruned                int
	pruneAgain            []int
	pos, demand           int64
	lastActive, pausedAt  time.Time
	lastOutput            time.Time
	demandAt              time.Time
	soft, throttled, dead bool
	finished              bool
	err                   error
	init                  []byte
}

func (job *Job) ID() string { return job.id }

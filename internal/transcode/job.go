package transcode

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const segmentWait = 20 * time.Second

func segmentName(index int) string { return fmt.Sprintf("seg-%05d.m4s", index) }

func parseSegment(name string) (int, bool) {
	raw := strings.TrimSuffix(strings.TrimPrefix(name, "seg-"), ".m4s")
	if len(raw) < 5 || len(raw) > 9 {
		return 0, false
	}
	index, err := strconv.Atoi(raw)
	return index, err == nil && index >= 0 && name == segmentName(index)
}

func (job *Job) timeline(ctx context.Context) {
	if job.line != nil || job.spec.Live {
		return
	}
	var cues []int64
	if job.spec.Mode != "video" {
		if !job.spec.Remote && job.load != nil && job.spec.Fingerprint != "" {
			cues = job.load(ctx, job.spec.Fingerprint)
		}
		if len(cues) == 0 {
			if job.spec.Remote {
				cues = remoteCues(ctx, job.spec.Input, job.spec.Headers, job.spec.VideoOrdinal)
			} else {
				cues = readCues(ctx, job.spec.Input, job.spec.VideoOrdinal)
				if len(cues) == 0 {
					cues = localMP4Cues(ctx, job.spec.Input, job.spec.VideoOrdinal)
				}
				if len(cues) == 0 {
					cues = job.engine.packetCues(ctx, job.spec)
				}
			}
			if !job.spec.Remote && len(cues) > 0 && job.save != nil && job.spec.Fingerprint != "" {
				job.save(ctx, job.spec.Fingerprint, cues)
			}
		}
	}
	if ctx.Err() == nil {
		job.line = makeTimeline(job.spec.DurationMs, cues)
	}
}

func (job *Job) Serve(w http.ResponseWriter, r *http.Request, name string) error {
	index, segment := parseSegment(name)
	if !segment && name != "index.m3u8" && name != "init.mp4" {
		return unavailable()
	}
	ctx, cancel := context.WithTimeout(r.Context(), segmentWait)
	defer cancel()
	poll := time.NewTicker(40 * time.Millisecond)
	defer poll.Stop()
	var first, end int
	prepared := false
	for {
		job.mu.Lock()
		if job.dead || ctx.Err() != nil {
			err := unavailable()
			if !job.dead && errors.Is(ctx.Err(), context.DeadlineExceeded) {
				// 后台巡检可能刚在同一时刻判定卡死并记下失败：已有结论时照实返回，不报“繁忙”。
				if job.stalled() || job.err != nil {
					err = job.err
				} else {
					err = failure(503, "busy", "media segment is not ready")
				}
			}
			job.mu.Unlock()
			return err
		}
		if !prepared {
			job.timeline(ctx)
			if !job.spec.Live && job.line == nil {
				job.mu.Unlock()
				return unavailable()
			}
			if segment && !job.spec.Live && index >= len(job.line.cuts)-1 {
				job.mu.Unlock()
				return unavailable()
			}
			job.lastActive = job.engine.now()
			if name == "index.m3u8" && !job.spec.Live {
				playlist := job.line.playlist()
				job.mu.Unlock()
				serveBytes(w, r, name, "application/vnd.apple.mpegurl", strings.NewReader(playlist))
				return nil
			}
			switch {
			case segment && !job.spec.Live:
				first, end = job.line.cuts[index], job.line.cuts[index+1]
				job.demand, job.demandAt = job.line.atoms[first], job.lastActive
			case segment:
				first, end = index, index+1
			case !job.spec.Live:
				first = job.line.atomAt(job.pos)
			}
		}
		asset, done, err := job.asset(name, first, end)
		if err == nil && !done {
			err = job.ensure(first, !prepared, segment)
		}
		job.mu.Unlock()
		prepared = true
		if err != nil {
			return err
		}
		if done {
			defer asset.close()
			serveBytes(w, r, name, asset.kind, asset.reader)
			return nil
		}
		select {
		case <-ctx.Done():
		case <-job.engine.ctx.Done():
			return unavailable()
		case <-poll.C:
		}
	}
}

func serveBytes(w http.ResponseWriter, r *http.Request, name, kind string, reader io.ReadSeeker) {
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, name, time.Time{}, reader)
}

type asset struct {
	reader io.ReadSeeker
	kind   string
	close  func()
}

func (job *Job) asset(name string, first, end int) (asset, bool, error) {
	switch name {
	case "index.m3u8":
		return job.livePlaylistAsset()
	case "init.mp4":
		return job.initAsset(name)
	default:
		return job.segmentAsset(first, end)
	}
}

func (job *Job) livePlaylistAsset() (asset, bool, error) {
	if job.proc == nil && !job.finished {
		return asset{}, false, nil
	}
	playlist, err := os.ReadFile(filepath.Join(job.dir, "work.m3u8"))
	if err != nil || !bytes.Contains(playlist, []byte("#EXTINF:")) {
		return asset{}, false, nil
	}
	floor, edge := scanPlaylistSegments(playlist)
	if floor < 0 {
		return asset{}, false, nil
	}
	if edge > job.liveEdge {
		job.lastOutput = job.engine.now()
	}
	job.liveFloor, job.liveEdge = floor, max(edge, job.liveEdge)
	if job.liveSerial > 0 {
		serial := job.liveSerial
		marker := ""
		if floor == job.liveEpoch {
			serial--
			marker = "#EXT-X-DISCONTINUITY\n"
		}
		playlist = bytes.Replace(playlist, []byte("#EXT-X-MEDIA-SEQUENCE:"), []byte(fmt.Sprintf("#EXT-X-DISCONTINUITY-SEQUENCE:%d\n#EXT-X-MEDIA-SEQUENCE:", serial)), 1)
		if marker != "" {
			playlist = bytes.Replace(playlist, []byte("#EXTINF:"), []byte(marker+"#EXTINF:"), 1)
		}
	}
	return asset{bytes.NewReader(playlist), "application/vnd.apple.mpegurl", func() {}}, true, nil
}

func (job *Job) initAsset(name string) (asset, bool, error) {
	if len(job.init) == 0 {
		if _, err := os.Stat(filepath.Join(job.dir, "work.m3u8")); err != nil {
			return asset{}, false, nil
		}
		data, err := os.ReadFile(filepath.Join(job.dir, name))
		if err != nil || len(data) == 0 {
			return asset{}, false, nil
		}
		job.init = data
	}
	return asset{bytes.NewReader(job.init), "video/mp4", func() {}}, true, nil
}

func (job *Job) segmentAsset(first, end int) (asset, bool, error) {
	if job.spec.Live && first < job.liveFloor {
		return asset{}, false, unavailable()
	}
	if job.proc != nil {
		job.readFrontier()
	}
	if (job.proc != nil || job.finished || job.err != nil) && end > job.first && end > job.frontier {
		return asset{}, false, nil
	}
	if end-first > 1024 {
		return asset{}, false, failure(422, "unsupported", "too many fragments in one segment")
	}
	var readers []io.Reader
	var files []*os.File
	closeAll := func() {
		for _, file := range files {
			_ = file.Close()
		}
	}
	var size int64
	for index := first; index < end; index++ {
		file, err := openSegment(filepath.Join(job.dir, segmentName(index)))
		if err != nil {
			closeAll()
			if errors.Is(err, fs.ErrNotExist) || pendingFile(err) {
				return asset{}, false, nil
			}
			return asset{}, false, err
		}
		files = append(files, file)
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			closeAll()
			return asset{}, false, unavailable()
		}
		readers = append(readers, file)
		size += info.Size()
	}
	for _, file := range files {
		job.handles[file] = struct{}{}
	}
	reader := &fragmentReader{files: files, size: size, reader: io.MultiReader(readers...)}
	return asset{reader, "video/iso.segment", func() {
		job.mu.Lock()
		defer job.mu.Unlock()
		closeAll()
		for _, file := range files {
			delete(job.handles, file)
		}
	}}, true, nil
}

type fragmentReader struct {
	files  []*os.File
	size   int64
	pos    int64
	reader io.Reader
}

func (reader *fragmentReader) Read(data []byte) (int, error) {
	count, err := reader.reader.Read(data)
	reader.pos += int64(count)
	return count, err
}

func (reader *fragmentReader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekEnd:
		offset += reader.size
	case io.SeekCurrent:
		offset += reader.pos
	case io.SeekStart:
	default:
		return 0, errors.New("invalid seek")
	}
	if offset < 0 {
		return 0, errors.New("negative seek")
	}
	remaining := offset
	var readers []io.Reader
	for _, file := range reader.files {
		info, err := file.Stat()
		if err != nil {
			return 0, err
		}
		if remaining >= info.Size() {
			remaining -= info.Size()
			continue
		}
		readers = append(readers, io.NewSectionReader(file, remaining, info.Size()-remaining))
		remaining = 0
	}
	reader.reader, reader.pos = io.MultiReader(readers...), offset
	return offset, nil
}

func (job *Job) ensure(first int, allowSeek, segment bool) error {
	job.observe()
	if job.err != nil {
		return job.err
	}
	if job.spec.Live {
		if segment && (first < job.liveFloor || first > max(job.liveEdge, job.frontier)+12) {
			return unavailable()
		}
		if job.proc != nil {
			return nil
		}
		if segment && job.finished {
			return unavailable()
		}
		return job.start(max(job.frontier, job.liveEdge))
	}
	if job.proc != nil {
		at := min(job.frontier, len(job.line.atoms)-1)
		far := first < job.first || (first < job.frontier && first < job.pruned)
		if !far && first > job.frontier {
			boundary := job.line.atoms[at] + 4*segmentMs
			if segment {
				ordinal := job.line.segmentAt(at)
				boundary = job.line.atoms[job.line.cuts[min(ordinal+4, len(job.line.cuts)-1)]]
			}
			far = job.line.atoms[first] > boundary
		}
		if !far || !allowSeek {
			return nil
		}
		job.halt()
	} else if job.finished && job.first == first && !allowSeek {
		return failure(500, "transcode_failed", "encoder produced an incomplete stream")
	}
	return job.start(first)
}

func (line *timeline) segmentAt(atom int) int {
	return max(0, sort.SearchInts(line.cuts, atom+1)-1)
}

func (job *Job) start(first int) error {
	if err := job.engine.reserve(job); err != nil {
		return err
	}
	spec := job.spec
	var seek int64
	if job.line != nil {
		seek = job.line.atoms[first]
		if job.line.cued {
			spec.SegmentSeconds = 0.001
			if first > 0 {
				seek += job.line.origin
			}
		}
	}
	if job.spec.Live {
		if job.liveStarted {
			job.liveSerial++
		}
		job.liveStarted, job.liveEpoch = true, first
		job.liveFloor = first
		job.discard()
	}
	hardware := "software"
	if !job.soft && spec.Mode == "video" {
		hardware = job.engine.hardware()
	}
	_ = os.Remove(filepath.Join(job.dir, "work.m3u8"))
	proc, err := job.engine.pipeline.Start(spec, job.dir, first, seek, hardware)
	if err != nil {
		job.err = failure(500, "transcode_failed", "cannot start media processing")
		job.reserved.Store(false)
		return job.err
	}
	job.proc, job.first, job.frontier = proc, first, first
	job.lastOutput = job.engine.now()
	job.pruned = min(job.pruned, first)
	job.finished, job.throttled = false, false
	job.running.Store(true)
	return nil
}

func scanPlaylistSegments(playlist []byte) (floor, edge int) {
	floor, edge = -1, -1
	for line := range strings.SplitSeq(string(playlist), "\n") {
		if index, ok := parseSegment(strings.TrimSpace(line)); ok {
			if floor < 0 {
				floor = index
			}
			edge = max(edge, index+1)
		}
	}
	return floor, edge
}

func (job *Job) readFrontier() {
	playlist, err := os.ReadFile(filepath.Join(job.dir, "work.m3u8"))
	if err != nil {
		return
	}
	if _, edge := scanPlaylistSegments(playlist); edge > job.frontier {
		job.frontier = edge
		job.lastOutput = job.engine.now()
	}
}

func (job *Job) observe() {
	if job.proc == nil {
		return
	}
	job.readFrontier()
	select {
	case <-job.proc.Done():
		job.readFrontier()
		proc := job.proc
		job.proc = nil
		job.running.Store(false)
		job.finished = true
		if proc.Err() != nil {
			if !job.soft && proc.Fallback() {
				job.soft = true
				job.discard()
				job.err = job.start(job.first)
				return
			}
			job.err = failure(500, "transcode_failed", "media processing failed")
		}
		job.reserved.Store(false)
	default:
	}
}

func (job *Job) halt() {
	if job.proc != nil {
		job.readFrontier()
		job.proc.Stop()
		job.proc = nil
		entries, _ := os.ReadDir(job.dir)
		for _, entry := range entries {
			if index, ok := parseSegment(entry.Name()); ok && index >= job.frontier {
				_ = os.Remove(filepath.Join(job.dir, entry.Name()))
			}
		}
	}
	job.running.Store(false)
	job.throttled = false
}

func (job *Job) maintain() {
	job.mu.Lock()
	defer job.mu.Unlock()
	if job.dead {
		return
	}
	job.observe()
	now := job.engine.now()
	idleRelease := job.engine.store == nil || job.engine.store.GetBool("transcode.idle_release")
	if idleRelease && (now.Sub(job.lastActive) >= 90*time.Second || !job.pausedAt.IsZero() && now.Sub(job.pausedAt) >= 2*time.Minute) {
		job.halt()
		if job.spec.Live {
			job.finished = false
		}
		job.reserved.Store(false)
		return
	}
	job.adjust(now)
	job.stalled()
}

func (job *Job) stalled() bool {
	if job.proc == nil || job.throttled || job.engine.now().Sub(job.lastOutput) < segmentWait {
		return false
	}
	job.halt()
	job.err = failure(500, "transcode_failed", "media processing stopped producing segments")
	job.reserved.Store(false)
	job.engine.warn("playback.transcode_timeout")
	return true
}

func (job *Job) adjust(now time.Time) {
	if job.line == nil || job.spec.Live {
		return
	}
	position := job.pos
	if job.demand > position && now.Sub(job.demandAt) < 10*time.Second {
		position = job.demand
	}
	keepFrom := sort.Search(len(job.line.atoms)-1, func(index int) bool { return job.line.atoms[index+1]+60_000 > job.pos })
	if keepFrom > job.pruned && keepFrom-job.pruned > 128 {
		entries, _ := os.ReadDir(job.dir)
		for _, entry := range entries {
			if index, ok := parseSegment(entry.Name()); ok && index < keepFrom && index >= job.pruned {
				job.removeOld(index)
			}
		}
		job.pruned = keepFrom
	} else {
		for job.pruned < keepFrom {
			job.removeOld(job.pruned)
			job.pruned++
		}
	}
	pending := job.pruneAgain
	job.pruneAgain = nil
	for _, index := range pending {
		if index < keepFrom {
			job.removeOld(index)
		}
	}
	if job.proc != nil {
		high, low := int64(180_000), int64(60_000)
		if job.spec.Mode == "video" {
			high, low = 90_000, 30_000
		}
		lead := job.line.atoms[min(job.frontier, len(job.line.atoms)-1)] - position
		if (!job.throttled && lead > high) || (job.throttled && lead <= low) {
			job.throttled = !job.throttled
			job.proc.Pause(job.throttled)
			job.lastOutput = now
		}
	}
}

func (job *Job) removeOld(index int) {
	err := os.Remove(filepath.Join(job.dir, segmentName(index)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		job.pruneAgain = append(job.pruneAgain, index)
	}
}

func (job *Job) Heartbeat(positionMs int64, paused bool) {
	job.mu.Lock()
	defer job.mu.Unlock()
	if job.dead {
		return
	}
	job.lastActive = job.engine.now()
	job.pos = max(0, positionMs)
	job.demandAt = time.Time{}
	if paused && job.pausedAt.IsZero() {
		job.pausedAt = job.lastActive
	} else if !paused {
		job.pausedAt = time.Time{}
	}
	job.adjust(job.lastActive)
}

func (job *Job) discard() {
	entries, _ := os.ReadDir(job.dir)
	for _, entry := range entries {
		_ = os.Remove(filepath.Join(job.dir, entry.Name()))
	}
	job.init, job.pruned, job.finished = nil, 0, false
	job.pruneAgain = nil
}

func (job *Job) close() {
	job.mu.Lock()
	job.dead = true
	job.halt()
	job.reserved.Store(false)
	for file := range job.handles {
		_ = file.Close()
	}
	job.mu.Unlock()
	_ = os.RemoveAll(job.dir)
	_ = os.Remove(filepath.Dir(job.dir))
}

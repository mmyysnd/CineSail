package scanner

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mmyysnd/CineSail/internal/media"
)

const resetProbeSQL = "UPDATE media_files SET container=NULL,duration_ms=NULL,bitrate=NULL,width=NULL,height=NULL,video_codec=NULL,video_profile=NULL,video_level=NULL,bit_depth=NULL,fps=NULL,hdr='',audio_codec=NULL,audio_channels=NULL,audio_atmos=0,streams=NULL,chapters=NULL,keyframes=NULL,probed_at=NULL,probe_error=NULL WHERE id=?"

func (e *Engine) probeFiles(ctx context.Context, libraryID int64, ids []int64, protected []string, report *Report) error {
	// Local STRM targets can disappear independently of the STRM text itself.
	rows, err := e.database.Read.QueryContext(ctx, `SELECT f.id,f.path,f.target,f.missing_since IS NOT NULL,f.probed_at IS NULL,f.target_size,f.target_mtime_ns,coalesce(f.probe_error='file_unavailable',0) FROM media_files f JOIN items i ON i.id=f.item_id WHERE i.library_id=? AND f.is_strm=1 AND f.target_kind='local'`, libraryID)
	if err != nil {
		return err
	}
	type local struct {
		id                int64
		path, target      string
		missing, unprobed bool
		size, mtime       int64
		unavailable       bool
	}
	locals := []local{}
	for rows.Next() {
		var f local
		if err = rows.Scan(&f.id, &f.path, &f.target, &f.missing, &f.unprobed, &f.size, &f.mtime, &f.unavailable); err != nil {
			break
		}
		locals = append(locals, f)
	}
	_ = rows.Close()
	if err != nil {
		return err
	}
	for _, f := range locals {
		unmounted := false
		for _, prefix := range protected {
			if inside(prefix, f.path) {
				unmounted = true
				break
			}
		}
		if unmounted {
			continue
		}
		if err := e.waitForSpace(ctx, libraryID); err != nil {
			return err
		}
		info, statErr := os.Stat(f.target)
		if statErr != nil || !info.Mode().IsRegular() {
			if _, err = e.database.Write.ExecContext(ctx, "UPDATE media_files SET missing_since=coalesce(missing_since,?),probe_error='file_unavailable' WHERE id=?", time.Now().UTC().Unix(), f.id); err != nil {
				return err
			}
			report.Warnings = append(report.Warnings, Warning{"local_target_unavailable", f.path})
		} else if f.missing || f.unprobed || f.unavailable || f.size != info.Size() || f.mtime != info.ModTime().UnixNano() {
			if _, err = e.database.Write.ExecContext(ctx, resetProbeSQL, f.id); err != nil {
				return err
			}
			if _, err = e.database.Write.ExecContext(ctx, "UPDATE media_files SET missing_since=NULL,target_size=?,target_mtime_ns=? WHERE id=?", info.Size(), info.ModTime().UnixNano(), f.id); err != nil {
				return err
			}
			ids = append(ids, f.id)
		}
	}
	if e.options.DisableMedia || !e.prober.Available() || e.prober.FFmpeg == "" {
		return nil
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	seen := map[int64]bool{}
	jobs := make(chan int64)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failure error
	completed := 0
	workers := e.probeLimit()
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			defer func() {
				if cause := recover(); cause != nil {
					cancel(fmt.Errorf("media probe worker panic: %v", cause))
				}
			}()
			for id := range jobs {
				if e.waitForSpace(ctx, libraryID) != nil {
					return
				}
				var path, target, kind string
				var strm bool
				err := e.database.Read.QueryRowContext(ctx, "SELECT path,coalesce(target,''),coalesce(target_kind,''),is_strm FROM media_files WHERE id=? AND missing_since IS NULL", id).Scan(&path, &target, &kind, &strm)
				if err != nil {
					continue
				}
				source := path
				if strm {
					if kind != "local" {
						continue
					}
					source = target
				}
				info, probeErr := e.probe(ctx, source)
				if ctx.Err() != nil {
					return
				}
				if e.waitForSpace(ctx, libraryID) != nil {
					return
				}
				if probeErr != nil {
					_, err = e.database.Write.ExecContext(ctx, "UPDATE media_files SET probed_at=?,probe_error='probe_failed' WHERE id=?", time.Now().UTC().Unix(), id)
					mu.Lock()
					report.Warnings = append(report.Warnings, Warning{"probe_failed", path})
					mu.Unlock()
				} else {
					for n := range info.Streams {
						info.Streams[n].Language = NormalizeLanguage(info.Streams[n].Language)
					}
					_, err = e.database.Write.ExecContext(ctx, `UPDATE media_files SET container=?,duration_ms=?,bitrate=?,width=?,height=?,video_codec=?,video_profile=?,video_level=?,bit_depth=?,fps=?,hdr=?,audio_codec=?,audio_channels=?,audio_atmos=?,streams=?,chapters=?,probed_at=?,probe_error=NULL WHERE id=?`, info.Container, info.DurationMs, info.Bitrate, info.Width, info.Height, info.VideoCodec, info.VideoProfile, info.VideoLevel, info.BitDepth, info.FPS, info.HDR, info.AudioCodec, info.AudioChannels, info.AudioAtmos, jsonText(info.Streams), jsonText(info.Chapters), time.Now().UTC().Unix(), id)
				}
				mu.Lock()
				if err != nil && failure == nil {
					failure = err
				}
				completed++
				e.phase(libraryID, "probe", completed, len(ids))
				mu.Unlock()
			}
		}()
	}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		select {
		case jobs <- id:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return context.Cause(ctx)
		}
	}
	close(jobs)
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return err
	}
	return failure
}

func (e *Engine) probe(ctx context.Context, source string) (media.Info, error) {
	if budget := e.options.ProbeBudget; budget != nil {
		release, err := budget.AcquireProbe(ctx)
		if err != nil {
			return media.Info{}, err
		}
		defer release()
	}
	return e.prober.Probe(ctx, source)
}

type versionInfo struct {
	ID                      int64
	Path, Label, Codec, HDR string
	Part, Width, Height     int
	Bitrate, Duration       int64
	Default                 bool
	oldLabel                string
}

func resolution(v versionInfo) string {
	if v.Width >= 3800 || v.Height >= 2100 {
		return "4K"
	}
	if v.Height >= 1000 {
		return "1080p"
	}
	if v.Height >= 700 {
		return "720p"
	}
	if v.Width > 0 {
		return "SD"
	}
	return ""
}
func (e *Engine) refreshVersions(ctx context.Context, libraryID int64, items []Item, desired map[string]int64) error {
	for _, item := range items {
		if len(item.Versions) == 0 {
			continue
		}
		if err := e.waitForSpace(ctx, libraryID); err != nil {
			return err
		}
		itemID := desired[identity(item.Type, item.Path)]
		rows, err := e.database.Read.QueryContext(ctx, `SELECT f.id,f.path,coalesce(f.version_label,''),coalesce(f.part_number,0),coalesce(f.width,0),coalesce(f.height,0),coalesce(f.bitrate,0),coalesce(f.video_codec,''),f.hdr,coalesce(f.duration_ms,0),f.is_default,coalesce(i.runtime_ms,0),i.is_uhd FROM media_files f JOIN items i ON i.id=f.item_id WHERE f.item_id=? AND f.missing_since IS NULL ORDER BY f.path`, itemID)
		if err != nil {
			return err
		}
		versions := []versionInfo{}
		var runtimeMs int64
		var wasUHD, uhd bool
		for rows.Next() {
			var v versionInfo
			if err = rows.Scan(&v.ID, &v.Path, &v.oldLabel, &v.Part, &v.Width, &v.Height, &v.Bitrate, &v.Codec, &v.HDR, &v.Duration, &v.Default, &runtimeMs, &wasUHD); err != nil {
				break
			}
			uhd = uhd || v.Width >= 3800 || v.Height >= 2100
			versions = append(versions, v)
		}
		_ = rows.Close()
		if err != nil {
			return err
		}
		if len(versions) == 0 {
			continue
		}
		explicit := map[string]string{}
		for _, v := range item.Versions {
			explicit[v.Path] = v.VersionLabel
		}
		paths := make([]string, len(versions))
		for n, v := range versions {
			paths[n] = v.Path
		}
		fallbacks := VersionFallbackLabels(paths)
		names := map[string]int{}
		for i := range versions {
			v := &versions[i]
			label := explicit[v.Path]
			if v.Part > 0 {
				label = fmt.Sprintf("Part %d", v.Part)
			} else if label == "" {
				label = resolution(*v)
				if label != "" {
					if strings.Contains(v.HDR, "dv") {
						label += " Dolby Vision"
					} else if v.HDR != "" {
						label += " HDR"
					}
				} else {
					label = fallbacks[i]
				}
			}
			v.Label = label
			names[label]++
		}
		used := map[string]int{}
		for i := range versions {
			v := &versions[i]
			if names[v.Label] > 1 && v.Codec != "" {
				v.Label += " " + strings.ToUpper(v.Codec)
			}
			used[v.Label]++
			if used[v.Label] > 1 {
				v.Label += fmt.Sprintf(" (%d)", used[v.Label])
			}
		}
		sorted := append([]versionInfo{}, versions...)
		sort.SliceStable(sorted, func(i, j int) bool {
			a, b := sorted[i], sorted[j]
			if a.Width*a.Height != b.Width*b.Height {
				return a.Width*a.Height > b.Width*b.Height
			}
			if a.Bitrate != b.Bitrate {
				return a.Bitrate > b.Bitrate
			}
			return a.Path < b.Path
		})
		defaultID := sorted[0].ID
		changes := wasUHD != uhd || sorted[0].Duration > 0 && sorted[0].Duration != runtimeMs
		for _, version := range versions {
			changes = changes || version.Label != version.oldLabel || version.Default != (version.ID == defaultID)
		}
		if !changes {
			continue
		}
		tx, err := e.database.Write.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		for _, v := range versions {
			if v.Label == v.oldLabel && v.Default == (v.ID == defaultID) {
				continue
			}
			if _, err = tx.ExecContext(ctx, "UPDATE media_files SET version_label=?,is_default=? WHERE id=?", v.Label, v.ID == defaultID, v.ID); err != nil {
				break
			}
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE items SET runtime_ms=coalesce(nullif(?,0),runtime_ms),is_uhd=? WHERE id=?", sorted[0].Duration, uhd, itemID)
		}
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	// Missing local targets and deleted final versions also hide their item.
	_, err := e.database.Write.ExecContext(ctx, `UPDATE items SET missing_since=coalesce(missing_since,?) WHERE library_id=? AND type IN ('movie','episode','video') AND NOT EXISTS(SELECT 1 FROM media_files f WHERE f.item_id=items.id AND f.missing_since IS NULL)`, time.Now().UTC().Unix(), libraryID)
	return err
}
func (e *Engine) thumbnails(ctx context.Context, id int64, report *Report) error {
	if e.options.DisableMedia || e.prober.FFmpeg == "" {
		return nil
	}
	rows, err := e.database.Read.QueryContext(ctx, `SELECT i.id,f.path,coalesce(f.target,''),f.is_strm,i.scan_signature,f.duration_ms FROM items i JOIN media_files f ON f.item_id=i.id AND f.is_default=1 WHERE i.library_id=? AND i.type IN ('episode','video') AND i.missing_since IS NULL AND (i.thumb IS NULL OR i.thumb='') AND i.thumb_attempt<>i.scan_signature AND f.missing_since IS NULL AND f.duration_ms>0 AND (f.is_strm=0 OR f.target_kind='local')`, id)
	if err != nil {
		return err
	}
	type thumb struct {
		id, duration            int64
		path, target, signature string
		strm                    bool
	}
	jobs := []thumb{}
	for rows.Next() {
		var job thumb
		if err = rows.Scan(&job.id, &job.path, &job.target, &job.strm, &job.signature, &job.duration); err != nil {
			break
		}
		jobs = append(jobs, job)
	}
	_ = rows.Close()
	if err != nil {
		return err
	}
	for n, job := range jobs {
		if err := e.waitForSpace(ctx, id); err != nil {
			return err
		}
		for e.options.Transcoding != nil && e.options.Transcoding() {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		e.phase(id, "thumbnail", n, len(jobs))
		if _, err = e.database.Write.ExecContext(ctx, "UPDATE items SET thumb_attempt=? WHERE id=?", job.signature, job.id); err != nil {
			return err
		}
		source := job.path
		if job.strm {
			source = job.target
		}
		path, thumbErr := e.prober.Thumbnail(ctx, source, e.database.DataDir, job.id, job.duration)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if thumbErr != nil {
			report.Warnings = append(report.Warnings, Warning{"thumbnail_failed", job.path})
			continue
		}
		if _, err = e.database.Write.ExecContext(ctx, "UPDATE items SET thumb=?,art_version=art_version+1 WHERE id=?", path, job.id); err != nil {
			return err
		}
	}
	return nil
}

// Badges derives public specifications from a default media version.
func Badges(info media.Info) []string {
	result := []string{}
	if strings.Contains(info.HDR, "dv") {
		result = append(result, "dv")
	}
	for _, hdr := range []string{"hdr10plus", "hdr10", "hlg"} {
		if strings.Contains(info.HDR, hdr) {
			result = append(result, hdr)
			break
		}
	}
	if info.Width >= 3800 || info.Height >= 2100 {
		result = append(result, "4k")
	} else if info.Height >= 700 {
		result = append(result, "hd")
	}
	if info.AudioAtmos {
		result = append(result, "atmos")
	}
	if info.AudioChannels >= 8 {
		result = append(result, "7.1")
	} else if info.AudioChannels >= 6 {
		result = append(result, "5.1")
	}
	return result
}

package library

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/mmyysnd/CineSail/internal/media"
)

func (s *Service) SaveRemoteProbe(ctx context.Context, file PlayFile, info media.Info) error {
	streams, err := json.Marshal(info.Streams)
	if err != nil {
		return err
	}
	chapters, err := json.Marshal(info.Chapters)
	if err != nil {
		return err
	}
	_, err = s.Database.Write.ExecContext(ctx, `UPDATE media_files SET container=?,duration_ms=?,bitrate=?,width=?,height=?,video_codec=?,video_profile=?,video_level=?,bit_depth=?,fps=?,hdr=?,audio_codec=?,audio_channels=?,audio_atmos=?,streams=?,chapters=?,probed_at=?,probe_error=NULL WHERE id=? AND fingerprint=? AND target=? AND is_strm=1 AND missing_since IS NULL`, info.Container, info.DurationMs, info.Bitrate, info.Width, info.Height, info.VideoCodec, info.VideoProfile, info.VideoLevel, info.BitDepth, info.FPS, info.HDR, info.AudioCodec, info.AudioChannels, info.AudioAtmos, string(streams), string(chapters), time.Now().Unix(), file.ID, file.Fingerprint, file.Target)
	return err
}

type keyframeIndex struct {
	Key   string  `json:"key"`
	Times []int64 `json:"times"`
}

func timelineFile(key string) int64 {
	id, _, _ := strings.Cut(key, ":")
	fileID, _ := strconv.ParseInt(id, 10, 64)
	return fileID
}

func (s *Service) LoadTimeline(ctx context.Context, key string) []int64 {
	var raw string
	if err := s.Database.Read.QueryRowContext(ctx, `SELECT keyframes FROM media_files WHERE id=? AND keyframes IS NOT NULL`, timelineFile(key)).Scan(&raw); err != nil {
		return nil
	}
	var index keyframeIndex
	if json.Unmarshal([]byte(raw), &index) != nil || index.Key != key {
		return nil
	}
	return index.Times
}

func (s *Service) SaveTimeline(ctx context.Context, key string, times []int64) {
	if raw, err := json.Marshal(keyframeIndex{key, times}); err == nil {
		_, _ = s.Database.Write.ExecContext(ctx, `UPDATE media_files SET keyframes=? WHERE id=?`, string(raw), timelineFile(key))
	}
}

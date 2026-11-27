package playback

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/mmyysnd/CineSail/internal/media"
)

func cacheHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func (s *Service) subCacheAvailable() bool {
	if s.cacheDir == "" {
		return false
	}
	info, err := os.Lstat(s.cacheDir)
	return err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
}

func (s *Service) readSubCache(name string) ([]byte, bool) {
	if !s.subCacheAvailable() {
		return nil, false
	}
	root, err := os.OpenRoot(s.cacheDir)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	file, err := root.Open(name)
	if err != nil {
		return nil, false
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, 4*maxSubtitleBytes+1))
	return body, err == nil && len(body) <= 4*maxSubtitleBytes
}

func (s *Service) cacheExternal(name string, body []byte) {
	if !s.subCacheAvailable() {
		return
	}
	temp, err := os.CreateTemp(s.cacheDir, ".external-*")
	if err != nil {
		return
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(body)
	if closeErr := temp.Close(); err == nil && closeErr == nil {
		_ = os.Rename(temp.Name(), filepath.Join(s.cacheDir, name))
	}
}

func (s *Service) embeddedSubtitle(ctx context.Context, src source, index int) ([]byte, error) {
	key := cacheHash(src.cacheKey)
	name := filepath.Join(key, strconv.Itoa(index)+".vtt")
	if body, ok := s.readSubCache(name); ok {
		return body, nil
	}
	if !s.subCacheAvailable() || s.prober == nil || s.prober.FFmpeg == "" {
		return nil, engineUnavailable(Remux)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	_, err := s.extractions.run(ctx, key, func(jobCtx context.Context) (struct{}, error) {
		select {
		case s.subtitleSlots <- struct{}{}:
			defer func() { <-s.subtitleSlots }()
		case <-jobCtx.Done():
			return struct{}{}, jobCtx.Err()
		}
		if _, ok := s.readSubCache(name); ok {
			return struct{}{}, nil
		}
		return struct{}{}, s.extractText(jobCtx, key, src)
	})
	if err == nil {
		if body, ok := s.readSubCache(name); ok {
			return body, nil
		}
	}
	return nil, playError(500, "transcode_failed", "could not extract this subtitle")
}

func (s *Service) extractText(ctx context.Context, key string, src source) error {
	dir, err := os.MkdirTemp(s.cacheDir, ".extract-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-protocol_whitelist", "file", "-i", src.path}
	for _, track := range src.embedded {
		index := strconv.Itoa(track.Index)
		codec, format := "webvtt", "webvtt"
		if track.Codec == "ass" || track.Codec == "ssa" {
			codec, format = "copy", "ass"
		}
		args = append(args, "-map", "0:"+index, "-c:s", codec, "-f", format, "-fs", strconv.Itoa(maxSubtitleBytes+1), filepath.Join(dir, index+".raw"))
	}
	if err := media.BackgroundCommand(ctx, s.prober.FFmpeg, args...).Run(); err != nil {
		return err
	}
	for _, track := range src.embedded {
		base := filepath.Join(dir, strconv.Itoa(track.Index))
		stat, err := os.Stat(base + ".raw")
		if err != nil || stat.Size() > maxSubtitleBytes {
			return errors.New("invalid extracted subtitle size")
		}
		raw, err := os.ReadFile(base + ".raw")
		if err != nil {
			return err
		}
		if err := os.WriteFile(base+".vtt", ToWebVTT(raw, track.Codec), 0600); err != nil {
			return err
		}
		if err := os.Remove(base + ".raw"); err != nil {
			return err
		}
	}
	return os.Rename(dir, filepath.Join(s.cacheDir, key))
}

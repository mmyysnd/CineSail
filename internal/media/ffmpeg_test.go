package media

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestParseFFmpegVersion(t *testing.T) {
	tests := []struct {
		in, want string
		wantErr  bool
	}{
		{in: "ffmpeg version 7.1 Copyright (c) 2000-2024 the FFmpeg developers\nbuilt with gcc", want: "7.1"},
		{in: "ffmpeg version 7.1.1-Jellyfin Copyright (c) 2000-2025 the FFmpeg developers\r\n", want: "7.1.1-Jellyfin"},
		{in: "ffmpeg version n8.0-12-gabcdef Copyright", want: "n8.0-12-gabcdef"},
		{in: "something else entirely", wantErr: true},
		{in: "", wantErr: true},
	}
	for _, tt := range tests {
		got, err := parseFFmpegVersion(tt.in)
		if (err != nil) != tt.wantErr {
			t.Errorf("parse(%q) err = %v, wantErr = %v", tt.in, err, tt.wantErr)
			continue
		}
		if got != tt.want {
			t.Errorf("parse(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestFindFFmpegConfigured(t *testing.T) {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, name)
	if err := os.WriteFile(exe, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}

	if got := FindFFmpeg(dir); got != exe {
		t.Errorf("configured directory: got %q, want %q", got, exe)
	}
	if got := FindFFmpeg(exe); got != exe {
		t.Errorf("configured file: got %q, want %q", got, exe)
	}
}

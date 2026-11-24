package config

import (
	"log/slog"
	"path/filepath"
	"testing"
)

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoad(t *testing.T) {
	srv := filepath.Clean("/srv/cs")
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{
			name: "defaults",
			want: Config{Port: 7245, Host: "0.0.0.0", DataDir: "data", CacheDir: filepath.Join("data", "cache"), LogLevel: slog.LevelInfo},
		},
		{
			name: "environment",
			env:  map[string]string{"CINESAIL_PORT": "8080", "CINESAIL_DATA": "/srv/cs", "CINESAIL_LOG_LEVEL": "DEBUG"},
			want: Config{Port: 8080, Host: "0.0.0.0", DataDir: srv, CacheDir: filepath.Join(srv, "cache"), LogLevel: slog.LevelDebug},
		},
		{
			name: "flags override environment",
			args: []string{"--port", "9000", "--host=127.0.0.1", "--cache", "/fast/cache", "--ffmpeg", "/opt/ffmpeg"},
			env:  map[string]string{"CINESAIL_PORT": "8080", "CINESAIL_CACHE": "/slow"},
			want: Config{Port: 9000, Host: "127.0.0.1", DataDir: "data", CacheDir: filepath.Clean("/fast/cache"), FFmpeg: "/opt/ffmpeg", LogLevel: slog.LevelInfo},
		},
		{name: "port not a number", env: map[string]string{"CINESAIL_PORT": "abc"}, wantErr: true},
		{name: "port out of range", args: []string{"--port", "70000"}, wantErr: true},
		{name: "bad log level", args: []string{"--log-level", "loud"}, wantErr: true},
		{name: "unknown flag", args: []string{"--nope"}, wantErr: true},
		{name: "stray argument", args: []string{"extra"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Load(tt.args, envOf(tt.env))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestAddrAndLocalURL(t *testing.T) {
	tests := []struct {
		host, addr, local string
	}{
		{"0.0.0.0", "0.0.0.0:7245", "http://127.0.0.1:7245"},
		{"192.168.1.5", "192.168.1.5:7245", "http://192.168.1.5:7245"},
		{"::", "[::]:7245", "http://[::1]:7245"},
	}
	for _, tt := range tests {
		c := Config{Host: tt.host, Port: 7245}
		if got := c.Addr(); got != tt.addr {
			t.Errorf("Addr(%q) = %q, want %q", tt.host, got, tt.addr)
		}
		if got := c.LocalURL(); got != tt.local {
			t.Errorf("LocalURL(%q) = %q, want %q", tt.host, got, tt.local)
		}
	}
}

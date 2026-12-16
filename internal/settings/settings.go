package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/mmyysnd/CineSail/internal/db"
)

// ErrImmutable protects the one-way initialization marker from later changes.
var ErrImmutable = errors.New("initialization is permanently completed")

type definition struct {
	Default  any
	validate func(json.RawMessage) (json.RawMessage, error)
}

var definitions = map[string]definition{
	"setup.completed_at":        {nil, integer(1, 1<<62)},
	"site.name":                 {"CineSail", text(1, 80)},
	"site.language":             {"zh-CN", enum("zh-CN", "zh-TW", "en")},
	"site.theme":                {"dark", enum("auto", "dark", "light")},
	"access.guest":              {false, boolean},
	"access.registration":       {false, boolean},
	"access.session_days":       {30, integer(0, 365)},
	"guest.policy":              {json.RawMessage(`{"remux":true,"audioTranscode":true,"videoTranscode":false,"proxy":false,"maxBitrateKbps":0,"maxStreams":0,"libraries":"all"}`), policy},
	"transcode.hwaccel":         {"auto", enum("auto", "vaapi", "nvenc", "qsv", "videotoolbox", "none")},
	"transcode.max_video":       {0, integer(0, 128)},
	"transcode.cache_limit_gb":  {20, integer(1, 1048576)},
	"transcode.idle_release":    {true, boolean},
	"network.proxy_concurrency": {8, integer(1, 1024)},
	"network.trusted_proxies":   {[]string{"127.0.0.0/8", "::1/128", "172.16.0.0/12"}, proxies},
	"scan.daily_time":           {"03:00", clockTime},
	"backup.enabled":            {true, boolean},
	"backup.time":               {"04:00", clockTime},
	"backup.keep":               {7, integer(1, 365)},
	"history.retention_days":    {0, integer(0, 3650)},
	"update.last_check":         {nil, object},
}

// Store keeps validated settings in memory; missing keys retain safe defaults.
type Store struct {
	database  *db.DB
	mu        sync.RWMutex
	writeMu   sync.Mutex
	values    map[string]json.RawMessage
	listeners map[int]func(string)
	nextID    int
}

// New loads settings before request handling begins.
func New(ctx context.Context, database *db.DB) (*Store, error) {
	s := &Store{database: database, listeners: make(map[int]func(string))}
	if err := s.Reload(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// Get returns a defensive copy so callers cannot mutate cached JSON.
func (s *Store) Get(key string) json.RawMessage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append(json.RawMessage(nil), s.values[key]...)
}

// Has distinguishes absent settings from defaults, including initialization.
func (s *Store) Has(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.values[key]
	return ok
}

// GetBool reads a boolean setting.
func (s *Store) GetBool(key string) bool {
	var v bool
	_ = json.Unmarshal(s.Get(key), &v)
	return v
}

// GetString reads a string setting.
func (s *Store) GetString(key string) string {
	var v string
	_ = json.Unmarshal(s.Get(key), &v)
	return v
}

// GetInt reads an integer setting.
func (s *Store) GetInt(key string) int {
	var v int
	_ = json.Unmarshal(s.Get(key), &v)
	return v
}

// GetStrings reads an independent array of strings.
func (s *Store) GetStrings(key string) []string {
	var v []string
	_ = json.Unmarshal(s.Get(key), &v)
	return v
}

// Validate normalizes a setting and rejects unknown keys and invalid values.
func Validate(key string, value any) (json.RawMessage, error) {
	d, ok := definitions[key]
	if !ok {
		return nil, errors.New("unknown setting")
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if string(raw) == "null" {
		return nil, errors.New("setting cannot be null")
	}
	return d.validate(raw)
}

const upsertSettingSQL = "INSERT INTO settings(key,value,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at"

// Set commits before publishing a change to subscribers.
func (s *Store) Set(ctx context.Context, key string, value any) error {
	raw, err := Validate(key, value)
	if err != nil {
		return fmt.Errorf("invalid setting %s: %w", key, err)
	}
	callbacks, err := s.setLocked(ctx, key, raw)
	if err != nil {
		return err
	}
	notify(callbacks, key)
	return nil
}

func (s *Store) setLocked(ctx context.Context, key string, raw json.RawMessage) ([]func(string), error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if key == "setup.completed_at" {
		var count int
		if err := s.database.Read.QueryRowContext(ctx, "SELECT count(*) FROM settings WHERE key=?", key).Scan(&count); err != nil {
			return nil, err
		}
		if count > 0 {
			return nil, ErrImmutable
		}
	}
	if _, err := s.database.Write.ExecContext(ctx, upsertSettingSQL, key, string(raw), time.Now().UTC().Unix()); err != nil {
		return nil, fmt.Errorf("save setting: %w", err)
	}
	s.mu.Lock()
	s.values[key] = append(json.RawMessage(nil), raw...)
	s.mu.Unlock()
	// Snapshot listeners while holding writeMu; callers invoke them after unlocking
	// so subscribers can read or write settings without deadlocking.
	return s.callbacks(), nil
}

// InvalidError 列出一次批量修改里没有通过校验的键。
type InvalidError struct{ Keys []string }

func (e *InvalidError) Error() string { return "invalid settings: " + strings.Join(e.Keys, ", ") }

// Update 一次修改多项设置：逐项校验，全部通过才在同一个事务里写入，然后通知订阅者。
// 返回真正变了的键（值与原来相同的不算）。初始化标记不能经这里修改。
func (s *Store) Update(ctx context.Context, values map[string]any) ([]string, error) {
	normalized := make(map[string]json.RawMessage, len(values))
	var invalid []string
	for key, value := range values {
		raw, err := Validate(key, value)
		if err != nil || key == "setup.completed_at" {
			invalid = append(invalid, key)
			continue
		}
		normalized[key] = raw
	}
	if len(invalid) > 0 {
		sort.Strings(invalid)
		return nil, &InvalidError{Keys: invalid}
	}
	changed, callbacks, err := s.updateLocked(ctx, normalized)
	if err != nil || len(changed) == 0 {
		return changed, err
	}
	notify(callbacks, changed...)
	return changed, nil
}

func (s *Store) updateLocked(ctx context.Context, normalized map[string]json.RawMessage) ([]string, []func(string), error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var changed []string
	s.mu.RLock()
	for key, raw := range normalized {
		if string(s.values[key]) != string(raw) {
			changed = append(changed, key)
		}
	}
	s.mu.RUnlock()
	sort.Strings(changed)
	if len(changed) == 0 {
		return nil, nil, nil
	}
	tx, err := s.database.Write.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("save settings: %w", err)
	}
	now := time.Now().UTC().Unix()
	for _, key := range changed {
		if _, err = tx.ExecContext(ctx, upsertSettingSQL, key, string(normalized[key]), now); err != nil {
			_ = tx.Rollback()
			return nil, nil, fmt.Errorf("save settings: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("save settings: %w", err)
	}
	s.mu.Lock()
	for _, key := range changed {
		s.values[key] = normalized[key]
	}
	s.mu.Unlock()
	return changed, s.callbacks(), nil
}

// Reload publishes changes made by a shared transaction such as initialization.
func (s *Store) Reload(ctx context.Context) error {
	changed, callbacks, err := s.reloadLocked(ctx)
	if err != nil {
		return err
	}
	notify(callbacks, changed...)
	return nil
}

func (s *Store) reloadLocked(ctx context.Context) ([]string, []func(string), error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	values := make(map[string]json.RawMessage, len(definitions))
	for key, d := range definitions {
		if d.Default != nil {
			raw, _ := json.Marshal(d.Default)
			values[key] = raw
		}
	}
	rows, err := s.database.Read.QueryContext(ctx, "SELECT key,value FROM settings")
	if err != nil {
		return nil, nil, fmt.Errorf("load settings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, raw string
		if err = rows.Scan(&key, &raw); err != nil {
			return nil, nil, fmt.Errorf("load settings: %w", err)
		}
		if _, known := definitions[key]; !known {
			continue
		}
		values[key], err = Validate(key, json.RawMessage(raw))
		if err != nil {
			return nil, nil, fmt.Errorf("load settings: %w", err)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("load settings: %w", err)
	}
	s.mu.Lock()
	old := s.values
	s.values = values
	s.mu.Unlock()
	var changed []string
	for key, value := range values {
		if string(old[key]) != string(value) {
			changed = append(changed, key)
		}
	}
	return changed, s.callbacks(), nil
}

func notify(callbacks []func(string), keys ...string) {
	for _, key := range keys {
		for _, callback := range callbacks {
			callback(key)
		}
	}
}

// Subscribe receives keys after successful writes; unsubscribe removes it.
func (s *Store) Subscribe(callback func(string)) func() {
	s.mu.Lock()
	id := s.nextID
	s.nextID++
	s.listeners[id] = callback
	s.mu.Unlock()
	return func() { s.mu.Lock(); delete(s.listeners, id); s.mu.Unlock() }
}
func (s *Store) callbacks() []func(string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]func(string), 0, len(s.listeners))
	for _, callback := range s.listeners {
		list = append(list, callback)
	}
	return list
}

func boolean(raw json.RawMessage) (json.RawMessage, error) {
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}
func enum(options ...string) func(json.RawMessage) (json.RawMessage, error) {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		if slices.Contains(options, v) {
			return json.Marshal(v)
		}
		return nil, errors.New("unsupported value")
	}
}
func integer(min, max int64) func(json.RawMessage) (json.RawMessage, error) {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		var v int64
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		if v < min || v > max {
			return nil, errors.New("value out of range")
		}
		return json.Marshal(v)
	}
}
func text(min, max int) func(json.RawMessage) (json.RawMessage, error) {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		v = strings.TrimSpace(v)
		n := utf8.RuneCountInString(v)
		if n < min || n > max {
			return nil, errors.New("invalid text length")
		}
		return json.Marshal(v)
	}
}

var clockPattern = regexp.MustCompile(`^(?:[01][0-9]|2[0-3]):[0-5][0-9]$`)

func clockTime(raw json.RawMessage) (json.RawMessage, error) {
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	if !clockPattern.MatchString(v) {
		return nil, errors.New("time must use HH:MM")
	}
	return json.Marshal(v)
}
func object(raw json.RawMessage) (json.RawMessage, error) {
	var v map[string]json.RawMessage
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	if v == nil {
		return nil, errors.New("object required")
	}
	return json.Marshal(v)
}
func proxies(raw json.RawMessage) (json.RawMessage, error) {
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, err
	}
	if values == nil || len(values) > 100 {
		return nil, errors.New("invalid proxy list")
	}
	for i, v := range values {
		v = strings.TrimSpace(v)
		if _, err := netip.ParsePrefix(v); err != nil {
			if _, err = netip.ParseAddr(v); err != nil {
				return nil, errors.New("invalid proxy address")
			}
		}
		values[i] = v
	}
	return json.Marshal(values)
}

type playbackPolicy struct {
	Remux          bool            `json:"remux"`
	AudioTranscode bool            `json:"audioTranscode"`
	VideoTranscode bool            `json:"videoTranscode"`
	Proxy          bool            `json:"proxy"`
	MaxBitrateKbps int             `json:"maxBitrateKbps"`
	MaxStreams     int             `json:"maxStreams"`
	Libraries      json.RawMessage `json:"libraries"`
}

func policy(raw json.RawMessage) (json.RawMessage, error) {
	var p playbackPolicy
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.MaxBitrateKbps < 0 || p.MaxBitrateKbps > 1048576000 || p.MaxStreams < 0 || p.MaxStreams > 1024 {
		return nil, errors.New("invalid policy limits")
	}
	var all string
	if json.Unmarshal(p.Libraries, &all) != nil || all != "all" {
		var ids []int64
		if err := json.Unmarshal(p.Libraries, &ids); err != nil || ids == nil {
			return nil, errors.New("libraries must be all or an id array")
		}
		seen := make(map[int64]bool)
		unique := []int64{}
		for _, id := range ids {
			if id <= 0 {
				return nil, errors.New("invalid library id")
			}
			if !seen[id] {
				unique = append(unique, id)
				seen[id] = true
			}
		}
		p.Libraries, _ = json.Marshal(unique)
	}
	if p.VideoTranscode {
		p.AudioTranscode = true
	}
	if p.AudioTranscode {
		p.Remux = true
	}
	if !p.VideoTranscode {
		p.MaxBitrateKbps = 0
	}
	return json.Marshal(p)
}

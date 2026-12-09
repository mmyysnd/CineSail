package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/mmyysnd/CineSail/internal/db"
)

// Store is the shared entry point for administrator-facing business events.
type Store struct{ database *db.DB }

// New binds activity writes to the serialized database pool.
func New(database *db.DB) *Store { return &Store{database: database} }

// MaxEntries 是活动日志最多保留的条数。
const MaxEntries = 1000

var (
	eventPattern  = regexp.MustCompile(`^[a-z][a-z0-9_]*(?:\.[a-z][a-z0-9_]*)+$`)
	sensitiveKeys = []string{"password", "passwd", "token", "secret", "credential", "authorization", "cookie", "apikey"}
)

// Record stores an event and keeps the most recent MaxEntries. Sensitive parameter
// names are rejected recursively; URLs have credentials and query data removed.
func (s *Store) Record(ctx context.Context, level, eventType string, params map[string]any, userID int64) error {
	if level != "info" && level != "warn" && level != "error" {
		return errors.New("invalid activity level")
	}
	if len(eventType) > 100 || !eventPattern.MatchString(eventType) {
		return errors.New("invalid activity type")
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	var decoded any
	if err = json.Unmarshal(raw, &decoded); err != nil {
		return err
	}
	clean, err := sanitize(decoded)
	if err != nil {
		return err
	}
	raw, err = json.Marshal(clean)
	if err != nil {
		return err
	}
	if len(raw) > 16384 {
		return errors.New("activity parameters exceed limit")
	}
	tx, err := s.database.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var user any
	if userID > 0 {
		user = userID
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO activity(ts,level,type,params,user_id) VALUES (?,?,?,?,?)", time.Now().UTC().Unix(), level, eventType, string(raw), user); err != nil {
		return fmt.Errorf("write activity: %w", err)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM activity WHERE id NOT IN (SELECT id FROM activity ORDER BY id DESC LIMIT ?)", MaxEntries); err != nil {
		return err
	}
	return tx.Commit()
}

// Entry 是一条活动记录。只有类型与参数，文案由界面按语言生成。
type Entry struct {
	ID    int64  `json:"id"`
	At    int64  `json:"at"`
	Level string `json:"level"`
	Type  string `json:"type"`
	// Params 始终是一个对象（没有参数时为空对象）。
	Params map[string]any `json:"params"`
}

func (s *Store) LatestID(ctx context.Context) (int64, error) {
	var latest int64
	err := s.database.Read.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM activity").Scan(&latest)
	return latest, err
}

// List 从新到旧返回一页活动记录与总数。
func (s *Store) List(ctx context.Context, offset, limit int) ([]Entry, int, error) {
	var total int
	if err := s.database.Read.QueryRowContext(ctx, "SELECT COUNT(*) FROM activity").Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count activity: %w", err)
	}
	rows, err := s.database.Read.QueryContext(ctx, "SELECT id,ts,level,type,coalesce(params,'') FROM activity ORDER BY id DESC LIMIT ? OFFSET ?", limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("read activity: %w", err)
	}
	defer rows.Close()
	list := []Entry{}
	for rows.Next() {
		var entry Entry
		var raw string
		if err = rows.Scan(&entry.ID, &entry.At, &entry.Level, &entry.Type, &raw); err != nil {
			return nil, 0, fmt.Errorf("read activity: %w", err)
		}
		// 读不懂的参数当作没有：一条记录坏了不该让整页打不开。
		if json.Unmarshal([]byte(raw), &entry.Params) != nil || entry.Params == nil {
			entry.Params = map[string]any{}
		}
		list = append(list, entry)
	}
	return list, total, rows.Err()
}

func sanitize(value any) (any, error) {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			lower := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "_", ""), "-", ""))
			for _, secret := range sensitiveKeys {
				if strings.Contains(lower, secret) {
					return nil, errors.New("sensitive activity parameter rejected")
				}
			}
			clean, err := sanitize(item)
			if err != nil {
				return nil, err
			}
			v[key] = clean
		}
	case []any:
		for i, item := range v {
			clean, err := sanitize(item)
			if err != nil {
				return nil, err
			}
			v[i] = clean
		}
	case string:
		if u, err := url.Parse(v); err == nil && u.Host != "" {
			u.User = nil
			u.RawQuery = ""
			u.Fragment = ""
			return u.String(), nil
		}
	}
	return value, nil
}

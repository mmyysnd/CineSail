// Package setup 负责只能完成一次的初始化事务与只读目录检查。
package setup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/settings"
)

// Request 是初始化向导提交的完整选择。
type Request struct {
	Language string `json:"language"`
	Theme    string `json:"theme"`
	Admin    struct {
		Username string `json:"username"`
		Password string `json:"password"`
	} `json:"admin"`
	Library *Library `json:"library,omitempty"`
	Guest   bool     `json:"guest"`
}

// Library 是向导中可选的第一个媒体分类。
type Library struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Folders []string `json:"folders"`
}

// Service 集中完成初始化；ProtectedDirs 是不能与媒体目录重叠的生成物目录。
type Service struct {
	Database      *db.DB
	Settings      *settings.Store
	ProtectedDirs []string
	AfterComplete func(context.Context)
}

func closed() error {
	return &httpx.APIError{Status: 403, Code: "setup_closed", Message: "setup is permanently closed"}
}

// Done 从数据库读取完成标记，避免其他进程完成初始化后缓存仍允许访问。
func (s *Service) Done(ctx context.Context) (bool, error) {
	var n int
	err := s.Database.Read.QueryRowContext(ctx, "SELECT COUNT(*) FROM settings WHERE key = ?", "setup.completed_at").Scan(&n)
	return n > 0, err
}

// Complete 在同一事务内建立账户、设置、分类与会话，失败时全部撤销。
func (s *Service) Complete(ctx context.Context, req Request, ip, ua string) (*auth.Session, error) {
	done, err := s.Done(ctx)
	if err != nil {
		return nil, err
	}
	if done {
		return nil, closed()
	}
	if fields := s.validateRequest(ctx, &req); len(fields) > 0 {
		return nil, &httpx.APIError{Status: 400, Code: "validation", Message: "invalid setup fields", Fields: fields}
	}
	hash, err := auth.HashPassword(ctx, req.Admin.Password)
	if err != nil {
		return nil, err
	}
	tx, err := s.Database.Write.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// 写池串行；这次读处于写事务内，不能被另一初始化请求越过。
	var existing string
	err = tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", "setup.completed_at").Scan(&existing)
	if err == nil {
		return nil, closed()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	now := time.Now().UTC().Unix()
	policy, _ := json.Marshal(auth.AdminPolicy())
	result, err := tx.ExecContext(ctx, `INSERT INTO users (username,display_name,password_hash,role,policy,created_at) VALUES (?,?,?,?,?,?)`, req.Admin.Username, req.Admin.Username, hash, "admin", string(policy), now)
	if err != nil {
		return nil, err
	}
	userID, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}
	for key, value := range map[string]any{"site.language": req.Language, "site.theme": req.Theme, "access.guest": req.Guest, "setup.completed_at": now} {
		encoded, _ := json.Marshal(value)
		if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, key, string(encoded), now); err != nil {
			return nil, err
		}
	}
	if req.Library != nil {
		l := req.Library
		result, err = tx.ExecContext(ctx, `INSERT INTO libraries(name,kind,position,created_at) VALUES(?,?,?,?)`, l.Name, l.Kind, 0, now)
		if err != nil {
			return nil, err
		}
		id, e := result.LastInsertId()
		if e != nil {
			return nil, e
		}
		for _, p := range l.Folders {
			if _, err = tx.ExecContext(ctx, "INSERT INTO library_folders(library_id,path) VALUES(?,?)", id, p); err != nil {
				return nil, err
			}
		}
	}
	session, err := auth.NewSession(userID, true, s.Settings.GetInt("access.session_days"), ip, ua)
	if err != nil {
		return nil, err
	}
	if err = auth.InsertSession(ctx, tx, session); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO activity(ts,level,type,user_id) VALUES(?,?,?,?)", now, "info", "setup.done", userID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	// 事务已经提交；即使请求断开，当前进程的默认值也必须同步到新设置。
	refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err = s.Settings.Reload(refreshCtx); err != nil {
		return nil, err
	}
	if s.AfterComplete != nil {
		s.AfterComplete(refreshCtx)
	}
	return session, nil
}

func (s *Service) validateRequest(ctx context.Context, req *Request) map[string]string {
	req.Admin.Username = strings.TrimSpace(req.Admin.Username)
	fields := map[string]string{}
	for key, value := range auth.ValidateCredentials(req.Admin.Username, req.Admin.Password) {
		fields["admin."+key] = value
	}
	if _, err := settings.Validate("site.language", req.Language); err != nil {
		fields["language"] = "invalid"
	}
	if req.Theme != "auto" && req.Theme != "dark" && req.Theme != "light" {
		fields["theme"] = "invalid"
	}
	l := req.Library
	if l == nil {
		return fields
	}
	l.Name = strings.TrimSpace(l.Name)
	if n := utf8.RuneCountInString(l.Name); n < 1 || n > 80 {
		fields["library.name"] = "invalid"
	}
	if l.Kind != "movie" && l.Kind != "series" && l.Kind != "video" {
		fields["library.kind"] = "invalid"
	}
	if len(l.Folders) == 0 || len(l.Folders) > 32 {
		fields["library.folders"] = "invalid"
	}
	seen := map[string]bool{}
	for i, p := range l.Folders {
		clean, err := cleanPath(p)
		if err != nil {
			fields["library.folders"] = "invalid"
			return fields
		}
		check, err := CheckPath(ctx, clean)
		if err != nil || !check.Readable || !check.IsDir {
			fields["library.folders"] = "unreadable"
			return fields
		}
		resolved, err := filepath.EvalSymlinks(clean)
		if err != nil {
			fields["library.folders"] = "unreadable"
			return fields
		}
		clean = resolved
		for _, previous := range l.Folders[:i] {
			if overlaps(clean, previous) {
				fields["library.folders"] = "overlap"
			}
		}
		for _, protected := range s.ProtectedDirs {
			if overlaps(clean, protected) {
				fields["library.folders"] = "overlaps_data"
			}
		}
		key := clean
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			fields["library.folders"] = "duplicate"
		}
		seen[key] = true
		l.Folders[i] = clean
	}
	return fields
}

// PathCheck 只返回可读性与当前目录的少量计数，不读取影片内容。
type PathCheck struct {
	Exists   bool `json:"exists"`
	Readable bool `json:"readable"`
	IsDir    bool `json:"isDir"`
	Sample   struct {
		Videos  int `json:"videos"`
		Folders int `json:"folders"`
	} `json:"sample"`
}

func cleanPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if len(p) > 4096 || strings.ContainsRune(p, 0) || !filepath.IsAbs(p) {
		return "", &httpx.APIError{Status: 400, Code: "validation", Message: "absolute directory required", Fields: map[string]string{"path": "invalid"}}
	}
	return filepath.Clean(p), nil
}

// CheckPath 检查绝对目录，最多查看前 200 个子项，不递归或写入。
func CheckPath(ctx context.Context, p string) (PathCheck, error) {
	var result PathCheck
	p, err := cleanPath(p)
	if err != nil {
		return result, err
	}
	info, err := os.Stat(p)
	if err != nil {
		return result, nil
	}
	result.Exists = true
	result.IsDir = info.IsDir()
	if !info.IsDir() {
		return result, nil
	}
	f, err := os.Open(p)
	if err != nil {
		return result, nil
	}
	defer f.Close()
	entries, err := f.ReadDir(200)
	if err != nil && !errors.Is(err, io.EOF) {
		return result, nil
	}
	result.Readable = true
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if entry.IsDir() {
			result.Sample.Folders++
			continue
		}
		switch strings.ToLower(filepath.Ext(entry.Name())) {
		case ".mkv", ".mp4", ".m4v", ".mov", ".avi", ".wmv", ".asf", ".flv", ".f4v", ".webm", ".ts", ".m2ts", ".mts", ".mpg", ".mpeg", ".vob", ".3gp", ".ogv", ".rm", ".rmvb", ".divx", ".strm":
			result.Sample.Videos++
		}
	}
	return result, nil
}

// Directory 是可浏览的目录名与其服务器绝对路径。
type Directory struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// BrowseResult 不包含文件名或文件内容。
type BrowseResult struct {
	Path   string      `json:"path"`
	Parent string      `json:"parent"`
	Dirs   []Directory `json:"dirs"`
}

// Browse 从根开始只列子目录。Windows 起始层列出已挂载的盘符。
func Browse(ctx context.Context, p string) (BrowseResult, error) {
	result := BrowseResult{Dirs: []Directory{}}
	if strings.TrimSpace(p) == "" {
		if runtime.GOOS == "windows" {
			for drive := 'A'; drive <= 'Z'; drive++ {
				root := string(drive) + ":\\"
				if info, err := os.Stat(root); err == nil && info.IsDir() {
					result.Dirs = append(result.Dirs, Directory{Name: root, Path: root})
				}
			}
			return result, nil
		}
		p = string(filepath.Separator)
	}
	p, err := cleanPath(p)
	if err != nil {
		return result, err
	}
	f, err := os.Open(p)
	if err != nil {
		return result, &httpx.APIError{Status: 400, Code: "validation", Message: "directory unreadable", Fields: map[string]string{"path": "unreadable"}}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.IsDir() {
		return result, &httpx.APIError{Status: 400, Code: "validation", Message: "directory required", Fields: map[string]string{"path": "unreadable"}}
	}
	result.Path = p
	result.Parent = filepath.Dir(p)
	if result.Parent == p {
		result.Parent = ""
	}
	for {
		if err = ctx.Err(); err != nil {
			return result, err
		}
		entries, e := f.ReadDir(200)
		if e != nil && !errors.Is(e, io.EOF) {
			return result, e
		}
		for _, entry := range entries {
			isDir := entry.IsDir()
			if entry.Type()&os.ModeSymlink != 0 {
				if info, e := os.Stat(filepath.Join(p, entry.Name())); e == nil {
					isDir = info.IsDir()
				}
			}
			if isDir {
				result.Dirs = append(result.Dirs, Directory{Name: entry.Name(), Path: filepath.Join(p, entry.Name())})
			}
		}
		if errors.Is(e, io.EOF) || len(result.Dirs) >= 1000 {
			break
		}
	}
	sort.Slice(result.Dirs, func(i, j int) bool {
		return strings.ToLower(result.Dirs[i].Name) < strings.ToLower(result.Dirs[j].Name)
	})
	return result, nil
}

func overlaps(a, b string) bool {
	a, e := filepath.Abs(a)
	if e != nil {
		return true
	}
	b, e = filepath.Abs(b)
	if e != nil {
		return true
	}
	if resolved, e := filepath.EvalSymlinks(b); e == nil {
		b = resolved
	}
	if runtime.GOOS == "windows" {
		a = strings.ToLower(a)
		b = strings.ToLower(b)
	}
	inside := func(root, p string) bool {
		rel, e := filepath.Rel(root, p)
		return e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	return inside(a, b) || inside(b, a)
}

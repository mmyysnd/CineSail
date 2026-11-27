package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/setup"
)

// ScanController separates classification management from background scanning.
type ScanController interface {
	Queue(context.Context, int64, bool) error
	Cancel(context.Context, int64) error
}

// Service manages database records while keeping media directories read-only.
type Service struct {
	Database        *db.DB
	ProtectedDirs   []string
	CacheDir        string
	Scanner         ScanController
	InvalidateImage func(context.Context, string) error
	configMu        sync.Mutex
	// search 是内存里的搜索索引，第一次搜索时建立（见 search.go）。
	search searchState
}

// Input contains editable classification settings. Omitted options preserve
// current settings, or use the defaults when creating a classification.
type Input struct {
	Name      string   `json:"name"`
	Kind      string   `json:"kind,omitempty"`
	Folders   []string `json:"folders"`
	Watch     *bool    `json:"watch,omitempty"`
	DailyScan *bool    `json:"dailyScan,omitempty"`
	LocalMeta *bool    `json:"localMeta,omitempty"`
}

// Library includes administrator-only paths and scan settings.
type Library struct {
	Ref
	Position     int             `json:"position"`
	Folders      []string        `json:"folders"`
	Watch        bool            `json:"watch"`
	DailyScan    bool            `json:"dailyScan"`
	LocalMeta    bool            `json:"localMeta"`
	ScanState    string          `json:"scanState"`
	LastScanAt   *int64          `json:"lastScanAt,omitempty"`
	LastScan     json.RawMessage `json:"lastScan,omitempty"`
	CreatedAt    int64           `json:"createdAt"`
	ItemCount    int             `json:"itemCount"`
	EpisodeCount int             `json:"episodeCount"`
	FileCount    int             `json:"fileCount"`
	Posters      []string        `json:"posters"`
	Progress     any             `json:"progress,omitempty"`
}

// ScanState describes persistent scan state and current in-memory progress.
type ScanState struct {
	LibraryID  int64           `json:"libraryId"`
	State      string          `json:"state"`
	LastScanAt *int64          `json:"lastScanAt,omitempty"`
	LastScan   json.RawMessage `json:"lastScan,omitempty"`
	Progress   any             `json:"progress,omitempty"`
}

func itoa(id int64) string { return strconv.FormatInt(id, 10) }
func validation(fields map[string]string) error {
	return &httpx.APIError{Status: 400, Code: "validation", Message: "invalid library fields", Fields: fields}
}
func notFoundError() error {
	return &httpx.APIError{Status: 404, Code: "not_found", Message: "library not found"}
}

func (s *Service) validate(ctx context.Context, in *Input, existing *Library) error {
	in.Name = strings.TrimSpace(in.Name)
	fields := map[string]string{}
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 80 {
		fields["name"] = "invalid"
	}
	if existing != nil {
		if in.Kind != "" && in.Kind != existing.Kind {
			fields["kind"] = "immutable"
		}
		in.Kind = existing.Kind
	}
	if in.Kind != "movie" && in.Kind != "series" && in.Kind != "video" {
		fields["kind"] = "invalid"
	}
	if len(in.Folders) < 1 || len(in.Folders) > 32 {
		fields["folders"] = "invalid"
	}
	cleanFolders := make([]string, 0, len(in.Folders))
	protected := append([]string{s.Database.DataDir, s.CacheDir}, s.ProtectedDirs...)
	for _, p := range in.Folders {
		p = strings.TrimSpace(p)
		if !filepath.IsAbs(p) || len(p) > 4096 || strings.ContainsRune(p, 0) {
			fields["folders"] = "invalid"
			break
		}
		clean := filepath.Clean(p)
		check, err := setup.CheckPath(ctx, clean)
		if err != nil || !check.IsDir || !check.Readable {
			fields["folders"] = "unreadable"
			break
		}
		clean, err = filepath.EvalSymlinks(clean)
		if err != nil {
			fields["folders"] = "unreadable"
			break
		}
		for _, reserved := range protected {
			if reserved != "" && overlaps(clean, reserved) {
				fields["folders"] = "overlaps_data"
			}
		}
		for _, previous := range cleanFolders {
			if overlaps(clean, previous) {
				fields["folders"] = "overlap"
			}
		}
		cleanFolders = append(cleanFolders, clean)
	}
	in.Folders = cleanFolders
	if len(fields) > 0 {
		return validation(fields)
	}
	return nil
}

func overlaps(a, b string) bool {
	a, err := filepath.Abs(a)
	if err != nil {
		return true
	}
	b, err = filepath.Abs(b)
	if err != nil {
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

// Create saves a new classification and schedules its first scan after commit.
func (s *Service) Create(ctx context.Context, in Input) (Library, error) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if err := s.validate(ctx, &in, nil); err != nil {
		return Library{}, err
	}
	watch, daily, local := true, false, true
	if in.Watch != nil {
		watch = *in.Watch
	}
	if in.DailyScan != nil {
		daily = *in.DailyScan
	}
	if in.LocalMeta != nil {
		local = *in.LocalMeta
	}
	tx, err := s.Database.Write.BeginTx(ctx, nil)
	if err != nil {
		return Library{}, fmt.Errorf("begin create library: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO libraries(name,kind,position,watch,daily_scan,local_meta,created_at,scan_state) VALUES(?,?,(SELECT COALESCE(MAX(position),-1)+1 FROM libraries),?,?,?,?,'queued')`, in.Name, in.Kind, watch, daily, local, time.Now().UTC().Unix())
	if err != nil {
		return Library{}, fmt.Errorf("create library: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Library{}, err
	}
	if err = writeFolders(ctx, tx, id, in.Folders); err != nil {
		return Library{}, err
	}
	if err = tx.Commit(); err != nil {
		return Library{}, fmt.Errorf("commit library: %w", err)
	}
	if err = s.resumeScan(ctx, id); err != nil {
		return Library{}, err
	}
	return s.Get(ctx, id)
}

func writeFolders(ctx context.Context, tx *db.WriteTx, id int64, folders []string) error {
	for _, p := range folders {
		if _, err := tx.ExecContext(ctx, "INSERT INTO library_folders(library_id,path) VALUES(?,?)", id, p); err != nil {
			return fmt.Errorf("save library folder: %w", err)
		}
	}
	return nil
}

// Update preserves the content kind and restarts scanning when recognition inputs change.
func (s *Service) Update(ctx context.Context, id int64, in Input) (Library, error) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	l, err := s.Get(ctx, id)
	if err != nil {
		return Library{}, err
	}
	if err = s.validate(ctx, &in, &l); err != nil {
		return Library{}, err
	}
	watch, daily, local := l.Watch, l.DailyScan, l.LocalMeta
	if in.Watch != nil {
		watch = *in.Watch
	}
	if in.DailyScan != nil {
		daily = *in.DailyScan
	}
	if in.LocalMeta != nil {
		local = *in.LocalMeta
	}
	changed := strings.Join(l.Folders, "\x00") != strings.Join(in.Folders, "\x00") || local != l.LocalMeta
	committed := false
	if changed && s.Scanner != nil {
		defer s.restoreScanOnFailure(ctx, id, &committed)
		if err = s.Scanner.Cancel(ctx, id); err != nil {
			return Library{}, err
		}
	}
	tx, err := s.Database.Write.BeginTx(ctx, nil)
	if err != nil {
		return Library{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE libraries SET name=?,watch=?,daily_scan=?,local_meta=?,scan_state=CASE WHEN ? THEN 'queued' ELSE scan_state END WHERE id=?", in.Name, watch, daily, local, changed, id)
	if err != nil {
		return Library{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Library{}, notFoundError()
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM library_folders WHERE library_id=?", id); err != nil {
		return Library{}, err
	}
	if err = writeFolders(ctx, tx, id, in.Folders); err != nil {
		return Library{}, err
	}
	for _, oldRoot := range l.Folders {
		retained := false
		for _, newRoot := range in.Folders {
			if oldRoot == newRoot {
				retained = true
				break
			}
		}
		if !retained {
			if _, err = tx.ExecContext(ctx, "DELETE FROM scan_inventory WHERE library_id=? AND root=?", id, oldRoot); err != nil {
				return Library{}, err
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return Library{}, err
	}
	committed = true
	if changed {
		if err = s.resumeScan(ctx, id); err != nil {
			return Library{}, err
		}
	} else if reconfigure, ok := s.Scanner.(interface {
		Reconfigure(context.Context, int64) error
	}); ok {
		if err = reconfigure.Reconfigure(ctx, id); err != nil {
			return Library{}, err
		}
	}
	return s.Get(ctx, id)
}

func (s *Service) resumeScan(ctx context.Context, id int64) error {
	if reconfigure, ok := s.Scanner.(interface {
		Reconfigure(context.Context, int64) error
	}); ok {
		if err := reconfigure.Reconfigure(ctx, id); err != nil && ctx.Err() == nil {
			slog.Warn("restore library watcher", "library", id, "err", err)
		}
	}
	if scanner, ok := s.Scanner.(interface{ PublishQueued(int64) }); ok {
		scanner.PublishQueued(id)
		return nil
	}
	return s.queue(ctx, id, false)
}

func (s *Service) restoreScanOnFailure(ctx context.Context, id int64, committed *bool) {
	if !*committed {
		_ = s.resumeScan(ctx, id)
	}
}

const librarySelect = `SELECT id,name,kind,position,watch,daily_scan,local_meta,scan_state,last_scan_at,last_scan,created_at FROM libraries`

type rowScanner interface{ Scan(...any) error }

func scanLibrary(row rowScanner) (Library, error) {
	var l Library
	var last sql.NullInt64
	var summary sql.NullString
	err := row.Scan(&l.ID, &l.Name, &l.Kind, &l.Position, &l.Watch, &l.DailyScan, &l.LocalMeta, &l.ScanState, &last, &summary, &l.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return l, notFoundError()
	}
	if err != nil {
		return l, fmt.Errorf("read library: %w", err)
	}
	if last.Valid {
		l.LastScanAt = &last.Int64
	}
	if summary.Valid && json.Valid([]byte(summary.String)) {
		l.LastScan = json.RawMessage(summary.String)
	}
	l.Folders = []string{}
	l.Posters = []string{}
	return l, nil
}

// List returns all classifications in navigation order with their current statistics.
func (s *Service) List(ctx context.Context) ([]Library, error) {
	rows, err := s.Database.Read.QueryContext(ctx, librarySelect+" ORDER BY position,id")
	if err != nil {
		return nil, err
	}
	list := []Library{}
	for rows.Next() {
		l, e := scanLibrary(rows)
		if e != nil {
			rows.Close()
			return nil, e
		}
		list = append(list, l)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if err = s.enrich(ctx, &list[i]); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// Get reads a classification including administrator-only paths.
func (s *Service) Get(ctx context.Context, id int64) (Library, error) {
	l, err := scanLibrary(s.Database.Read.QueryRowContext(ctx, librarySelect+" WHERE id=?", id))
	if err != nil {
		return l, err
	}
	err = s.enrich(ctx, &l)
	return l, err
}

func (s *Service) enrich(ctx context.Context, l *Library) error {
	rows, err := s.Database.Read.QueryContext(ctx, "SELECT path FROM library_folders WHERE library_id=? ORDER BY id", l.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var path string
		if err = rows.Scan(&path); err != nil {
			rows.Close()
			return err
		}
		l.Folders = append(l.Folders, path)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if err = s.Database.Read.QueryRowContext(ctx, `SELECT COUNT(CASE WHEN type IN ('movie','series','video') THEN 1 END),COUNT(CASE WHEN type='episode' THEN 1 END) FROM items WHERE library_id=? AND missing_since IS NULL`, l.ID).Scan(&l.ItemCount, &l.EpisodeCount); err != nil {
		return err
	}
	if err = s.Database.Read.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_files m JOIN items i ON i.id=m.item_id WHERE i.library_id=? AND m.missing_since IS NULL`, l.ID).Scan(&l.FileCount); err != nil {
		return err
	}
	rows, err = s.Database.Read.QueryContext(ctx, `SELECT id,art_version FROM items WHERE library_id=? AND missing_since IS NULL AND type IN ('movie','series','video') AND poster IS NOT NULL AND poster<>'' ORDER BY added_at DESC,id LIMIT 3`, l.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, version int64
		if err = rows.Scan(&id, &version); err != nil {
			rows.Close()
			return err
		}
		l.Posters = append(l.Posters, "/api/images/items/"+itoa(id)+"/poster?v="+itoa(version))
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if status, ok := s.Scanner.(interface{ Status(int64) any }); ok {
		l.Progress = status.Status(l.ID)
	}
	return nil
}

// State combines the durable summary with the scanner's live progress.
func (s *Service) State(ctx context.Context, id int64) (ScanState, error) {
	l, err := s.Get(ctx, id)
	if err != nil {
		return ScanState{}, err
	}
	return ScanState{LibraryID: id, State: l.ScanState, LastScanAt: l.LastScanAt, LastScan: l.LastScan, Progress: l.Progress}, nil
}

// Order accepts every current classification id exactly once, atomically.
func (s *Service) Order(ctx context.Context, ids []int64) error {
	if len(ids) > 10000 {
		return validation(map[string]string{"ids": "invalid"})
	}
	tx, err := s.Database.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT id FROM libraries")
	if err != nil {
		return err
	}
	want := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		want[id] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(ids) != len(want) {
		return validation(map[string]string{"ids": "incomplete"})
	}
	for position, id := range ids {
		if !want[id] {
			return validation(map[string]string{"ids": "invalid"})
		}
		delete(want, id)
		if _, err = tx.ExecContext(ctx, "UPDATE libraries SET position=? WHERE id=?", position, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Service) queue(ctx context.Context, id int64, full bool) error {
	if s.Scanner == nil {
		return nil
	}
	return s.Scanner.Queue(ctx, id, full)
}

// Scan requests an incremental or full scan without doing work in the HTTP request.
func (s *Service) Scan(ctx context.Context, id int64, full bool) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	return s.queue(ctx, id, full)
}

// ScanAll requests scans in classification order; duplicate requests are coalesced by the controller.
func (s *Service) ScanAll(ctx context.Context) error {
	list, err := s.List(ctx)
	if err != nil {
		return err
	}
	for _, l := range list {
		if err = s.queue(ctx, l.ID, false); err != nil {
			return err
		}
	}
	return nil
}

// Delete cancels scanning before removing records and only deletes generated files.
func (s *Service) Delete(ctx context.Context, id int64) error {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	committed := false
	if s.Scanner != nil {
		defer s.restoreScanOnFailure(ctx, id, &committed)
		if err := s.Scanner.Cancel(ctx, id); err != nil {
			return err
		}
	}
	tx, err := s.Database.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT id,poster,backdrop,thumb,logo FROM items WHERE library_id=?", id)
	if err != nil {
		return err
	}
	var itemIDs []int64
	artSources := map[string]bool{}
	for rows.Next() {
		var itemID int64
		var poster, backdrop, thumb, logo sql.NullString
		if err = rows.Scan(&itemID, &poster, &backdrop, &thumb, &logo); err != nil {
			rows.Close()
			return err
		}
		itemIDs = append(itemIDs, itemID)
		for _, source := range []sql.NullString{poster, backdrop, thumb, logo} {
			if source.Valid && source.String != "" {
				artSources[source.String] = true
			}
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	rows, err = tx.QueryContext(ctx, "SELECT m.id FROM media_files m JOIN items i ON i.id=m.item_id WHERE i.library_id=?", id)
	if err != nil {
		return err
	}
	var fileIDs []int64
	for rows.Next() {
		var fileID int64
		if err = rows.Scan(&fileID); err != nil {
			rows.Close()
			return err
		}
		fileIDs = append(fileIDs, fileID)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM libraries WHERE id=?", id); err != nil {
		return err
	}
	// Keep the serialized write transaction open during cleanup so SQLite cannot
	// reuse a removed id for a newly scanned item before its old artwork is gone.
	for _, itemID := range itemIDs {
		if err = removeGenerated(filepath.Join(s.Database.DataDir, "metadata", "items"), itoa(itemID)); err != nil {
			return err
		}
	}
	for _, fileID := range fileIDs {
		if err = removeGenerated(filepath.Join(s.Database.DataDir, "metadata", "subtitles"), itoa(fileID)); err != nil {
			return err
		}
	}
	if s.InvalidateImage != nil {
		for source := range artSources {
			if err = s.InvalidateImage(ctx, source); err != nil {
				return err
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	committed = true
	if scanner, ok := s.Scanner.(interface{ Forget(int64) }); ok {
		scanner.Forget(id)
	}
	// 分类删掉后它的条目立刻从搜索里消失：条目 id 以后可能被新条目复用，不能留在索引里。
	s.RefreshSearch(id)
	return nil
}

func removeGenerated(root, name string) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	target := filepath.Join(root, name)
	if filepath.Dir(target) != root || name == "" || strings.ContainsAny(name, "/\\") {
		return errors.New("generated path outside metadata")
	}
	// Resolve the parent separately. Removing a symlink target would risk following
	// a metadata folder redirected into a user's media directory.
	resolved, err := filepath.EvalSymlinks(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if filepath.Clean(resolved) != root {
		return errors.New("refusing cleanup through metadata symlink")
	}
	return os.RemoveAll(target)
}

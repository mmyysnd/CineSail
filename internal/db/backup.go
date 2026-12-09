package db

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Backup makes a consistent standalone database, including uncheckpointed WAL data.
// An explicit target is never overwritten. Empty targets use the backup directory.
func (d *DB) Backup(ctx context.Context, target, kind string) (string, error) {
	if kind != "manual" && kind != "pre-migrate" && kind != "auto" {
		return "", errors.New("invalid backup kind")
	}
	backupDir := filepath.Join(d.DataDir, "backups")
	generated := target == ""
	if generated {
		var err error
		target, err = nextBackupPath(backupDir, kind)
		if err != nil {
			return "", err
		}
	}
	target, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if _, err = os.Stat(target); err == nil {
		return "", errors.New("backup target already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return "", err
	}
	reserved, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", fmt.Errorf("reserve backup path: %w", err)
	}
	completed := false
	defer func() {
		if !completed {
			_ = os.Remove(target)
		}
	}()
	if err = reserved.Close(); err != nil {
		return "", err
	}
	pool := d.Read
	if pool == nil {
		pool = d.Write.DB
	}
	if _, err = pool.ExecContext(ctx, "VACUUM INTO ?", target); err != nil {
		return "", fmt.Errorf("create database snapshot: %w", err)
	}
	if err = os.Chmod(target, 0600); err != nil {
		return "", err
	}
	if err = validateBackup(ctx, target); err != nil {
		return "", fmt.Errorf("verify backup: %w", err)
	}
	completed = true
	if generated && kind != "auto" {
		if _, err = pruneBackups(backupDir, kind, 5); err != nil {
			return target, err
		}
	}
	return target, nil
}

func backupKindSuffix(kind string) string {
	if kind == "auto" {
		return ""
	}
	return "-" + kind
}

func nextBackupPath(backupDir, kind string) (string, error) {
	suffix := backupKindSuffix(kind)
	base := "cinesail-" + time.Now().UTC().Format("20060102-150405")
	files, err := os.ReadDir(backupDir)
	if err != nil {
		return "", err
	}
	sequence := -1
	for _, file := range files {
		name := file.Name()
		if name == base+suffix+".db" {
			if sequence < 0 {
				sequence = 0
			}
			continue
		}
		if part, ok := strings.CutPrefix(name, base+"-"); ok {
			if part, ok = strings.CutSuffix(part, suffix+".db"); ok {
				if n, parseErr := strconv.Atoi(part); parseErr == nil && n > sequence {
					sequence = n
				}
			}
		}
	}
	target := filepath.Join(backupDir, base+suffix+".db")
	if sequence >= 0 {
		target = filepath.Join(backupDir, fmt.Sprintf("%s-%03d%s.db", base, sequence+1, suffix))
	}
	for i := sequence + 2; ; i++ {
		_, err := os.Stat(target)
		if errors.Is(err, os.ErrNotExist) {
			return target, nil
		}
		if err != nil {
			return "", err
		}
		target = filepath.Join(backupDir, fmt.Sprintf("%s-%03d%s.db", base, i, suffix))
	}
}

func validateBackup(ctx context.Context, path string) error {
	conn, err := sql.Open("sqlite", dsn(path, true)+"&immutable=1")
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = integrity(ctx, conn, "PRAGMA integrity_check"); err != nil {
		return err
	}
	version, err := schemaVersion(ctx, conn)
	if err != nil {
		return err
	}
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	if version > len(files) {
		return fmt.Errorf("backup version %d exceeds supported version %d", version, len(files))
	}
	var count int
	if err = conn.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table'").Scan(&count); err != nil {
		return err
	}
	// Version-zero databases are legitimate pre-migration snapshots.
	if count == 0 {
		return errors.New("backup has no database tables")
	}
	return nil
}

func (d *DB) recoveryHint(ctx context.Context) string {
	backups, err := d.Backups()
	if err == nil {
		for _, backup := range backups {
			path := filepath.Join(d.DataDir, "backups", backup.Name)
			if validateBackup(ctx, path) == nil {
				return fmt.Sprintf(`restore the latest verified backup: cinesail restore "%s" --data "%s"`, path, d.DataDir)
			}
		}
	}
	return fmt.Sprintf(`no usable local backup found in "%s"; restore a known good external backup: cinesail restore <backup> --data "%s"`, filepath.Join(d.DataDir, "backups"), d.DataDir)
}

func (d *DB) hasRecoveryFiles() (bool, error) {
	entries, err := os.ReadDir(d.DataDir)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == "cinesail.db-wal" || name == "cinesail.db-shm" || strings.HasPrefix(name, "cinesail.db.replaced-") || (strings.HasPrefix(name, ".restore-") && strings.HasSuffix(name, ".db")) {
			return true, nil
		}
	}
	backups, err := d.Backups()
	return len(backups) > 0, err
}

// PruneAutoBackups 只保留最近 keep 份自动备份，返回删掉的份数。手动备份与升级前的备份不受影响。
func (d *DB) PruneAutoBackups(keep int) (int, error) {
	if keep < 1 {
		return 0, errors.New("invalid backup retention")
	}
	return pruneBackups(filepath.Join(d.DataDir, "backups"), "auto", keep)
}

func pruneBackups(dir, kind string, keep int) (int, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	wantSuffix := backupKindSuffix(kind)
	type candidate struct {
		name string
		key  string
	}
	var candidates []candidate
	for _, file := range files {
		if !file.Type().IsRegular() {
			continue
		}
		match := backupName.FindStringSubmatch(file.Name())
		if match == nil || match[3] != wantSuffix {
			continue
		}
		// 同一秒内的第一份没有序号，相当于 000。
		seq := match[2]
		if seq == "" {
			seq = "000"
		}
		candidates = append(candidates, candidate{name: file.Name(), key: match[1] + "-" + seq})
	}
	slices.SortFunc(candidates, func(a, b candidate) int { return cmp.Compare(a.key, b.key) })
	removed := 0
	for len(candidates) > keep {
		if err = os.Remove(filepath.Join(dir, candidates[0].name)); err != nil {
			return removed, err
		}
		removed++
		candidates = candidates[1:]
	}
	return removed, nil
}

// Restore replaces a stopped service's database only after verifying the input.
// The old database and WAL companions remain together as a recoverable archive.
func Restore(ctx context.Context, dataDir, source string) error {
	lock, err := AcquireServiceLock(dataDir)
	if err != nil {
		return fmt.Errorf("stop the service before restoring: %w", err)
	}
	defer lock.Close()
	maintenance, err := AcquireMaintenanceLock(dataDir, true)
	if err != nil {
		return err
	}
	defer maintenance.Close()
	dataDir, err = filepath.Abs(dataDir)
	if err != nil {
		return err
	}
	source, err = filepath.Abs(source)
	if err != nil {
		return err
	}
	target := filepath.Join(dataDir, "cinesail.db")
	if filepath.Clean(source) == target {
		return errors.New("source backup cannot be the active database")
	}
	if err = validateBackup(ctx, source); err != nil {
		return fmt.Errorf("invalid backup: %w", err)
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	stage, err := os.CreateTemp(dataDir, ".restore-*.db")
	if err != nil {
		return err
	}
	staging := stage.Name()
	defer os.Remove(staging)
	if _, err = io.Copy(stage, input); err != nil {
		_ = stage.Close()
		return err
	}
	if err = stage.Sync(); err != nil {
		_ = stage.Close()
		return err
	}
	if err = stage.Close(); err != nil {
		return err
	}
	if err = validateBackup(ctx, staging); err != nil {
		return fmt.Errorf("verify staged restore: %w", err)
	}
	archive := target + ".replaced-" + time.Now().UTC().Format("20060102-150405.000000000")
	var moved []string
	rollback := func() {
		for i := len(moved) - 1; i >= 0; i-- {
			_ = os.Rename(archive+moved[i], target+moved[i])
		}
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if _, err = os.Stat(target + suffix); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			rollback()
			return err
		}
		if err = os.Rename(target+suffix, archive+suffix); err != nil {
			rollback()
			return fmt.Errorf("preserve previous database: %w", err)
		}
		moved = append(moved, suffix)
	}
	if err = os.Rename(staging, target); err != nil {
		rollback()
		return fmt.Errorf("install restored database: %w", err)
	}
	return nil
}

// BackupFile 是备份目录里的一份备份。只有文件名，没有完整路径。
type BackupFile struct {
	Name string `json:"name"`
	// Kind 是备份的来历：auto 每天自动、manual 手动、pre-migrate 升级前。
	Kind      string `json:"kind"`
	SizeBytes int64  `json:"sizeBytes"`
	// CreatedAt 取自文件名里的时间（Unix 秒）。
	CreatedAt int64 `json:"createdAt"`
	modified  time.Time
}

var backupName = regexp.MustCompile(`^cinesail-([0-9]{8}-[0-9]{6})(?:-([0-9]{3}))?(-manual|-pre-migrate)?[.]db$`)

// Backups 列出备份目录里的备份，从新到旧。名字不合规则的文件不列出。
func (d *DB) Backups() ([]BackupFile, error) {
	entries, err := os.ReadDir(filepath.Join(d.DataDir, "backups"))
	if errors.Is(err, os.ErrNotExist) {
		return []BackupFile{}, nil
	}
	if err != nil {
		return nil, err
	}
	list := []BackupFile{}
	for _, entry := range entries {
		match := backupName.FindStringSubmatch(entry.Name())
		if match == nil || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		file := BackupFile{Name: entry.Name(), Kind: "auto", SizeBytes: info.Size(), CreatedAt: info.ModTime().Unix(), modified: info.ModTime()}
		if match[3] != "" {
			file.Kind = strings.TrimPrefix(match[3], "-")
		}
		if at, err := time.ParseInLocation("20060102-150405", match[1], time.UTC); err == nil {
			file.CreatedAt = at.Unix()
		}
		list = append(list, file)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt > list[j].CreatedAt
		}
		if !list[i].modified.Equal(list[j].modified) {
			return list[i].modified.After(list[j].modified)
		}
		return list[i].Name > list[j].Name
	})
	return list, nil
}

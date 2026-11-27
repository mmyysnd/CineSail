package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrations embed.FS

// DB separates serialized writes from independent read connections.
type DB struct {
	Read    *sql.DB
	Write   *WritePool
	DataDir string
	Path    string
}

// Open checks and migrates a database without taking the service lifecycle lock.
// Maintenance commands can therefore safely run while the service is active.
func Open(ctx context.Context, dataDir string) (_ *DB, err error) {
	dataDir, err = filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve data directory: %w", err)
	}
	if err = os.MkdirAll(dataDir, 0700); err != nil {
		return nil, dataAccessError(dataDir, err)
	}
	path := filepath.Join(dataDir, "cinesail.db")
	info, statErr := os.Stat(path)
	existed := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect database: %w", statErr)
	}
	d := &DB{DataDir: dataDir, Path: path}
	version := 0
	if !existed {
		prior, err := d.hasRecoveryFiles()
		if err != nil {
			return nil, dataAccessError(dataDir, err)
		}
		if prior {
			return nil, fmt.Errorf("database file is missing but recovery files remain; refusing to create a new site; %s", d.recoveryHint(ctx))
		}
	} else {
		if !info.Mode().IsRegular() {
			return nil, dataAccessError(path, errors.New("expected a regular database file"))
		}
		if info.Size() == 0 {
			return nil, fmt.Errorf("database integrity check failed: database file is empty; %s", d.recoveryHint(ctx))
		}
		version, err = d.inspect(ctx)
		if err != nil {
			return nil, err
		}
	}
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	latest := len(files)
	if version > latest {
		return nil, fmt.Errorf("database version %d is newer than supported version %d; downgrade is not supported", version, latest)
	}
	for _, dir := range []string{"backups", "plugins", "metadata/items", "metadata/people", "metadata/subtitles", "cache/transcode", "cache/images", "cache/subtitles"} {
		if err = os.MkdirAll(filepath.Join(dataDir, dir), 0700); err != nil {
			return nil, dataAccessError(filepath.Join(dataDir, dir), err)
		}
	}
	if errors.Is(statErr, os.ErrNotExist) {
		file, createErr := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if createErr != nil {
			return nil, dataAccessError(path, createErr)
		}
		if createErr = file.Close(); createErr != nil {
			return nil, createErr
		}
	}
	w, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	w.SetMaxOpenConns(1)
	w.SetMaxIdleConns(1)
	d.Write = &WritePool{DB: w, wait: writeWait}
	defer func() {
		if err != nil {
			_ = d.Close()
		}
	}()
	if err = os.Chmod(path, 0600); err != nil {
		return nil, fmt.Errorf("protect database permissions: %w", err)
	}
	if _, err = w.ExecContext(ctx, "PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL;"); err != nil {
		return nil, fmt.Errorf("configure database WAL: %w", dataAccessError(path, err))
	}
	if version < latest && existed {
		if _, err = d.Backup(ctx, "", "pre-migrate"); err != nil {
			return nil, fmt.Errorf("backup before migration: %w", err)
		}
	}
	if version < latest {
		tx, txErr := w.BeginTx(ctx, nil)
		if txErr != nil {
			return nil, fmt.Errorf("begin migration: %w", txErr)
		}
		defer tx.Rollback() //nolint:errcheck -- commit closes the transaction.
		if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)"); err != nil {
			return nil, err
		}
		for _, file := range files {
			n, parseErr := strconv.Atoi(strings.SplitN(file.Name(), "_", 2)[0])
			if parseErr != nil {
				return nil, parseErr
			}
			if n <= version {
				continue
			}
			body, readErr := migrations.ReadFile("migrations/" + file.Name())
			if readErr != nil {
				return nil, readErr
			}
			if _, err = tx.ExecContext(ctx, string(body)); err != nil {
				return nil, fmt.Errorf("migration %s failed (transaction rolled back; pre-migrate backup retained): %w", file.Name(), err)
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO schema_migrations(version,applied_at) VALUES (?,?)", n, time.Now().UTC().Unix()); err != nil {
				return nil, err
			}
		}
		if err = tx.Commit(); err != nil {
			return nil, fmt.Errorf("commit migrations: %w", err)
		}
	}
	if err = os.Chmod(path, 0600); err != nil {
		return nil, fmt.Errorf("protect database permissions: %w", err)
	}
	d.Read, err = sql.Open("sqlite", dsn(path, true))
	if err != nil {
		return nil, err
	}
	d.Read.SetMaxOpenConns(4)
	d.Read.SetMaxIdleConns(4)
	if err = d.Read.PingContext(ctx); err != nil {
		return nil, err
	}
	return d, nil
}

func dataAccessError(path string, err error) error {
	return fmt.Errorf(`cannot access "%s"; the service account needs read/write permission on the data directory and its files: %w`, path, err)
}

func (d *DB) inspect(ctx context.Context) (int, error) {
	reader, err := sql.Open("sqlite", dsn(d.Path, true))
	if err != nil {
		return 0, err
	}
	defer reader.Close()
	if err = integrity(ctx, reader, "PRAGMA quick_check"); err != nil {
		if ctx.Err() != nil || IsBusy(err) {
			return 0, err
		}
		if isUnreadable(err) {
			return 0, dataAccessError(d.Path, err)
		}
		return 0, fmt.Errorf("database integrity check failed: %w; %s", err, d.recoveryHint(ctx))
	}
	return schemaVersion(ctx, reader)
}

func dsn(path string, readOnly bool) string {
	uriPath := filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	u := url.URL{Scheme: "file", Path: uriPath}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(ON)")
	q.Add("_pragma", "temp_store(MEMORY)")
	q.Add("_pragma", "synchronous(NORMAL)")
	if readOnly {
		q.Set("mode", "ro")
		q.Add("_pragma", "cache_size(-6144)")
	} else {
		q.Set("mode", "rwc")
		q.Add("_pragma", "cache_size(-8192)")
		q.Set("_txlock", "immediate")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func integrity(ctx context.Context, conn *sql.DB, pragma string) error {
	rows, err := conn.QueryContext(ctx, pragma)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			return err
		}
		if result != "ok" {
			return errors.New(result)
		}
	}
	return rows.Err()
}

func schemaVersion(ctx context.Context, conn *sql.DB) (int, error) {
	var count int
	if err := conn.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='schema_migrations'").Scan(&count); err != nil {
		return 0, fmt.Errorf("inspect schema: %w", err)
	}
	if count == 0 {
		return 0, nil
	}
	var version int
	if err := conn.QueryRowContext(ctx, "SELECT coalesce(max(version),0) FROM schema_migrations").Scan(&version); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return version, nil
}

// Close releases both pools after ongoing requests have finished.
func (d *DB) Close() error {
	var errs []error
	if d.Read != nil {
		errs = append(errs, d.Read.Close())
	}
	if d.Write != nil {
		errs = append(errs, d.Write.Close())
	}
	return errors.Join(errs...)
}

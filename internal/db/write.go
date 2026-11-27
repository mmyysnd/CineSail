package db

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const writeWait = 5 * time.Second

var errWriteBusy = errors.New("database writer is busy")

func IsBusy(err error) bool {
	var failure *sqlite.Error
	if errors.As(err, &failure) {
		switch failure.Code() & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return true
		}
	}
	return errors.Is(err, errWriteBusy)
}

func isUnreadable(err error) bool {
	var failure *sqlite.Error
	if errors.As(err, &failure) {
		switch failure.Code() & 0xff {
		case sqlite3.SQLITE_CANTOPEN, sqlite3.SQLITE_READONLY, sqlite3.SQLITE_PERM, sqlite3.SQLITE_IOERR:
			return true
		}
	}
	return false
}

type WritePool struct {
	*sql.DB
	wait time.Duration
}

func (pool *WritePool) Conn(ctx context.Context) (*sql.Conn, error) {
	queued, cancel := context.WithTimeoutCause(ctx, pool.wait, errWriteBusy)
	defer cancel()
	conn, err := pool.DB.Conn(queued)
	if err != nil && context.Cause(queued) == errWriteBusy {
		return nil, errWriteBusy
	}
	return conn, err
}

func (pool *WritePool) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	conn, err := pool.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return conn.ExecContext(ctx, query, args...)
}

func (pool *WritePool) Exec(query string, args ...any) (sql.Result, error) {
	return pool.ExecContext(context.Background(), query, args...)
}

type WriteTx struct {
	*sql.Tx
	cancel context.CancelCauseFunc
}

func (pool *WritePool) BeginTx(ctx context.Context, opts *sql.TxOptions) (*WriteTx, error) {
	transaction, cancel := context.WithCancelCause(ctx)
	timer := time.AfterFunc(pool.wait, func() { cancel(errWriteBusy) })
	tx, err := pool.DB.BeginTx(transaction, opts)
	if !timer.Stop() && ctx.Err() == nil {
		if tx != nil {
			_ = tx.Rollback()
		}
		err = errWriteBusy
	}
	if err != nil {
		cancel(nil)
		return nil, err
	}
	return &WriteTx{Tx: tx, cancel: cancel}, nil
}

func (tx *WriteTx) Commit() error {
	defer tx.cancel(nil)
	return tx.Tx.Commit()
}

func (tx *WriteTx) Rollback() error {
	defer tx.cancel(nil)
	return tx.Tx.Rollback()
}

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

// IsBusy 报告错误是否由 SQLite 锁竞争或写队列等待超时导致。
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

// WritePool 包装单连接写池，对排队等待写连接和开启事务施加超时上限，但不截断已开始的事务。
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

// WriteTx 包装已获取的写事务，在提交或回滚时释放对应的取消上下文。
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

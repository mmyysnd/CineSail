package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/mmyysnd/CineSail/internal/db"
)

// selfProtected 是"不能对自己这样做"。不用 403：后台把 403 当作"这个账户已经不是管理员了"来处理。
func selfProtected() error { return failure(409, "self_protected") }

// 管理操作的保护规则在事务里复查，避免两名管理员并发移除最后一个管理员。
func protect(ctx context.Context, tx *db.WriteTx, actorID, targetID int64, losesAdmin bool) error {
	if actorID == targetID {
		return selfProtected()
	}
	var role string
	var disabled bool
	if err := tx.QueryRowContext(ctx, "SELECT role,disabled FROM users WHERE id=?", targetID).Scan(&role, &disabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return failure(404, "not_found")
		}
		return err
	}
	if losesAdmin && role == "admin" && !disabled {
		var admins int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE role='admin' AND disabled=0").Scan(&admins); err != nil {
			return err
		}
		if admins <= 1 {
			return failure(409, "last_admin")
		}
	}
	return nil
}

// SetDisabled 停用时在同一事务里删除全部会话。
func (s *Service) SetDisabled(ctx context.Context, actorID, targetID int64, disabled bool) error {
	tx, err := s.database.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = protect(ctx, tx, actorID, targetID, disabled); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE users SET disabled=? WHERE id=?", disabled, targetID); err != nil {
		return err
	}
	if disabled {
		if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", targetID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteUser 依靠外键同时清除进度、收藏、历史与会话。
func (s *Service) DeleteUser(ctx context.Context, actorID, targetID int64) error {
	tx, err := s.database.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = protect(ctx, tx, actorID, targetID, true); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM users WHERE id=?", targetID); err != nil {
		return err
	}
	return tx.Commit()
}

// SetRole 不允许降级自己或系统中最后一位可用管理员。
func (s *Service) SetRole(ctx context.Context, actorID, targetID int64, role string) error {
	if role != "admin" && role != "user" {
		return validation(map[string]string{"role": "invalid"})
	}
	tx, err := s.database.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if role == "user" {
		if err = protect(ctx, tx, actorID, targetID, true); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE users SET role=? WHERE id=?", role, targetID); err != nil {
		return err
	}
	return tx.Commit()
}

// SetPolicy 把依赖修正后再保存，后续请求立即读取新权限。
func (s *Service) SetPolicy(ctx context.Context, userID int64, p Policy) error {
	p, err := NormalizePolicy(p)
	if err != nil {
		return validation(map[string]string{"policy": "invalid"})
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.database.Write.ExecContext(ctx, "UPDATE users SET policy=? WHERE id=?", string(data), userID)
	return err
}

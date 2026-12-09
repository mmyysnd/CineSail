package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mmyysnd/CineSail/internal/db"
)

// onlineWindow：登录会话在这段时间内有过请求的账户算作"在线"（会话的最近使用时间最多每 5 分钟写一次）。
const onlineWindow = 10 * time.Minute

// Account 是后台用户列表里的一行。里面没有密码散列与会话令牌。
type Account struct {
	ID                 int64  `json:"id"`
	Username           string `json:"username"`
	DisplayName        string `json:"displayName"`
	Role               string `json:"role"`
	Disabled           bool   `json:"disabled"`
	MustChangePassword bool   `json:"mustChangePassword"`
	// Policy 是保存着的播放设置。管理员的各项播放权限与上限同样按它生效；
	// 其中的可见分类对管理员不起作用（始终可见全部分类），降为普通用户后才起作用。
	Policy    Policy `json:"policy"`
	CreatedAt int64  `json:"createdAt"`
	// LastActiveAt 是最近一次使用网站的时间；从没登录过的账户没有。
	LastActiveAt int64 `json:"lastActiveAt,omitempty"`
	Online       bool  `json:"online"`
}

// AccountPatch 是对一个账户的修改；为空的项保持不变。
type AccountPatch struct {
	Username    *string
	DisplayName *string
	Role        *string
	Disabled    *bool
	Policy      *Policy
}

const accountQuery = `SELECT u.id,u.username,u.display_name,u.role,u.disabled,u.must_change_pw,u.policy,u.created_at,
	max(coalesce(u.last_active_at,0),coalesce((SELECT max(last_seen_at) FROM sessions WHERE user_id=u.id),0)),
	EXISTS(SELECT 1 FROM sessions WHERE user_id=u.id AND expires_at>? AND last_seen_at>=?) FROM users u`

func scanAccount(row interface{ Scan(...any) error }) (Account, error) {
	var account Account
	var policy string
	if err := row.Scan(&account.ID, &account.Username, &account.DisplayName, &account.Role, &account.Disabled, &account.MustChangePassword, &policy, &account.CreatedAt, &account.LastActiveAt, &account.Online); err != nil {
		return account, err
	}
	// 读不懂的播放设置按默认处理：一个账户的数据坏了不该让整张列表打不开。
	account.Policy = DefaultPolicy()
	var stored Policy
	if json.Unmarshal([]byte(policy), &stored) == nil {
		if normalized, err := NormalizePolicy(stored); err == nil {
			account.Policy = normalized
		}
	}
	account.Online = account.Online && !account.Disabled
	return account, nil
}

// Accounts 返回全部账户：管理员在前，其余按创建先后。
func (s *Service) Accounts(ctx context.Context) ([]Account, error) {
	now := s.now()
	rows, err := s.database.Read.QueryContext(ctx, accountQuery+" ORDER BY (u.role='admin') DESC,u.created_at,u.id", now.Unix(), now.Add(-onlineWindow).Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Account{}
	for rows.Next() {
		account, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, account)
	}
	return list, rows.Err()
}

// Account 返回一个账户；不存在时是 404。
func (s *Service) Account(ctx context.Context, id int64) (Account, error) {
	now := s.now()
	account, err := scanAccount(s.database.Read.QueryRowContext(ctx, accountQuery+" WHERE u.id=?", now.Unix(), now.Add(-onlineWindow).Unix(), id))
	if errors.Is(err, sql.ErrNoRows) {
		return account, failure(404, "not_found")
	}
	return account, err
}

func displayError(name string) bool {
	n := utf8.RuneCountInString(name)
	return n < 1 || n > 40
}

func uniqueViolation(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unique")
}

// CreateAccount 由管理员新建账户。显示名称留空时用用户名。
func (s *Service) CreateAccount(ctx context.Context, username, display, password, role string, policy Policy) (Account, error) {
	username, display = strings.TrimSpace(username), strings.TrimSpace(display)
	if display == "" {
		display = username
	}
	fields := ValidateCredentials(username, password)
	if displayError(display) {
		fields["displayName"] = "length"
	}
	if role != "admin" && role != "user" {
		fields["role"] = "invalid"
	}
	policy, err := NormalizePolicy(policy)
	if err != nil {
		fields["policy"] = "invalid"
	}
	if len(fields) > 0 {
		return Account{}, validation(fields)
	}
	hash, err := HashPassword(ctx, password)
	if err != nil {
		return Account{}, err
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return Account{}, err
	}
	result, err := s.database.Write.ExecContext(ctx, "INSERT INTO users(username,display_name,password_hash,role,policy,created_at) VALUES(?,?,?,?,?,?)", username, display, hash, role, string(raw), s.now().Unix())
	if uniqueViolation(err) {
		return Account{}, failure(409, "username_taken")
	}
	if err != nil {
		return Account{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Account{}, err
	}
	return s.Account(ctx, id)
}

// UpdateAccount 在一个事务里修改账户并复查保护规则：不能停用或降级自己，不能让系统失去最后一位可用的管理员。
// 停用时同时撤销这个账户的全部登录。
func (s *Service) UpdateAccount(ctx context.Context, actorID, targetID int64, patch AccountPatch) (Account, error) {
	fields := map[string]string{}
	if patch.Username != nil {
		*patch.Username = strings.TrimSpace(*patch.Username)
		if !usernamePattern.MatchString(*patch.Username) {
			fields["username"] = "format"
		}
	}
	if patch.DisplayName != nil {
		*patch.DisplayName = strings.TrimSpace(*patch.DisplayName)
		if displayError(*patch.DisplayName) {
			fields["displayName"] = "length"
		}
	}
	if patch.Role != nil && *patch.Role != "admin" && *patch.Role != "user" {
		fields["role"] = "invalid"
	}
	var policy string
	if patch.Policy != nil {
		normalized, err := NormalizePolicy(*patch.Policy)
		if err != nil {
			fields["policy"] = "invalid"
		} else if raw, err := json.Marshal(normalized); err != nil {
			return Account{}, err
		} else {
			policy = string(raw)
		}
	}
	if len(fields) > 0 {
		return Account{}, validation(fields)
	}
	tx, err := s.database.Write.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, err
	}
	defer tx.Rollback()
	demote := patch.Role != nil && *patch.Role == "user"
	disable := patch.Disabled != nil && *patch.Disabled
	if demote || disable {
		if err = protect(ctx, tx, actorID, targetID, true); err != nil {
			return Account{}, err
		}
	} else {
		var exists bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id=?)", targetID).Scan(&exists); err != nil {
			return Account{}, err
		}
		if !exists {
			return Account{}, failure(404, "not_found")
		}
	}
	set := func(column string, value any) error {
		_, err := tx.ExecContext(ctx, "UPDATE users SET "+column+"=? WHERE id=?", value, targetID)
		return err
	}
	if patch.Username != nil {
		if err = set("username", *patch.Username); err != nil {
			if uniqueViolation(err) {
				return Account{}, failure(409, "username_taken")
			}
			return Account{}, err
		}
	}
	if patch.DisplayName != nil {
		if err = set("display_name", *patch.DisplayName); err != nil {
			return Account{}, err
		}
	}
	if patch.Role != nil {
		if err = set("role", *patch.Role); err != nil {
			return Account{}, err
		}
	}
	if patch.Policy != nil {
		if err = set("policy", policy); err != nil {
			return Account{}, err
		}
	}
	if patch.Disabled != nil {
		if err = set("disabled", *patch.Disabled); err != nil {
			return Account{}, err
		}
		if *patch.Disabled {
			if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", targetID); err != nil {
				return Account{}, err
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return Account{}, err
	}
	return s.Account(ctx, targetID)
}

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

// ResetAccountPassword 给另一个账户生成临时密码：它的全部登录立即失效，下次登录必须改密。
// 密码只在这里返回一次；管理员不能这样重置自己的密码（改自己的密码要先验证当前密码）。
func (s *Service) ResetAccountPassword(ctx context.Context, actorID, targetID int64) (password, username string, err error) {
	if actorID == targetID {
		return "", "", selfProtected()
	}
	if err = s.database.Read.QueryRowContext(ctx, "SELECT username FROM users WHERE id=?", targetID).Scan(&username); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", failure(404, "not_found")
		}
		return "", "", err
	}
	password, err = s.ResetTemporaryPassword(ctx, username)
	return password, username, err
}

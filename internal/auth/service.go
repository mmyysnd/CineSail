package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/settings"
)

// User 的序列化只公开账户基本信息，密码与播放设置留在服务端。
type User struct {
	ID                 int64  `json:"id"`
	Username           string `json:"username"`
	DisplayName        string `json:"displayName"`
	Role               string `json:"role"`
	MustChangePassword bool   `json:"mustChangePassword"`
	Disabled           bool   `json:"-"`
	PasswordHash       string `json:"-"`
	Policy             Policy `json:"-"`
}

// Service 不缓存会话权限，使另一个进程的密码重置立即生效。
type Service struct {
	database *db.DB
	settings *settings.Store
	limiter  *Limiter
	now      func() time.Time
	Activity func(context.Context, string, map[string]any)
}

// New 绑定数据库与实时设置；会话权限在每个请求中读取。
func New(database *db.DB, cfg *settings.Store) *Service {
	return &Service{database: database, settings: cfg, limiter: NewLimiter(), now: time.Now}
}
func failure(status int, code string) error {
	return &httpx.APIError{Status: status, Code: code, Message: strings.ReplaceAll(code, "_", " ")}
}
func validation(fields map[string]string) error {
	return &httpx.APIError{Status: 400, Code: "validation", Message: "invalid fields", Fields: fields}
}
func limited(seconds int) error {
	return &httpx.APIError{Status: 429, Code: "rate_limited", Message: "too many attempts", RetryAfter: seconds}
}

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{3,32}$`)

// ValidateCredentials 使用统一规则供初始化与注册复用；密码空格属于密码内容。
func ValidateCredentials(username, password string) map[string]string {
	fields := make(map[string]string)
	if !usernamePattern.MatchString(strings.TrimSpace(username)) {
		fields["username"] = "format"
	}
	if n := utf8.RuneCountInString(password); n < 8 || n > 128 {
		fields["password"] = "length"
	}
	return fields
}

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	user := &User{}
	var policy string
	if err := row.Scan(&user.ID, &user.Username, &user.DisplayName, &user.PasswordHash, &user.Role, &user.Disabled, &user.MustChangePassword, &policy); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(policy), &user.Policy); err != nil {
		return nil, fmt.Errorf("decode user policy: %w", err)
	}
	p, err := NormalizePolicy(user.Policy)
	if user.Role == "admin" {
		// 管理员的播放设置与普通用户一样生效，只有可见分类始终是全部。
		// 设置读不懂时按管理员的默认值处理，不把管理员挡在后台外面。
		if err != nil {
			p = AdminPolicy()
		}
		p.Libraries = AdminPolicy().Libraries
	} else if err != nil {
		return nil, err
	}
	user.Policy = p
	return user, nil
}

const userColumns = "id,username,display_name,password_hash,role,disabled,must_change_pw,policy"

// User 返回当前账户状态，调用方不缓存授权结论。
func (s *Service) User(ctx context.Context, id int64) (*User, error) {
	return scanUser(s.database.Read.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE id=?", id))
}
func (s *Service) activity(ctx context.Context, key string, params map[string]any) {
	if s.Activity != nil {
		s.Activity(ctx, key, params)
	}
}

// Login 按 IP 与用户名分别限制失败；未知用户执行同样的散列计算。
func (s *Service) Login(ctx context.Context, username, password string, remember bool, ip, ua string) (*User, *Session, error) {
	username = strings.TrimSpace(username)
	nameKey := "name:" + strings.ToLower(username)
	ipKey := "ip:" + ip
	if retry := max(s.limiter.blocked(nameKey), s.limiter.blocked(ipKey)); retry > 0 {
		return nil, nil, limited(retry)
	}
	if len(username) > 128 || utf8.RuneCountInString(password) > 128 {
		return nil, nil, failure(401, "invalid_credentials")
	}
	user, err := scanUser(s.database.Read.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE username=?", username))
	valid, rehash := false, false
	if errors.Is(err, sql.ErrNoRows) {
		err = dummyPassword(ctx, password)
	} else if err == nil {
		valid, rehash, err = verifyPassword(ctx, password, user.PasswordHash)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("verify login: %w", err)
	}
	if !valid {
		blockedName := s.limiter.failure(nameKey)
		blockedIP := s.limiter.failure(ipKey)
		if blockedName || blockedIP {
			s.activity(ctx, "auth.locked", map[string]any{"username": username, "ip": ip})
		}
		return nil, nil, failure(401, "invalid_credentials")
	}
	if user.Disabled {
		return nil, nil, failure(401, "account_disabled")
	}
	if rehash {
		hash, err := HashPassword(ctx, password)
		if err != nil {
			return nil, nil, err
		}
		result, err := s.database.Write.ExecContext(ctx, "UPDATE users SET password_hash=? WHERE id=? AND password_hash=?", hash, user.ID, user.PasswordHash)
		if err != nil {
			return nil, nil, err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return nil, nil, err
		}
		if count != 1 {
			return nil, nil, failure(401, "invalid_credentials")
		}
		user.PasswordHash = hash
	}
	session, err := s.createSession(ctx, user.ID, remember, ip, ua, user.PasswordHash)
	if err != nil {
		return nil, nil, err
	}
	s.limiter.clear(nameKey)
	s.activity(ctx, "auth.login", map[string]any{"username": user.Username, "ip": ip})
	return user, session, nil
}

// GuestPolicy 获取最新访客设置，不在浏览器或会话中保存权限。
func (s *Service) GuestPolicy() Policy {
	var p Policy
	if json.Unmarshal(s.settings.Get("guest.policy"), &p) != nil {
		return DefaultPolicy()
	}
	p, err := NormalizePolicy(p)
	if err != nil {
		return DefaultPolicy()
	}
	return p
}

// Register 复制此时的访客权限，角色固定为普通用户。
func (s *Service) Register(ctx context.Context, username, display, password, ip, ua string) (*User, *Session, error) {
	if !s.settings.GetBool("access.registration") {
		return nil, nil, failure(403, "registration_closed")
	}
	if retry := s.limiter.Allow("register:"+ip, 5, time.Hour); retry > 0 {
		return nil, nil, limited(retry)
	}
	username = strings.TrimSpace(username)
	display = strings.TrimSpace(display)
	fields := ValidateCredentials(username, password)
	if n := utf8.RuneCountInString(display); n < 1 || n > 40 {
		fields["displayName"] = "length"
	}
	if len(fields) > 0 {
		return nil, nil, validation(fields)
	}
	hash, err := HashPassword(ctx, password)
	if err != nil {
		return nil, nil, err
	}
	policy, err := json.Marshal(s.GuestPolicy())
	if err != nil {
		return nil, nil, err
	}
	tx, err := s.database.Write.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "INSERT INTO users(username,display_name,password_hash,role,policy,created_at) VALUES(?,?,?,'user',?,?)", username, display, hash, string(policy), s.now().Unix())
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, nil, failure(409, "username_taken")
		}
		return nil, nil, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, nil, err
	}
	session, err := NewSession(id, false, s.settings.GetInt("access.session_days"), ip, ua)
	if err != nil {
		return nil, nil, err
	}
	if err = InsertSession(ctx, tx, session); err != nil {
		return nil, nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, nil, err
	}
	user, err := s.User(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	s.activity(ctx, "user.created", map[string]any{"username": username, "ip": ip})
	return user, session, nil
}

// ChangePassword 撤销其他设备会话，保留当前会话并解除临时密码限制。
func (s *Service) ChangePassword(ctx context.Context, userID int64, sessionID, current, next string) error {
	user, err := s.User(ctx, userID)
	if err != nil {
		return err
	}
	valid, _, err := verifyPassword(ctx, current, user.PasswordHash)
	if err != nil {
		return err
	}
	if !valid {
		return validation(map[string]string{"current": "incorrect"})
	}
	hash, err := HashPassword(ctx, next)
	if err != nil {
		return err
	}
	tx, err := s.database.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sessions JOIN users ON users.id=sessions.user_id WHERE sessions.id=? AND sessions.user_id=? AND sessions.expires_at>? AND users.disabled=0)", sessionID, userID, s.now().Unix()).Scan(&active); err != nil {
		return err
	}
	if !active {
		return failure(401, "unauthorized")
	}
	result, err := tx.ExecContext(ctx, "UPDATE users SET password_hash=?,must_change_pw=0 WHERE id=? AND password_hash=?", hash, userID, user.PasswordHash)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return failure(409, "conflict")
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=? AND id<>?", userID, sessionID); err != nil {
		return err
	}
	return tx.Commit()
}

// ResetPassword 也供独立 CLI 使用；与服务共享的 SQLite 事务立即撤销会话。
func (s *Service) ResetPassword(ctx context.Context, username, password string, temporary bool) error {
	hash, err := HashPassword(ctx, password)
	if err != nil {
		return err
	}
	tx, err := s.database.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE username=?", strings.TrimSpace(username)).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return failure(404, "not_found")
		}
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE users SET password_hash=?,must_change_pw=? WHERE id=?", hash, temporary, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}

// ResetTemporaryPassword 只返回一次随机密码，调用方不得把它写入日志。
func (s *Service) ResetTemporaryPassword(ctx context.Context, username string) (string, error) {
	bytes := make([]byte, 6)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	password := hex.EncodeToString(bytes)
	if err := s.ResetPassword(ctx, username, password, true); err != nil {
		return "", err
	}
	return password, nil
}

func tokenHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

// EnsureGuestCookie 只在未来的播放入口调用，匿名令牌不代表账户身份。
func EnsureGuestCookie(w http.ResponseWriter, r *http.Request) (string, error) {
	if cookie, err := r.Cookie("cs_guest"); err == nil && len(cookie.Value) == 32 {
		if _, err := hex.DecodeString(cookie.Value); err == nil {
			return cookie.Value, nil
		}
	}
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	token := hex.EncodeToString(bytes)
	http.SetCookie(w, &http.Cookie{Name: "cs_guest", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: httpx.Client(r).Proto == "https"})
	return token, nil
}

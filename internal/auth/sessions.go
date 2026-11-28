package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/httpx"
)

// Session 的明文只用于 Cookie，ID 为数据库保存的 SHA-256。
type Session struct {
	ID         string
	Token      string
	UserID     int64
	Persistent bool
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastSeenAt time.Time
	IP         string
	UserAgent  string
}

// NewSession 生成 256 位随机令牌，供原子事务写入。
func NewSession(userID int64, remember bool, sessionDays int, ip, ua string) (*Session, error) {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	persistent := remember && sessionDays > 0
	ttl := 24 * time.Hour
	if persistent {
		ttl = time.Duration(sessionDays) * 24 * time.Hour
	}
	plain := hex.EncodeToString(token)
	return &Session{ID: tokenHash(plain), Token: plain, UserID: userID, Persistent: persistent, CreatedAt: now, ExpiresAt: now.Add(ttl), LastSeenAt: now, IP: ip, UserAgent: ua}, nil
}

// InsertSession 可放入初始化或注册的同一个数据库事务。
func InsertSession(ctx context.Context, tx *db.WriteTx, session *Session) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO sessions(id,user_id,persistent,created_at,expires_at,last_seen_at,ip,user_agent) VALUES(?,?,?,?,?,?,?,?)", session.ID, session.UserID, session.Persistent, session.CreatedAt.Unix(), session.ExpiresAt.Unix(), session.LastSeenAt.Unix(), session.IP, session.UserAgent)
	if err != nil {
		return err
	}
	// 账户的"最近活动"单独记一份：会话退出或过期被删掉以后，后台的用户列表仍然知道这个人上次是什么时候来的。
	_, err = tx.ExecContext(ctx, "UPDATE users SET last_active_at=? WHERE id=?", session.LastSeenAt.Unix(), session.UserID)
	return err
}

// CreateSession 为已确认的账户创建服务端会话。
func (s *Service) CreateSession(ctx context.Context, userID int64, remember bool, ip, ua string) (*Session, error) {
	return s.createSession(ctx, userID, remember, ip, ua, "")
}
func (s *Service) createSession(ctx context.Context, userID int64, remember bool, ip, ua, expectedHash string) (*Session, error) {
	session, err := NewSession(userID, remember, s.settings.GetInt("access.session_days"), ip, ua)
	if err != nil {
		return nil, err
	}
	tx, err := s.database.Write.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// 密码验证与写入之间可能发生停用，重新确认后再创建会话。
	var disabled bool
	var passwordHash string
	if err = tx.QueryRowContext(ctx, "SELECT disabled,password_hash FROM users WHERE id=?", userID).Scan(&disabled, &passwordHash); err != nil {
		return nil, err
	}
	if disabled {
		return nil, failure(401, "account_disabled")
	}
	if expectedHash != "" && subtle.ConstantTimeCompare([]byte(expectedHash), []byte(passwordHash)) != 1 {
		return nil, failure(401, "invalid_credentials")
	}
	if err = InsertSession(ctx, tx, session); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return session, nil
}

// SetSessionCookie 按受信任的协议识别设置 Secure 和持久性。
func SetSessionCookie(w http.ResponseWriter, r *http.Request, session *Session) {
	cookie := &http.Cookie{Name: "cs_session", Value: session.Token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: httpx.Client(r).Proto == "https"}
	if session.Persistent {
		cookie.Expires = session.ExpiresAt
		cookie.MaxAge = max(1, int(time.Until(session.ExpiresAt).Seconds()))
	}
	http.SetCookie(w, cookie)
}

// ClearSessionCookie 使用与创建时相同的路径删除 Cookie。
func ClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "cs_session", Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: httpx.Client(r).Proto == "https", MaxAge: -1, Expires: time.Unix(1, 0)})
}

// Logout 只结束当前会话。
func (s *Service) Logout(ctx context.Context, sessionID string) error {
	_, err := s.database.Write.ExecContext(ctx, "DELETE FROM sessions WHERE id=?", sessionID)
	return err
}

type userKey struct{}
type sessionKey struct{}

// UserFromRequest 只返回会话中间件验证过的账户。
func UserFromRequest(r *http.Request) *User {
	user, _ := r.Context().Value(userKey{}).(*User)
	return user
}

// SessionFromRequest 只返回会话中间件验证过的会话。
func SessionFromRequest(r *http.Request) *Session {
	session, _ := r.Context().Value(sessionKey{}).(*Session)
	return session
}

// Middleware 每次从数据库读账户，避免权限变更或 CLI 重置被缓存遮蔽。
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity := httpx.Identity{CanBrowse: s.settings.GetBool("access.guest")}
		cookie, err := r.Cookie("cs_session")
		if err != nil {
			next.ServeHTTP(w, httpx.WithIdentity(r, identity))
			return
		}
		if len(cookie.Value) != 64 {
			ClearSessionCookie(w, r)
			next.ServeHTTP(w, httpx.WithIdentity(r, identity))
			return
		}
		if _, err = hex.DecodeString(cookie.Value); err != nil {
			ClearSessionCookie(w, r)
			next.ServeHTTP(w, httpx.WithIdentity(r, identity))
			return
		}
		session := &Session{ID: tokenHash(cookie.Value), Token: cookie.Value}
		var created, expires, seen int64
		err = s.database.Read.QueryRowContext(r.Context(), "SELECT user_id,persistent,created_at,expires_at,last_seen_at FROM sessions WHERE id=?", session.ID).Scan(&session.UserID, &session.Persistent, &created, &expires, &seen)
		if errors.Is(err, sql.ErrNoRows) {
			ClearSessionCookie(w, r)
			next.ServeHTTP(w, httpx.WithIdentity(r, identity))
			return
		}
		if err != nil {
			httpx.ErrorResponse(w, err)
			return
		}
		now := s.now()
		session.CreatedAt = time.Unix(created, 0)
		session.ExpiresAt = time.Unix(expires, 0)
		session.LastSeenAt = time.Unix(seen, 0)
		if !now.Before(session.ExpiresAt) {
			_ = s.Logout(r.Context(), session.ID)
			ClearSessionCookie(w, r)
			next.ServeHTTP(w, httpx.WithIdentity(r, identity))
			return
		}
		user, err := s.User(r.Context(), session.UserID)
		if errors.Is(err, sql.ErrNoRows) {
			ClearSessionCookie(w, r)
			next.ServeHTTP(w, httpx.WithIdentity(r, identity))
			return
		}
		if err != nil {
			httpx.ErrorResponse(w, err)
			return
		}
		if user.Disabled {
			_ = s.Logout(r.Context(), session.ID)
			ClearSessionCookie(w, r)
			httpx.ErrorResponse(w, failure(401, "account_disabled"))
			return
		}
		ttl := 24 * time.Hour
		if session.Persistent {
			days := s.settings.GetInt("access.session_days")
			if days > 0 {
				ttl = time.Duration(days) * 24 * time.Hour
			} else {
				session.Persistent = false
			}
		}
		if session.ExpiresAt.Sub(now) < ttl/2 {
			session.ExpiresAt = now.Add(ttl)
			_, err = s.database.Write.ExecContext(r.Context(), "UPDATE sessions SET expires_at=?,persistent=?,last_seen_at=? WHERE id=?", session.ExpiresAt.Unix(), session.Persistent, now.Unix(), session.ID)
			if err == nil {
				SetSessionCookie(w, r, session)
			}
		} else if now.Sub(session.LastSeenAt) >= 5*time.Minute {
			_, err = s.database.Write.ExecContext(r.Context(), "UPDATE sessions SET last_seen_at=? WHERE id=? AND last_seen_at<=?", now.Unix(), session.ID, now.Add(-5*time.Minute).Unix())
			if err == nil {
				_, err = s.database.Write.ExecContext(r.Context(), "UPDATE users SET last_active_at=? WHERE id=?", now.Unix(), user.ID)
			}
		}
		if err != nil {
			httpx.ErrorResponse(w, fmt.Errorf("refresh session: %w", err))
			return
		}
		identity = httpx.Identity{UserID: user.ID, Role: user.Role, MustChangePassword: user.MustChangePassword, CanBrowse: true}
		r = httpx.WithIdentity(r, identity)
		r = r.WithContext(context.WithValue(r.Context(), userKey{}, user))
		r = r.WithContext(context.WithValue(r.Context(), sessionKey{}, session))
		next.ServeHTTP(w, r)
	})
}

// SessionID 从一个已验证的令牌得到存储标识，供受控 CLI 与测试使用。
func SessionID(token string) string { return tokenHash(strings.TrimSpace(token)) }

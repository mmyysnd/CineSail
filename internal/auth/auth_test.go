package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/settings"
)

func serviceFixture(t *testing.T) (*Service, *db.DB, *settings.Store) {
	t.Helper()
	database, err := db.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	cfg, err := settings.New(context.Background(), database)
	if err != nil {
		t.Fatal(err)
	}
	return New(database, cfg), database, cfg
}
func addUser(t *testing.T, database *db.DB, name, role string) int64 {
	t.Helper()
	hash, err := HashPassword(context.Background(), "initial-password")
	if err != nil {
		t.Fatal(err)
	}
	policy, _ := json.Marshal(DefaultPolicy())
	result, err := database.Write.Exec("INSERT INTO users(username,display_name,password_hash,role,policy,created_at) VALUES(?,?,?,?,?,?)", name, name, hash, role, string(policy), time.Now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := result.LastInsertId()
	return id
}
func code(err error) string {
	var failure *httpx.APIError
	if errors.As(err, &failure) {
		return failure.Code
	}
	return ""
}
func identityFor(t *testing.T, s *Service, session *Session) httpx.Identity {
	t.Helper()
	var got httpx.Identity
	r := httptest.NewRequest("GET", "http://site/api/bootstrap", nil)
	r.AddCookie(&http.Cookie{Name: "cs_session", Value: session.Token})
	w := httptest.NewRecorder()
	s.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = httpx.RequestIdentity(r) })).ServeHTTP(w, r)
	return got
}

func TestPasswordAndPolicy(t *testing.T) {
	hash, err := HashPassword(context.Background(), "空格 password ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$") {
		t.Fatal("not phc")
	}
	for _, test := range []struct {
		password string
		want     bool
	}{{"空格 password ", true}, {"空格 password", false}, {"incorrect", false}} {
		valid, rehash, err := verifyPassword(context.Background(), test.password, hash)
		if err != nil || valid != test.want || rehash {
			t.Fatal(valid, rehash, err)
		}
	}
	for _, password := range []string{"short", strings.Repeat("x", 129)} {
		if _, err := HashPassword(context.Background(), password); code(err) != "validation" {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := HashPassword(ctx, "valid-password"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, p := range []Policy{{VideoTranscode: true, Libraries: json.RawMessage(`[1]`)}, {AudioTranscode: true, Libraries: json.RawMessage(`"all"`)}, {MaxBitrateKbps: 5000, Libraries: json.RawMessage(`[]`)}} {
		normalized, err := NormalizePolicy(p)
		if err != nil {
			t.Fatal(err)
		}
		if normalized.VideoTranscode && (!normalized.AudioTranscode || !normalized.Remux) || normalized.AudioTranscode && !normalized.Remux {
			t.Fatal(normalized)
		}
		if !normalized.VideoTranscode && normalized.MaxBitrateKbps != 0 {
			t.Fatal("irrelevant bitrate")
		}
	}
	p := Policy{Libraries: json.RawMessage(`[1,3]`)}
	if !p.CanSeeLibrary(1) || p.CanSeeLibrary(2) {
		t.Fatal("classification isolation")
	}
}

func TestLoginLimiterAndSuccessReset(t *testing.T) {
	s, database, _ := serviceFixture(t)
	addUser(t, database, "Alice", "user")
	ctx := context.Background()
	for i := 0; i < 9; i++ {
		_, _, err := s.Login(ctx, "ALICE", "wrong-password", false, "192.0.2.1", "")
		if code(err) != "invalid_credentials" {
			t.Fatal(i, err)
		}
	}
	if _, _, err := s.Login(ctx, "alice", "initial-password", false, "192.0.2.2", ""); err != nil {
		t.Fatal(err)
	}
	if s.limiter.entries["name:alice"].count != 0 {
		t.Fatal("name not cleared")
	}
	for i := 0; i < 10; i++ {
		_, _, err := s.Login(ctx, "missing", "wrong-password", false, "192.0.2.3", "")
		if code(err) != "invalid_credentials" {
			t.Fatal(i, err)
		}
	}
	_, _, err := s.Login(ctx, "missing", "wrong-password", false, "192.0.2.4", "")
	if code(err) != "rate_limited" {
		t.Fatal(err)
	}
	var failure *httpx.APIError
	if !errors.As(err, &failure) || failure.RetryAfter < 899 {
		t.Fatal("missing retry")
	}
	_, _, err = s.Login(ctx, "different", "wrong-password", false, "192.0.2.3", "")
	if code(err) != "rate_limited" {
		t.Fatal("IP limit not applied", err)
	}
}

func TestSessionRevocationAndLivePermission(t *testing.T) {
	s, database, _ := serviceFixture(t)
	ctx := context.Background()
	id := addUser(t, database, "Alice", "user")
	_, first, err := s.Login(ctx, "alice", "initial-password", true, "192.0.2.1", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.createSession(ctx, id, false, "192.0.2.2", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err = database.Read.QueryRow("SELECT id FROM sessions WHERE id=?", first.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == first.Token || len(first.Token) != 64 {
		t.Fatal("raw session stored")
	}
	if err = s.ChangePassword(ctx, id, first.ID, "initial-password", "changed-password"); err != nil {
		t.Fatal(err)
	}
	if identityFor(t, s, first).UserID != id || identityFor(t, s, second).UserID != 0 {
		t.Fatal("change did not revoke other sessions")
	}
	if _, err = database.Write.Exec("UPDATE users SET role='admin' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if identityFor(t, s, first).Role != "admin" {
		t.Fatal("stale role")
	}
	other, err := db.Open(ctx, database.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	otherSettings, err := settings.New(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	cli := New(other, otherSettings)
	if err = cli.ResetPassword(ctx, "Alice", "cli-new-password", false); err != nil {
		t.Fatal(err)
	}
	if identityFor(t, s, first).UserID != 0 {
		t.Fatal("CLI did not revoke live session")
	}
	if err = s.ChangePassword(ctx, id, first.ID, "cli-new-password", "revoked-password"); code(err) != "unauthorized" {
		t.Fatal("revoked session could change password", err)
	}
	_, session, err := s.Login(ctx, "alice", "cli-new-password", false, "192.0.2.1", "")
	if err != nil {
		t.Fatal(err)
	}
	disable := true
	if _, err = s.UpdateAccount(ctx, 999, id, AccountPatch{Disabled: &disable}); code(err) != "last_admin" {
		t.Fatal("last admin", err)
	}
	addUser(t, database, "OtherAdmin", "admin")
	if _, err = s.UpdateAccount(ctx, 999, id, AccountPatch{Disabled: &disable}); err != nil {
		t.Fatal(err)
	}
	if identityFor(t, s, session).UserID != 0 {
		t.Fatal("disabled session")
	}
	if _, _, err = s.Login(ctx, "alice", "wrong-password", false, "192.0.2.1", ""); code(err) != "invalid_credentials" {
		t.Fatal(err)
	}
	if _, _, err = s.Login(ctx, "alice", "cli-new-password", false, "192.0.2.1", ""); code(err) != "account_disabled" {
		t.Fatal(err)
	}
}

func TestSessionCreationRejectsPasswordResetRace(t *testing.T) {
	s, database, _ := serviceFixture(t)
	ctx := context.Background()
	id := addUser(t, database, "RaceUser", "user")
	before, err := s.User(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ResetPassword(ctx, "RaceUser", "new-password", false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.createSession(ctx, id, false, "192.0.2.1", "", before.PasswordHash); code(err) != "invalid_credentials" {
		t.Fatal("old verification resurrected a session", err)
	}
	var count int
	if err = database.Read.QueryRow("SELECT count(*) FROM sessions WHERE user_id=?", id).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}

func TestTemporaryPasswordAndAdminProtection(t *testing.T) {
	s, database, _ := serviceFixture(t)
	ctx := context.Background()
	id := addUser(t, database, "Admin", "admin")
	disable := true
	userRole := "user"
	for _, operation := range []func() error{
		func() error { return s.DeleteUser(ctx, id, id) },
		func() error { _, err := s.UpdateAccount(ctx, id, id, AccountPatch{Disabled: &disable}); return err },
		func() error { _, err := s.UpdateAccount(ctx, id, id, AccountPatch{Role: &userRole}); return err },
	} {
		if code(operation()) != "self_protected" {
			t.Fatal("self mutation allowed")
		}
	}
	for _, operation := range []func() error{
		func() error { return s.DeleteUser(ctx, 99, id) },
		func() error { _, err := s.UpdateAccount(ctx, 99, id, AccountPatch{Disabled: &disable}); return err },
		func() error { _, err := s.UpdateAccount(ctx, 99, id, AccountPatch{Role: &userRole}); return err },
	} {
		if code(operation()) != "last_admin" {
			t.Fatal("lost last admin")
		}
	}
	password, err := s.ResetTemporaryPassword(ctx, "Admin")
	if err != nil || len(password) != 12 {
		t.Fatal(password, err)
	}
	user, session, err := s.Login(ctx, "Admin", password, false, "192.0.2.1", "")
	if err != nil || !user.MustChangePassword {
		t.Fatal(user, err)
	}
	identity := identityFor(t, s, session)
	r := httpx.WithIdentity(httptest.NewRequest("GET", "http://site/api/private", nil), identity)
	w := httptest.NewRecorder()
	if httpx.Authorize(httpx.Public, w, r) || !strings.Contains(w.Body.String(), "must_change_password") {
		t.Fatal(w.Body.String())
	}
	if err = s.ChangePassword(ctx, id, session.ID, password, "permanent-password"); err != nil {
		t.Fatal(err)
	}
	if identityFor(t, s, session).MustChangePassword {
		t.Fatal("still forced")
	}
}

func TestCookiesExpiryAndRegistration(t *testing.T) {
	s, database, cfg := serviceFixture(t)
	ctx := context.Background()
	addUser(t, database, "Admin", "admin")
	for _, test := range []struct {
		remember   bool
		days       int
		persistent bool
	}{{true, 30, true}, {false, 30, false}, {true, 0, false}} {
		session, err := NewSession(1, test.remember, test.days, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if session.Persistent != test.persistent {
			t.Fatal(session)
		}
		r := httptest.NewRequest("GET", "https://site", nil)
		w := httptest.NewRecorder()
		SetSessionCookie(w, r, session)
		cookie := w.Result().Cookies()[0]
		if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
			t.Fatal(cookie)
		}
		if test.persistent == (cookie.MaxAge == 0) {
			t.Fatal("wrong persistence", cookie)
		}
	}
	if _, _, err := s.Register(ctx, "new-user", "New User", "initial-password", "192.0.2.1", ""); code(err) != "registration_closed" {
		t.Fatal(err)
	}
	if err := cfg.Set(ctx, "access.registration", true); err != nil {
		t.Fatal(err)
	}
	guest := DefaultPolicy()
	guest.Proxy = true
	guest.Libraries = json.RawMessage(`[4]`)
	if err := cfg.Set(ctx, "guest.policy", guest); err != nil {
		t.Fatal(err)
	}
	user, session, err := s.Register(ctx, "new-user", "New User", "initial-password", "192.0.2.1", "")
	if err != nil || user.Role != "user" || !user.Policy.Proxy || !user.Policy.CanSeeLibrary(4) || user.Policy.CanSeeLibrary(3) {
		t.Fatal(user, err)
	}
	if _, _, err = s.Register(ctx, "NEW-USER", "Other", "initial-password", "192.0.2.1", ""); code(err) != "username_taken" {
		t.Fatal(err)
	}
	if _, err = database.Write.Exec("UPDATE sessions SET expires_at=? WHERE id=?", time.Now().Add(-time.Second).Unix(), session.ID); err != nil {
		t.Fatal(err)
	}
	if identityFor(t, s, session).UserID != 0 {
		t.Fatal("expired authorized")
	}
	limiter := NewLimiter()
	for i := 0; i < 5; i++ {
		if limiter.Allow("register", 5, time.Hour) != 0 {
			t.Fatal(i)
		}
	}
	if limiter.Allow("register", 5, time.Hour) <= 0 {
		t.Fatal("no registration cap")
	}
}

// 管理员的播放设置与普通用户一样生效；保存着的可见分类对管理员不起作用，但原样留着。
func TestAdminPlaybackPolicyApplies(t *testing.T) {
	s, database, _ := serviceFixture(t)
	ctx := context.Background()
	id := addUser(t, database, "Admin", "admin")
	policy := Policy{Remux: true, Proxy: true, MaxStreams: 2, Libraries: json.RawMessage(`[3]`)}
	if _, err := s.UpdateAccount(ctx, id, id, AccountPatch{Policy: &policy}); err != nil {
		t.Fatal(err)
	}
	user, err := s.User(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if p := user.Policy; !p.Remux || p.AudioTranscode || p.VideoTranscode || !p.Proxy || p.MaxStreams != 2 {
		t.Fatalf("admin policy is not the saved one: %+v", p)
	}
	if !user.Policy.CanSeeLibrary(1) || !user.Policy.CanSeeLibrary(3) {
		t.Fatal("an admin lost sight of a library")
	}
	account, err := s.Account(ctx, id)
	if err != nil || string(account.Policy.Libraries) != "[3]" {
		t.Fatalf("saved libraries were not kept: %+v %v", account.Policy, err)
	}
	// 设置读不懂时按管理员的默认值，不把管理员挡在外面。
	if _, err = database.Write.Exec(`UPDATE users SET policy='{"maxStreams":-1,"libraries":"all"}' WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	if user, err = s.User(ctx, id); err != nil || !user.Policy.VideoTranscode || !user.Policy.Proxy || user.Policy.MaxStreams != 0 {
		t.Fatalf("unreadable admin policy: %+v %v", user, err)
	}
}

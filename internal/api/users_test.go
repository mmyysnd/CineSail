package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/db"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/playback"
)

type usersBody struct {
	Items     []auth.Account `json:"items"`
	Total     int            `json:"total"`
	Libraries []library.Ref  `json:"libraries"`
}

// loginAs 用账户密码登录，返回登录凭据；登录不成时返回空和响应。
func loginAs(h http.Handler, username, password string) (*http.Cookie, *httptest.ResponseRecorder) {
	rec := request(h, "POST", "/api/auth/login", fmt.Sprintf(`{"username":%q,"password":%q}`, username, password))
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "cs_session" && cookie.Value != "" {
			return cookie, rec
		}
	}
	return nil, rec
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return value
}

func errorCode(rec *httptest.ResponseRecorder) string {
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return body.Error.Code
}

func activityTypes(t *testing.T, w *playWorld) map[string]map[string]any {
	t.Helper()
	entries, _, err := w.s.Activity.List(context.Background(), 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]map[string]any{}
	for _, entry := range entries {
		if _, ok := seen[entry.Type]; !ok {
			seen[entry.Type] = entry.Params
		}
	}
	return seen
}

// 阶段 9 新增的后台接口：没登录的人 401，普通用户 403，而且什么都没有发生。
func TestUserAndSettingsRoutesAreAdminOnly(t *testing.T) {
	w := playFixture(t)
	hits := atomic.Int32{}
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	t.Cleanup(upstream.Close)
	w.s.UpdateURL = upstream.URL
	routes := []struct{ method, path, body string }{
		{"GET", "/api/console/users", ""},
		{"POST", "/api/console/users", `{"username":"mallory","password":"mallory-password","role":"admin"}`},
		{"PUT", "/api/console/users/1", `{"disabled":true}`},
		{"DELETE", "/api/console/users/1", ""},
		{"POST", "/api/console/users/1/reset-password", ""},
		{"GET", "/api/console/guest", ""},
		{"PUT", "/api/console/guest", `{"enabled":true}`},
		{"GET", "/api/console/settings", ""},
		{"PATCH", "/api/console/settings", `{"site.name":"Owned"}`},
		{"GET", "/api/console/about", ""},
		{"POST", "/api/console/update-check", ""},
		{"GET", "/api/console/backups", ""},
		{"POST", "/api/console/backups", ""},
	}
	for _, route := range routes {
		if rec := request(w.h, route.method, route.path, route.body); rec.Code != 401 {
			t.Errorf("anonymous %s %s = %d", route.method, route.path, rec.Code)
		}
		rec := request(w.h, route.method, route.path, route.body, w.reader)
		if rec.Code != 403 || strings.Contains(rec.Body.String(), "admin") || strings.Contains(rec.Body.String(), w.s.Database.DataDir) {
			t.Errorf("ordinary user %s %s = %d %s", route.method, route.path, rec.Code, rec.Body.String())
		}
	}
	if w.s.Settings.GetString("site.name") != "CineSail" || w.s.Settings.GetBool("access.guest") {
		t.Error("an ordinary user changed settings")
	}
	if list := fetch[usersBody](t, w.h, "/api/console/users", w.admin); list.Total != 2 || list.Items[0].Disabled {
		t.Errorf("an ordinary user changed accounts: %+v", list.Items)
	}
	if files, err := w.s.Database.Backups(); err != nil || len(files) != 0 {
		t.Errorf("an ordinary user made a backup: %v %v", files, err)
	}
	if hits.Load() != 0 {
		t.Error("an ordinary user triggered an outbound request")
	}
}

func TestUserManagement(t *testing.T) {
	w := playFixture(t)
	list := fetch[usersBody](t, w.h, "/api/console/users", w.admin)
	// 管理员在前；两个账户都刚登录过，所以都在线、都有最近活动时间。
	if list.Total != 2 || list.Items[0].Username != "admin" || list.Items[0].Role != "admin" || list.Items[1].Username != "reader" {
		t.Fatalf("users = %+v", list.Items)
	}
	for _, account := range list.Items {
		if !account.Online || account.LastActiveAt == 0 || account.Disabled {
			t.Errorf("account %s = %+v", account.Username, account)
		}
	}
	if len(list.Libraries) != 4 || list.Libraries[0].Name != "电影" {
		t.Errorf("libraries = %+v", list.Libraries)
	}
	// 新建：依赖关系由服务端强制（开了视频转码，音频转码与重新封装跟着开）；没有视频转码时码率上限不生效。
	rec := request(w.h, "POST", "/api/console/users", `{"username":"lin","displayName":"林舟","password":"lin-password","role":"user",
		"policy":{"remux":false,"audioTranscode":false,"videoTranscode":true,"proxy":false,"maxBitrateKbps":8000,"maxStreams":2,"libraries":[1,1,2]}}`, w.admin)
	if rec.Code != 200 {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "lin-password") || strings.Contains(rec.Body.String(), "argon2") {
		t.Fatalf("create response leaks a secret: %s", rec.Body.String())
	}
	lin := decodeBody[auth.Account](t, rec)
	if lin.DisplayName != "林舟" || !lin.Policy.Remux || !lin.Policy.AudioTranscode || !lin.Policy.VideoTranscode || lin.Policy.MaxBitrateKbps != 8000 || lin.Policy.MaxStreams != 2 || string(lin.Policy.Libraries) != "[1,2]" {
		t.Errorf("created = %+v", lin)
	}
	if lin.Online || lin.LastActiveAt != 0 {
		t.Errorf("a new account already looks active: %+v", lin)
	}
	path := fmt.Sprintf("/api/console/users/%d", lin.ID)
	rec = request(w.h, "PUT", path, `{"policy":{"remux":true,"audioTranscode":true,"videoTranscode":false,"proxy":true,"maxBitrateKbps":8000,"maxStreams":0,"libraries":"all"}}`, w.admin)
	if updated := decodeBody[auth.Account](t, rec); rec.Code != 200 || updated.Policy.VideoTranscode || updated.Policy.MaxBitrateKbps != 0 || !updated.Policy.Proxy || string(updated.Policy.Libraries) != `"all"` {
		t.Errorf("update policy = %d %+v", rec.Code, updated)
	}
	// 输入校验与重名。
	for body, field := range map[string]string{
		`{"username":"x","password":"long-enough"}`:                                                     "username",
		`{"username":"valid","password":"short"}`:                                                       "password",
		`{"username":"valid","password":"long-enough","role":"owner"}`:                                  "role",
		`{"username":"valid","password":"long-enough","displayName":"` + strings.Repeat("长", 41) + `"}`: "displayName",
		`{"username":"valid","password":"long-enough","policy":{"libraries":[0]}}`:                      "policy",
	} {
		rec = request(w.h, "POST", "/api/console/users", body, w.admin)
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"`+field+`"`) {
			t.Errorf("create %s = %d %s", body, rec.Code, rec.Body.String())
		}
	}
	if rec = request(w.h, "POST", "/api/console/users", `{"username":"LIN","password":"another-password"}`, w.admin); rec.Code != 409 || errorCode(rec) != "username_taken" {
		t.Errorf("duplicate username = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(w.h, "PUT", path, `{"username":"reader"}`, w.admin); rec.Code != 409 || errorCode(rec) != "username_taken" {
		t.Errorf("rename onto another account = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(w.h, "PUT", path, `{"username":"linzhou","displayName":"Lin"}`, w.admin); rec.Code != 200 {
		t.Fatalf("rename = %d %s", rec.Code, rec.Body.String())
	}
	if cookie, _ := loginAs(w.h, "linzhou", "lin-password"); cookie == nil {
		t.Error("a renamed account cannot sign in with its new username")
	}
	if rec = request(w.h, "PUT", "/api/console/users/9999", `{"displayName":"nobody"}`, w.admin); rec.Code != 404 {
		t.Errorf("update unknown = %d", rec.Code)
	}
	if rec = request(w.h, "DELETE", "/api/console/users/abc", "", w.admin); rec.Code != 404 {
		t.Errorf("delete malformed id = %d", rec.Code)
	}
	if seen := activityTypes(t, w); seen["user.created"]["username"] != "lin" {
		t.Errorf("user.created = %v", seen["user.created"])
	}
}

// 保护规则：不能删除、停用、降级自己，不能重置自己的密码；不能让系统失去最后一位可用的管理员。
func TestUserProtectionRules(t *testing.T) {
	w := playFixture(t)
	list := fetch[usersBody](t, w.h, "/api/console/users", w.admin)
	adminID, readerID := list.Items[0].ID, list.Items[1].ID
	self := fmt.Sprintf("/api/console/users/%d", adminID)
	for _, attempt := range []struct{ method, path, body string }{
		{"DELETE", self, ""},
		{"PUT", self, `{"disabled":true}`},
		{"PUT", self, `{"role":"user"}`},
		{"POST", self + "/reset-password", ""},
	} {
		rec := request(w.h, attempt.method, attempt.path, attempt.body, w.admin)
		if rec.Code != 409 || errorCode(rec) != "self_protected" {
			t.Errorf("%s %s %s = %d %s", attempt.method, attempt.path, attempt.body, rec.Code, rec.Body.String())
		}
	}
	// 管理员可以改自己的显示名称，角色原样提交也不算降级。
	if rec := request(w.h, "PUT", self, `{"displayName":"站长","role":"admin","disabled":false}`, w.admin); rec.Code != 200 {
		t.Errorf("edit own profile = %d %s", rec.Code, rec.Body.String())
	}
	// 第二位管理员：他可以把第一位降级；之后他就是最后一位，谁也动不了他。
	other := fmt.Sprintf("/api/console/users/%d", readerID)
	if rec := request(w.h, "PUT", other, `{"role":"admin"}`, w.admin); rec.Code != 200 {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body.String())
	}
	if rec := request(w.h, "PUT", self, `{"role":"user"}`, w.reader); rec.Code != 200 {
		t.Fatalf("second admin demotes the first = %d %s", rec.Code, rec.Body.String())
	}
	if rec := request(w.h, "GET", "/api/console/users", "", w.admin); rec.Code != 403 {
		t.Errorf("a demoted admin still reads the console: %d", rec.Code)
	}
	for _, attempt := range []struct{ method, body string }{{"DELETE", ""}, {"PUT", `{"disabled":true}`}, {"PUT", `{"role":"user"}`}} {
		rec := request(w.h, attempt.method, other, attempt.body, w.reader)
		if rec.Code != 409 {
			t.Errorf("last admin %s %s = %d %s", attempt.method, attempt.body, rec.Code, rec.Body.String())
		}
	}
	// 绕开"自己"这一条也不行：事务里复查的是"还剩几位可用的管理员"。
	if err := w.s.Auth.DeleteUser(context.Background(), adminID, readerID); err == nil || !strings.Contains(err.Error(), "last_admin") {
		t.Errorf("last admin deleted by someone else: %v", err)
	}
	if after := fetch[usersBody](t, w.h, "/api/console/users", w.reader); after.Total != 2 || after.Items[0].Username != "reader" || after.Items[0].Role != "admin" || after.Items[0].Disabled {
		t.Errorf("accounts after the attempts = %+v", after.Items)
	}
}

// 停用、重置密码、删除：登录立即失效，正在播放的立即结束。
func TestDisableResetAndDeleteTakeEffectAtOnce(t *testing.T) {
	w := playFixture(t)
	list := fetch[usersBody](t, w.h, "/api/console/users", w.admin)
	path := fmt.Sprintf("/api/console/users/%d", list.Items[1].ID)
	start := `{"itemId":101,"versionId":1002,` + playCaps + `}`

	// 重置密码。
	w.start(t, start, w.reader)
	rec := request(w.h, "POST", path+"/reset-password", "", w.admin)
	reset := decodeBody[struct {
		Password string `json:"password"`
	}](t, rec)
	if rec.Code != 200 || len(reset.Password) != 12 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("reset = %d %s", rec.Code, rec.Body.String())
	}
	if len(w.s.Playback.Sessions()) != 0 {
		t.Error("playback survived a password reset")
	}
	if rec = request(w.h, "GET", "/api/home", "", w.reader); rec.Code != 401 {
		t.Errorf("old session after reset = %d", rec.Code)
	}
	if cookie, _ := loginAs(w.h, "reader", "reader-password"); cookie != nil {
		t.Error("the old password still works after a reset")
	}
	temporary, rec := loginAs(w.h, "reader", reset.Password)
	if temporary == nil || !strings.Contains(rec.Body.String(), `"mustChangePassword":true`) {
		t.Fatalf("temporary login = %d %s", rec.Code, rec.Body.String())
	}
	// 用临时密码登录后，除了改密什么都做不了。
	if rec = request(w.h, "GET", "/api/home", "", temporary); rec.Code != 403 || !strings.Contains(rec.Body.String(), "must_change_password") {
		t.Errorf("temporary session browses: %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(w.h, "POST", "/api/auth/password", fmt.Sprintf(`{"current":%q,"next":"brand-new-password"}`, reset.Password), temporary); rec.Code != 204 {
		t.Fatalf("change temporary password = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(w.h, "GET", "/api/home", "", temporary); rec.Code != 200 {
		t.Errorf("after changing the password = %d", rec.Code)
	}
	// 临时密码不进活动记录：记下的只有"重置了谁"。
	entries, _, err := w.s.Activity.List(context.Background(), 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range entries {
		raw, _ := json.Marshal(entry)
		if strings.Contains(string(raw), reset.Password) {
			t.Errorf("activity holds the temporary password: %s", raw)
		}
		if entry.Type == "user.password_reset" && entry.Params["username"] == "reader" {
			found = true
		}
	}
	if !found {
		t.Error("the reset was not recorded")
	}

	// 停用。
	w.start(t, start, temporary)
	if rec = request(w.h, "PUT", path, `{"disabled":true}`, w.admin); rec.Code != 200 || !decodeBody[auth.Account](t, rec).Disabled {
		t.Fatalf("disable = %d %s", rec.Code, rec.Body.String())
	}
	if len(w.s.Playback.Sessions()) != 0 {
		t.Error("playback survived disabling the account")
	}
	if rec = request(w.h, "GET", "/api/home", "", temporary); rec.Code != 401 {
		t.Errorf("session of a disabled account = %d", rec.Code)
	}
	if _, rec = loginAs(w.h, "reader", "brand-new-password"); rec.Code != 401 || errorCode(rec) != "account_disabled" {
		t.Errorf("login to a disabled account = %d %s", rec.Code, rec.Body.String())
	}
	if after := fetch[usersBody](t, w.h, "/api/console/users", w.admin); !after.Items[1].Disabled || after.Items[1].Online {
		t.Errorf("disabled account in the list = %+v", after.Items[1])
	}
	// 重新启用后要重新登录。
	if rec = request(w.h, "PUT", path, `{"disabled":false}`, w.admin); rec.Code != 200 {
		t.Fatalf("enable = %d", rec.Code)
	}
	again, _ := loginAs(w.h, "reader", "brand-new-password")
	if again == nil {
		t.Fatal("cannot sign in after the account was enabled again")
	}

	// 删除：个人数据随之清除。
	if rec = request(w.h, "PUT", "/api/me/favorites/101", "", again); rec.Code >= 300 {
		t.Fatalf("favorite = %d %s", rec.Code, rec.Body.String())
	}
	w.start(t, start, again)
	if rec = request(w.h, "DELETE", path, "", w.admin); rec.Code != 204 {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if len(w.s.Playback.Sessions()) != 0 {
		t.Error("playback survived deleting the account")
	}
	if rec = request(w.h, "GET", "/api/home", "", again); rec.Code != 401 {
		t.Errorf("session of a deleted account = %d", rec.Code)
	}
	var left int
	if err = w.s.Database.Read.QueryRow("SELECT (SELECT count(*) FROM user_data WHERE user_id<>1)+(SELECT count(*) FROM sessions WHERE user_id<>1)").Scan(&left); err != nil || left != 0 {
		t.Errorf("personal data left behind: %d %v", left, err)
	}
	if rec = request(w.h, "DELETE", path, "", w.admin); rec.Code != 404 {
		t.Errorf("delete twice = %d", rec.Code)
	}
	if seen := activityTypes(t, w); seen["user.deleted"]["username"] != "reader" {
		t.Errorf("user.deleted = %v", seen["user.deleted"])
	}
}

// 改了播放设置，下一次播放就按新设置决策；改了可见分类，立刻看不到被取消的分类，正在放的也停下。
func TestPolicyChangesApplyToTheNextRequest(t *testing.T) {
	w := playFixture(t)
	list := fetch[usersBody](t, w.h, "/api/console/users", w.admin)
	path := fmt.Sprintf("/api/console/users/%d", list.Items[1].ID)
	// 1001 是 mkv（HEVC）：浏览器支持这些编码时需要重新封装。
	needsRemux := `{"itemId":101,"versionId":1001,"caps":{"containers":["mp4","mse"],"video":[{"codec":"h264","maxBitDepth":8},{"codec":"hevc","maxBitDepth":10,"hdr":true}],"audio":["aac","eac3"]}}`
	mkv := filepath.Join(w.dir, "alpha.mkv")
	if err := os.WriteFile(mkv, []byte("bytes-of-alpha.mkv"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Database.Write.Exec(`UPDATE media_files SET path=? WHERE id=1001`, mkv); err != nil {
		t.Fatal(err)
	}
	policy := func(remux bool, libraries string) string {
		return fmt.Sprintf(`{"policy":{"remux":%v,"audioTranscode":false,"videoTranscode":false,"proxy":false,"maxBitrateKbps":0,"maxStreams":0,"libraries":%s}}`, remux, libraries)
	}
	if rec := request(w.h, "PUT", path, policy(false, `"all"`), w.admin); rec.Code != 200 {
		t.Fatalf("revoke remux = %d %s", rec.Code, rec.Body.String())
	}
	rec := request(w.h, "POST", "/api/playback/start", needsRemux, w.reader)
	if rec.Code != 403 || errorCode(rec) != "transcode_required" || !strings.Contains(rec.Body.String(), `"need":"remux"`) {
		t.Errorf("start without the permission = %d %s", rec.Code, rec.Body.String())
	}
	// 现在全部分类可见：原来看不到的私藏分类也出现了。
	if rec = request(w.h, "GET", "/api/items/301", "", w.reader); rec.Code != 200 {
		t.Errorf("newly visible library = %d", rec.Code)
	}
	info := w.start(t, `{"itemId":301,`+playCaps+`}`, w.reader)
	if rec = request(w.h, "PUT", path, policy(true, `[1]`), w.admin); rec.Code != 200 {
		t.Fatalf("narrow libraries = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(w.h, "GET", "/api/items/301", "", w.reader); rec.Code != 404 {
		t.Errorf("revoked library still visible = %d", rec.Code)
	}
	boot := fetch[struct {
		Libraries []library.Ref `json:"libraries"`
	}](t, w.h, "/api/bootstrap", w.reader)
	if len(boot.Libraries) != 1 || boot.Libraries[0].ID != 1 {
		t.Errorf("navigation after narrowing = %+v", boot.Libraries)
	}
	// 正在放的那一部：下一次心跳就结束。
	if rec = request(w.h, "POST", "/api/playback/"+info.SessionID+"/progress", `{"positionMs":1000,"paused":false}`, w.reader); rec.Code != 404 {
		t.Errorf("heartbeat after the library was revoked = %d", rec.Code)
	}
	if len(w.s.Playback.Sessions()) != 0 {
		t.Error("playback of a revoked library goes on")
	}
}

func TestGuestSwitchAndPolicy(t *testing.T) {
	w := playFixture(t)
	guest := fetch[struct {
		Enabled bool        `json:"enabled"`
		Policy  auth.Policy `json:"policy"`
	}](t, w.h, "/api/console/guest", w.admin)
	if guest.Enabled || string(guest.Policy.Libraries) != "[1,2,4]" {
		t.Fatalf("guest = %+v", guest)
	}
	if rec := request(w.h, "PUT", "/api/console/guest", `{"enabled":true}`, w.admin); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("enable guests = %d %s", rec.Code, rec.Body.String())
	}
	rec := request(w.h, "POST", "/api/playback/start", `{"itemId":101,"versionId":1002,`+playCaps+`}`)
	if rec.Code != 200 {
		t.Fatalf("guest start = %d %s", rec.Code, rec.Body.String())
	}
	info := decodeBody[playback.Info](t, rec)
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "cs_guest" {
			cookie = c
		}
	}
	// 访客的播放设置：收回一个分类后，访客立刻看不到它。
	if rec = request(w.h, "GET", "/api/libraries/2/items", ""); rec.Code != 200 {
		t.Fatalf("guest reads a visible library = %d", rec.Code)
	}
	if rec = request(w.h, "PUT", "/api/console/guest", `{"policy":{"remux":true,"audioTranscode":true,"videoTranscode":true,"proxy":false,"maxBitrateKbps":4000,"maxStreams":1,"libraries":[1]}}`, w.admin); rec.Code != 200 {
		t.Fatalf("guest policy = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(w.h, "GET", "/api/libraries/2/items", ""); rec.Code != 404 {
		t.Errorf("guest still reads a revoked library = %d", rec.Code)
	}
	if got := w.s.Auth.GuestPolicy(); got.MaxBitrateKbps != 4000 || got.MaxStreams != 1 || !got.VideoTranscode {
		t.Errorf("guest policy = %+v", got)
	}
	if rec = request(w.h, "PUT", "/api/console/guest", `{"policy":{"libraries":"some"}}`, w.admin); rec.Code != 400 {
		t.Errorf("invalid guest policy = %d", rec.Code)
	}
	// 关闭访客观看：正在看的访客立刻被中断，未登录的请求一律要登录，启动数据里不再有分类。
	if len(w.s.Playback.Sessions()) != 1 {
		t.Fatal("the guest session is gone too early")
	}
	if rec = request(w.h, "PUT", "/api/console/guest", `{"enabled":false}`, w.admin); rec.Code != 200 {
		t.Fatalf("disable guests = %d", rec.Code)
	}
	if len(w.s.Playback.Sessions()) != 0 {
		t.Error("guest playback survived the switch")
	}
	for _, path := range []string{"/api/home", info.Stream.URL, "/api/libraries/1/items"} {
		if rec = request(w.h, "GET", path, "", cookie); rec.Code != 401 {
			t.Errorf("guest off: %s = %d", path, rec.Code)
		}
	}
	boot := fetch[struct {
		CanBrowse bool          `json:"canBrowse"`
		Libraries []library.Ref `json:"libraries"`
	}](t, w.h, "/api/bootstrap")
	if boot.CanBrowse || len(boot.Libraries) != 0 {
		t.Errorf("bootstrap with guests off = %+v", boot)
	}
	seen := activityTypes(t, w)
	if seen["guest.changed"]["enabled"] != false {
		t.Errorf("guest.changed = %v", seen["guest.changed"])
	}
	if sections, _ := seen["settings.changed"]["sections"].([]any); len(sections) != 1 || sections[0] != "guest" {
		t.Errorf("settings.changed = %v", seen["settings.changed"])
	}
}

type settingsBody struct {
	Values map[string]json.RawMessage `json:"values"`
	Info   struct {
		Port      int    `json:"port"`
		DataDir   string `json:"dataDir"`
		CacheDir  string `json:"cacheDir"`
		BackupDir string `json:"backupDir"`
		Hardware  struct {
			Available bool     `json:"available"`
			Ready     bool     `json:"ready"`
			Detected  []string `json:"detected"`
			Active    string   `json:"active"`
		} `json:"hardware"`
		Client struct {
			IP       string `json:"ip"`
			Proto    string `json:"proto"`
			ViaProxy bool   `json:"viaProxy"`
		} `json:"client"`
	} `json:"info"`
}

func TestSettingsReadAndPatch(t *testing.T) {
	w := playFixture(t)
	w.s.Deploy = Deploy{Port: 7245, DataDir: w.s.Database.DataDir, CacheDir: t.TempDir()}
	body := fetch[settingsBody](t, w.h, "/api/console/settings", w.admin)
	if len(body.Values) != len(editableSettings) || string(body.Values["site.name"]) != `"CineSail"` || string(body.Values["backup.keep"]) != "7" {
		t.Errorf("values = %v", body.Values)
	}
	for _, hidden := range []string{"setup.completed_at", "guest.policy", "update.last_check"} {
		if _, ok := body.Values[hidden]; ok {
			t.Errorf("settings expose %s", hidden)
		}
	}
	if body.Info.Port != 7245 || body.Info.DataDir == "" || body.Info.CacheDir == "" || !strings.HasSuffix(body.Info.BackupDir, "backups") {
		t.Errorf("deploy info = %+v", body.Info)
	}
	if body.Info.Hardware.Active != "software" || body.Info.Hardware.Detected == nil || !body.Info.Hardware.Ready {
		t.Errorf("hardware = %+v", body.Info.Hardware)
	}
	// 测试请求来自 192.0.2.1，不在受信任的代理之列：转发头被忽略。
	if body.Info.Client.IP != "192.0.2.1" || body.Info.Client.Proto != "http" || body.Info.Client.ViaProxy {
		t.Errorf("client = %+v", body.Info.Client)
	}
	// 把来源加进受信任的代理之后，同一个请求带着转发头就被识别成真正的访问者。
	patch := `{"site.name":"  家庭影院  ","site.language":"zh-TW","access.session_days":7,"network.trusted_proxies":["192.0.2.0/24"],"backup.keep":14,"history.retention_days":90}`
	rec := request(w.h, "PATCH", "/api/console/settings", patch, w.admin)
	if rec.Code != 200 {
		t.Fatalf("patch = %d %s", rec.Code, rec.Body.String())
	}
	if w.s.Settings.GetString("site.name") != "家庭影院" || w.s.Settings.GetInt("access.session_days") != 7 || w.s.Settings.GetInt("backup.keep") != 14 {
		t.Error("settings were not saved")
	}
	forwarded := send(w.h, "GET", "/api/console/settings", "", map[string]string{"X-Forwarded-For": "203.0.113.9", "X-Forwarded-Proto": "https"}, w.admin)
	if seen := decodeBody[settingsBody](t, forwarded); seen.Info.Client.IP != "203.0.113.9" || seen.Info.Client.Proto != "https" || !seen.Info.Client.ViaProxy {
		t.Errorf("client behind a trusted proxy = %+v", seen.Info.Client)
	}
	// 对端在受信任名单里但没有带转发头（比如在服务器本机直接打开）：不说成"经过反向代理"。
	if direct := fetch[settingsBody](t, w.h, "/api/console/settings", w.admin); direct.Info.Client.IP != "192.0.2.1" || direct.Info.Client.ViaProxy {
		t.Errorf("direct client from a trusted address = %+v", direct.Info.Client)
	}
	// 站点名称和默认语言立即出现在启动数据里。
	if boot := request(w.h, "GET", "/api/bootstrap", ""); !strings.Contains(boot.Body.String(), "家庭影院") || !strings.Contains(boot.Body.String(), `"language":"zh-TW"`) {
		t.Errorf("bootstrap after renaming the site: %s", boot.Body.String())
	}
	// 逐项校验，有一项不对就一项都不写。
	for body, field := range map[string]string{
		`{"site.name":"Other","backup.keep":0}`:                              "backup.keep",
		`{"site.name":"Other","backup.time":"25:00"}`:                        "backup.time",
		`{"site.name":"Other","site.theme":"pink"}`:                          "site.theme",
		`{"site.name":"Other","site.language":"zh-Hant"}`:                    "site.language",
		`{"site.name":"Other","setup.completed_at":1}`:                       "setup.completed_at",
		`{"site.name":"Other","update.last_check":{}}`:                       "update.last_check",
		`{"site.name":"Other","guest.policy":{}}`:                            "guest.policy",
		`{"site.name":"Other","no.such.setting":true}`:                       "no.such.setting",
		`{"site.name":"Other","transcode.max_video":-1}`:                     "transcode.max_video",
		`{"site.name":"Other","network.trusted_proxies":["not-an-address"]}`: "network.trusted_proxies",
		`{"site.name":""}`: "site.name",
	} {
		rec = request(w.h, "PATCH", "/api/console/settings", body, w.admin)
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"`+field+`"`) {
			t.Errorf("patch %s = %d %s", body, rec.Code, rec.Body.String())
		}
	}
	if w.s.Settings.GetString("site.name") != "家庭影院" {
		t.Error("a rejected patch changed a setting")
	}
	if rec = request(w.h, "PATCH", "/api/console/settings", `{}`, w.admin); rec.Code != 400 {
		t.Errorf("empty patch = %d", rec.Code)
	}
	// 活动里写的是改了哪几块，不写具体的值；没有变化的保存不记。
	seen := activityTypes(t, w)
	sections, _ := seen["settings.changed"]["sections"].([]any)
	if fmt.Sprint(sections) != "[access maintenance network site]" {
		t.Errorf("settings.changed = %v", seen["settings.changed"])
	}
	_, before, _ := w.s.Activity.List(context.Background(), 0, 1)
	if rec = request(w.h, "PATCH", "/api/console/settings", `{"backup.keep":14}`, w.admin); rec.Code != 200 {
		t.Fatalf("no-op patch = %d", rec.Code)
	}
	if _, after, _ := w.s.Activity.List(context.Background(), 0, 1); after != before {
		t.Error("a patch that changed nothing was recorded")
	}
}

// 登录有效期改了以后，新的"保持登录"按新的天数来。
func TestSessionLifetimeSettingAppliesToNewLogins(t *testing.T) {
	w := playFixture(t)
	remember := func() *http.Cookie {
		rec := request(w.h, "POST", "/api/auth/login", `{"username":"reader","password":"reader-password","remember":true}`)
		for _, cookie := range rec.Result().Cookies() {
			if cookie.Name == "cs_session" {
				return cookie
			}
		}
		t.Fatalf("login = %d %s", rec.Code, rec.Body.String())
		return nil
	}
	if cookie := remember(); cookie.MaxAge < 29*86400 {
		t.Errorf("default lifetime = %d", cookie.MaxAge)
	}
	if rec := request(w.h, "PATCH", "/api/console/settings", `{"access.session_days":0}`, w.admin); rec.Code != 200 {
		t.Fatalf("patch = %d", rec.Code)
	}
	if cookie := remember(); cookie.MaxAge != 0 {
		t.Errorf("lifetime with remember-me turned off = %d", cookie.MaxAge)
	}
	// 天数可以自由填写，不限于常用的几档。
	if rec := request(w.h, "PATCH", "/api/console/settings", `{"access.session_days":45}`, w.admin); rec.Code != 200 {
		t.Fatalf("custom lifetime patch = %d %s", rec.Code, rec.Body.String())
	}
	if cookie := remember(); cookie.MaxAge < 44*86400 || cookie.MaxAge > 45*86400 {
		t.Errorf("custom lifetime = %d", cookie.MaxAge)
	}
}

func TestBackupsListAndManualBackup(t *testing.T) {
	w := playFixture(t)
	type backups struct {
		Items   []db.BackupFile `json:"items"`
		Total   int             `json:"total"`
		Dir     string          `json:"dir"`
		Created string          `json:"created"`
	}
	if list := fetch[backups](t, w.h, "/api/console/backups", w.admin); list.Total != 0 || list.Items == nil || !strings.HasSuffix(list.Dir, "backups") {
		t.Fatalf("backups = %+v", list)
	}
	rec := request(w.h, "POST", "/api/console/backups", "", w.admin)
	made := decodeBody[backups](t, rec)
	if rec.Code != 200 || made.Total != 1 || made.Items[0].Kind != "manual" || made.Items[0].SizeBytes == 0 || made.Items[0].CreatedAt == 0 || made.Created != made.Items[0].Name {
		t.Fatalf("manual backup = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := w.s.Database.Backup(context.Background(), "", "auto"); err != nil {
		t.Fatal(err)
	}
	list := fetch[backups](t, w.h, "/api/console/backups", w.admin)
	kinds := map[string]int{}
	for _, file := range list.Items {
		kinds[file.Kind]++
		if strings.ContainsAny(file.Name, `/\`) {
			t.Errorf("backup name carries a path: %s", file.Name)
		}
	}
	if list.Total != 2 || kinds["manual"] != 1 || kinds["auto"] != 1 {
		t.Errorf("backups = %+v", list.Items)
	}
}

// 检查更新：只在这个接口被调用时联网；结果记下来，网络不通时给出明确的错误。
func TestAboutAndUpdateCheck(t *testing.T) {
	w := playFixture(t)
	w.s.Version, w.s.PluginAPI = "0.1.0", 1
	var hits atomic.Int32
	release := atomic.Value{}
	release.Store(`{"tag_name":"v0.2.0","html_url":"https://github.com/mmyysnd/CineSail/releases/tag/v0.2.0"}`)
	status := atomic.Int32{}
	status.Store(200)
	upstream := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Cookie") != "" || r.URL.RawQuery != "" {
			t.Errorf("update check sent more than it should: %v %s", r.Header, r.URL)
		}
		rw.WriteHeader(int(status.Load()))
		_, _ = rw.Write([]byte(release.Load().(string)))
	}))
	w.s.UpdateURL = upstream.URL
	type update struct {
		Current   string `json:"current"`
		Latest    string `json:"latest"`
		HasUpdate bool   `json:"hasUpdate"`
		URL       string `json:"url"`
		CheckedAt int64  `json:"checkedAt"`
	}
	type about struct {
		Version   string `json:"version"`
		PluginAPI int    `json:"pluginApi"`
		FFmpeg    struct {
			Found bool `json:"found"`
		} `json:"ffmpeg"`
		DataDir  string  `json:"dataDir"`
		Platform string  `json:"platform"`
		Update   *update `json:"update"`
	}
	info := fetch[about](t, w.h, "/api/console/about", w.admin)
	if info.Version != "0.1.0" || info.PluginAPI != 1 || info.DataDir == "" || !strings.Contains(info.Platform, "/") || info.Update != nil || info.FFmpeg.Found {
		t.Errorf("about = %+v", info)
	}
	// 读设置、读关于、读概览都不联网。
	for _, path := range []string{"/api/console/settings", "/api/console/about", "/api/console/overview", "/api/bootstrap"} {
		request(w.h, "GET", path, "", w.admin)
	}
	if hits.Load() != 0 {
		t.Fatalf("%d outbound requests before anyone asked", hits.Load())
	}
	rec := request(w.h, "POST", "/api/console/update-check", "", w.admin)
	got := decodeBody[update](t, rec)
	if rec.Code != 200 || hits.Load() != 1 || got.Current != "0.1.0" || got.Latest != "0.2.0" || !got.HasUpdate || !strings.HasPrefix(got.URL, "https://github.com/") || got.CheckedAt == 0 {
		t.Fatalf("update check = %d %s", rec.Code, rec.Body.String())
	}
	if info = fetch[about](t, w.h, "/api/console/about", w.admin); info.Update == nil || !info.Update.HasUpdate || hits.Load() != 1 {
		t.Errorf("about after a check = %+v (hits %d)", info.Update, hits.Load())
	}
	// 已经是最新；还没有任何发行版；发行页面的地址不对就不给链接。
	release.Store(`{"tag_name":"v0.1.0","html_url":"http://evil.example/x"}`)
	if got = decodeBody[update](t, request(w.h, "POST", "/api/console/update-check", "", w.admin)); got.HasUpdate || got.Latest != "0.1.0" || got.URL != "" {
		t.Errorf("up to date = %+v", got)
	}
	status.Store(404)
	if rec = request(w.h, "POST", "/api/console/update-check", "", w.admin); rec.Code != 200 || decodeBody[update](t, rec).Latest != "" {
		t.Errorf("no release yet = %d %s", rec.Code, rec.Body.String())
	}
	// 连不上：明确的错误，上一次的结果保留。
	status.Store(500)
	if rec = request(w.h, "POST", "/api/console/update-check", "", w.admin); rec.Code != 502 || errorCode(rec) != "update_unreachable" {
		t.Errorf("server error = %d %s", rec.Code, rec.Body.String())
	}
	upstream.Close()
	if rec = request(w.h, "POST", "/api/console/update-check", "", w.admin); rec.Code != 502 || errorCode(rec) != "update_unreachable" {
		t.Errorf("unreachable = %d %s", rec.Code, rec.Body.String())
	}
	if info = fetch[about](t, w.h, "/api/console/about", w.admin); info.Update == nil || info.Update.CheckedAt == 0 {
		t.Errorf("the last result was lost: %+v", info.Update)
	}
}

func TestVersionComparison(t *testing.T) {
	for _, c := range []struct {
		latest, current string
		newer           bool
	}{
		{"0.2.0", "0.1.0", true}, {"v0.2.0", "0.1.9", true}, {"1.0.0", "0.9.9", true}, {"0.1.1", "0.1.0", true}, {"0.10.0", "0.9.0", true},
		{"0.1.0", "0.1.0", false}, {"0.1.0", "0.2.0", false}, {"0.1.0", "0.0.0-dev+abc123", true}, {"", "0.1.0", false}, {"latest", "0.1.0", false}, {"0.2.0", "dev", false},
	} {
		if got := newerVersion(c.latest, c.current); got != c.newer {
			t.Errorf("newerVersion(%q, %q) = %v", c.latest, c.current, got)
		}
	}
}

// 管理员的播放设置同样可以在后台修改并照样生效；可见分类对管理员不起作用。
func TestAdminPlaybackPolicyApplies(t *testing.T) {
	w := playFixture(t)
	list := fetch[usersBody](t, w.h, "/api/console/users", w.admin)
	owner := list.Items[0]
	// 初始化时建的管理员：四项全开、不限制。
	if p := owner.Policy; owner.Role != "admin" || !p.Remux || !p.AudioTranscode || !p.VideoTranscode || !p.Proxy || p.MaxBitrateKbps != 0 || p.MaxStreams != 0 {
		t.Fatalf("first admin = %+v", owner)
	}
	// 1001 是 mkv（HEVC）：浏览器支持这些编码时需要重新封装。
	needsRemux := `{"itemId":101,"versionId":1001,"caps":{"containers":["mp4","mse"],"video":[{"codec":"h264","maxBitDepth":8},{"codec":"hevc","maxBitDepth":10,"hdr":true}],"audio":["aac","eac3"]}}`
	mkv := filepath.Join(w.dir, "alpha.mkv")
	if err := os.WriteFile(mkv, []byte("bytes-of-alpha.mkv"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Database.Write.Exec(`UPDATE media_files SET path=? WHERE id=1001`, mkv); err != nil {
		t.Fatal(err)
	}
	// 管理员改自己的播放设置：收回重新封装，只许一台设备，可见分类写成只有一个。
	self := fmt.Sprintf("/api/console/users/%d", owner.ID)
	rec := request(w.h, "PUT", self, `{"policy":{"remux":false,"audioTranscode":false,"videoTranscode":false,"proxy":false,"maxBitrateKbps":0,"maxStreams":1,"libraries":[1]}}`, w.admin)
	if saved := decodeBody[auth.Account](t, rec); rec.Code != 200 || saved.Policy.Remux || saved.Policy.Proxy || saved.Policy.MaxStreams != 1 || string(saved.Policy.Libraries) != "[1]" {
		t.Fatalf("save an admin policy = %d %s", rec.Code, rec.Body.String())
	}
	rec = request(w.h, "POST", "/api/playback/start", needsRemux, w.admin)
	if rec.Code != 403 || errorCode(rec) != "transcode_required" || !strings.Contains(rec.Body.String(), `"need":"remux"`) {
		t.Errorf("admin start without the permission = %d %s", rec.Code, rec.Body.String())
	}
	// 可见分类对管理员不起作用：别的分类照样看得到，后台也照样进得去。
	if rec = request(w.h, "GET", "/api/items/301", "", w.admin); rec.Code != 200 {
		t.Errorf("an admin lost a library = %d", rec.Code)
	}
	if rec = request(w.h, "GET", "/api/console/users", "", w.admin); rec.Code != 200 {
		t.Errorf("an admin lost the console = %d", rec.Code)
	}
	// 同时播放设备数：第一台能放，第二台被拦下。
	w.start(t, `{"itemId":101,"versionId":1002,`+playCaps+`}`, w.admin)
	if rec = request(w.h, "POST", "/api/playback/start", `{"itemId":301,`+playCaps+`}`, w.admin); rec.Code != 429 || errorCode(rec) != "stream_limit" {
		t.Errorf("admin second stream = %d %s", rec.Code, rec.Body.String())
	}
	// 新建管理员：没带播放设置时四项全开；带了就按带的保存。
	rec = request(w.h, "POST", "/api/console/users", `{"username":"second","password":"second-password","role":"admin"}`, w.admin)
	if second := decodeBody[auth.Account](t, rec); rec.Code != 200 || !second.Policy.VideoTranscode || !second.Policy.Proxy || second.Policy.MaxStreams != 0 {
		t.Errorf("new admin default = %d %s", rec.Code, rec.Body.String())
	}
	rec = request(w.h, "POST", "/api/console/users", `{"username":"third","password":"third-password","role":"admin",
		"policy":{"remux":true,"audioTranscode":true,"videoTranscode":false,"proxy":false,"maxBitrateKbps":0,"maxStreams":2,"libraries":"all"}}`, w.admin)
	if third := decodeBody[auth.Account](t, rec); rec.Code != 200 || third.Policy.VideoTranscode || third.Policy.Proxy || third.Policy.MaxStreams != 2 {
		t.Errorf("new admin with a policy = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(w.h, "POST", "/api/console/users", `{"username":"fourth","password":"fourth-password"}`, w.admin); rec.Code != 200 || decodeBody[auth.Account](t, rec).Policy.VideoTranscode {
		t.Errorf("new user default = %d %s", rec.Code, rec.Body.String())
	}
}

package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mmyysnd/CineSail/internal/plugin"
)

func pluginPackage(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, _ := w.Create(name)
		_, _ = f.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func upload(h http.Handler, path string, data []byte, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("file", "plugin.csplugin")
	_, _ = part.Write(data)
	_ = form.Close()
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("POST", path, &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	r.Header.Set("X-Requested-With", "CineSail")
	for _, cookie := range cookies {
		r.AddCookie(cookie)
	}
	h.ServeHTTP(rec, r)
	return rec
}

const apiPlugin = `module.exports = {
  metadata: { lookup() { return null } },
  tasks: { refresh() { return { message: 'ok' } } },
  rpc: {
    echo(params, caller) { return { params, caller, secret: typeof cs.config.get('token') } },
    boom() { throw new Error('rpc failed on purpose') }
  },
  validateConfig(config) { return config.server === 'bad' ? { ok: false, message: 'cannot connect', fields: { server: 'unreachable' } } : { ok: true } }
}`

func apiPluginFiles(version string) map[string]string {
	return map[string]string{
		"plugin.json": `{"id":"t.api","name":{"zh-CN":"接口测试","en":"API Test"},"version":"` + version + `","apiVersion":1,"provides":["metadata","task","player"],"main":"main.js","web":{"entry":"web/index.js"},
			"tasks":[{"id":"refresh","name":"Refresh","schedule":{"every":"1h"}}],
			"config":[{"key":"server","type":"text","label":"Server","required":true,"public":true},{"key":"token","type":"password","label":"Token"}]}`,
		"main.js":         apiPlugin,
		"web/index.js":    `export function activate() {}`,
		"locales/en.json": `{"hello":"Hello"}`,
	}
}

func pluginWorld(t *testing.T) (*playWorld, *plugin.Manager) {
	t.Helper()
	w := playFixture(t)
	m, err := plugin.Open(context.Background(), plugin.Options{Database: w.s.Database, Settings: w.s.Settings, Activity: w.s.Activity, Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	w.s.Plugins, w.s.Playback.Plugins = m, m
	return w, m
}

func TestPluginManagementIsAdminOnly(t *testing.T) {
	w, m := pluginWorld(t)
	data := pluginPackage(t, apiPluginFiles("1.0.0"))
	if rec := upload(w.h, "/api/console/plugins", data); rec.Code != 401 {
		t.Fatalf("anonymous upload = %d", rec.Code)
	}
	if rec := upload(w.h, "/api/console/plugins", data, w.reader); rec.Code != 403 {
		t.Fatalf("ordinary user upload = %d %s", rec.Code, rec.Body.String())
	}
	if len(m.List()) != 0 {
		t.Fatal("a non-admin installed a plugin")
	}
	if rec := upload(w.h, "/api/console/plugins", data, w.admin); rec.Code != 200 {
		t.Fatalf("admin upload = %d %s", rec.Code, rec.Body.String())
	}
	routes := []struct{ method, path, body string }{
		{"GET", "/api/console/plugins", ""},
		{"GET", "/api/console/plugins/t.api", ""},
		{"PUT", "/api/console/plugins/t.api/enabled", `{"enabled":true}`},
		{"PUT", "/api/console/plugins/t.api/config", `{"values":{"server":"x"}}`},
		{"POST", "/api/console/plugins/t.api/test", `{"values":{"server":"x"}}`},
		{"POST", "/api/console/plugins/t.api/tasks/refresh/run", ""},
		{"PUT", "/api/console/plugins/order", `{"ids":["t.api"]}`},
		{"DELETE", "/api/console/plugins/t.api", ""},
	}
	for _, route := range routes {
		if rec := request(w.h, route.method, route.path, route.body); rec.Code != 401 {
			t.Errorf("anonymous %s %s = %d", route.method, route.path, rec.Code)
		}
		if rec := request(w.h, route.method, route.path, route.body, w.reader); rec.Code != 403 {
			t.Errorf("ordinary user %s %s = %d", route.method, route.path, rec.Code)
		}
	}
	if list := m.List(); len(list) != 1 || list[0].Enabled {
		t.Fatalf("a non-admin changed plugins: %+v", list)
	}
}

func TestPluginLifecycleOverHTTP(t *testing.T) {
	w, m := pluginWorld(t)
	type info struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Enabled bool   `json:"enabled"`
		Status  string `json:"status"`
	}
	// 上传：不是插件包、超过上限、有效的包。
	if rec := upload(w.h, "/api/console/plugins", []byte("not a zip"), w.admin); rec.Code != 422 || errorCode(rec) != "plugin_invalid" {
		t.Fatalf("garbage upload = %d %s", rec.Code, rec.Body.String())
	}
	if rec := upload(w.h, "/api/console/plugins", pluginPackage(t, map[string]string{"plugin.json": `{"id":"t.x","name":"X","version":"1.0.0","apiVersion":1,"provides":["metadata"]}`, "../evil.js": "x", "main.js": ""}), w.admin); rec.Code != 422 {
		t.Fatalf("path traversal upload = %d %s", rec.Code, rec.Body.String())
	}
	if rec := upload(w.h, "/api/console/plugins", bytes.Repeat([]byte("a"), plugin.MaxPackageBytes+200<<10), w.admin); rec.Code != 413 {
		t.Fatalf("oversized upload = %d", rec.Code)
	}
	rec := upload(w.h, "/api/console/plugins", pluginPackage(t, apiPluginFiles("1.0.0")), w.admin)
	if got := decodeBody[info](t, rec); rec.Code != 200 || got.ID != "t.api" || got.Enabled || got.Status != "disabled" {
		t.Fatalf("install = %d %s", rec.Code, rec.Body.String())
	}
	// 安装后默认停用：浏览器拿不到它，rpc 也调不通。
	boot := fetch[struct {
		Plugins []plugin.BrowserPlugin `json:"plugins"`
	}](t, w.h, "/api/bootstrap", w.reader)
	if len(boot.Plugins) != 0 {
		t.Fatalf("a disabled plugin reached the browser: %+v", boot.Plugins)
	}
	if rec = request(w.h, "POST", "/api/plugins/t.api/rpc/echo", `{}`, w.reader); rec.Code != 404 {
		t.Fatalf("rpc on a disabled plugin = %d", rec.Code)
	}
	// 同标识再传：先回答"已存在"，确认后才替换。
	rec = upload(w.h, "/api/console/plugins", pluginPackage(t, apiPluginFiles("1.1.0")), w.admin)
	if rec.Code != 409 || errorCode(rec) != "plugin_exists" || !strings.Contains(rec.Body.String(), `"next":"1.1.0"`) {
		t.Fatalf("second upload = %d %s", rec.Code, rec.Body.String())
	}
	rec = upload(w.h, "/api/console/plugins?replace=1", pluginPackage(t, apiPluginFiles("1.1.0")), w.admin)
	if got := decodeBody[info](t, rec); rec.Code != 200 || got.Version != "1.1.0" {
		t.Fatalf("upgrade = %d %s", rec.Code, rec.Body.String())
	}

	// 启用：必填项没填，状态是"需要配置"。
	rec = request(w.h, "PUT", "/api/console/plugins/t.api/enabled", `{"enabled":true}`, w.admin)
	if got := decodeBody[info](t, rec); rec.Code != 200 || got.Status != "needs_setup" {
		t.Fatalf("enable = %d %s", rec.Code, rec.Body.String())
	}
	// 配置测试用的是还没保存的值；校验不通过时不保存。
	rec = request(w.h, "POST", "/api/console/plugins/t.api/test", `{"values":{"server":"bad"}}`, w.admin)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":false`) || !strings.Contains(rec.Body.String(), "cannot connect") || !strings.Contains(rec.Body.String(), "unreachable") {
		t.Fatalf("test config = %d %s", rec.Code, rec.Body.String())
	}
	rec = request(w.h, "PUT", "/api/console/plugins/t.api/config", `{"values":{"server":"bad","token":"s3cret-value"}}`, w.admin)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":false`) || m.List()[0].Status != "needs_setup" {
		t.Fatalf("rejected config = %d %s", rec.Code, rec.Body.String())
	}
	rec = request(w.h, "PUT", "/api/console/plugins/t.api/config", `{"values":{"server":"https://media.example","token":"s3cret-value"}}`, w.admin)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"running"`) || strings.Contains(rec.Body.String(), "s3cret-value") || !strings.Contains(rec.Body.String(), `"secrets":{"token":true}`) {
		t.Fatalf("save config = %d %s", rec.Code, rec.Body.String())
	}
	// 详情里没有机密的值。
	rec = request(w.h, "GET", "/api/console/plugins/t.api", "", w.admin)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "s3cret-value") || !strings.Contains(rec.Body.String(), `"canTest":true`) {
		t.Fatalf("detail = %d %s", rec.Code, rec.Body.String())
	}

	// 运行中：浏览器拿到入口，取得公开配置与文案；机密不在其中。
	boot = fetch[struct {
		Plugins []plugin.BrowserPlugin `json:"plugins"`
	}](t, w.h, "/api/bootstrap", w.reader)
	if len(boot.Plugins) != 1 || !strings.HasPrefix(boot.Plugins[0].Entry, "/plugins/t.api/web/index.js?v=") {
		t.Fatalf("bootstrap plugins = %+v", boot.Plugins)
	}
	rec = request(w.h, "GET", "/api/plugins/t.api/context", "", w.reader)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "s3cret") || !strings.Contains(rec.Body.String(), `"server":"https://media.example"`) || !strings.Contains(rec.Body.String(), `"hello":"Hello"`) {
		t.Fatalf("context = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(w.h, "GET", "/api/plugins/t.api/context", ""); rec.Code != 401 {
		t.Fatalf("anonymous context while guests are off = %d", rec.Code)
	}
	// rpc：调用者的身份由服务端填写，浏览器改不了。
	rec = request(w.h, "POST", "/api/plugins/t.api/rpc/echo", `{"params":{"a":1,"caller":{"role":"admin"}}}`, w.reader)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"role":"user"`) || !strings.Contains(rec.Body.String(), `"params":{"a":1,"caller":{"role":"admin"}}`) {
		t.Fatalf("rpc = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(w.h, "POST", "/api/plugins/t.api/rpc/missing", `{}`, w.reader); rec.Code != 404 {
		t.Fatalf("unknown rpc method = %d", rec.Code)
	}
	if rec = request(w.h, "POST", "/api/plugins/t.api/rpc/boom", `{}`, w.reader); rec.Code != 502 || errorCode(rec) != "plugin_error" || !strings.Contains(rec.Body.String(), "rpc failed on purpose") {
		t.Fatalf("failing rpc = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(w.h, "POST", "/api/plugins/t.api/rpc/echo", `{}`); rec.Code != 401 {
		t.Fatalf("anonymous rpc while guests are off = %d", rec.Code)
	}
	// 每个访问者每分钟 120 次。
	limited := false
	for i := 0; i < 130 && !limited; i++ {
		limited = request(w.h, "POST", "/api/plugins/t.api/rpc/echo", `{}`, w.reader).Code == 429
	}
	if !limited {
		t.Fatal("rpc is not rate limited")
	}

	// 浏览器端文件由 /plugins/ 提供（装配在程序入口，这里直接问插件宿主）。
	file := httptest.NewRecorder()
	m.ServeHTTP(file, httptest.NewRequest("GET", "/plugins/t.api/web/index.js", nil))
	if file.Code != 200 || !strings.Contains(file.Header().Get("Content-Type"), "javascript") || file.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("web file = %d %v", file.Code, file.Header())
	}

	// 顺序、停用、卸载。
	if rec = request(w.h, "PUT", "/api/console/plugins/order", `{"ids":["t.api","t.ghost"]}`, w.admin); rec.Code != 400 {
		t.Fatalf("bad order = %d", rec.Code)
	}
	if rec = request(w.h, "PUT", "/api/console/plugins/order", `{"ids":["t.api"]}`, w.admin); rec.Code != 200 {
		t.Fatalf("order = %d %s", rec.Code, rec.Body.String())
	}
	rec = request(w.h, "PUT", "/api/console/plugins/t.api/enabled", `{"enabled":false}`, w.admin)
	if got := decodeBody[info](t, rec); got.Status != "disabled" {
		t.Fatalf("disable = %s", rec.Body.String())
	}
	if rec = request(w.h, "POST", "/api/plugins/t.api/rpc/echo", `{}`, w.admin); rec.Code != 404 {
		t.Fatalf("rpc after disabling = %d", rec.Code)
	}
	if rec = request(w.h, "DELETE", "/api/console/plugins/t.api", "", w.admin); rec.Code != 204 {
		t.Fatalf("uninstall = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(w.s.Database.DataDir, "plugins", "t.api")); !os.IsNotExist(err) {
		t.Fatalf("plugin files left behind: %v", err)
	}
	if rec = request(w.h, "GET", "/api/console/plugins/t.api", "", w.admin); rec.Code != 404 {
		t.Fatalf("detail after uninstall = %d", rec.Code)
	}
	seen := activityTypes(t, w)
	for _, kind := range []string{"plugin.installed", "plugin.enabled", "plugin.disabled", "plugin.removed"} {
		if seen[kind] == nil {
			t.Errorf("no %s activity", kind)
		}
	}
	if raw, _ := json.Marshal(seen); strings.Contains(string(raw), "s3cret") {
		t.Fatalf("activity leaks a secret: %s", raw)
	}
}

func TestSubtitleSearchRoutesNeedALogin(t *testing.T) {
	w, _ := pluginWorld(t)
	if !w.s.Settings.GetBool("access.guest") {
		if rec := request(w.h, "PUT", "/api/console/guest", `{"enabled":true}`, w.admin); rec.Code != 200 {
			t.Fatalf("enable guests = %d %s", rec.Code, rec.Body.String())
		}
	}
	// 访客能浏览，但不能在线搜索字幕。
	for _, path := range []string{"/api/playback/abc/subtitles/search", "/api/playback/abc/subtitles/download"} {
		if rec := request(w.h, "POST", path, `{"key":"x"}`); rec.Code != 401 {
			t.Errorf("guest %s = %d", path, rec.Code)
		}
		// 已登录但没有这个播放会话：与不存在一样。
		if rec := request(w.h, "POST", path, `{"key":"x"}`, w.reader); rec.Code != 404 && rec.Code != 400 {
			t.Errorf("unknown session %s = %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

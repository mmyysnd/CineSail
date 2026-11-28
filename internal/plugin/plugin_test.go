package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mmyysnd/CineSail/internal/activity"
	"github.com/mmyysnd/CineSail/internal/db"
)

// pack 把一组文件打成插件压缩包。
func pack(t testing.TB, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func manifest(id string, extra string) string {
	if extra != "" {
		extra = "," + extra
	}
	return fmt.Sprintf(`{"id":%q,"name":{"zh-CN":"测试","en":"Test"},"version":"1.0.0","apiVersion":1%s}`, id, extra)
}

type host struct {
	*Manager
	database  *db.DB
	scheduler *fakeScheduler
}

func open(t testing.TB) *host {
	t.Helper()
	database, err := db.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	scheduler := newFakeScheduler()
	m, err := Open(context.Background(), Options{Database: database, Activity: activity.New(database), Scheduler: scheduler, Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); scheduler.work.Wait(); database.Close() })
	return &host{m, database, scheduler}
}

// add 安装并启用一个插件。
func (h *host) add(t testing.TB, files map[string]string) Info {
	t.Helper()
	info, err := h.Install(context.Background(), pack(t, files), false)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if info.Status != StatusDisabled || info.Enabled {
		t.Fatalf("a new plugin must start disabled, got %+v", info)
	}
	info, err = h.SetEnabled(context.Background(), info.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func (h *host) rpc(t testing.TB, id, method string, params any) (string, error) {
	t.Helper()
	raw, _ := json.Marshal(params)
	out, err := h.RPC(context.Background(), id, method, raw, Caller{Role: "guest"})
	return string(out), err
}

func TestManifestRejections(t *testing.T) {
	cases := map[string]string{
		"not json":            `{`,
		"bad id":              `{"id":"NoDots","name":"x","version":"1.0.0","apiVersion":1,"provides":["metadata"]}`,
		"missing name":        `{"id":"a.b","version":"1.0.0","apiVersion":1,"provides":["metadata"]}`,
		"localized w/o en":    `{"id":"a.b","name":{"zh-CN":"x"},"version":"1.0.0","apiVersion":1,"provides":["metadata"]}`,
		"bad version":         `{"id":"a.b","name":"x","version":"1.0","apiVersion":1,"provides":["metadata"]}`,
		"no apiVersion":       `{"id":"a.b","name":"x","version":"1.0.0","provides":["metadata"]}`,
		"no provides":         `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":[]}`,
		"unknown point":       `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["theme"]}`,
		"main escapes":        `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["metadata"],"main":"../main.js"}`,
		"player w/o web":      `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["player"]}`,
		"web outside web/":    `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["player"],"web":{"entry":"index.js"}}`,
		"resolver w/o claims": `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["resolver"]}`,
		"bad pattern":         `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["resolver"],"resolver":{"patterns":["("]}}`,
		"network not a host":  `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["metadata"],"permissions":{"network":["http://x.com/a"]}}`,
		"config: unknown key": `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["metadata"],"permissions":{"network":["config:server"]}}`,
		"task too frequent":   `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["task"],"tasks":[{"id":"t","name":"T","schedule":{"every":"5m"}}]}`,
		"task bad weekly":     `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["task"],"tasks":[{"id":"t","name":"T","schedule":{"weekly":"someday 03:00"}}]}`,
		"unknown event":       `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["metadata"],"events":["user.login"]}`,
		"public secret":       `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["metadata"],"config":[{"key":"k","type":"password","label":"K","public":true}]}`,
		"duplicate key":       `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["metadata"],"config":[{"key":"k","type":"text","label":"K"},{"key":"k","type":"text","label":"K"}]}`,
		"select w/o options":  `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["metadata"],"config":[{"key":"k","type":"select","label":"K"}]}`,
		"bad default":         `{"id":"a.b","name":"x","version":"1.0.0","apiVersion":1,"provides":["metadata"],"config":[{"key":"k","type":"number","label":"K","default":"many"}]}`,
	}
	for name, raw := range cases {
		if _, err := ParseManifest([]byte(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		} else if _, ok := err.(*PackageError); !ok {
			t.Errorf("%s: error is not a PackageError: %v", name, err)
		}
	}
	good := `{"id":"example.ok","name":"OK","version":"1.2.3","apiVersion":1,"provides":["metadata","task"],"unknownField":true,
		"permissions":{"network":["api.example.com","*.example.org","config:server","*"]},
		"tasks":[{"id":"refresh","name":"R","schedule":{"every":"6h"}},{"id":"daily","name":"D","schedule":{"daily":"03:40"}},{"id":"weekly","name":"W","schedule":{"weekly":"sun 03:40"}}],
		"config":[{"key":"server","type":"text","label":"S"}]}`
	if _, err := ParseManifest([]byte(good)); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
}

func TestPackageRejections(t *testing.T) {
	meta := manifest("t.meta", `"provides":["metadata"]`)
	bad := map[string]map[string]string{
		"no manifest":      {"main.js": "module.exports={}"},
		"manifest nested":  {"plugin/plugin.json": meta, "plugin/main.js": ""},
		"missing main":     {"plugin.json": meta},
		"syntax error":     {"plugin.json": meta, "main.js": "module.exports = {"},
		"path traversal":   {"plugin.json": meta, "main.js": "", "../evil.js": "x"},
		"deep traversal":   {"plugin.json": meta, "main.js": "", "web/../../evil.js": "x"},
		"absolute path":    {"plugin.json": meta, "main.js": "", "/etc/passwd": "x"},
		"windows absolute": {"plugin.json": meta, "main.js": "", "C:/evil.js": "x"},
		"backslash":        {"plugin.json": meta, "main.js": "", "..\\evil.js": "x"},
		"missing icon":     {"plugin.json": manifest("t.meta", `"provides":["metadata"],"icon":"icon.png"`), "main.js": ""},
		"missing web":      {"plugin.json": manifest("t.meta", `"provides":["player"],"web":{"entry":"web/index.js"}`)},
		"bad locale":       {"plugin.json": meta, "main.js": "", "locales/en.json": `{"a":{"b":"c"}}`},
	}
	for name, files := range bad {
		if _, err := ReadZip(pack(t, files)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := ReadZip([]byte("not a zip")); err == nil {
		t.Error("garbage accepted")
	}

	// 符号链接
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, _ := w.Create("plugin.json")
	_, _ = f.Write([]byte(meta))
	f, _ = w.Create("main.js")
	_, _ = f.Write(nil)
	header := &zip.FileHeader{Name: "link"}
	header.SetMode(fs.ModeSymlink | 0o777)
	f, _ = w.CreateHeader(header)
	_, _ = f.Write([]byte("/etc/passwd"))
	_ = w.Close()
	if _, err := ReadZip(buf.Bytes()); err == nil {
		t.Error("symlink accepted")
	}

	// 文件太多、解压后太大
	many := map[string]string{"plugin.json": meta, "main.js": ""}
	for i := 0; i < MaxPackageFiles; i++ {
		many[fmt.Sprintf("web/f%d.txt", i)] = "x"
	}
	if _, err := ReadZip(pack(t, many)); err == nil {
		t.Error("more than 500 files accepted")
	}
	big := strings.Repeat("a", 26<<20)
	if _, err := ReadZip(pack(t, map[string]string{"plugin.json": meta, "main.js": "", "a.txt": big, "b.txt": big})); err == nil {
		t.Error("more than 50 MB unpacked accepted")
	}
}

func TestInstallRunsNoCodeAndExtractsInsideDataDir(t *testing.T) {
	h := open(t)
	files := map[string]string{"plugin.json": manifest("t.boom", `"provides":["metadata"]`), "main.js": `throw new Error("top level ran")`}
	info, err := h.Install(context.Background(), pack(t, files), false)
	if err != nil || info.Status != StatusDisabled {
		t.Fatalf("install: %v %+v", err, info)
	}
	if _, err = os.Stat(filepath.Join(h.database.DataDir, "plugins", "t.boom", "main.js")); err != nil {
		t.Fatal(err)
	}
	// 同标识再装一次要先确认。
	var exists *ExistsError
	if _, err = h.Install(context.Background(), pack(t, files), false); !errors.As(err, &exists) || exists.Current != "1.0.0" {
		t.Fatalf("want ExistsError, got %v", err)
	}
	info, _ = h.SetEnabled(context.Background(), "t.boom", true)
	if info.Status != StatusError || info.Detail == nil || info.Detail.Code != "load_failed" || !strings.Contains(info.Detail.Message, "top level ran") {
		t.Fatalf("enable should fail with the plugin's own message: %+v %+v", info, info.Detail)
	}
	// 声明了却没有实现。
	info = h.add(t, map[string]string{"plugin.json": manifest("t.empty", `"provides":["metadata"]`), "main.js": `module.exports = {}`})
	if info.Status != StatusError || info.Detail.Code != "export_missing" {
		t.Fatalf("missing export not detected: %+v", info)
	}
	// 接口版本不受支持。
	info, err = h.Install(context.Background(), pack(t, map[string]string{"plugin.json": strings.Replace(manifest("t.future", `"provides":["metadata"]`), `"apiVersion":1`, `"apiVersion":9`, 1), "main.js": ""}), false)
	if err != nil || info.Status != StatusIncompatible {
		t.Fatalf("incompatible: %v %+v", err, info)
	}
	if info, _ = h.SetEnabled(context.Background(), "t.future", true); info.Status != StatusIncompatible {
		t.Fatalf("incompatible plugin must not run: %+v", info)
	}
}

const sandboxPlugin = `
module.exports = {
  analyzer: { identify(req) {
    if (req.fileName === 'loop') { while (true) {} }
    if (req.fileName === 'sleep') { cs.util.sleep(60000) }
    if (req.fileName === 'catch') { try { while (true) {} } catch (e) { return { title: 'caught' } } }
    if (req.fileName === 'deep') { const f = () => f() + 1; return { title: String(f()) } }
    if (req.fileName === 'throw') { throw new Error('boom from plugin') }
    if (req.fileName === 'huge') { return { title: 'x'.repeat(5 * 1024 * 1024) } }
    if (req.fileName === 'async') { return (async () => ({ title: await Promise.resolve('from async') }))() }
    if (req.fileName === 'null') { return null }
    return { title: 'T:' + req.guess.title, year: 1999 }
  } },
  rpc: {
    globals() { return [typeof require, typeof process, typeof fetch, typeof setTimeout, typeof Buffer, typeof XMLHttpRequest, typeof globalThis.os] },
    fetch(p) { try { const r = cs.http.fetch(p.url, p.options); return { status: r.status, body: r.body, url: r.url } } catch (e) { return { code: e.code, message: e.message } } },
    many(p) { try { for (let i = 0; i < 40; i++) cs.http.fetch(p.url); return 'ok' } catch (e) { return e.code } },
    library() { try { return cs.library.listItems({}) } catch (e) { return e.code } },
    util() { return [cs.util.hash('sha1', 'abc'), cs.util.hmac('sha256', 'k', 'd', 'base64'), cs.util.base64Decode(cs.util.base64Encode('影帆')), cs.util.randomHex(4).length, cs.util.uuid().length, cs.util.parseXml('<a x="1"><b>t</b></a>').children[0].text, cs.i18n.t('hello', { name: 'A' }), cs.i18n.t('missing'), cs.plugin.id, cs.apiVersion, cs.host.has('nope'), cs.config.get('server')] },
    who(params, caller) { return caller }
  }
}`

func sandbox(t testing.TB, h *host, network string) {
	t.Helper()
	h.add(t, map[string]string{
		"plugin.json":     manifest("t.sandbox", `"provides":["analyzer"],"permissions":{"network":`+network+`},"config":[{"key":"server","type":"text","label":"S"}]`),
		"main.js":         sandboxPlugin,
		"locales/en.json": `{"hello":"Hello {name}"}`,
	})
}

func TestSandboxLimits(t *testing.T) {
	h := open(t)
	sandbox(t, h, `[]`)
	out, err := h.rpc(t, "t.sandbox", "globals", nil)
	if err != nil || out != `["undefined","undefined","undefined","undefined","undefined","undefined","undefined"]` {
		t.Fatalf("sandbox exposes host globals: %s %v", out, err)
	}
	out, err = h.rpc(t, "t.sandbox", "util", nil)
	want := `["a9993e364706816aba3e25717850c26c9cd0d89d","` + "rBKrBqOqSTXTV0UdBRSAxE0tDTZvk3NKPaPHUoEsX1Q=" + `","影帆",8,36,"t","Hello A","missing","t.sandbox",1,false,null]`
	if err != nil || !strings.HasPrefix(out, `["a9993e364706816aba3e25717850c26c9cd0d89d","`) || !strings.HasSuffix(out, `"影帆",8,36,"t","Hello A","missing","t.sandbox",1,false,null]`) {
		t.Fatalf("util: %s %v (want like %s)", out, err, want)
	}
	if out, _ = h.rpc(t, "t.sandbox", "library", nil); out != `"E_PERMISSION"` {
		t.Fatalf("library without permission: %s", out)
	}
	if out, _ = h.rpc(t, "t.sandbox", "who", nil); out != `{"userId":null,"role":"guest"}` {
		t.Fatalf("caller: %s", out)
	}
	if _, err = h.rpc(t, "t.sandbox", "nope", nil); !errors.Is(err, ErrNoMethod) {
		t.Fatalf("unknown rpc method: %v", err)
	}

	ask := func(name string) *Guess {
		return h.Analyze(context.Background(), AnalyzeRequest{LibraryKind: "movie", FileName: name, Guess: Guess{Title: "G"}})
	}
	if g := ask("ok"); g == nil || g.Title != "T:G" || g.Year != 1999 {
		t.Fatalf("analyze: %+v", g)
	}
	if g := ask("async"); g == nil || g.Title != "from async" {
		t.Fatalf("async extension function: %+v", g)
	}
	// 死循环、睡过头、连 try…catch 都拦不住的中断：到时限即结束，主流程拿到"没有结果"。
	for _, name := range []string{"loop", "sleep", "catch"} {
		started := time.Now()
		if g := ask(name); g != nil {
			t.Fatalf("%s: runaway call returned %+v", name, g)
		}
		if took := time.Since(started); took < 1500*time.Millisecond || took > 6*time.Second {
			t.Fatalf("%s: interrupted after %v, want about 2s", name, took)
		}
	}
	for _, name := range []string{"deep", "throw", "huge", "null"} {
		if g := ask(name); g != nil {
			t.Fatalf("%s: got %+v", name, g)
		}
	}
	// 出过这些错之后，插件照常工作。
	if g := ask("ok"); g == nil || g.Title != "T:G" {
		t.Fatalf("plugin unusable after failures: %+v", g)
	}
	if info := h.List()[0]; info.Status != StatusRunning || info.LastError == "" {
		t.Fatalf("last error should be shown on a running plugin: %+v", info)
	}
}

func TestNetworkGuard(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hop":
			// 重定向到另一个主机名（localhost 与 127.0.0.1 是两个不同的主机）。
			http.Redirect(w, r, "http://localhost:"+r.URL.Query().Get("port")+"/ok", http.StatusFound)
		case "/same":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/big":
			w.Write(bytes.Repeat([]byte("a"), maxResponseBytes+10))
		case "/echo":
			fmt.Fprintf(w, "%s %s ua=%s q=%s", r.Method, r.Header.Get("X-Test"), r.Header.Get("User-Agent"), r.URL.RawQuery)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer upstream.Close()
	port := upstream.URL[strings.LastIndex(upstream.URL, ":")+1:]

	h := open(t)
	// 声明了主机名，但没有走 config：内网与本机地址一律拒绝，包括"域名解析到本机"的 localhost。
	sandbox(t, h, `["127.0.0.1","localhost","config:server"]`)
	fetch := func(url string, options any) map[string]any {
		t.Helper()
		out, err := h.rpc(t, "t.sandbox", "fetch", map[string]any{"url": url, "options": options})
		if err != nil {
			t.Fatal(err)
		}
		result := map[string]any{}
		_ = json.Unmarshal([]byte(out), &result)
		return result
	}
	for _, target := range []string{upstream.URL + "/ok", "http://localhost:" + port + "/ok", "http://[::1]:" + port + "/ok", "http://10.0.0.1/", "http://169.254.169.254/latest/meta-data", "http://192.168.1.1/"} {
		if got := fetch(target, nil); got["code"] != "E_PERMISSION" {
			t.Errorf("%s: private address reachable: %v", target, got)
		}
	}
	for _, target := range []string{"https://example.com/", "ftp://127.0.0.1/x", "file:///etc/passwd", "http://user:pw@127.0.0.1/"} {
		if got := fetch(target, nil); got["code"] != "E_PERMISSION" {
			t.Errorf("%s: undeclared target reachable: %v", target, got)
		}
	}

	// 管理员在配置里填了地址：这个主机可以是内网地址。
	if result, err := h.SaveConfig(context.Background(), "t.sandbox", map[string]any{"server": upstream.URL}); err != nil || !result.OK {
		t.Fatalf("save config: %v %+v", err, result)
	}
	if got := fetch(upstream.URL+"/ok", map[string]any{"responseType": "json"}); got["status"] != float64(200) || got["body"].(map[string]any)["ok"] != true {
		t.Fatalf("configured host not reachable: %v", got)
	}
	if got := fetch(upstream.URL+"/same", nil); got["status"] != float64(200) || !strings.HasSuffix(got["url"].(string), "/ok") {
		t.Fatalf("same-host redirect: %v", got)
	}
	if got := fetch(upstream.URL+"/same", map[string]any{"redirect": "manual"}); got["status"] != float64(302) {
		t.Fatalf("manual redirect: %v", got)
	}
	// 重定向之后的目标同样受检：localhost 声明过但没有走 config，仍是内网地址。
	if got := fetch(upstream.URL+"/hop?port="+port, nil); got["code"] != "E_PERMISSION" {
		t.Fatalf("redirect to a private host followed: %v", got)
	}
	if got := fetch(upstream.URL+"/big", nil); got["code"] != "E_TOO_LARGE" {
		t.Fatalf("oversized response: %v", got)
	}
	if got := fetch(upstream.URL+"/ok", map[string]any{"responseType": "json", "query": map[string]any{"a": 1}}); got["status"] != float64(200) {
		t.Fatalf("query: %v", got)
	}
	if got := fetch(upstream.URL+"/big", map[string]any{"responseType": "json"}); got["code"] != "E_TOO_LARGE" {
		t.Fatalf("oversized json: %v", got)
	}
	if got := fetch(upstream.URL+"/echo", map[string]any{"method": "POST", "headers": map[string]string{"X-Test": "v"}, "query": map[string]any{"k": "a b"}, "body": map[string]any{"x": 1}}); got["body"] != "POST v ua=CineSail/0.1.0 (t.sandbox) q=k=a+b" {
		t.Fatalf("request shape: %v", got)
	}
	if got := fetch(upstream.URL+"/echo", map[string]any{"responseType": "json"}); got["code"] != "E_PARSE" {
		t.Fatalf("bad json: %v", got)
	}
	if out, _ := h.rpc(t, "t.sandbox", "many", map[string]any{"url": upstream.URL + "/ok"}); out != `"E_QUOTA"` {
		t.Fatalf("request cap: %s", out)
	}
	// 宿主代为下载（图片、字幕）同样受联网许可约束。
	if _, err := h.Download(context.Background(), "t.sandbox", "https://example.com/a.jpg", 1<<20); err == nil {
		t.Fatal("host download ignored permissions")
	}
	if body, err := h.Download(context.Background(), "t.sandbox", upstream.URL+"/ok", 1<<20); err != nil || string(body) != `{"ok":true}` {
		t.Fatalf("host download: %s %v", body, err)
	}
}

func TestPublicAddress(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.0.1", "169.254.1.1", "100.64.0.1", "0.0.0.0", "::1", "fe80::1", "fc00::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "224.0.0.1", "64:ff9b::a00:1"} {
		if publicAddress(mustAddr(ip)) {
			t.Errorf("%s treated as public", ip)
		}
	}
	for _, ip := range []string{"1.1.1.1", "93.184.216.34", "2606:4700:4700::1111"} {
		if !publicAddress(mustAddr(ip)) {
			t.Errorf("%s treated as private", ip)
		}
	}
}

const storePlugin = `
module.exports = {
  metadata: { lookup(req) { if (req.title === 'fail') throw new Error('nope'); return req.title === 'none' ? null : { overview: 'O', rating: 99, extra: 1, people: [{ name: 'A', kind: 'actor' }, { name: '', kind: 'actor' }, { name: 'B', kind: 'singer' }] } } },
  rpc: {
    set(p) { try { cs.storage.set(p.key, p.value); return 'ok' } catch (e) { return e.code } },
    get(p) { return cs.storage.get(p.key) === undefined ? 'undefined' : cs.storage.get(p.key) },
    del(p) { cs.storage.delete(p.key); return cs.storage.keys() },
    keys(p) { return cs.storage.keys(p.prefix) },
    cset(p) { try { cs.cache.set(p.key, p.value, p.ttl); return 'ok' } catch (e) { return e.code } },
    cget(p) { const v = cs.cache.get(p.key); return v === undefined ? 'undefined' : v },
    fill() { try { for (let i = 0; i < 60; i++) cs.storage.set('k' + i, 'x'.repeat(200000)); return 'no limit' } catch (e) { return e.code } },
    cfill() { for (let i = 0; i < 60; i++) cs.cache.set('k' + i, 'x'.repeat(200000), 1000 + i); return [cs.cache.get('k0') === undefined, cs.cache.get('k59') !== undefined] },
    secret() { return cs.config.all() }
  },
  validateConfig(config) { return config.name === 'bad' ? { ok: false, message: 'M', fields: { name: 'F', ghost: 'G' } } : { ok: true } }
}`

func store(id string) map[string]string {
	return map[string]string{
		"plugin.json": manifest(id, `"provides":["metadata"],"config":[{"key":"name","type":"text","label":"N","required":true,"public":true},{"key":"key","type":"password","label":"K"},{"key":"n","type":"number","label":"N","default":5,"min":1,"max":9}]`),
		"main.js":     storePlugin,
	}
}

func TestStorageIsolationAndQuota(t *testing.T) {
	h := open(t)
	for _, id := range []string{"t.one", "t.two"} {
		if info := h.add(t, store(id)); info.Status != StatusNeedsSetup {
			t.Fatalf("required field empty should mean needs_setup: %+v", info)
		}
		if _, err := h.SaveConfig(context.Background(), id, map[string]any{"name": id}); err != nil {
			t.Fatal(err)
		}
	}
	call := func(id, method string, params any) string {
		t.Helper()
		out, err := h.rpc(t, id, method, params)
		if err != nil {
			t.Fatalf("%s.%s: %v", id, method, err)
		}
		return out
	}
	if out := call("t.one", "set", map[string]any{"key": "a", "value": map[string]any{"n": 1}}); out != `"ok"` {
		t.Fatal(out)
	}
	if out := call("t.one", "get", map[string]any{"key": "a"}); out != `{"n":1}` {
		t.Fatal(out)
	}
	// 另一个插件看不到，也覆盖不了。
	if out := call("t.two", "get", map[string]any{"key": "a"}); out != `"undefined"` {
		t.Fatalf("storage leaked across plugins: %s", out)
	}
	call("t.two", "set", map[string]any{"key": "a", "value": "other"})
	if out := call("t.one", "get", map[string]any{"key": "a"}); out != `{"n":1}` {
		t.Fatal(out)
	}
	// 永久存储与缓存互不相干。
	call("t.one", "cset", map[string]any{"key": "a", "value": "cached", "ttl": 100})
	if out := call("t.one", "keys", map[string]any{"prefix": ""}); out != `["a"]` {
		t.Fatalf("keys: %s", out)
	}
	if out := call("t.one", "cget", map[string]any{"key": "a"}); out != `"cached"` {
		t.Fatal(out)
	}
	if _, err := h.database.Write.Exec("UPDATE plugin_storage SET expires_at=1 WHERE expires_at IS NOT NULL"); err != nil {
		t.Fatal(err)
	}
	if out := call("t.one", "cget", map[string]any{"key": "a"}); out != `"undefined"` {
		t.Fatalf("expired cache entry still visible: %s", out)
	}
	if out := call("t.one", "set", map[string]any{"key": strings.Repeat("k", 129), "value": 1}); out != `"E_INVALID"` {
		t.Fatalf("long key: %s", out)
	}
	if out := call("t.one", "set", map[string]any{"key": "big", "value": strings.Repeat("x", 300<<10)}); out != `"E_TOO_LARGE"` {
		t.Fatalf("large value: %s", out)
	}
	if out := call("t.one", "fill", nil); out != `"E_QUOTA"` {
		t.Fatalf("quota: %s", out)
	}
	// 缓存写满时先清掉最早过期的。
	if out := call("t.two", "cfill", nil); out != `[true,true]` {
		t.Fatalf("cache eviction: %s", out)
	}
	// 卸载：文件、配置、存储都删除。
	if err := h.Uninstall(context.Background(), "t.one"); err != nil {
		t.Fatal(err)
	}
	var left int
	_ = h.database.Read.QueryRow("SELECT count(*) FROM plugin_storage WHERE plugin_id='t.one'").Scan(&left)
	if _, err := os.Stat(filepath.Join(h.database.DataDir, "plugins", "t.one")); left != 0 || !os.IsNotExist(err) {
		t.Fatalf("uninstall left data behind: rows=%d err=%v", left, err)
	}
}

func TestConfigSecretsAndValidation(t *testing.T) {
	h := open(t)
	h.add(t, store("t.cfg"))
	ctx := context.Background()
	result, _ := h.SaveConfig(ctx, "t.cfg", map[string]any{"name": "bad", "key": "s3cret"})
	if result.OK || result.Message != "M" || result.Fields["name"] != "F" || len(result.Fields) != 1 {
		t.Fatalf("validateConfig result: %+v", result)
	}
	if full, _ := h.Get("t.cfg"); full.Status != StatusNeedsSetup || len(full.Values) != 0 || !full.CanTest {
		t.Fatalf("rejected config was saved: %+v", full)
	}
	if result, _ = h.SaveConfig(ctx, "t.cfg", map[string]any{"name": "ok", "n": 99.0}); result.OK || result.Codes["n"] != "range" {
		t.Fatalf("range: %+v", result)
	}
	if result, _ = h.SaveConfig(ctx, "t.cfg", map[string]any{"name": "ok", "key": "s3cret", "ghost": 1}); !result.OK {
		t.Fatalf("save: %+v", result)
	}
	full, _ := h.Get("t.cfg")
	raw, _ := json.Marshal(full)
	if full.Status != StatusRunning || strings.Contains(string(raw), "s3cret") || !full.Secrets["key"] || full.Values["name"] != "ok" {
		t.Fatalf("detail leaks or loses config: %s", raw)
	}
	// 机密项传 null 表示不修改。
	if result, _ = h.SaveConfig(ctx, "t.cfg", map[string]any{"name": "ok2", "key": nil}); !result.OK {
		t.Fatal(result)
	}
	if out, _ := h.rpc(t, "t.cfg", "secret", nil); out != `{"key":"s3cret","n":5,"name":"ok2"}` {
		t.Fatalf("effective config: %s", out)
	}
	// 给浏览器的只有标记为 public 的项。
	browser, err := h.Context("t.cfg")
	if raw, _ = json.Marshal(browser.Config); err == nil || string(raw) != `{}` {
		// 这个插件没有浏览器端入口，不提供浏览器内容。
		if err == nil {
			t.Fatalf("context for a plugin without web entry: %s", raw)
		}
	}
	if test, _ := h.TestConfig(ctx, "t.cfg", map[string]any{"name": "bad"}); test.OK || test.Message != "M" {
		t.Fatalf("test config: %+v", test)
	}
	// 重启后配置与状态都在。
	reopened, err := Open(ctx, Options{Database: h.database, Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if list := reopened.List(); len(list) != 1 || list[0].Status != StatusRunning {
		t.Fatalf("after restart: %+v", list)
	}
}

func TestPluginDiagnosticsProtectConfiguration(t *testing.T) {
	h := open(t)
	files := store("t.diagnostics")
	files["main.js"] = `module.exports = {
		metadata: { lookup() { return null } },
		rpc: { report() { throw new Error(cs.config.get("key")) }, later() { return Promise.reject(cs.config.get("key")) } },
		validateConfig(config) {
			console.warn(config);
			return {ok: config.name === "ok", message: config.key, fields: {name: "see https://service.invalid/check?detail=private-query or demo://film?detail=private-query"}};
		}
	}`
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	h.add(t, files)
	ctx := context.Background()
	values := map[string]any{"name": "check", "key": `secret"&suffix`}
	result, err := h.TestConfig(ctx, "t.diagnostics", values)
	if err != nil || result.OK || result.Message != "[redacted]" || result.Fields["name"] != "see [URL] or [URL]" {
		t.Fatalf("validation did not filter diagnostics: %+v %v", result, err)
	}
	values["name"] = "ok"
	if result, err := h.SaveConfig(ctx, "t.diagnostics", values); err != nil || !result.OK {
		t.Fatal("save:", result, err)
	}
	for _, method := range []string{"report", "later"} {
		if _, err := h.rpc(t, "t.diagnostics", method, nil); err == nil || err.Error() != "[redacted]" {
			t.Fatalf("%s: expected a filtered error, got %v", method, err)
		}
	}
	if !strings.Contains(logs.String(), "[redacted]") || strings.Contains(logs.String(), "suffix") || strings.Contains(logs.String(), "private-query") {
		t.Fatal("unexpected diagnostic log output")
	}
}

func TestAutoDisableAfterRepeatedFailures(t *testing.T) {
	h := open(t)
	h.add(t, store("t.flaky"))
	ctx := context.Background()
	_, _ = h.SaveConfig(ctx, "t.flaky", map[string]any{"name": "x"})
	changed := make(chan []string, 8)
	h.Changed = func(points []string) { changed <- points }
	ask := func(title string) (*Metadata, error) {
		return h.Lookup(ctx, "t.flaky", MetadataRequest{Type: "movie", Title: title})
	}
	meta, err := ask("ok")
	if err != nil || meta.Overview != "O" || meta.Rating != 0 || len(meta.People) != 1 {
		t.Fatalf("metadata is not sanitized: %+v %v", meta, err)
	}
	if meta, err = ask("none"); meta != nil || err != nil {
		t.Fatalf("null result: %+v %v", meta, err)
	}
	// 19 次失败后成功一次：计数清零。
	h.mu.Lock()
	h.plugins["t.flaky"].unit.lastAsk = time.Time{}
	h.mu.Unlock()
	fail := func(n int) {
		for i := 0; i < n; i++ {
			u := h.running("t.flaky")
			if u == nil {
				return
			}
			_, _ = h.call(ctx, u, MetadataX, []string{"metadata", "lookup"}, MetadataRequest{Title: "fail"})
		}
	}
	fail(19)
	if _, err = ask("ok"); err != nil {
		t.Fatal(err)
	}
	fail(19)
	if info := h.List()[0]; info.Status != StatusRunning {
		t.Fatalf("disabled too early: %+v", info)
	}
	fail(1)
	deadline := time.Now().Add(5 * time.Second)
	for h.List()[0].Status == StatusRunning && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	info := h.List()[0]
	if info.Status != StatusError || info.Enabled || info.Detail == nil || info.Detail.Code != "auto_disabled" || info.Detail.Message != "nope" {
		t.Fatalf("not auto-disabled: %+v %+v", info, info.Detail)
	}
	if _, err = ask("ok"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("auto-disabled plugin still called: %v", err)
	}
	entries, _, _ := activity.New(h.database).List(ctx, 0, 20)
	seen := false
	for _, e := range entries {
		seen = seen || e.Type == "plugin.error"
	}
	if !seen {
		t.Fatal("no error activity recorded")
	}
	// 重启后仍然是"运行异常"，管理员手动启用后恢复。
	reopened, err := Open(ctx, Options{Database: h.database, Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	if again := reopened.List()[0]; again.Status != StatusError {
		t.Fatalf("auto-disabled state lost on restart: %+v", again)
	}
	reopened.Close()
	if info, _ = h.SetEnabled(ctx, "t.flaky", true); info.Status != StatusRunning {
		t.Fatalf("manual re-enable: %+v", info)
	}
}

func TestEventsTasksResolverAndSubtitles(t *testing.T) {
	h := open(t)
	main := `
module.exports = {
  resolver: { resolve(req) {
    if (req.url.indexOf('fail') >= 0) throw new Error('x')
    if (req.url.indexOf('bad') >= 0) return { url: 'file:///etc/passwd' }
    return { url: 'http://media.example/' + req.url.slice(7), headers: { 'X-Token': 't', 'Host': 'evil', 'Bad\nName': 'x' }, expiresInSec: 999999, type: 'weird' }
  } },
  subtitles: {
    search(req) { return [{ id: '1', language: 'en', title: 'English', format: 'srt', score: 50 }, { id: '2', language: 'zh-Hans', title: '中文', format: 'srt', score: 10, data: { n: 2 } }, { id: '3', language: 'en', title: 'zip', format: 'zip' }] },
    download(c) { return c.id === '2' ? { content: '1\n00:00:01,000 --> 00:00:02,000\n' + c.data.n } : { content: 'PK\u0003\u0004zip' } }
  },
  tasks: { refresh(ctx) { cs.storage.set('ran', ctx.trigger + ':' + ctx.shouldStop()); return { message: 'done 3' } } },
  events: { 'item.added'(e) { cs.storage.set('event', e.title) } },
  rpc: { read(p) { return cs.storage.get(p) || null } }
}`
	h.add(t, map[string]string{"plugin.json": manifest("t.multi", `"provides":["resolver","subtitles","task"],"resolver":{"schemes":["demo"],"hosts":["pan.example.com"]},"tasks":[{"id":"refresh","name":"R","schedule":{"every":"1h"}}],"events":["item.added"]`), "main.js": main})
	ctx := context.Background()
	wait := func(key, want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			out, _ := h.rpc(t, "t.multi", "read", key)
			if out == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s = %s, want %s", key, out, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	h.Emit("scan.completed", map[string]any{"title": "ignored"})
	h.Emit("item.added", map[string]any{"title": "新片"})
	wait("event", `"新片"`)

	if err := h.RunTask("t.multi", "refresh"); err != nil {
		t.Fatal(err)
	}
	wait("ran", `"manual:false"`)
	deadline := time.Now().Add(5 * time.Second)
	for {
		full, _ := h.Get("t.multi")
		if full.Tasks[0].LastStatus == "ok" && full.Tasks[0].Message == "done 3" && full.Tasks[0].NextRunAt > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("task state: %+v", full.Tasks)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if !h.Claimed("demo://a/b.mp4") || !h.Claimed("https://pan.example.com/s/1") || h.Claimed("https://other.example.com/") {
		t.Fatal("claims")
	}
	if _, err := h.Resolve(ctx, "other://x", "UA", true); !errors.Is(err, ErrUnclaimed) {
		t.Fatalf("unclaimed: %v", err)
	}
	for _, target := range []string{"demo://fail", "demo://bad"} {
		if _, err := h.Resolve(ctx, target, "UA", true); !errors.Is(err, ErrResolveFailed) {
			t.Fatalf("%s: %v", target, err)
		}
	}
	resolved, err := h.Resolve(ctx, "demo://a/b.mp4", "UA", true)
	if err != nil || resolved.URL != "http://media.example/a/b.mp4" || len(resolved.Headers) != 1 || resolved.Headers["X-Token"] != "t" || resolved.ExpiresInSec != 86400 || resolved.Type != "" {
		t.Fatalf("resolve: %+v %v", resolved, err)
	}

	hits := h.SearchSubtitles(ctx, "session-1", SubtitleQuery{Languages: []string{"zh-Hans", "en"}})
	if len(hits) != 2 || hits[0].Title != "中文" || hits[1].Title != "English" || len(hits[0].Key) != 32 {
		t.Fatalf("search: %+v", hits)
	}
	if _, err = h.DownloadSubtitle(ctx, "session-2", hits[0].Key); !errors.Is(err, ErrCandidateGone) {
		t.Fatalf("candidate usable from another session: %v", err)
	}
	if _, err = h.DownloadSubtitle(ctx, "session-1", hits[1].Key); err == nil {
		t.Fatal("archive accepted as subtitle")
	}
	sub, err := h.DownloadSubtitle(ctx, "session-1", hits[0].Key)
	if err != nil || sub.Language != "zh-Hans" || !strings.HasSuffix(string(sub.Content), "\n2") {
		t.Fatalf("download: %+v %v", sub, err)
	}

	// 停用立即生效：不再被调用，定时任务取消。
	if _, err = h.SetEnabled(ctx, "t.multi", false); err != nil {
		t.Fatal(err)
	}
	if h.Claimed("demo://a") || h.Has(Subtitles) {
		t.Fatal("disabled plugin still provides extension points")
	}
	if err = h.RunTask("t.multi", "refresh"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("task of a disabled plugin: %v", err)
	}
	if _, ok := h.scheduler.State(taskName("t.multi", "refresh")); ok {
		t.Fatal("task still scheduled after disabling")
	}
}

func TestUpgradeKeepsConfigAndStorage(t *testing.T) {
	h := open(t)
	h.add(t, store("t.up"))
	ctx := context.Background()
	_, _ = h.SaveConfig(ctx, "t.up", map[string]any{"name": "keep", "key": "k"})
	_, _ = h.rpc(t, "t.up", "set", map[string]any{"key": "a", "value": 7})
	next := store("t.up")
	next["plugin.json"] = strings.Replace(strings.Replace(next["plugin.json"], `"version":"1.0.0"`, `"version":"1.1.0"`, 1), `{"key":"n","type":"number","label":"N","default":5,"min":1,"max":9}`, `{"key":"extra","type":"text","label":"E","required":true}`, 1)
	info, err := h.Install(ctx, pack(t, next), true)
	if err != nil || info.Version != "1.1.0" || info.Status != StatusNeedsSetup || !info.Enabled {
		t.Fatalf("upgrade with a new required field: %+v %v", info, err)
	}
	if result, _ := h.SaveConfig(ctx, "t.up", map[string]any{"extra": "e"}); !result.OK {
		t.Fatal(result)
	}
	if out, _ := h.rpc(t, "t.up", "secret", nil); out != `{"extra":"e","key":"k","name":"keep"}` {
		t.Fatalf("config after upgrade: %s", out)
	}
	if out, _ := h.rpc(t, "t.up", "get", map[string]any{"key": "a"}); out != `7` {
		t.Fatalf("storage after upgrade: %s", out)
	}
}

func TestDevDirectoryReload(t *testing.T) {
	dev := t.TempDir()
	dir := filepath.Join(dev, "mine")
	_ = os.MkdirAll(filepath.Join(dir, "web"), 0o700)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugin.json", manifest("t.dev", `"provides":["player"],"web":{"entry":"web/index.js"},"main":"main.js"`))
	write("main.js", `module.exports = { rpc: { v() { return 1 } } }`)
	write("web/index.js", `export function activate() {}`)
	database, err := db.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	m, err := Open(context.Background(), Options{Database: database, Version: "0.1.0", DevDir: dev})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	list := m.List()
	if len(list) != 1 || !list[0].Dev || list[0].Status != StatusDisabled {
		t.Fatalf("dev plugin: %+v", list)
	}
	if err = m.Uninstall(context.Background(), "t.dev"); !errors.Is(err, ErrDevPlugin) {
		t.Fatalf("dev plugin uninstalled from the UI: %v", err)
	}
	_, _ = m.SetEnabled(context.Background(), "t.dev", true)
	if out, _ := m.RPC(context.Background(), "t.dev", "v", nil, Caller{}); string(out) != "1" {
		t.Fatalf("rpc: %s", out)
	}
	first := m.Browser()
	write("main.js", `module.exports = { rpc: { v() { return 2 } } } // changed`)
	m.change.Lock()
	m.syncDev(context.Background())
	m.change.Unlock()
	if out, _ := m.RPC(context.Background(), "t.dev", "v", nil, Caller{}); string(out) != "2" {
		t.Fatalf("file change not picked up: %s", out)
	}
	if second := m.Browser(); len(first) != 1 || len(second) != 1 || first[0].Entry == second[0].Entry {
		t.Fatalf("browser entry must change with the files: %+v %+v", first, second)
	}

	// 浏览器端文件只从插件目录里取。
	for path, want := range map[string]int{"/plugins/t.dev/web/index.js": 200, "/plugins/t.dev/web/../main.js": 404, "/plugins/t.dev/main.js": 404, "/plugins/t.dev/web/%2e%2e/plugin.json": 404, "/plugins/nope/web/index.js": 404, "/plugins/t.dev/icon": 404} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "http://x"+path, nil)
		m.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", path, rec.Code, want)
		}
	}
}

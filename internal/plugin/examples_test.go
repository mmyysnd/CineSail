package plugin

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// 仓库里的三个示例插件同时是插件宿主的测试素材（docs/plugin-spec.md 15.3）：
// 它们必须始终能通过校验、能安装，并且真的跑得通各自的扩展点。

const examplesDir = "../../plugins/examples"

// example 读出一个示例插件的全部文件。
func example(t testing.TB, name string) map[string]string {
	t.Helper()
	root := filepath.Join(examplesDir, name)
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		files[filepath.ToSlash(rel)] = string(body)
		return nil
	})
	if err != nil || len(files) == 0 {
		t.Fatalf("read example %s: %v", name, err)
	}
	return files
}

func TestExamplesValidate(t *testing.T) {
	params := regexp.MustCompile(`\{\w+\}`)
	for _, name := range []string{"metadata-sidecar", "resolver-demo", "player-skip"} {
		report, err := Validate(filepath.Join(examplesDir, name), "0.1.0")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		m := report.Manifest
		if !strings.HasPrefix(m.ID, "example.") {
			t.Errorf("%s: unexpected id %q", name, m.ID)
		}
		// 示例需要直接提供三种语言，不能让主语言或英文回退掩盖缺失。
		files := example(t, name)
		base, err := parseLocale([]byte(files["locales/en.json"]))
		if err != nil || len(base) == 0 {
			t.Fatalf("%s: missing English messages: %v", name, err)
		}
		for _, lang := range []string{"zh-CN", "zh-TW", "en"} {
			if m.Name[lang] == "" || m.Description[lang] == "" {
				t.Errorf("%s: missing name or description in %s", name, lang)
			}
			for _, field := range m.Config {
				if field.Label[lang] == "" || len(field.Hint) > 0 && field.Hint[lang] == "" {
					t.Errorf("%s: missing %s text for %s", name, lang, field.Key)
				}
			}
			dict, err := parseLocale([]byte(files["locales/"+lang+".json"]))
			if err != nil || len(dict) != len(base) {
				t.Errorf("%s: invalid %s messages: %v", name, lang, err)
				continue
			}
			for key, value := range base {
				got := strings.TrimSpace(dict[key])
				if got == "" || !slices.Equal(params.FindAllString(got, -1), params.FindAllString(value, -1)) {
					t.Errorf("%s: missing text or wrong parameters for %s/%s", name, lang, key)
				}
			}
		}
	}
}

func TestExampleMetadataSidecar(t *testing.T) {
	h := open(t)
	ctx := context.Background()
	images := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/posters/") && strings.HasSuffix(r.URL.Path, ".jpg") {
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("jpeg"))
			return
		}
		http.NotFound(w, r)
	}))
	defer images.Close()
	const id = "example.metadata-sidecar"
	if info := h.add(t, example(t, "metadata-sidecar")); info.Status != StatusRunning {
		t.Fatalf("status = %+v", info)
	}

	// 没填图片服务器：只补文字资料，不给图片。
	meta, err := h.Lookup(ctx, id, MetadataRequest{Type: "movie", Title: "北纬的回声", Year: 2023, Language: "zh-CN"})
	if err != nil || meta == nil || !strings.Contains(meta.Overview, "录音师") || len(meta.Genres) == 0 || len(meta.People) != 3 || meta.ExternalIDs["sidecar"] != "sc-1001" || meta.Images.Poster != "" {
		t.Fatalf("lookup = %+v %v", meta, err)
	}
	if art, err := h.LookupArtwork(ctx, id, MetadataRequest{Type: "movie", Title: "北纬的回声", Year: 2023, Language: "zh-CN", Need: []string{"poster"}}); err != nil || art != nil {
		t.Fatalf("artwork without an image server = %+v %v", art, err)
	}
	// 按期望的语言给资料；按外部编号也能找到。
	meta, err = h.Lookup(ctx, id, MetadataRequest{Type: "movie", Title: "北纬的回声", Year: 2023, Language: "zh-TW"})
	if err != nil || meta == nil || meta.Title != "北緯的回聲" || meta.OriginalTitle != "北纬的回声" || !strings.Contains(meta.Overview, "錄音師") || len(meta.People) != 3 || meta.People[1].Name != "許望舒" {
		t.Fatalf("Traditional Chinese metadata = %+v %v", meta, err)
	}
	meta, err = h.Lookup(ctx, id, MetadataRequest{Type: "movie", Title: "whatever", ExternalIDs: map[string]string{"sidecar": "sc-1003"}, Language: "en"})
	if err != nil || meta == nil || meta.Title != "Night Beacon" || !strings.Contains(meta.Overview, "lighthouse keeper") {
		t.Fatalf("lookup by id = %+v %v", meta, err)
	}
	// 宁缺毋滥：年份对不上、不认识的片名、不是电影，都回答没找到。
	for _, req := range []MetadataRequest{
		{Type: "movie", Title: "北纬的回声", Year: 1999, Language: "zh-CN"},
		{Type: "movie", Title: "没有这部片", Language: "zh-CN"},
		{Type: "series", Title: "北纬的回声", Year: 2023, Language: "zh-CN"},
	} {
		if meta, err = h.Lookup(ctx, id, req); err != nil || meta != nil {
			t.Fatalf("lookup %+v = %+v %v", req, meta, err)
		}
	}

	// 配置校验：格式不对、服务器上没有海报、可用。
	if result, err := h.TestConfig(ctx, id, map[string]any{"imageBase": "not an address"}); err != nil || result.OK || result.Fields["imageBase"] == "" {
		t.Fatalf("bad address = %+v %v", result, err)
	}
	empty := httptest.NewServer(http.NotFoundHandler())
	defer empty.Close()
	if result, err := h.TestConfig(ctx, id, map[string]any{"imageBase": empty.URL}); err != nil || result.OK || !strings.Contains(result.Fields["imageBase"], "404") {
		t.Fatalf("server without posters = %+v %v", result, err)
	}
	if result, err := h.SaveConfig(ctx, id, map[string]any{"imageBase": images.URL + "/", "withPeople": false}); err != nil || !result.OK {
		t.Fatalf("save = %+v %v", result, err)
	}
	// 填了图片服务器：资料里带海报地址，海报扩展点按 need 给图；演职员按设置省略。
	meta, err = h.Lookup(ctx, id, MetadataRequest{Type: "movie", Title: "Paper Boats", Year: 2021, Language: "en"})
	if err != nil || meta == nil || meta.Images.Poster != images.URL+"/posters/paper-boat.jpg" || len(meta.People) != 0 {
		t.Fatalf("lookup with images = %+v %v", meta, err)
	}
	art, err := h.LookupArtwork(ctx, id, MetadataRequest{Type: "movie", Title: "纸船与海", Year: 2021, Language: "zh-CN", Need: []string{"poster", "backdrop"}})
	if err != nil || art == nil || len(art.Poster) != 1 || len(art.Backdrop) != 1 || art.Backdrop[0].URL != images.URL+"/posters/paper-boat-wide.jpg" {
		t.Fatalf("artwork = %+v %v", art, err)
	}
	if art, err = h.LookupArtwork(ctx, id, MetadataRequest{Type: "movie", Title: "纸船与海", Year: 2021, Language: "zh-CN", Need: []string{"thumb"}}); err != nil || art != nil {
		t.Fatalf("artwork for a kind it does not have = %+v %v", art, err)
	}
}

func TestExampleResolverDemo(t *testing.T) {
	h := open(t)
	ctx := context.Background()
	var mu sync.Mutex
	var heads int
	var tokens []string
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		heads++
		tokens = append(tokens, r.Header.Get("X-Demo-Token"))
		mu.Unlock()
		switch r.URL.Path {
		case "/", "/letter.mp4", "/shows/live.m3u8":
			w.Header().Set("Content-Length", "1234")
		case "/broken.mp4":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer files.Close()
	const id = "example.resolver-demo"
	// 必填的服务器地址还没填：需要配置，也不认领任何地址。
	if info := h.add(t, example(t, "resolver-demo")); info.Status != StatusNeedsSetup {
		t.Fatalf("status before setup = %+v", info)
	}
	if h.Claimed("demo://letter.mp4") {
		t.Fatal("a plugin that needs setup must not claim addresses")
	}
	if result, err := h.SaveConfig(ctx, id, map[string]any{"server": "ftp://x"}); err != nil || result.OK || result.Fields["server"] == "" {
		t.Fatalf("bad server = %+v %v", result, err)
	}
	if result, err := h.SaveConfig(ctx, id, map[string]any{"server": files.URL + "/"}); err != nil || !result.OK {
		t.Fatalf("save = %+v %v", result, err)
	}
	if !h.Claimed("demo://letter.mp4") || h.Claimed("https://elsewhere.example/x.mp4") {
		t.Fatal("the example should claim demo:// links only")
	}

	resolved, err := h.Resolve(ctx, "demo://letter.mp4", "Mozilla/5.0", false)
	if err != nil || resolved.URL != files.URL+"/letter.mp4" || resolved.Type != "file" || resolved.Container != "mp4" || resolved.SizeBytes != 1234 || resolved.ExpiresInSec != 300 || len(resolved.Headers) != 0 {
		t.Fatalf("resolve = %+v %v", resolved, err)
	}
	// 记住了结果：再解析同一个文件不再问服务器。
	mu.Lock()
	before := heads
	mu.Unlock()
	if _, err = h.Resolve(ctx, "demo://letter.mp4", "Mozilla/5.0", true); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	after := heads
	mu.Unlock()
	if after != before {
		t.Fatalf("the cached result was not used: %d -> %d requests", before, after)
	}
	if resolved, err = h.Resolve(ctx, "demo://shows/live.m3u8", "", true); err != nil || resolved.Type != "hls" {
		t.Fatalf("hls = %+v %v", resolved, err)
	}
	// 不存在的文件、跳出服务器的路径：不认识。服务器出错：解析失败。
	for _, target := range []string{"demo://missing.mp4", "demo://../secret.mp4", "demo://", "demo://broken.mp4"} {
		if resolved, err = h.Resolve(ctx, target, "", true); err == nil {
			t.Fatalf("resolve %s = %+v", target, resolved)
		}
	}

	// 填了令牌：访问文件时带上它，返回的地址要求附带请求头（只能经由服务器播放）；有效期按设置。
	if result, err := h.SaveConfig(ctx, id, map[string]any{"server": files.URL, "token": "s3cret", "ttl": 90.0}); err != nil || !result.OK {
		t.Fatalf("save token = %+v %v", result, err)
	}
	resolved, err = h.Resolve(ctx, "demo://letter.mp4", "", true)
	if err != nil || resolved.Headers["X-Demo-Token"] != "s3cret" || resolved.ExpiresInSec != 90 {
		t.Fatalf("resolve with token = %+v %v", resolved, err)
	}
	mu.Lock()
	sent := strings.Join(tokens, ",")
	mu.Unlock()
	if !strings.Contains(sent, "s3cret") {
		t.Fatalf("the token was not sent to the server: %q", sent)
	}
}

func TestExamplePlayerSkip(t *testing.T) {
	h := open(t)
	ctx := context.Background()
	const id = "example.player-skip"
	if info := h.add(t, example(t, "player-skip")); info.Status != StatusRunning {
		t.Fatalf("status = %+v", info)
	}
	// 浏览器拿到入口、公开配置（默认值）与文案。
	browser := h.Browser()
	if len(browser) != 1 || browser[0].ID != id || !strings.HasPrefix(browser[0].Entry, "/plugins/"+id+"/web/index.js?v=") {
		t.Fatalf("browser plugins = %+v", browser)
	}
	context, err := h.Context(id)
	if err != nil || context.Config["seconds"] != float64(85) || context.Locales["zh-CN"]["skip"] == "" || context.Locales["zh-TW"]["skip"] != "快轉 {n} 秒" || context.Locales["en"]["skip"] == "" {
		t.Fatalf("context = %+v %v", context, err)
	}
	if result, err := h.SaveConfig(ctx, id, map[string]any{"seconds": 30.0}); err != nil || !result.OK {
		t.Fatalf("save = %+v %v", result, err)
	}
	if context, _ = h.Context(id); context.Config["seconds"] != float64(30) {
		t.Fatalf("public config after saving = %+v", context.Config)
	}
	file := httptest.NewRecorder()
	h.ServeHTTP(file, httptest.NewRequest("GET", "/plugins/"+id+"/web/index.js", nil))
	if file.Code != 200 || !strings.Contains(file.Body.String(), "export function activate") {
		t.Fatalf("web entry = %d", file.Code)
	}
	// 服务端方法：计数；参数不对时抛错。调用者的身份由宿主给出。
	user := int64(7)
	call := func(method, params string, caller Caller) (string, error) {
		out, err := h.RPC(ctx, id, method, json.RawMessage(params), caller)
		return string(out), err
	}
	if out, err := call("skipped", `{"seconds":30}`, Caller{UserID: &user, Role: "user"}); err != nil || out != `{"total":1}` {
		t.Fatalf("skipped = %s %v", out, err)
	}
	if out, err := call("skipped", `{"seconds":30}`, Caller{Role: "guest"}); err != nil || out != `{"total":2}` {
		t.Fatalf("skipped as guest = %s %v", out, err)
	}
	if _, err := call("skipped", `{"seconds":"lots"}`, Caller{Role: "guest"}); err == nil {
		t.Fatal("bad params should be rejected")
	}
	if out, err := call("total", `null`, Caller{Role: "guest"}); err != nil || out != `{"total":2}` {
		t.Fatalf("total = %s %v", out, err)
	}
}

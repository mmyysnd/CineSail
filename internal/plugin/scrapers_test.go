package plugin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// 分类单独选用刮削插件时，媒体识别只问给出的那几个，按给出的先后。
func TestAnalyzeWithAsksOnlyTheGivenPluginsInOrder(t *testing.T) {
	h := open(t)
	ctx := context.Background()
	for _, analyzer := range [][2]string{{"t.first", "First"}, {"t.second", "Second"}} {
		h.add(t, map[string]string{
			"plugin.json": manifest(analyzer[0], `"provides":["analyzer"]`),
			"main.js":     `module.exports = { analyzer: { identify(req) { return { title: '` + analyzer[1] + `' } } } }`,
		})
	}
	h.add(t, map[string]string{
		"plugin.json": manifest("t.meta", `"provides":["metadata"]`),
		"main.js":     `module.exports = { metadata: { lookup(req) { return null } } }`,
	})
	req := AnalyzeRequest{LibraryKind: "movie", FileName: "Odd.Name.mkv", FolderName: "movies"}
	title := func(guess *Guess) string {
		if guess == nil {
			return ""
		}
		return guess.Title
	}
	if got := title(h.Analyze(ctx, req)); got != "First" {
		t.Fatalf("every analyzer in the administrator's order = %q", got)
	}
	if got := title(h.AnalyzeWith(ctx, []string{"t.second", "t.first"}, req)); got != "Second" {
		t.Fatalf("the library's own order = %q", got)
	}
	// 不提供媒体识别的、没安装的标识直接跳过。
	if got := title(h.AnalyzeWith(ctx, []string{"t.meta", "t.absent", "t.first"}, req)); got != "First" {
		t.Fatalf("ids that cannot analyze must be skipped: %q", got)
	}
	if guess := h.AnalyzeWith(ctx, nil, req); guess != nil {
		t.Fatalf("no plugin chosen but something answered: %+v", guess)
	}
	if _, err := h.SetEnabled(ctx, "t.second", false); err != nil {
		t.Fatal(err)
	}
	if guess := h.AnalyzeWith(ctx, []string{"t.second"}, req); guess != nil {
		t.Fatalf("a disabled plugin answered: %+v", guess)
	}
}

// "重新读取全部信息"清掉选用插件缓存着的查询结果：只清 cs.cache，cs.storage 与别的插件不动。
func TestClearCacheLeavesStorageAndOtherPlugins(t *testing.T) {
	h := open(t)
	ctx := context.Background()
	for _, id := range []string{"t.one", "t.two"} {
		h.add(t, store(id))
		if _, err := h.SaveConfig(ctx, id, map[string]any{"name": "x"}); err != nil {
			t.Fatal(err)
		}
		for _, call := range [][2]string{{"set", ""}, {"cset", ""}} {
			if out, err := h.rpc(t, id, call[0], map[string]any{"key": "answer", "value": id, "ttl": 3600}); err != nil || out != `"ok"` {
				t.Fatalf("%s %s: %s %v", id, call[0], out, err)
			}
		}
	}
	read := func(id, method string) string {
		t.Helper()
		out, err := h.rpc(t, id, method, map[string]any{"key": "answer"})
		if err != nil {
			t.Fatal(err)
		}
		return strings.Trim(out, `"`)
	}
	if err := h.ClearCache(ctx, []string{"t.one", "t.absent"}); err != nil {
		t.Fatal(err)
	}
	if got := read("t.one", "cget"); got != "undefined" {
		t.Fatalf("the cache of the chosen plugin survived: %q", got)
	}
	if got := read("t.one", "get"); got != "t.one" {
		t.Fatalf("clearing the cache touched cs.storage: %q", got)
	}
	if got := read("t.two", "cget"); got != "t.two" {
		t.Fatalf("another plugin's cache was cleared: %q", got)
	}
	if err := (*Manager)(nil).ClearCache(ctx, []string{"t.one"}); err != nil {
		t.Fatalf("without a plugin host there is nothing to clear: %v", err)
	}
}

func TestValidID(t *testing.T) {
	for _, id := range []string{"a.b", "yourname.plugin", "a1.b-2.c", "a." + strings.Repeat("b", 62)} {
		if !ValidID(id) {
			t.Errorf("%q rejected", id)
		}
	}
	for _, id := range []string{"", "ab", "nodots", "Upper.case", "has space.x", "../escape", "a/b.c", "a.b\n", "a." + strings.Repeat("b", 63)} {
		if ValidID(id) {
			t.Errorf("%q accepted", id)
		}
	}
}

// 调用方中途取消一次调用（比如分类的刮削被叫停）：插件里随之失败的联网请求不是它的故障，
// 不显示成"最近一次调用失败"，也不计入自动停用。
func TestCancelledCallIsNotCountedAsAPluginFailure(t *testing.T) {
	arrived, release := make(chan struct{}, 4), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer upstream.Close()
	defer unblock()

	h := open(t)
	h.add(t, map[string]string{
		"plugin.json": manifest("t.waits", `"provides":["metadata"],"permissions":{"network":["config:server"]},"config":[{"key":"server","type":"text","label":"S"}]`),
		"main.js": `module.exports = { metadata: { lookup(req) {
			cs.http.fetch(cs.config.get('server') + '/wait', { timeoutMs: 20000 })
			return { overview: 'Late answer' }
		} } }`,
	})
	if result, err := h.SaveConfig(context.Background(), "t.waits", map[string]any{"server": upstream.URL}); err != nil || !result.OK {
		t.Fatalf("save config: %v %+v", err, result)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := h.Lookup(ctx, "t.waits", MetadataRequest{Type: "movie", Title: "Bare Film"})
		finished <- err
	}()
	select {
	case <-arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("the plugin never asked its server")
	}
	cancel()
	select {
	case err := <-finished:
		var failure *CallError
		if !errors.As(err, &failure) || failure.Code != "stopped" {
			t.Fatalf("a cancelled call returned %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the cancelled call did not return")
	}
	h.mu.RLock()
	failures := len(h.plugins["t.waits"].failures)
	h.mu.RUnlock()
	if info := h.List()[0]; failures != 0 || info.LastError != "" || info.Status != StatusRunning {
		t.Fatalf("the cancellation was blamed on the plugin: failures=%d %+v", failures, info)
	}
	// 之后照常可用。
	unblock()
	if meta, err := h.Lookup(context.Background(), "t.waits", MetadataRequest{Type: "movie", Title: "Bare Film"}); err != nil || meta == nil || meta.Overview != "Late answer" {
		t.Fatalf("the plugin after a cancelled call: %+v %v", meta, err)
	}
}

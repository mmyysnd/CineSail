package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/plugin"
)

// scraperWorld 在带插件宿主的测试站点上接好分类管理接口；扫描用替身，只数被触发了几次。
func scraperWorld(t *testing.T) (*playWorld, *plugin.Manager, http.Handler, *libraryScanStub) {
	t.Helper()
	w, m := pluginWorld(t)
	scan := &libraryScanStub{}
	w.s.Libraries = &library.Service{Database: w.s.Database, ProtectedDirs: []string{w.s.Database.DataDir}, Scanner: scan}
	router := httpx.NewRouter(nil)
	w.s.registerLibraries(router)
	return w, m, httpx.Security(w.s.Auth.Middleware(router), nil, nil), scan
}

type offeredScraper struct {
	ID       string      `json:"id"`
	Name     plugin.Text `json:"name"`
	Provides []string    `json:"provides"`
	Status   string      `json:"status"`
}

type scraperListing struct {
	Items []struct {
		ID       int64     `json:"id"`
		Kind     string    `json:"kind"`
		Scrapers *[]string `json:"scrapers"`
	} `json:"items"`
	ScraperPlugins []offeredScraper `json:"scraperPlugins"`
}

func TestLibraryListOffersEnabledScraperPlugins(t *testing.T) {
	w, m, h, _ := scraperWorld(t)
	ctx := context.Background()
	install := func(enable bool, files map[string]string) string {
		t.Helper()
		info, err := m.Install(ctx, pluginPackage(t, files), false)
		if err != nil {
			t.Fatal(err)
		}
		if enable {
			if _, err = m.SetEnabled(ctx, info.ID, true); err != nil {
				t.Fatal(err)
			}
		}
		return info.ID
	}
	// 还没有任何插件：给出空列表而不是 null，界面据此显示"还没有启用刮削插件"。
	if rec := request(h, "GET", "/api/console/libraries", "", w.admin); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"scraperPlugins":[]`) {
		t.Fatalf("without plugins: %d %s", rec.Code, rec.Body.String())
	}
	// 启用了但还缺必填设置的元数据插件：没在运行也照样列出；它另外提供的定时任务、播放器功能与刮削无关。
	install(true, apiPluginFiles("1.0.0"))
	// 文件识别与海报，正在运行。
	install(true, map[string]string{
		"plugin.json": `{"id":"t.scan","name":{"zh-CN":"识别与海报","en":"Recognize"},"version":"1.0.0","apiVersion":1,"provides":["analyzer","artwork"]}`,
		"main.js":     `module.exports = { analyzer: { identify() { return null } }, artwork: { lookup() { return null } } }`,
	})
	// 装了没启用的不能选。
	install(false, map[string]string{
		"plugin.json": `{"id":"t.off","name":"Off","version":"1.0.0","apiVersion":1,"provides":["metadata"]}`,
		"main.js":     `module.exports = { metadata: { lookup() { return null } } }`,
	})
	// 启用着、但不提供文件识别、元数据或海报的也不出现。
	install(true, map[string]string{
		"plugin.json": `{"id":"t.task","name":"Task","version":"1.0.0","apiVersion":1,"provides":["task"],"tasks":[{"id":"refresh","name":"Refresh","schedule":{"every":"1h"}}]}`,
		"main.js":     `module.exports = { tasks: { refresh() { return { message: 'ok' } } } }`,
	})
	offered := func() []offeredScraper {
		t.Helper()
		return fetch[scraperListing](t, h, "/api/console/libraries", w.admin).ScraperPlugins
	}
	list := offered()
	if len(list) != 2 {
		t.Fatalf("offered %+v", list)
	}
	if got := list[0]; got.ID != "t.api" || got.Status != plugin.StatusNeedsSetup || !slices.Equal(got.Provides, []string{"metadata"}) || got.Name.In("zh-CN") != "接口测试" {
		t.Fatalf("plugin waiting for setup: %+v", got)
	}
	if got := list[1]; got.ID != "t.scan" || got.Status != plugin.StatusRunning || !slices.Equal(got.Provides, []string{"analyzer", "artwork"}) || got.Name.In("en") != "Recognize" {
		t.Fatalf("running plugin: %+v", got)
	}
	// 顺序跟着「插件」页的顺序走。
	if err := m.Reorder(ctx, []string{"t.off", "t.scan", "t.task", "t.api"}); err != nil {
		t.Fatal(err)
	}
	if list = offered(); len(list) != 2 || list[0].ID != "t.scan" || list[1].ID != "t.api" {
		t.Fatalf("after reordering: %+v", list)
	}
	// 停用之后不再出现。
	if _, err := m.SetEnabled(ctx, "t.scan", false); err != nil {
		t.Fatal(err)
	}
	if list = offered(); len(list) != 1 || list[0].ID != "t.api" {
		t.Fatalf("after disabling: %+v", list)
	}
	// 这份清单只给管理员。
	if rec := request(h, "GET", "/api/console/libraries", ""); rec.Code != 401 {
		t.Fatalf("anonymous = %d", rec.Code)
	}
	if rec := request(h, "GET", "/api/console/libraries", "", w.reader); rec.Code != 403 || strings.Contains(rec.Body.String(), "t.api") {
		t.Fatalf("ordinary user = %d %s", rec.Code, rec.Body.String())
	}
}

func TestLibraryScrapersOverHTTP(t *testing.T) {
	w, _, h, scan := scraperWorld(t)
	root := t.TempDir()
	body := func(fields map[string]any) string {
		raw, _ := json.Marshal(fields)
		return string(raw)
	}
	rec := request(h, "POST", "/api/console/libraries", body(map[string]any{"name": "纪录片", "kind": "movie", "folders": []string{root}}), w.admin)
	if rec.Code != 200 {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	// 没有单独设置过的分类不带 scrapers 这一项。
	if strings.Contains(rec.Body.String(), `"scrapers"`) {
		t.Fatalf("an unset selection must be omitted: %s", rec.Body.String())
	}
	created := decodeBody[library.Library](t, rec)
	path := fmt.Sprintf("/api/console/libraries/%d", created.ID)
	save := func(fields map[string]any) (int, string) {
		t.Helper()
		fields["name"], fields["folders"] = "纪录片", []string{root}
		rec := request(h, "PUT", path, body(fields), w.admin)
		return rec.Code, rec.Body.String()
	}
	if code, text := save(map[string]any{"scrapers": []string{"t.beta", "t.alpha"}}); code != 200 || !strings.Contains(text, `"scrapers":["t.beta","t.alpha"]`) {
		t.Fatalf("choose %d %s", code, text)
	}
	if scan.count != 2 || scan.full {
		t.Fatalf("choosing scrapers must queue one ordinary scan: %+v", scan)
	}
	// 一个都不选是明确的选择：照样带在响应里。
	if code, text := save(map[string]any{"scrapers": []string{}}); code != 200 || !strings.Contains(text, `"scrapers":[]`) {
		t.Fatalf("choose none %d %s", code, text)
	}
	listed := fetch[scraperListing](t, h, "/api/console/libraries", w.admin)
	found := false
	for _, item := range listed.Items {
		if item.ID == created.ID {
			found = item.Scrapers != nil && len(*item.Scrapers) == 0
		} else if item.Scrapers != nil {
			t.Fatalf("library %d was never configured: %+v", item.ID, *item.Scrapers)
		}
	}
	if !found {
		t.Fatalf("listed %+v", listed.Items)
	}
	// 写法不对的整个拒绝，并指出是哪一项。
	for _, bad := range [][]string{{"Bad ID"}, {"t.alpha", "t.alpha"}} {
		code, text := save(map[string]any{"scrapers": bad})
		if code != 400 || !strings.Contains(text, `"scrapers":"invalid"`) {
			t.Fatalf("%v accepted: %d %s", bad, code, text)
		}
	}
	if rec := request(h, "PUT", path, body(map[string]any{"name": "纪录片", "folders": []string{root}, "scrapers": []string{"t.alpha"}}), w.reader); rec.Code != 403 {
		t.Fatalf("ordinary user changed scrapers: %d", rec.Code)
	}
	if scan.count != 3 {
		t.Fatalf("rejected saves must not queue scans: %+v", scan)
	}
}

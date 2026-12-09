package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/images"
)

// 登录页的海报墙不登录也能读，所以把它的边界逐条钉住：只用所有人都看得到的分类、
// 只给图片、尺寸固定、最多 24 张，谁能看哪些分类一收紧，这里立刻跟着变。
func TestLoginWallOnlyUsesPostersEveryoneMaySee(t *testing.T) {
	s, h := fixture(t)
	admin := setupAccount(t, h) // 访客观看是关闭的
	ctx := context.Background()
	s.Images = images.New(t.TempDir())
	h = httpx.Security(s.Auth.Middleware(s.Router()), nil, nil)
	root := t.TempDir()

	// 用图片的高度区分来源：该上墙的高 600，其余都是别的高度，缩到 320 宽以后仍然分得出来。
	encoded := map[int][]byte{}
	write := func(name string, height int) string {
		if encoded[height] == nil {
			var data bytes.Buffer
			if err := jpeg.Encode(&data, image.NewRGBA(image.Rect(0, 0, 400, height)), nil); err != nil {
				t.Fatal(err)
			}
			encoded[height] = data.Bytes()
		}
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, encoded[height], 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if _, err := s.Database.Write.ExecContext(ctx, `INSERT INTO libraries(id,name,kind,position,created_at) VALUES
(1,'Open','movie',0,0),(2,'Guests excluded','movie',1,0),(3,'One account excluded','series',2,0)`); err != nil {
		t.Fatal(err)
	}
	insert := func(id, libraryID int, kind, poster string, addedAt int, missingSince any) {
		t.Helper()
		var source any
		if poster != "" {
			source = poster
		}
		_, err := s.Database.Write.ExecContext(ctx, `INSERT INTO items(id,library_id,type,path,title,sort_title,poster,art_version,added_at,updated_at,missing_since)
VALUES(?,?,?,?,?,?,?,1,?,0,?)`, id, libraryID, kind, fmt.Sprintf("item-%d", id), fmt.Sprintf("Secret title %d", id), fmt.Sprintf("secret title %d", id), source, addedAt, missingSince)
		if err != nil {
			t.Fatal(err)
		}
	}
	for id := 1; id <= 30; id++ {
		height := 600
		if id <= 6 {
			height = 800 // 最早加入的六部排不进前 24
		}
		insert(id, 1, "movie", write(fmt.Sprintf("p%d.jpg", id), height), id, nil)
	}
	insert(101, 1, "movie", filepath.Join(root, "p30.jpg"), 1000, nil) // 与第 30 部共用一张图，只算一次
	insert(102, 1, "movie", write("gone.jpg", 200), 1001, 1)           // 文件已经不在
	insert(103, 1, "movie", "", 1002, nil)                             // 没有海报
	insert(104, 1, "video", write("video.jpg", 300), 1003, nil)        // 普通视频不上墙
	insert(201, 2, "movie", write("guests-excluded.jpg", 400), 2000, nil)
	insert(301, 3, "series", write("account-excluded.jpg", 400), 2001, nil)

	// 访客设置看得到 1、3，普通账户 reader 看得到 1、2：所有人都看得到的只有 1。
	guest := auth.DefaultPolicy()
	guest.Libraries = json.RawMessage(`[1,3]`)
	if err := s.Settings.Set(ctx, "guest.policy", guest); err != nil {
		t.Fatal(err)
	}
	if err := s.Settings.Set(ctx, "access.registration", true); err != nil {
		t.Fatal(err)
	}
	if rec := request(h, "POST", "/api/auth/register", `{"username":"reader","displayName":"Reader","password":"reader-password"}`); rec.Code != 200 {
		t.Fatalf("register %d %s", rec.Code, rec.Body.String())
	}
	var readerID int64
	if err := s.Database.Read.QueryRowContext(ctx, "SELECT id FROM users WHERE username='reader'").Scan(&readerID); err != nil {
		t.Fatal(err)
	}
	limit := func(libraries string) {
		t.Helper()
		policy := auth.DefaultPolicy()
		policy.Libraries = json.RawMessage(libraries)
		if _, err := s.Auth.UpdateAccount(ctx, 0, readerID, auth.AccountPatch{Policy: &policy}); err != nil {
			t.Fatal(err)
		}
	}
	limit(`[1,2]`)

	// 没有登录、访客观看关闭：仍然拿得到这面墙。
	rec := request(h, "GET", "/api/wall", "")
	if rec.Code != 200 {
		t.Fatalf("wall %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	var wall struct {
		Posters []string `json:"posters"`
	}
	if err := json.Unmarshal([]byte(body), &wall); err != nil {
		t.Fatal(err)
	}
	if len(wall.Posters) != 24 {
		t.Fatalf("wall has %d posters, want 24", len(wall.Posters))
	}
	// 片名、条目路径、图片文件名、所在文件夹（临时目录以测试名命名）、分类名，一样都不能出现。
	for _, secret := range []string{"Secret title", "item-", ".jpg", filepath.Base(filepath.Dir(root)), "Open", "excluded"} {
		if strings.Contains(body, secret) {
			t.Errorf("wall response reveals %q: %s", secret, body)
		}
	}
	// 登录的人、管理员拿到的是同一面墙：身份不会让它多出什么。
	if again := request(h, "GET", "/api/wall", "", admin).Body.String(); again != body {
		t.Errorf("wall differs for an administrator:\n%s\n%s", body, again)
	}
	opaque := regexp.MustCompile(`^/api/wall/[0-9a-f]{24}$`)
	seen := map[string]bool{}
	for i, url := range wall.Posters {
		if !opaque.MatchString(url) || seen[url] {
			t.Fatalf("poster address %q is not an opaque, unique address", url)
		}
		seen[url] = true
		// 请求里要别的尺寸不起作用，写错了也不报错：尺寸由服务端定死。
		query := []string{"?w=1920", "?w=wrong", ""}[i%3]
		rec = request(h, "GET", url+query, "")
		if rec.Code != 200 {
			t.Fatalf("%s%s = %d %s", url, query, rec.Code, rec.Body.String())
		}
		if !strings.HasPrefix(rec.Header().Get("Cache-Control"), "public,") {
			t.Errorf("wall image cache is %q, want public", rec.Header().Get("Cache-Control"))
		}
		cfg, _, err := image.DecodeConfig(rec.Body)
		if err != nil || cfg.Width != 320 || cfg.Height != 480 {
			t.Fatalf("%s%s served %+v %v, want one of the 24 newest open posters at 320x480", url, query, cfg, err)
		}
	}
	if rec = request(h, "GET", "/api/wall/"+strings.Repeat("0", 24), ""); rec.Code != 404 {
		t.Fatalf("unknown wall image %d", rec.Code)
	}

	// 分类 1 不再对 reader 开放：墙立刻空了，刚才的地址也立刻失效。
	limit(`[2]`)
	rec = request(h, "GET", "/api/wall", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"posters":[]`) {
		t.Fatalf("wall after restricting the library: %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(h, "GET", wall.Posters[0], ""); rec.Code != 404 {
		t.Fatalf("poster of a restricted library is still served: %d", rec.Code)
	}
}

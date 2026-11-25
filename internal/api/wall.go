package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"

	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
)

// 登录页的海报墙。主人决定它一直显示（00-overview 调整记录 A-23），所以这两个接口不需要登录。
// 为此只给图片本身：地址里是一串不透明的标识，不带片名、条目编号或文件路径；
// 图片固定为一种小尺寸；而且只取"所有人都看得到的分类"里的海报（library.PublicViewer）。

// wallWidth 是海报墙图片的固定宽度，请求里的 w 不起作用。
const wallWidth = 320

// wallSecret 只在本次运行期间有效：地址里的标识由它算出，猜不出来，重启后全部换新。
var wallSecret = func() []byte {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		panic("api: no random source for the wall secret: " + err.Error())
	}
	return secret
}()

func (s *Server) registerWall(router *httpx.Router) {
	if s.Images == nil {
		return
	}
	router.Handle("GET /api/wall", httpx.Public, s.wall)
	router.Handle("GET /api/wall/{key}", httpx.Public, s.wallImage)
}

// wallPosters 每次请求都重新算一遍：谁能看哪些分类一变，这里立刻跟着变，不留缓存。
func (s *Server) wallPosters(r *http.Request) ([]library.WallPoster, error) {
	v, err := s.catalog.PublicViewer(r.Context(), s.Auth.GuestPolicy())
	if err != nil {
		return nil, err
	}
	return s.catalog.WallPosters(r.Context(), v)
}

// wallKey 把一张海报变成地址里的标识，无法从它反推出文件路径或条目。
func wallKey(poster library.WallPoster) string {
	mac := hmac.New(sha256.New, wallSecret)
	mac.Write([]byte(poster.Source))
	mac.Write([]byte{0})
	mac.Write([]byte(strconv.FormatInt(poster.Version, 10)))
	return hex.EncodeToString(mac.Sum(nil)[:12])
}

func (s *Server) wall(w http.ResponseWriter, r *http.Request) {
	posters, err := s.wallPosters(r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	urls := make([]string, len(posters))
	for i, poster := range posters {
		urls[i] = "/api/wall/" + wallKey(poster)
	}
	httpx.WriteJSON(w, 200, map[string]any{"posters": urls})
}

// wallImage 只认当前这面墙上的图：标识对不上（包括那张图已经不在墙上）一律按不存在处理。
func (s *Server) wallImage(w http.ResponseWriter, r *http.Request) {
	posters, err := s.wallPosters(r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	key := []byte(r.PathValue("key"))
	for _, poster := range posters {
		if hmac.Equal([]byte(wallKey(poster)), key) {
			// 尺寸由服务端定死，不让未登录的请求挑别的尺寸。
			fixed := r.Clone(r.Context())
			fixed.URL.RawQuery = "w=" + strconv.Itoa(wallWidth)
			s.serveImage(w, fixed, poster.Source, poster.Version, true)
			return
		}
	}
	notFound(w, r)
}

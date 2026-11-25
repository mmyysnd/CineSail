package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
)

func (s *Server) registerBrowse(router *httpx.Router) {
	router.Handle("GET /api/home", httpx.Browse, s.home)
	router.Handle("GET /api/libraries/{id}", httpx.Browse, s.libraryInfo)
	router.Handle("GET /api/libraries/{id}/items", httpx.Browse, s.libraryItems)
	router.Handle("GET /api/items/{id}", httpx.Browse, s.itemDetail)
	router.Handle("GET /api/items/{id}/episodes", httpx.Browse, s.itemEpisodes)
	router.Handle("GET /api/items/{id}/related", httpx.Browse, s.itemRelated)
	router.Handle("PUT /api/me/favorites/{itemId}", httpx.User, s.addFavorite)
	router.Handle("DELETE /api/me/favorites/{itemId}", httpx.User, s.removeFavorite)
	router.Handle("PUT /api/me/played/{itemId}", httpx.User, s.setPlayed)
}

// viewerPolicy 取当前访问者的身份与播放设置：登录用户用自己的，未登录用访客设置。
func (s *Server) viewerPolicy(r *http.Request) (userID int64, admin bool, policy auth.Policy, err error) {
	if u := auth.UserFromRequest(r); u != nil {
		return u.ID, u.Role == "admin", u.Policy, nil
	}
	policy = auth.DefaultPolicy()
	err = json.Unmarshal(s.Settings.Get("guest.policy"), &policy)
	return 0, false, policy, err
}

// viewer 是所有浏览接口取访问者的唯一入口；条目的可见性只由它决定。
func (s *Server) viewer(r *http.Request) (library.Viewer, error) {
	userID, admin, policy, err := s.viewerPolicy(r)
	if err != nil {
		return library.Viewer{}, err
	}
	return s.catalog.Viewer(r.Context(), userID, admin, policy)
}

// pathID 读取路径里的条目或分类 id。写法不对的 id 与不存在的一样是 404。
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		notFound(w, r)
		return 0, false
	}
	return id, true
}

// browsing 取出访问者与路径里的 id，失败时已经写好响应。
func (s *Server) browsing(w http.ResponseWriter, r *http.Request, name string) (library.Viewer, int64, bool) {
	id, ok := pathID(w, r, name)
	if !ok {
		return library.Viewer{}, 0, false
	}
	v, err := s.viewer(r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return library.Viewer{}, 0, false
	}
	return v, id, true
}

func respond(w http.ResponseWriter, value any, err error) {
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, value)
}

func done(w http.ResponseWriter, err error) {
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	v, err := s.viewer(r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	home, err := s.catalog.Home(r.Context(), v)
	respond(w, home, err)
}

func (s *Server) libraryInfo(w http.ResponseWriter, r *http.Request) {
	v, id, ok := s.browsing(w, r, "id")
	if !ok {
		return
	}
	info, err := s.catalog.LibraryInfo(r.Context(), v, id)
	respond(w, info, err)
}

func badQuery(w http.ResponseWriter, name string) {
	httpx.WriteError(w, 400, "bad_request", "invalid "+name)
}

// pageQuery 读取分页参数：offset 默认 0，limit 默认 60、最大 200。
func pageQuery(w http.ResponseWriter, r *http.Request) (offset, limit int, ok bool) {
	limit = library.DefaultPage
	query := r.URL.Query()
	if raw := query.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			badQuery(w, "offset")
			return 0, 0, false
		}
		offset = n
	}
	if raw := query.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			badQuery(w, "limit")
			return 0, 0, false
		}
		limit = min(n, library.MaxPage)
	}
	return offset, limit, true
}

func (s *Server) libraryItems(w http.ResponseWriter, r *http.Request) {
	v, id, ok := s.browsing(w, r, "id")
	if !ok {
		return
	}
	query := r.URL.Query()
	q := library.ItemsQuery{Genre: query.Get("genre"), Sort: query.Get("sort")}
	if q.Offset, q.Limit, ok = pageQuery(w, r); !ok {
		return
	}
	if utf8.RuneCountInString(q.Genre) > 100 {
		badQuery(w, "genre")
		return
	}
	switch query.Get("uhd") {
	case "", "0":
	case "1":
		q.Uhd = true
	default:
		badQuery(w, "uhd")
		return
	}
	if q.Sort == "" {
		q.Sort = "added"
	}
	// 默认从新到旧、从高到低；按名称时默认从前往后。
	q.Desc = q.Sort != "name"
	switch query.Get("order") {
	case "":
	case "asc":
		q.Desc = false
	case "desc":
		q.Desc = true
	default:
		badQuery(w, "order")
		return
	}
	page, err := s.catalog.Items(r.Context(), v, id, q)
	respond(w, page, err)
}

func (s *Server) itemDetail(w http.ResponseWriter, r *http.Request) {
	v, id, ok := s.browsing(w, r, "id")
	if !ok {
		return
	}
	detail, err := s.catalog.Detail(r.Context(), v, id)
	respond(w, detail, err)
}

func (s *Server) itemEpisodes(w http.ResponseWriter, r *http.Request) {
	v, id, ok := s.browsing(w, r, "id")
	if !ok {
		return
	}
	// 不带 season 时取第一季。
	season := -1
	if raw := r.URL.Query().Get("season"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			badQuery(w, "season")
			return
		}
		season = n
	}
	episodes, err := s.catalog.Episodes(r.Context(), v, id, season)
	respond(w, map[string]any{"items": episodes}, err)
}

func (s *Server) itemRelated(w http.ResponseWriter, r *http.Request) {
	v, id, ok := s.browsing(w, r, "id")
	if !ok {
		return
	}
	related, err := s.catalog.Related(r.Context(), v, id)
	respond(w, map[string]any{"items": related}, err)
}

func (s *Server) addFavorite(w http.ResponseWriter, r *http.Request) {
	if v, id, ok := s.browsing(w, r, "itemId"); ok {
		done(w, s.catalog.SetFavorite(r.Context(), v, id, true))
	}
}

func (s *Server) removeFavorite(w http.ResponseWriter, r *http.Request) {
	if v, id, ok := s.browsing(w, r, "itemId"); ok {
		done(w, s.catalog.SetFavorite(r.Context(), v, id, false))
	}
}

func (s *Server) setPlayed(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Played *bool `json:"played"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Played == nil {
		httpx.WriteError(w, 400, "bad_request", "played is required")
		return
	}
	if v, id, ok := s.browsing(w, r, "itemId"); ok {
		done(w, s.catalog.SetPlayed(r.Context(), v, id, *req.Played))
	}
}

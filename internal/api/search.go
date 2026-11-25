package api

import (
	"context"
	"net/http"
	"time"

	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
	"github.com/mmyysnd/CineSail/internal/search"
)

// 同一个地址每分钟最多计入这么多次搜索点击，超出的不计数（"大家在搜"不该被一个人刷上去）。
const searchHitsPerMinute = 30

func (s *Server) registerSearch(router *httpx.Router) {
	router.Handle("GET /api/search/suggest", httpx.Browse, s.searchSuggest)
	router.Handle("GET /api/search", httpx.Browse, s.search)
	router.Handle("GET /api/search/trending", httpx.Browse, s.searchTrending)
	router.Handle("POST /api/search/hit", httpx.Browse, s.searchHit)
	router.Handle("GET /api/me/favorites", httpx.User, s.favorites)
	router.Handle("GET /api/me/history", httpx.User, s.history)
	router.Handle("DELETE /api/me/history/{itemId}", httpx.User, s.removeHistory)
	router.Handle("DELETE /api/me/history", httpx.User, s.clearHistory)
}

// searchText 读取查询文字。超过长度上限的部分不参与匹配。
func searchText(r *http.Request) string {
	text := []rune(r.URL.Query().Get("q"))
	if len(text) > search.MaxQuery {
		text = text[:search.MaxQuery]
	}
	return string(text)
}

func (s *Server) searchSuggest(w http.ResponseWriter, r *http.Request) {
	v, err := s.viewer(r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	suggest, err := s.catalog.Suggest(r.Context(), v, searchText(r))
	respond(w, suggest, err)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	q := library.SearchQuery{Text: searchText(r), Type: query.Get("type"), Sort: query.Get("sort")}
	if q.Type == "" {
		q.Type = "all"
	}
	if q.Sort == "" {
		q.Sort = "relevance"
	}
	switch q.Type {
	case "all", "movie", "series", "video", "person":
	default:
		badQuery(w, "type")
		return
	}
	switch q.Sort {
	case "relevance", "year", "rating", "name":
	default:
		badQuery(w, "sort")
		return
	}
	var ok bool
	if q.Offset, q.Limit, ok = pageQuery(w, r); !ok {
		return
	}
	v, err := s.viewer(r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	result, err := s.catalog.Search(r.Context(), v, q)
	respond(w, result, err)
}

func (s *Server) searchTrending(w http.ResponseWriter, r *http.Request) {
	v, err := s.viewer(r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	titles, err := s.catalog.Trending(r.Context(), v)
	respond(w, map[string]any{"items": titles}, err)
}

func (s *Server) searchHit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ItemID int64 `json:"itemId"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.ItemID <= 0 {
		notFound(w, r)
		return
	}
	v, err := s.viewer(r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	if s.hitLimit.Allow(httpx.Client(r).IP, searchHitsPerMinute, time.Minute) > 0 {
		// 点得太快的不计数，也不必让页面知道。
		w.WriteHeader(204)
		return
	}
	done(w, s.catalog.SearchHit(r.Context(), v, req.ItemID))
}

func (s *Server) favorites(w http.ResponseWriter, r *http.Request) {
	s.personalList(w, r, s.catalog.Favorites)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	s.personalList(w, r, s.catalog.History)
}

func (s *Server) personalList(w http.ResponseWriter, r *http.Request, list func(ctx context.Context, v library.Viewer, offset, limit int) (library.Page, error)) {
	offset, limit, ok := pageQuery(w, r)
	if !ok {
		return
	}
	v, err := s.viewer(r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	page, err := list(r.Context(), v, offset, limit)
	respond(w, page, err)
}

func (s *Server) removeHistory(w http.ResponseWriter, r *http.Request) {
	if v, id, ok := s.browsing(w, r, "itemId"); ok {
		done(w, s.catalog.RemoveHistory(r.Context(), v, id))
	}
}

func (s *Server) clearHistory(w http.ResponseWriter, r *http.Request) {
	v, err := s.viewer(r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	done(w, s.catalog.ClearHistory(r.Context(), v))
}

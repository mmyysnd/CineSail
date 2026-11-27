package api

import (
	"net/http"
	"strconv"

	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
)

func (s *Server) registerLibraries(router *httpx.Router) {
	if s.Libraries == nil {
		return
	}
	router.Handle("GET /api/console/libraries", httpx.Admin, s.listLibraries)
	router.Handle("POST /api/console/libraries", httpx.Admin, s.createLibrary)
	router.Handle("GET /api/console/libraries/{id}", httpx.Admin, s.getLibrary)
	router.Handle("PUT /api/console/libraries/{id}", httpx.Admin, s.updateLibrary)
	router.Handle("DELETE /api/console/libraries/{id}", httpx.Admin, s.deleteLibrary)
	router.Handle("PUT /api/console/libraries/order", httpx.Admin, s.orderLibraries)
	router.Handle("POST /api/console/libraries/{id}/scan", httpx.Admin, s.scanLibrary)
	router.Handle("GET /api/console/libraries/{id}/scan", httpx.Admin, s.libraryScanState)
	router.Handle("POST /api/console/scan", httpx.Admin, s.scanLibraries)
	router.Handle("GET /api/console/fs", httpx.Admin, s.browse)
	router.Handle("POST /api/console/fs/check", httpx.Admin, s.checkPath)
}

func libraryID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		httpx.WriteError(w, 400, "bad_request", "invalid library id")
		return 0, false
	}
	return id, true
}

func (s *Server) listLibraries(w http.ResponseWriter, r *http.Request) {
	list, err := s.Libraries.List(r.Context())
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	// dailyScanTime 让界面能写出"每天几点定时扫描"；时间本身在系统设置里改。
	httpx.WriteJSON(w, 200, map[string]any{"items": list, "total": len(list), "dailyScanTime": s.Settings.GetString("scan.daily_time")})
}

func (s *Server) createLibrary(w http.ResponseWriter, r *http.Request) {
	var req library.Input
	if !decode(w, r, &req) {
		return
	}
	l, err := s.Libraries.Create(r.Context(), req)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	s.record(r.Context(), "info", "library.created", map[string]any{"libraryId": l.ID, "name": l.Name}, actor(r))
	httpx.WriteJSON(w, 200, l)
}

func (s *Server) getLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := libraryID(w, r)
	if !ok {
		return
	}
	l, err := s.Libraries.Get(r.Context(), id)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, l)
}

func (s *Server) updateLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := libraryID(w, r)
	if !ok {
		return
	}
	var req library.Input
	if !decode(w, r, &req) {
		return
	}
	l, err := s.Libraries.Update(r.Context(), id, req)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, l)
}

func (s *Server) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := libraryID(w, r)
	if !ok {
		return
	}
	// 先记下名称：移除之后就查不到了，活动里要写"移除了哪个分类"。
	removed, err := s.Libraries.Get(r.Context(), id)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	if err := s.Libraries.Delete(r.Context(), id); err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	s.record(r.Context(), "info", "library.deleted", map[string]any{"name": removed.Name}, actor(r))
	w.WriteHeader(204)
}

func (s *Server) orderLibraries(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Libraries.Order(r.Context(), req.IDs); err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) scanLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := libraryID(w, r)
	if !ok {
		return
	}
	var req struct {
		Full bool `json:"full,omitempty"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Libraries.Scan(r.Context(), id, req.Full); err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	state, err := s.Libraries.State(r.Context(), id)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, state)
}

func (s *Server) libraryScanState(w http.ResponseWriter, r *http.Request) {
	id, ok := libraryID(w, r)
	if !ok {
		return
	}
	state, err := s.Libraries.State(r.Context(), id)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, state)
}

func (s *Server) scanLibraries(w http.ResponseWriter, r *http.Request) {
	if err := s.Libraries.ScanAll(r.Context()); err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	w.WriteHeader(204)
}

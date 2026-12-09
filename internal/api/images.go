package api

import (
	"errors"
	"net/http"
	"os"
	"strconv"

	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/images"
	"github.com/mmyysnd/CineSail/internal/library"
)

func (s *Server) registerImages(router *httpx.Router) {
	if s.Images == nil {
		return
	}
	router.Handle("GET /api/images/items/{id}/{kind}", httpx.Browse, s.itemImage)
	router.Handle("GET /api/images/people/{id}", httpx.Browse, s.personImage)
}

func (s *Server) imageViewer(w http.ResponseWriter, r *http.Request) (library.Viewer, int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, 400, "bad_request", "invalid image id")
		return library.Viewer{}, 0, false
	}
	v, err := s.viewer(r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return library.Viewer{}, 0, false
	}
	return v, id, true
}

// 图片与条目走同一个可见性入口：条目不可见时，它的图片同样按不存在处理。
func (s *Server) itemImage(w http.ResponseWriter, r *http.Request) {
	v, id, ok := s.imageViewer(w, r)
	if !ok {
		return
	}
	source, version, err := s.catalog.ItemImage(r.Context(), v, id, r.PathValue("kind"))
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	s.serveImage(w, r, source, version, v.UserID == 0)
}

func (s *Server) personImage(w http.ResponseWriter, r *http.Request) {
	v, id, ok := s.imageViewer(w, r)
	if !ok {
		return
	}
	source, err := s.catalog.PersonImage(r.Context(), v, id)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	s.serveImage(w, r, source, 0, v.UserID == 0)
}

// serveImage 输出一张服务端已知的图片。public 表示不登录也读得到它，可以被共享缓存保存。
func (s *Server) serveImage(w http.ResponseWriter, r *http.Request, source string, version int64, public bool) {
	if source == "" {
		notFound(w, r)
		return
	}
	imageResult(w, r, s.Images.Serve(r.Context(), w, r, source, version, public))
}

func imageResult(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	w.Header().Del("Cache-Control")
	w.Header().Del("ETag")
	w.Header().Del("Vary")
	switch {
	case errors.Is(err, images.ErrInvalidWidth):
		httpx.WriteError(w, 400, "bad_request", "invalid image width")
	case errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission):
		notFound(w, r)
	default:
		httpx.ErrorResponse(w, err)
	}
}

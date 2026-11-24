package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/images"
)

func (s *Server) registerImages(router *httpx.Router) {
	if s.Images == nil {
		return
	}
	router.Handle("GET /api/images/items/{id}/{kind}", httpx.Browse, s.itemImage)
	router.Handle("GET /api/images/people/{id}", httpx.Browse, s.personImage)
}
func (s *Server) canSee(r *http.Request, libraryID int64) bool {
	u := auth.UserFromRequest(r)
	if u != nil {
		return u.Role == "admin" || u.Policy.CanSeeLibrary(libraryID)
	}
	policy := auth.DefaultPolicy()
	if err := json.Unmarshal(s.Settings.Get("guest.policy"), &policy); err != nil {
		return false
	}
	return policy.CanSeeLibrary(libraryID)
}
func imageID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, 400, "bad_request", "invalid image id")
		return 0, false
	}
	return id, true
}
func (s *Server) itemImage(w http.ResponseWriter, r *http.Request) {
	id, ok := imageID(w, r)
	if !ok {
		return
	}
	kind := r.PathValue("kind")
	if kind != "poster" && kind != "backdrop" && kind != "thumb" {
		notFound(w, r)
		return
	}
	var libraryID, version, seriesID int64
	var itemType string
	var poster, backdrop, thumb sql.NullString
	err := s.Database.Read.QueryRowContext(r.Context(), "SELECT library_id,art_version,coalesce(series_id,0),type,poster,backdrop,thumb FROM items WHERE id=? AND missing_since IS NULL", id).Scan(&libraryID, &version, &seriesID, &itemType, &poster, &backdrop, &thumb)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !s.canSee(r, libraryID) {
		notFound(w, r)
		return
	}
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	source := poster.String
	if kind == "backdrop" {
		source = backdrop.String
	}
	if kind == "thumb" {
		source = thumb.String
		if source == "" && itemType == "episode" && seriesID > 0 {
			_ = s.Database.Read.QueryRowContext(r.Context(), "SELECT coalesce(backdrop,''),art_version FROM items WHERE id=? AND missing_since IS NULL", seriesID).Scan(&source, &version)
		}
	}
	s.serveImage(w, r, source, version)
}
func (s *Server) personImage(w http.ResponseWriter, r *http.Request) {
	id, ok := imageID(w, r)
	if !ok {
		return
	}
	var source sql.NullString
	if err := s.Database.Read.QueryRowContext(r.Context(), "SELECT image FROM people WHERE id=?", id).Scan(&source); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			notFound(w, r)
		} else {
			httpx.ErrorResponse(w, err)
		}
		return
	}
	rows, err := s.Database.Read.QueryContext(r.Context(), "SELECT DISTINCT i.library_id FROM credits c JOIN items i ON i.id=c.item_id WHERE c.person_id=? AND i.missing_since IS NULL", id)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	visible := false
	for rows.Next() {
		var libraryID int64
		if err = rows.Scan(&libraryID); err != nil {
			break
		}
		if s.canSee(r, libraryID) {
			visible = true
		}
	}
	_ = rows.Close()
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	if !visible {
		notFound(w, r)
		return
	}
	s.serveImage(w, r, source.String, 0)
}
func (s *Server) serveImage(w http.ResponseWriter, r *http.Request, source string, version int64) {
	if source == "" {
		notFound(w, r)
		return
	}
	err := s.Images.Serve(r.Context(), w, r, source, version, s.Settings.GetBool("access.guest"))
	if err == nil {
		return
	}
	w.Header().Del("Cache-Control")
	w.Header().Del("ETag")
	if errors.Is(err, images.ErrInvalidWidth) {
		httpx.WriteError(w, 400, "bad_request", "invalid image width")
	} else if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		notFound(w, r)
	} else {
		httpx.ErrorResponse(w, err)
	}
}

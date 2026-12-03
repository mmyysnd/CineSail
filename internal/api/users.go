package api

import (
	"net/http"
	"strconv"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/httpx"
	"github.com/mmyysnd/CineSail/internal/library"
)

// 用户与访客的管理接口。
func (s *Server) registerUsers(router *httpx.Router) {
	router.Handle("GET /api/console/users", httpx.Admin, s.listUsers)
	router.Handle("POST /api/console/users", httpx.Admin, s.createUser)
	router.Handle("PUT /api/console/users/{id}", httpx.Admin, s.updateUser)
	router.Handle("DELETE /api/console/users/{id}", httpx.Admin, s.deleteUser)
	router.Handle("POST /api/console/users/{id}/reset-password", httpx.Admin, s.resetUserPassword)
	router.Handle("GET /api/console/guest", httpx.Admin, s.getGuest)
	router.Handle("PUT /api/console/guest", httpx.Admin, s.putGuest)
}

func userID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		notFound(w, r)
		return 0, false
	}
	return id, true
}

// allLibraries 是全部分类（按前台导航的顺序），供"可见分类"的多选用。
func (s *Server) allLibraries(r *http.Request) ([]library.Ref, error) {
	viewer, err := s.catalog.Viewer(r.Context(), actor(r), true, auth.AdminPolicy())
	if err != nil {
		return nil, err
	}
	if viewer.Libraries == nil {
		return []library.Ref{}, nil
	}
	return viewer.Libraries, nil
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	accounts, err := s.Auth.Accounts(r.Context())
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	libraries, err := s.allLibraries(r)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": accounts, "total": len(accounts), "libraries": libraries})
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string       `json:"username"`
		DisplayName string       `json:"displayName"`
		Password    string       `json:"password"`
		Role        string       `json:"role"`
		Policy      *auth.Policy `json:"policy"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Role == "" {
		req.Role = "user"
	}
	// 没带播放设置时按角色取默认值：管理员全部开启，普通用户只开重新封装与音频转码。
	policy := auth.DefaultPolicy()
	if req.Role == "admin" {
		policy = auth.AdminPolicy()
	}
	if req.Policy != nil {
		policy = *req.Policy
	}
	account, err := s.Auth.CreateAccount(r.Context(), req.Username, req.DisplayName, req.Password, req.Role, policy)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	s.record(r.Context(), "info", "user.created", map[string]any{"username": account.Username}, actor(r))
	httpx.WriteJSON(w, 200, account)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}
	var req struct {
		Username    *string      `json:"username"`
		DisplayName *string      `json:"displayName"`
		Role        *string      `json:"role"`
		Disabled    *bool        `json:"disabled"`
		Policy      *auth.Policy `json:"policy"`
	}
	if !decode(w, r, &req) {
		return
	}
	account, err := s.Auth.UpdateAccount(r.Context(), actor(r), id, auth.AccountPatch{Username: req.Username, DisplayName: req.DisplayName, Role: req.Role, Disabled: req.Disabled, Policy: req.Policy})
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	// 停用后登录已经全部失效；正在播放的也立刻结束，不等它的下一次心跳。
	if account.Disabled {
		s.Playback.EndUser(id)
	}
	httpx.WriteJSON(w, 200, account)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}
	// 先记下用户名：删除之后就查不到了，活动里要写"删除了谁"。
	account, err := s.Auth.Account(r.Context(), id)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	if err = s.Auth.DeleteUser(r.Context(), actor(r), id); err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	s.Playback.EndUser(id)
	s.record(r.Context(), "info", "user.deleted", map[string]any{"username": account.Username}, actor(r))
	w.WriteHeader(204)
}

// resetUserPassword 生成临时密码并只在这一次响应里返回；它不进日志，也不进活动记录。
func (s *Server) resetUserPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}
	password, username, err := s.Auth.ResetAccountPassword(r.Context(), actor(r), id)
	if err != nil {
		httpx.ErrorResponse(w, err)
		return
	}
	s.Playback.EndUser(id)
	s.record(r.Context(), "info", "user.password_reset", map[string]any{"username": username}, actor(r))
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, 200, map[string]string{"password": password})
}

func (s *Server) guestState() map[string]any {
	return map[string]any{"enabled": s.Settings.GetBool("access.guest"), "policy": s.Auth.GuestPolicy()}
}

func (s *Server) getGuest(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, 200, s.guestState())
}

func (s *Server) putGuest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled *bool        `json:"enabled"`
		Policy  *auth.Policy `json:"policy"`
	}
	if !decode(w, r, &req) {
		return
	}
	values := map[string]any{}
	if req.Enabled != nil {
		values["access.guest"] = *req.Enabled
	}
	if req.Policy != nil {
		policy, err := auth.NormalizePolicy(*req.Policy)
		if err != nil {
			httpx.ErrorResponse(w, &httpx.APIError{Status: 400, Code: "validation", Message: "invalid fields", Fields: map[string]string{"policy": "invalid"}})
			return
		}
		values["guest.policy"] = policy
	}
	if !s.applySettings(w, r, values) {
		return
	}
	httpx.WriteJSON(w, 200, s.guestState())
}

package httpx

import (
	"context"
	"net/http"
	"strings"
)

// Access 必须显式选择；零值不能注册，避免遗漏权限检查。
type Access uint8

const (
	Public Access = iota + 1
	Browse
	User
	Admin
)

// Identity 只包含授权需要的内容；会话令牌不在权限上下文中。
type Identity struct {
	UserID             int64
	Role               string
	MustChangePassword bool
	CanBrowse          bool
}
type identityKey struct{}

// WithIdentity 给授权层设置已经验证的身份。
func WithIdentity(r *http.Request, identity Identity) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), identityKey{}, identity))
}

// RequestIdentity 的零值表示没有验证过的账户身份。
func RequestIdentity(r *http.Request) Identity {
	value, _ := r.Context().Value(identityKey{}).(Identity)
	return value
}

// Route 保存注册的访问级别供自动遍历审核。
type Route struct {
	Pattern string
	Access  Access
}

// Router 只提供必须声明权限的注册入口。
type Router struct {
	mux       *http.ServeMux
	routes    []Route
	authorize func(Access, http.ResponseWriter, *http.Request) bool
}

// NewRouter 可在标准权限检查前追加初始化等应用级约束。
func NewRouter(authorize func(Access, http.ResponseWriter, *http.Request) bool) *Router {
	if authorize == nil {
		authorize = Authorize
	}
	return &Router{mux: http.NewServeMux(), authorize: authorize}
}

// Handle 拒绝没有明确访问级别或级别错误的后台路由。
func (router *Router) Handle(pattern string, level Access, handler http.HandlerFunc) {
	if level < Public || level > Admin {
		panic("route requires explicit access level")
	}
	if strings.Contains(pattern, "/api/console/") && level != Admin {
		panic("console route requires administrator access")
	}
	router.routes = append(router.routes, Route{Pattern: pattern, Access: level})
	router.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if router.authorize(level, w, r) {
			handler(w, r)
		}
	})
}

// Routes 返回副本供安全测试遍历。
func (router *Router) Routes() []Route { return append([]Route(nil), router.routes...) }

// ServeHTTP 将匹配后的处理器交给声明的权限检查。
func (router *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) { router.mux.ServeHTTP(w, r) }

// Authorize 检查当前身份，临时密码只允许读取启动状态、改密与退出。
func Authorize(level Access, w http.ResponseWriter, r *http.Request) bool {
	identity := RequestIdentity(r)
	if identity.MustChangePassword && !passwordChangeAllowedPath(r.URL.Path) {
		ErrorResponse(w, &APIError{Status: http.StatusForbidden, Code: "forbidden", Message: "password change required", Detail: map[string]any{"reason": "must_change_password"}})
		return false
	}
	if hasAccess(level, identity) {
		return true
	}
	if identity.UserID == 0 {
		WriteError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
	} else {
		WriteError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
	}
	return false
}

func passwordChangeAllowedPath(path string) bool {
	switch path {
	case "/api/auth/password", "/api/auth/logout", "/api/bootstrap", "/api/health":
		return true
	default:
		return false
	}
}

func hasAccess(level Access, identity Identity) bool {
	switch level {
	case Public:
		return true
	case Browse:
		return identity.CanBrowse
	case User:
		return identity.UserID != 0
	case Admin:
		return identity.UserID != 0 && identity.Role == "admin"
	default:
		return false
	}
}

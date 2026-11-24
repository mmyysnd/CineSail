// Package api 包含 HTTP 处理器：解析与校验参数、检查权限、调用领域包并输出 JSON。
// 业务规则不写在这里。
package api

import (
	"net/http"

	"github.com/mmyysnd/CineSail/internal/httpx"
)

// Register 把全部接口注册到 mux 上。未匹配的 /api/ 路径统一返回 JSON 格式的 404，
// 不落到前端页面。
func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", health)
	mux.HandleFunc("/api/", notFound)
}

func health(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteError(w, http.StatusNotFound, "not_found", "not found")
}

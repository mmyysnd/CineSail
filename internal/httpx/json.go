// Package httpx 提供路由、中间件、错误格式与前端静态资源服务。
package httpx

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// WriteJSON 以给定状态码输出 JSON。接口响应不应被缓存。
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("write json response", "err", err)
	}
}

// WriteError 按统一错误格式输出：code 是稳定的机器可读代码，
// message 是只用于日志与调试的英文说明，不展示给用户。
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}

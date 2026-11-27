// Package httpx 提供路由、中间件、错误格式与前端静态资源服务。
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/mmyysnd/CineSail/internal/db"
)

// APIError 是可以安全公开的失败；底层数据库和文件错误不会进入响应。
type APIError struct {
	Status     int               `json:"-"`
	Code       string            `json:"code"`
	Message    string            `json:"message"`
	Fields     map[string]string `json:"fields,omitempty"`
	Detail     map[string]any    `json:"detail,omitempty"`
	RetryAfter int               `json:"-"`
}

func (e *APIError) Error() string { return e.Code }

// ErrorResponse 将领域错误输出，未预期的错误只返回通用说明。
func ErrorResponse(w http.ResponseWriter, err error) {
	var failure *APIError
	if db.IsBusy(err) {
		failure = &APIError{Status: http.StatusServiceUnavailable, Code: "busy", Message: "database is busy", Detail: map[string]any{"reason": "database_busy"}}
	} else if !errors.As(err, &failure) {
		failure = &APIError{Status: 500, Code: "internal", Message: "internal server error"}
	}
	if failure.RetryAfter > 0 {
		w.Header().Set("Retry-After", fmt.Sprint(failure.RetryAfter))
	}
	WriteJSON(w, failure.Status, map[string]any{"error": failure})
}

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

package httpx

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/andybalholm/brotli"
)

// ClientInfo 由直接连接和受信任代理共同确定，不使用浏览器提供的任意头。
type ClientInfo struct {
	IP           string
	Proto        string
	Host         string
	TrustedProxy bool
}
type clientKey struct{}

// Client 读取安全中间件验证过的连接信息。
func Client(r *http.Request) ClientInfo {
	if result, ok := r.Context().Value(clientKey{}).(ClientInfo); ok {
		return result
	}
	return IdentifyClient(r, nil)
}
func address(value string) (netip.Addr, bool) {
	value = strings.TrimSpace(strings.Trim(value, "\""))
	if ip, err := netip.ParseAddr(value); err == nil {
		return ip.Unmap(), true
	}
	if host, _, err := net.SplitHostPort(value); err == nil {
		ip, err := netip.ParseAddr(host)
		return ip.Unmap(), err == nil
	}
	return netip.Addr{}, false
}
func trusted(ip netip.Addr, list []string) bool {
	for _, entry := range list {
		if prefix, err := netip.ParsePrefix(entry); err == nil && prefix.Contains(ip) {
			return true
		}
		if value, ok := address(entry); ok && value == ip {
			return true
		}
	}
	return false
}
func firstHeader(value string) string {
	first, _, _ := strings.Cut(value, ",")
	return strings.TrimSpace(first)
}

// IdentifyClient 忽略不受信任对端的转发头，XFF 从右侧跳过受信任的代理。
func IdentifyClient(r *http.Request, list []string) ClientInfo {
	ip, valid := address(r.RemoteAddr)
	result := ClientInfo{IP: ip.String(), Proto: "http", Host: r.Host}
	if !valid {
		result.IP = "unknown"
	}
	if r.TLS != nil {
		result.Proto = "https"
	}
	if !valid || !trusted(ip, list) {
		return result
	}
	result.TrustedProxy = true
	forwardedIPs, forwardedProto := forwarded(r.Header.Get("Forwarded"))
	var chain []string
	if value := r.Header.Get("X-Forwarded-For"); value != "" {
		chain = strings.Split(value, ",")
	} else if value := r.Header.Get("X-Real-IP"); value != "" {
		chain = []string{value}
	} else {
		chain = forwardedIPs
	}
	if resolved, ok := resolveForwardedIP(chain, list); ok {
		result.IP = resolved
	}
	proto := firstHeader(r.Header.Get("X-Forwarded-Proto"))
	if proto == "" {
		proto = forwardedProto
	}
	if proto == "http" || proto == "https" {
		result.Proto = proto
	}
	if host := firstHeader(r.Header.Get("X-Forwarded-Host")); validHost(host) {
		result.Host = host
	}
	return result
}
func resolveForwardedIP(chain, trustedList []string) (string, bool) {
	if len(chain) == 0 {
		return "", false
	}
	values := make([]netip.Addr, len(chain))
	for i, value := range chain {
		addr, ok := address(value)
		if !ok {
			return "", false
		}
		values[i] = addr
	}
	for i := len(values) - 1; i >= 0; i-- {
		if !trusted(values[i], trustedList) {
			return values[i].String(), true
		}
	}
	return values[0].String(), true
}

func forwarded(header string) ([]string, string) {
	if header == "" {
		return nil, ""
	}
	var ips []string
	proto := ""
	for _, item := range strings.Split(header, ",") {
		for _, field := range strings.Split(item, ";") {
			key, rawValue, ok := strings.Cut(strings.TrimSpace(field), "=")
			if !ok {
				continue
			}
			value := strings.Trim(strings.TrimSpace(rawValue), "\"")
			switch strings.ToLower(key) {
			case "for":
				ips = append(ips, value)
			case "proto":
				if proto == "" {
					proto = value
				}
			}
		}
	}
	return ips, proto
}
func validHost(host string) bool {
	if host == "" || strings.ContainsAny(host, "/\\\r\n\t ,@?#") {
		return false
	}
	parsed, err := url.Parse("http://" + host)
	return err == nil && parsed.Host == host && parsed.Hostname() != ""
}

// playbackBeacon 认出离开页面时用 sendBeacon 发来的进度上报：浏览器不让它带自定义请求头。
// 这两个地址里带着 128 位随机的播放会话 id，别的网站猜不到，处理时还要再核对会话的归属；来源头仍照常检查。
func playbackBeacon(r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/playback/")
	if !ok || r.Method != http.MethodPost {
		return false
	}
	sid, action, ok := strings.Cut(rest, "/")
	return ok && len(sid) == 32 && (action == "progress" || action == "stop")
}

func csrfAllowed(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	if r.Header.Get("X-Requested-With") != "CineSail" && !playbackBeacon(r) {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	client := Client(r)
	return parsed.Scheme == client.Proto && strings.EqualFold(parsed.Host, client.Host)
}

func requestLogPath(path string) string {
	if path == "/api/playback/start" {
		return path
	}
	for _, prefix := range []string{"/api/playback/", "/api/stream/", "/api/console/playback/", "/api/wall/"} {
		if rest, ok := strings.CutPrefix(path, prefix); ok {
			if _, action, found := strings.Cut(rest, "/"); found {
				return prefix + ":id/" + action
			}
			return prefix + ":id"
		}
	}
	return path
}

// Security 是统一入口；仅文本响应压缩，日志不包含查询参数、Cookie 或正文。
func Security(next http.Handler, trustedProxies func() []string, inlineHashes []string) http.Handler {
	scripts := "script-src 'self'"
	for _, hash := range inlineHashes {
		scripts += " 'sha256-" + hash + "'"
	}
	csp := "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob: https: http:; connect-src 'self' https: http:; style-src 'self' 'unsafe-inline'; " + scripts
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		record := &responseRecord{ResponseWriter: w}
		var list []string
		if trustedProxies != nil {
			list = trustedProxies()
		}
		info := IdentifyClient(r, list)
		r = r.WithContext(context.WithValue(r.Context(), clientKey{}, info))
		defer func() {
			if value := recover(); value != nil {
				slog.Error("request panic", "type", fmt.Sprintf("%T", value))
				if record.status == 0 {
					WriteError(record, 500, "internal", "internal server error")
				}
			}
			slog.Info("http request", "method", r.Method, "path", requestLogPath(r.URL.Path), "ip", info.IP, "status", record.status, "bytes", record.bytes, "duration", time.Since(start))
		}()
		h := record.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Content-Security-Policy", csp)
		if info.Proto == "https" {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if !csrfAllowed(r) {
			WriteError(record, 403, "csrf", "request origin rejected")
			return
		}
		compressed := &compressedResponse{ResponseWriter: record, encoding: acceptedEncoding(r.Header.Get("Accept-Encoding")), method: r.Method}
		defer compressed.close()
		next.ServeHTTP(compressed, r)
		compressed.start(nil)
	})
}

type responseRecord struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *responseRecord) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *responseRecord) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *responseRecord) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	n, err := w.ResponseWriter.Write(data)
	w.bytes += n
	return n, err
}

func acceptedEncoding(header string) string {
	quality := map[string]float64{}
	for _, item := range strings.Split(header, ",") {
		parts := strings.Split(item, ";")
		name := strings.ToLower(strings.TrimSpace(parts[0]))
		q := 1.0
		for _, option := range parts[1:] {
			if rawQ, ok := strings.CutPrefix(strings.TrimSpace(option), "q="); ok {
				value, err := strconv.ParseFloat(rawQ, 64)
				if err != nil || value < 0 || value > 1 {
					q = 0
				} else {
					q = value
				}
			}
		}
		quality[name] = q
	}
	br, brOK := quality["br"]
	gz, gzipOK := quality["gzip"]
	if wildcard, ok := quality["*"]; ok {
		if !brOK {
			br = wildcard
		}
		if !gzipOK {
			gz = wildcard
		}
	}
	if br > 0 && br >= gz {
		return "br"
	}
	if gz > 0 {
		return "gzip"
	}
	return ""
}

type compressedResponse struct {
	http.ResponseWriter
	encoding, method string
	status           int
	writer           io.WriteCloser
	started          bool
}

func (w *compressedResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *compressedResponse) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	if w.Header().Get("Content-Type") != "" || status == http.StatusNoContent || status == http.StatusNotModified {
		w.start(nil)
	}
}
func (w *compressedResponse) start(data []byte) {
	if w.started {
		return
	}
	w.started = true
	if w.status == 0 {
		w.status = http.StatusOK
	}
	h := w.Header()
	content := h.Get("Content-Type")
	if content == "" && len(data) > 0 {
		content = http.DetectContentType(data)
		h.Set("Content-Type", content)
	}
	if w.shouldCompress(content) {
		h.Add("Vary", "Accept-Encoding")
		if w.encoding != "" {
			h.Set("Content-Encoding", w.encoding)
			h.Del("Content-Length")
			if w.encoding == "br" {
				w.writer = brotli.NewWriterLevel(w.ResponseWriter, 4)
			} else {
				w.writer = gzip.NewWriter(w.ResponseWriter)
			}
		}
	}
	w.ResponseWriter.WriteHeader(w.status)
}

func (w *compressedResponse) shouldCompress(content string) bool {
	if !isCompressibleType(content) || w.method == http.MethodHead {
		return false
	}
	switch w.status {
	case http.StatusNoContent, http.StatusNotModified, http.StatusPartialContent:
		return false
	}
	h := w.Header()
	return h.Get("Content-Range") == "" && h.Get("Content-Encoding") == ""
}

func isCompressibleType(content string) bool {
	if content == "text/event-stream" {
		return false
	}
	if strings.HasPrefix(content, "image/") || strings.HasPrefix(content, "video/") || strings.HasPrefix(content, "audio/") {
		return false
	}
	return strings.HasPrefix(content, "text/") ||
		strings.Contains(content, "json") ||
		strings.Contains(content, "javascript") ||
		strings.Contains(content, "xml")
}
func (w *compressedResponse) Write(data []byte) (int, error) {
	w.start(data)
	if w.writer != nil {
		return w.writer.Write(data)
	}
	return w.ResponseWriter.Write(data)
}
func (w *compressedResponse) Flush() {
	w.start(nil)
	if flusher, ok := w.writer.(interface{ Flush() error }); ok {
		_ = flusher.Flush()
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}
func (w *compressedResponse) close() {
	if w.writer != nil {
		_ = w.writer.Close()
	}
}

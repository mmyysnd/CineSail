package playback

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// 代理中继的时间与缓冲规则，见 docs/07-playback.md 5.5。
const (
	upstreamDial     = 10 * time.Second
	upstreamHeaders  = 20 * time.Second
	upstreamIdle     = 60 * time.Second
	upstreamRedirect = 5
	relayBuffer      = 64 << 10
)

// newUpstream 是访问远端片源用的客户端：不带任何 Cookie，不解压内容，限制重定向次数。
func newUpstream() *http.Client {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: upstreamDial, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   upstreamDial,
		ResponseHeaderTimeout: upstreamHeaders,
		IdleConnTimeout:       upstreamIdle,
		MaxIdleConnsPerHost:   4,
		DisableCompression:    true,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > upstreamRedirect {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
}

// ServeFile 把会话对应的本地文件交给浏览器，支持按范围读取。文件由会话决定，请求里的任何参数都不影响它。
func (s *Service) ServeFile(w http.ResponseWriter, r *http.Request, owner Owner, id string) error {
	src, err := s.touch(owner, id)
	if err != nil {
		return err
	}
	if src.remote || src.path == "" {
		return sessionNotFound()
	}
	file, err := os.Open(src.path)
	if err != nil {
		return playError(404, "source_missing", "media file is missing or unreadable")
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		return playError(404, "source_missing", "media file is missing or unreadable")
	}
	h := w.Header()
	h.Set("Content-Type", src.contentType)
	h.Set("Cache-Control", "private, no-cache")
	if src.fingerprint != "" && !strings.ContainsAny(src.fingerprint, "\"\r\n") {
		h.Set("ETag", `"`+src.fingerprint+`"`)
	}
	http.ServeContent(w, r, "", stat.ModTime(), file)
	return nil
}

// ServeProxy 由服务器代为读取会话对应的远端地址。地址只来自会话（即服务端保存的 .strm），
// 请求里的路径、查询参数与请求头都不能改变它；浏览器始终只看得到站内地址。
func (s *Service) ServeProxy(w http.ResponseWriter, r *http.Request, owner Owner, id string) error {
	src, err := s.touch(owner, id)
	if err != nil {
		return err
	}
	if !src.remote || !src.proxied || src.target == "" {
		return sessionNotFound()
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	method := http.MethodGet
	if r.Method == http.MethodHead {
		method = http.MethodHead
	}
	req, err := http.NewRequestWithContext(ctx, method, src.target, nil)
	if err != nil {
		return s.unreachable(id, "remote address is not usable")
	}
	for _, name := range []string{"Range", "If-Range"} {
		if value := r.Header.Get(name); value != "" {
			req.Header.Set(name, value)
		}
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := s.upstream.Do(req)
	if err != nil {
		if r.Context().Err() != nil {
			// 浏览器自己断开了（拖动、离开页面）：不是片源的问题。
			return nil
		}
		return s.unreachable(id, "remote source did not respond")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusPartialContent, http.StatusRequestedRangeNotSatisfiable:
	default:
		return s.unreachable(id, "remote source answered "+resp.Status)
	}
	h := w.Header()
	for _, name := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if value := resp.Header.Get(name); value != "" {
			h.Set(name, value)
		}
	}
	kind := resp.Header.Get("Content-Type")
	// 不少网盘服务把视频标成"未知的二进制内容"：这时用按片源容器得出的类型，浏览器才肯播放。
	if generic := kind == "" || strings.HasPrefix(kind, "application/octet-stream") || strings.HasPrefix(kind, "binary/"); generic && strings.HasPrefix(src.contentType, "video/") {
		kind = src.contentType
	}
	if kind == "" {
		kind = "application/octet-stream"
	}
	h.Set("Content-Type", kind)
	h.Set("Cache-Control", "private, no-cache")
	w.WriteHeader(resp.StatusCode)
	if method == http.MethodHead {
		return nil
	}

	// 流式转发：固定大小的缓冲，不落盘。上游超过空闲时限不出数据就断开；
	// 浏览器暂停时写不出去不算上游空闲，所以只给"读"计时。
	buffer := make([]byte, relayBuffer)
	idle := time.AfterFunc(upstreamIdle, cancel)
	defer idle.Stop()
	for {
		idle.Reset(upstreamIdle)
		n, readErr := resp.Body.Read(buffer)
		idle.Stop()
		if n > 0 {
			if _, err := w.Write(buffer[:n]); err != nil {
				return nil
			}
		}
		if readErr != nil {
			if readErr != io.EOF && r.Context().Err() == nil {
				s.note(id, "remote source stopped sending data")
			}
			return nil
		}
	}
}

// unreachable 把远端出的问题记在会话上，并返回对应的错误。
func (s *Service) unreachable(id, reason string) error {
	s.note(id, reason)
	return playError(502, "source_unreachable", reason)
}

// note 在会话上记下最近一次远端出的问题，供后台"正在播放"显示；日志里不写远端地址。
func (s *Service) note(id, reason string) {
	s.mu.Lock()
	if sess := s.sessions[id]; sess != nil {
		sess.failure = reason
	}
	s.mu.Unlock()
	slog.Warn("proxy relay", "reason", reason)
}

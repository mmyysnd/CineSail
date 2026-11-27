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
func (s *Service) ServeFile(w http.ResponseWriter, r *http.Request, owner Owner, id string) (failure error) {
	src, err := s.touch(owner, id)
	if err != nil {
		return err
	}
	if src.remote || src.path == "" || src.job != nil {
		return sessionNotFound()
	}
	defer func() { s.recordStreamError(id, src.revision, failure) }()
	file, err := os.Open(src.path)
	if err != nil {
		return playError(404, "source_missing", "media file is missing or unreadable")
	}
	defer file.Close()
	ctx, cancel := src.requestContext(r.Context())
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = file.Close() })
	defer stop()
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

func (src source) localError() error {
	if !src.remote && src.path != "" {
		if info, err := os.Stat(src.path); err != nil || !info.Mode().IsRegular() {
			return playError(404, "source_missing", "media file is missing or unreadable")
		}
	}
	return nil
}

// ServeProxy 由服务器代为读取会话对应的远端地址。地址只来自会话（即服务端保存的 .strm），
// 请求里的路径、查询参数与请求头都不能改变它；浏览器始终只看得到站内地址。
func (s *Service) ServeProxy(w http.ResponseWriter, r *http.Request, owner Owner, id string) error {
	src, err := s.touch(owner, id)
	if err != nil {
		return err
	}
	if !src.remote || !src.proxied || src.hls || src.target == "" || src.job != nil {
		return sessionNotFound()
	}
	return s.relay(w, r, id, src, src.target, false, false)
}

func (s *Service) relay(w http.ResponseWriter, r *http.Request, id string, src source, target string, playlist, detectPlaylist bool) (failure error) {
	defer func() { s.recordStreamError(id, src.revision, failure) }()
	ctx, cancel := src.requestContext(r.Context())
	defer cancel()
	method := http.MethodGet
	if r.Method == http.MethodHead {
		method = http.MethodHead
	}
	if playlist {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return playError(502, "source_unreachable", "remote address is not usable")
	}
	for _, name := range []string{"Range", "If-Range"} {
		if value := r.Header.Get(name); !playlist && value != "" {
			req.Header.Set(name, value)
		}
	}
	req.Header.Set("Accept-Encoding", "identity")
	src.applyHeaders(req)
	resp, err := s.upstream.Do(req)
	// 解析出的地址被上游拒绝：多半是过期了，重新解析一次再试。
	if err == nil && src.origin != nil && target == src.target && expiredStatus(resp.StatusCode) {
		if next, ok := s.reresolve(ctx, id, src); ok {
			_ = resp.Body.Close()
			src, target = next, next.target
			req, err = http.NewRequestWithContext(ctx, method, target, nil)
			if err != nil {
				return playError(502, "source_unreachable", "remote address is not usable")
			}
			for _, name := range []string{"Range", "If-Range"} {
				if value := r.Header.Get(name); !playlist && value != "" {
					req.Header.Set(name, value)
				}
			}
			req.Header.Set("Accept-Encoding", "identity")
			src.applyHeaders(req)
			resp, err = s.upstream.Do(req)
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			// 浏览器自己断开了（拖动、离开页面）：不是片源的问题。
			return nil
		}
		return playError(502, "source_unreachable", "remote source did not respond")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusPartialContent, http.StatusRequestedRangeNotSatisfiable:
	default:
		return playError(502, "source_unreachable", "remote source returned an error")
	}
	if playlist || detectPlaylist && strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "mpegurl") {
		if resp.StatusCode != http.StatusOK {
			return playError(502, "source_unreachable", "incomplete remote playlist")
		}
		deadline := time.AfterFunc(upstreamHeaders, cancel)
		defer deadline.Stop()
		return s.writePlaylist(w, r, id, src, resp)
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
				s.recordStreamError(id, src.revision, playError(502, "source_unreachable", "remote source stopped sending data"))
				slog.Warn("remote source stopped sending data")
			}
			return nil
		}
	}
}

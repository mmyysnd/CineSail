package plugin

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// 插件联网的防护：只能访问清单声明的主机；内网、本机、链路本地地址默认不可达；
// 每一次重定向都重新检查；并且在真正建立连接时按实际 IP 再检查一次，
// 所以"域名解析到内网地址"也过不去。

const (
	maxResponseBytes = 10 << 20
	maxRedirects     = 5
	defaultFetchWait = 15 * time.Second
	maxFetchWait     = 30 * time.Second
)

var blockedPrefixes = func() []netip.Prefix {
	list := []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "64:ff9b::/96", "2001:db8::/32"}
	out := make([]netip.Prefix, 0, len(list))
	for _, cidr := range list {
		out = append(out, netip.MustParsePrefix(cidr))
	}
	return out
}()

// publicAddress 判断一个 IP 是不是公网地址。
func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	for _, prefix := range blockedPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

type privateKey struct{}

// netError 是联网被拒绝或失败的原因，code 即 plugin-spec 第 13 节的错误代码。
type netError struct{ code, message string }

func (e *netError) Error() string { return e.message }

var errPrivateAddress = &netError{"E_PERMISSION", "the address is on a private network"}

func guardedTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	// ControlContext 在每一次真正的连接建立前执行，拿到的是解析之后的 IP。
	dialer.ControlContext = func(ctx context.Context, _, address string, _ syscall.RawConn) error {
		if allowed, _ := ctx.Value(privateKey{}).(bool); allowed {
			return nil
		}
		addrPort, err := netip.ParseAddrPort(address)
		if err != nil || !publicAddress(addrPort.Addr()) {
			return errPrivateAddress
		}
		return nil
	}
	return &http.Transport{
		// 不走系统代理：经过代理的话，上面检查到的只是代理的地址。
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: maxFetchWait,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       60 * time.Second,
		DisableCompression:    true,
	}
}

// configuredHost 从管理员填写的配置项里取出主机名（没写协议时按 http:// 补齐）。
func configuredHost(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

// allowance 判断一个地址是否在插件的联网许可之内，并说明它是否可以是内网地址
// （只有管理员亲手填进配置项的地址可以）。
func (u *unit) allowance(target *url.URL) (allowed, private bool) {
	if target.Scheme != "http" && target.Scheme != "https" {
		return false, false
	}
	host := strings.ToLower(strings.TrimSuffix(target.Hostname(), "."))
	if host == "" || target.User != nil {
		return false, false
	}
	for _, rule := range u.manifest.Permissions.Network {
		if key, ok := strings.CutPrefix(rule, "config:"); ok {
			value, _ := u.config[key].(string)
			if configured := configuredHost(value); configured != "" && strings.EqualFold(strings.TrimSuffix(configured, "."), host) {
				return true, true
			}
			continue
		}
		if rule == "*" || hostMatches(rule, host) {
			allowed = true
		}
	}
	return allowed, false
}

type fetchOptions struct {
	Method   string
	Headers  map[string]string
	Body     io.Reader
	Timeout  time.Duration
	Manual   bool
	MaxBytes int64
}

type fetchResult struct {
	Status  int
	URL     string
	Headers map[string]string
	Body    []byte
}

// fetch 在插件的联网许可之内发出一次请求。
func (u *unit) fetch(ctx context.Context, rawURL string, opts fetchOptions) (*fetchResult, error) {
	target, err := url.Parse(rawURL)
	if err != nil {
		return nil, &netError{"E_INVALID", "the address is not valid"}
	}
	allowed, private := u.allowance(target)
	if !allowed {
		return nil, &netError{"E_PERMISSION", "host is not declared in permissions.network: " + target.Hostname()}
	}
	// 写成 IP 的地址不必等到连接时才知道是不是内网。
	if ip, err := netip.ParseAddr(target.Hostname()); err == nil && !private && !publicAddress(ip) {
		return nil, errPrivateAddress
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultFetchWait
	}
	opts.Timeout = min(opts.Timeout, maxFetchWait)
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = maxResponseBytes
	}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	// 许可随每一跳变化：重定向到另一个主机时重新判断它能不能是内网地址。
	ctx = context.WithValue(ctx, privateKey{}, private)
	req, err := http.NewRequestWithContext(ctx, opts.Method, target.String(), opts.Body)
	if err != nil {
		return nil, &netError{"E_INVALID", "the request is not valid"}
	}
	req.Header.Set("User-Agent", "CineSail/"+u.host.version+" ("+u.id+")")
	req.Header.Set("Accept-Encoding", "gzip")
	for name, value := range opts.Headers {
		if strings.EqualFold(name, "Host") {
			continue
		}
		req.Header.Set(name, value)
	}
	var denied error
	client := &http.Client{Transport: u.host.transport, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if opts.Manual {
			return http.ErrUseLastResponse
		}
		if len(via) > maxRedirects {
			denied = &netError{"E_NETWORK", "too many redirects"}
			return denied
		}
		ok, nextPrivate := u.allowance(next.URL)
		if !ok {
			denied = &netError{"E_PERMISSION", "redirected to a host that is not declared in permissions.network: " + next.URL.Hostname()}
			return denied
		}
		if ip, err := netip.ParseAddr(next.URL.Hostname()); err == nil && !nextPrivate && !publicAddress(ip) {
			denied = errPrivateAddress
			return denied
		}
		*next = *next.WithContext(context.WithValue(next.Context(), privateKey{}, nextPrivate))
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		var ne *netError
		switch {
		case denied != nil:
			return nil, denied
		case errors.As(err, &ne):
			return nil, ne
		case ctx.Err() != nil:
			return nil, &netError{"E_TIMEOUT", "the request timed out"}
		}
		return nil, &netError{"E_NETWORK", "the request failed: " + networkReason(err)}
	}
	defer resp.Body.Close()
	var body io.Reader = resp.Body
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") && opts.Method != http.MethodHead {
		unzipped, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, &netError{"E_NETWORK", "the response is not valid gzip"}
		}
		defer unzipped.Close()
		body = unzipped
	}
	data, err := io.ReadAll(io.LimitReader(body, opts.MaxBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, &netError{"E_TIMEOUT", "the request timed out"}
		}
		return nil, &netError{"E_NETWORK", "the response was cut short"}
	}
	if int64(len(data)) > opts.MaxBytes {
		return nil, &netError{"E_TOO_LARGE", "the response is too large"}
	}
	headers := map[string]string{}
	for name, values := range resp.Header {
		headers[strings.ToLower(name)] = strings.Join(values, ", ")
	}
	return &fetchResult{Status: resp.StatusCode, URL: resp.Request.URL.String(), Headers: headers, Body: data}, nil
}

// networkReason 给出不含地址细节的失败原因。
func networkReason(err error) string {
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return "host not found"
	}
	var op *net.OpError
	if errors.As(err, &op) {
		return op.Op + " failed"
	}
	return "connection error"
}

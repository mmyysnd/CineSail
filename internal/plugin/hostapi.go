package plugin

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/dop251/goja"
)

// features 是接口版本 1 发布之后新增的能力名（plugin-spec 3.2）；目前没有。
var features = map[string]bool{}

func parseLocale(raw []byte) (map[string]string, error) {
	out := map[string]string{}
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// translate 取插件自己的文案：指定语言 → en → 键名本身。
func translate(locales map[string]map[string]string, locale, key string, params map[string]any) string {
	text, ok := locales[locale][key]
	if !ok {
		if base, _, found := strings.Cut(locale, "-"); found {
			text, ok = locales[base][key]
		}
	}
	if !ok {
		text, ok = locales["en"][key]
	}
	if !ok {
		return key
	}
	for name, value := range params {
		text = strings.ReplaceAll(text, "{"+name+"}", fmt.Sprint(value))
	}
	return text
}

func hasher(inst *instance, algorithm string, allowMD5 bool) func() hash.Hash {
	switch algorithm {
	case "md5":
		if allowMD5 {
			return md5.New
		}
	case "sha1":
		return sha1.New
	case "sha256":
		return sha256.New
	case "sha512":
		return sha512.New
	}
	inst.throw("E_INVALID", "unsupported algorithm")
	return nil
}

func encodeDigest(inst *instance, sum []byte, encoding string) string {
	switch encoding {
	case "", "hex":
		return hex.EncodeToString(sum)
	case "base64":
		return base64.StdEncoding.EncodeToString(sum)
	}
	inst.throw("E_INVALID", "unsupported encoding")
	return ""
}

func argString(call goja.FunctionCall, index int) string {
	value := call.Argument(index)
	if goja.IsUndefined(value) || goja.IsNull(value) {
		return ""
	}
	return value.String()
}

// log 写入主程序日志，每个插件每分钟最多 120 条。
func (u *unit) log(level slog.Level, parts []string) {
	now := time.Now()
	u.mu.Lock()
	keep := u.logs[:0]
	for _, at := range u.logs {
		if now.Sub(at) < time.Minute {
			keep = append(keep, at)
		}
	}
	u.logs = keep
	if len(u.logs) >= 120 {
		u.mu.Unlock()
		return
	}
	u.logs = append(u.logs, now)
	u.mu.Unlock()
	message := strings.Join(parts, " ")
	if len(message) > 2000 {
		message = message[:2000]
	}
	// 开发目录里的插件日志完整输出，不受主程序日志级别影响。
	if u.dev && level < slog.LevelInfo {
		level = slog.LevelInfo
	}
	slog.Log(u.ctx, level, message, "plugin", u.id)
}

// hostAPI 建立全局对象 cs 与 console。
func (inst *instance) hostAPI() (*goja.Object, *goja.Object) {
	vm, u := inst.vm, inst.u
	cs := vm.NewObject()
	set := func(obj *goja.Object, name string, value any) { _ = obj.Set(name, value) }
	object := func(parent *goja.Object, name string) *goja.Object {
		child := vm.NewObject()
		set(parent, name, child)
		return child
	}
	ctx := func() *invocation {
		if inst.now == nil {
			inst.throw("E_INVALID", "host functions can only be used during a call")
		}
		return inst.now
	}

	set(cs, "apiVersion", u.manifest.APIVersion)
	set(object(cs, "app"), "version", u.host.version)
	plug := object(cs, "plugin")
	set(plug, "id", u.id)
	set(plug, "version", u.manifest.Version)
	set(cs, "locale", u.host.locale())
	set(object(cs, "host"), "has", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(features[argString(call, 0)])
	})

	// 日志
	logger := object(cs, "log")
	console := vm.NewObject()
	logAt := func(level slog.Level) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			parts := make([]string, 0, len(call.Arguments))
			for _, arg := range call.Arguments {
				if obj, ok := arg.(*goja.Object); ok {
					if _, isFn := goja.AssertFunction(obj); !isFn {
						if text, err := inst.stringify(goja.Undefined(), arg); err == nil && !goja.IsUndefined(text) {
							parts = append(parts, text.String())
							continue
						}
					}
				}
				parts = append(parts, arg.String())
			}
			u.log(level, parts)
			return goja.Undefined()
		}
	}
	set(logger, "debug", logAt(slog.LevelDebug))
	set(logger, "info", logAt(slog.LevelInfo))
	set(logger, "warn", logAt(slog.LevelWarn))
	set(logger, "error", logAt(slog.LevelError))
	set(console, "debug", logAt(slog.LevelDebug))
	set(console, "log", logAt(slog.LevelInfo))
	set(console, "info", logAt(slog.LevelInfo))
	set(console, "warn", logAt(slog.LevelWarn))
	set(console, "error", logAt(slog.LevelError))

	// 配置
	config := object(cs, "config")
	set(config, "get", func(call goja.FunctionCall) goja.Value {
		value, ok := u.config[argString(call, 0)]
		if !ok {
			return goja.Undefined()
		}
		return vm.ToValue(value)
	})
	set(config, "all", func(goja.FunctionCall) goja.Value { return inst.json(u.config) })

	// 网络
	set(object(cs, "http"), "fetch", func(call goja.FunctionCall) goja.Value { return inst.httpFetch(ctx(), call) })

	// 存储
	checkKey := func(key string) string {
		if key == "" || len([]rune(key)) > 128 {
			inst.throw("E_INVALID", "storage keys must be 1-128 characters")
		}
		return key
	}
	read := func(space string) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			value, ok, err := u.host.storageGet(ctx().ctx, u.id, space+checkKey(argString(call, 0)))
			if err != nil {
				inst.throw("E_INVALID", "storage is unavailable")
			}
			if !ok {
				return goja.Undefined()
			}
			out, err := inst.parse(goja.Undefined(), vm.ToValue(value))
			if err != nil {
				return goja.Undefined()
			}
			return out
		}
	}
	write := func(space string, withTTL bool) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			key := space + checkKey(argString(call, 0))
			text := inst.text(call.Argument(1))
			if text == "" {
				inst.throw("E_INVALID", "the value must be serializable as JSON")
			}
			var expires int64
			if withTTL {
				ttl := call.Argument(2).ToFloat()
				if !(ttl > 0) || ttl > 10*365*86400 {
					inst.throw("E_INVALID", "ttlSeconds must be a positive number")
				}
				expires = time.Now().Unix() + int64(ttl)
				if expires <= time.Now().Unix() {
					expires = time.Now().Unix() + 1
				}
			}
			if err := u.host.storageSet(ctx().ctx, u.id, key, text, expires); err != nil {
				var se *storageError
				if errors.As(err, &se) {
					inst.throw(se.code, "%s", se.message)
				}
				inst.throw("E_INVALID", "storage is unavailable")
			}
			return goja.Undefined()
		}
	}
	remove := func(space string) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			if err := u.host.storageDelete(ctx().ctx, u.id, space+checkKey(argString(call, 0))); err != nil {
				inst.throw("E_INVALID", "storage is unavailable")
			}
			return goja.Undefined()
		}
	}
	storage := object(cs, "storage")
	set(storage, "get", read("s:"))
	set(storage, "set", write("s:", false))
	set(storage, "delete", remove("s:"))
	set(storage, "keys", func(call goja.FunctionCall) goja.Value {
		keys, err := u.host.storageKeys(ctx().ctx, u.id, "s:"+argString(call, 0))
		if err != nil {
			inst.throw("E_INVALID", "storage is unavailable")
		}
		return inst.json(keys)
	})
	cache := object(cs, "cache")
	set(cache, "get", read("c:"))
	set(cache, "set", write("c:", true))
	set(cache, "delete", remove("c:"))

	// 工具
	util := object(cs, "util")
	set(util, "hash", func(call goja.FunctionCall) goja.Value {
		h := hasher(inst, argString(call, 0), true)()
		h.Write([]byte(argString(call, 1)))
		return vm.ToValue(encodeDigest(inst, h.Sum(nil), argString(call, 2)))
	})
	set(util, "hmac", func(call goja.FunctionCall) goja.Value {
		h := hmac.New(hasher(inst, argString(call, 0), false), []byte(argString(call, 1)))
		h.Write([]byte(argString(call, 2)))
		return vm.ToValue(encodeDigest(inst, h.Sum(nil), argString(call, 3)))
	})
	set(util, "base64Encode", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(base64.StdEncoding.EncodeToString([]byte(argString(call, 0))))
	})
	set(util, "base64Decode", func(call goja.FunctionCall) goja.Value {
		text := strings.TrimSpace(argString(call, 0))
		raw, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			if raw, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(text, "=")); err != nil {
				if raw, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(text, "=")); err != nil {
					inst.throw("E_INVALID", "the data is not valid base64")
				}
			}
		}
		return vm.ToValue(string(raw))
	})
	set(util, "randomHex", func(call goja.FunctionCall) goja.Value {
		n := call.Argument(0).ToInteger()
		if n < 1 || n > 1024 {
			inst.throw("E_INVALID", "bytes must be between 1 and 1024")
		}
		raw := make([]byte, n)
		_, _ = rand.Read(raw)
		return vm.ToValue(hex.EncodeToString(raw))
	})
	set(util, "uuid", func(goja.FunctionCall) goja.Value {
		var raw [16]byte
		_, _ = rand.Read(raw[:])
		raw[6], raw[8] = raw[6]&0x0f|0x40, raw[8]&0x3f|0x80
		return vm.ToValue(fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]))
	})
	set(util, "now", func(goja.FunctionCall) goja.Value { return vm.ToValue(time.Now().UnixMilli()) })
	set(util, "sleep", func(call goja.FunctionCall) goja.Value {
		ms := call.Argument(0).ToInteger()
		if ms <= 0 {
			return goja.Undefined()
		}
		timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx().ctx.Done():
			inst.throw("E_TIMEOUT", "the call ran out of time")
		}
		return goja.Undefined()
	})
	set(util, "parseXml", func(call goja.FunctionCall) goja.Value {
		node, err := parseXML(argString(call, 0))
		if err != nil {
			inst.throw("E_PARSE", "the text is not valid XML")
		}
		return inst.json(node)
	})

	// 文案
	set(object(cs, "i18n"), "t", func(call goja.FunctionCall) goja.Value {
		params, _ := call.Argument(1).Export().(map[string]any)
		locale := argString(call, 2)
		if locale == "" {
			locale = u.host.locale()
		}
		return vm.ToValue(translate(u.locales, locale, argString(call, 0), params))
	})

	// 片库
	library := object(cs, "library")
	need := func() {
		if !u.manifest.Permissions.Library {
			inst.throw("E_PERMISSION", "the plugin did not declare the library permission")
		}
	}
	set(library, "getItem", func(call goja.FunctionCall) goja.Value {
		need()
		item, err := u.host.libraryItem(ctx().ctx, call.Argument(0).ToInteger())
		if err != nil {
			inst.throw("E_INVALID", "the library is unavailable")
		}
		if item == nil {
			return goja.Null()
		}
		return inst.json(item)
	})
	set(library, "listItems", func(call goja.FunctionCall) goja.Value {
		need()
		query := libraryQuery{}
		if raw := inst.text(call.Argument(0)); raw != "" {
			if err := json.Unmarshal([]byte(raw), &query); err != nil {
				inst.throw("E_INVALID", "the query is not valid")
			}
		}
		items, total, err := u.host.libraryList(ctx().ctx, query)
		if err != nil {
			var se *storageError
			if errors.As(err, &se) {
				inst.throw(se.code, "%s", se.message)
			}
			inst.throw("E_INVALID", "the library is unavailable")
		}
		return inst.json(map[string]any{"items": items, "total": total})
	})
	set(library, "refresh", func(call goja.FunctionCall) goja.Value {
		need()
		id := call.Argument(0).ToInteger()
		if id <= 0 {
			inst.throw("E_INVALID", "itemId must be a positive number")
		}
		if refresh := u.host.Refresh; refresh != nil {
			refresh(id)
		}
		return goja.Undefined()
	})
	return cs, console
}

// httpFetch 实现 cs.http.fetch。
func (inst *instance) httpFetch(now *invocation, call goja.FunctionCall) goja.Value {
	vm, u := inst.vm, inst.u
	if now.allowance == 0 {
		inst.throw("E_QUOTA", "network requests are not allowed here")
	}
	if now.allowance > 0 && now.requests >= now.allowance {
		inst.throw("E_QUOTA", "too many network requests in one call")
	}
	now.requests++
	var options struct {
		Method       string            `json:"method"`
		Headers      map[string]string `json:"headers"`
		Query        map[string]any    `json:"query"`
		Body         json.RawMessage   `json:"body"`
		Form         map[string]string `json:"form"`
		ResponseType string            `json:"responseType"`
		TimeoutMs    float64           `json:"timeoutMs"`
		Redirect     string            `json:"redirect"`
	}
	if raw := inst.text(call.Argument(1)); raw != "" {
		if err := json.Unmarshal([]byte(raw), &options); err != nil {
			inst.throw("E_INVALID", "fetch options are not valid")
		}
	}
	method := strings.ToUpper(options.Method)
	if method == "" {
		method = http.MethodGet
	}
	if !containsString([]string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"}, method) {
		inst.throw("E_INVALID", "unsupported method")
	}
	if !containsString([]string{"", "text", "json", "base64"}, options.ResponseType) || !containsString([]string{"", "follow", "manual"}, options.Redirect) {
		inst.throw("E_INVALID", "fetch options are not valid")
	}
	target, err := url.Parse(argString(call, 0))
	if err != nil {
		inst.throw("E_INVALID", "the address is not valid")
	}
	if len(options.Query) > 0 {
		query := target.Query()
		for name, value := range options.Query {
			if value != nil {
				query.Set(name, fmt.Sprint(value))
			}
		}
		target.RawQuery = query.Encode()
	}
	opts := fetchOptions{Method: method, Headers: map[string]string{}, Manual: options.Redirect == "manual", Timeout: time.Duration(options.TimeoutMs) * time.Millisecond}
	hasBody := len(options.Body) > 0 && string(options.Body) != "null"
	switch {
	case hasBody && len(options.Form) > 0:
		inst.throw("E_INVALID", "body and form cannot be used together")
	case len(options.Form) > 0:
		form := url.Values{}
		for name, value := range options.Form {
			form.Set(name, value)
		}
		opts.Body = strings.NewReader(form.Encode())
		opts.Headers["Content-Type"] = "application/x-www-form-urlencoded"
	case hasBody:
		var text string
		if json.Unmarshal(options.Body, &text) == nil {
			opts.Body = strings.NewReader(text)
		} else {
			opts.Body = bytes.NewReader(options.Body)
			opts.Headers["Content-Type"] = "application/json"
		}
	}
	for name, value := range options.Headers {
		for existing := range opts.Headers {
			if strings.EqualFold(existing, name) {
				delete(opts.Headers, existing)
			}
		}
		opts.Headers[name] = value
	}
	result, err := u.fetch(now.ctx, target.String(), opts)
	if err != nil {
		var ne *netError
		if errors.As(err, &ne) {
			inst.throw(ne.code, "%s", ne.message)
		}
		inst.throw("E_NETWORK", "the request failed")
	}
	out := vm.NewObject()
	_ = out.Set("status", result.Status)
	_ = out.Set("ok", result.Status >= 200 && result.Status <= 299)
	_ = out.Set("url", result.URL)
	_ = out.Set("headers", inst.json(result.Headers))
	switch options.ResponseType {
	case "json":
		body, err := inst.parse(goja.Undefined(), vm.ToValue(string(bytes.TrimPrefix(result.Body, []byte("\xef\xbb\xbf")))))
		if err != nil {
			inst.throw("E_PARSE", "the response is not valid JSON")
		}
		_ = out.Set("body", body)
	case "base64":
		_ = out.Set("body", base64.StdEncoding.EncodeToString(result.Body))
	default:
		_ = out.Set("body", string(result.Body))
	}
	return out
}

// xmlNode 是 cs.util.parseXml 返回的简单对象。
type xmlNode struct {
	Tag      string            `json:"tag"`
	Attrs    map[string]string `json:"attrs"`
	Children []*xmlNode        `json:"children"`
	Text     string            `json:"text"`
}

func parseXML(text string) (*xmlNode, error) {
	decoder := xml.NewDecoder(strings.NewReader(text))
	decoder.Strict = false
	var root *xmlNode
	stack := []*xmlNode{}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			if len(stack) >= 200 {
				return nil, errors.New("too deep")
			}
			node := &xmlNode{Tag: t.Name.Local, Attrs: map[string]string{}, Children: []*xmlNode{}}
			for _, attr := range t.Attr {
				node.Attrs[attr.Name.Local] = attr.Value
			}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, node)
			} else if root == nil {
				root = node
			}
			stack = append(stack, node)
		case xml.EndElement:
			if len(stack) > 0 {
				node := stack[len(stack)-1]
				node.Text = strings.TrimSpace(node.Text)
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].Text += string(t)
			}
		}
	}
	if root == nil || len(stack) != 0 {
		return nil, errors.New("no root element")
	}
	return root, nil
}

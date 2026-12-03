package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// 运行限制，见 plugin-spec 6.4。
const (
	maxInstances   = 4
	maxCallStack   = 2000
	maxTransfer    = 4 << 20
	maxHTTPPerCall = 32
	loadTimeout    = 5 * time.Second
)

// 各类调用的时限。
var callTimeouts = map[string]time.Duration{
	Analyzer: 2 * time.Second, Resolver: 15 * time.Second,
	MetadataX: 20 * time.Second, Artwork: 20 * time.Second, Subtitles: 20 * time.Second,
	"events": 10 * time.Second, "rpc": 10 * time.Second, "validateConfig": 15 * time.Second,
	Task: 10 * time.Minute,
}

// CallError 是一次插件调用失败的原因。
type CallError struct {
	// Code 取 timeout / busy / exception / too_large / unavailable / stopped。
	Code    string
	Message string
}

func (e *CallError) Error() string { return e.Message }

func callError(code, format string, args ...any) *CallError {
	return &CallError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// ErrUnavailable 表示插件此刻不在运行（没安装、已停用、需要配置、出错）。
var ErrUnavailable = &CallError{Code: "unavailable", Message: "plugin is not running"}

func wrapModule(source string) string {
	return "(function (module, exports, cs, console) {" + source + "\n})"
}

// unit 是一个已启用插件的运行状态：代码、配置与一小组可复用的运行实例。
// 配置或文件变化时整个替换，旧的 unit 随即作废。
type unit struct {
	host     *Manager
	id       string
	manifest *Manifest
	program  *goja.Program
	locales  map[string]map[string]string
	config   map[string]any
	secrets  []string
	dev      bool
	sem      chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc

	mu      sync.Mutex
	idle    []*instance
	logs    []time.Time
	metaMu  sync.Mutex
	lastAsk time.Time
}

// invocation 是正在进行的一次调用，宿主函数据此判断时限与配额。
type invocation struct {
	ctx       context.Context
	kind      string
	requests  int
	allowance int
}

// instance 是一个互相独立的 JavaScript 运行实例。同一时间只有一次调用在用它。
type instance struct {
	u         *unit
	vm        *goja.Runtime
	exports   *goja.Object
	parse     goja.Callable
	stringify goja.Callable
	makeError goja.Callable
	now       *invocation
}

func newUnit(host *Manager, id string, manifest *Manifest, source []byte, locales map[string]map[string]string, config map[string]any, dev bool) (*unit, error) {
	u := &unit{host: host, id: id, manifest: manifest, locales: locales, config: config, dev: dev, sem: make(chan struct{}, maxInstances)}
	for _, field := range manifest.Config {
		secret, ok := config[field.Key].(string)
		if field.Type != "password" || !ok || secret == "" {
			continue
		}
		u.secrets = append(u.secrets, secret)
		var buffer bytes.Buffer
		encoder := json.NewEncoder(&buffer)
		encoder.SetEscapeHTML(false)
		if encoder.Encode(secret) == nil {
			encoded := strings.TrimSpace(buffer.String())
			if escaped := encoded[1 : len(encoded)-1]; escaped != secret {
				u.secrets = append(u.secrets, escaped)
			}
		}
	}
	u.ctx, u.cancel = context.WithCancel(context.Background())
	if manifest.NeedsServer() {
		program, err := goja.Compile(manifest.MainFile(), wrapModule(string(source)), false)
		if err != nil {
			return nil, callError("exception", "%s", firstLine(err.Error()))
		}
		u.program = program
	}
	return u, nil
}

var diagnosticURL = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s<>"']+`)

func (u *unit) diagnostic(text string, limit int) string {
	for _, secret := range u.secrets {
		if strings.Contains(text, secret) {
			return "[redacted]"
		}
	}
	text = diagnosticURL.ReplaceAllString(text, "[URL]")
	if len(text) > limit {
		text = strings.ToValidUTF8(text[:limit], "")
	}
	return text
}

// close 让这个 unit 上所有进行中的调用尽快结束，并丢掉全部实例。
func (u *unit) close() {
	u.cancel()
	u.mu.Lock()
	u.idle = nil
	u.mu.Unlock()
}

// throw 抛出带 code 的 Error（plugin-spec 第 13 节）。
func (inst *instance) throw(code, format string, args ...any) {
	value, err := inst.makeError(goja.Undefined(), inst.vm.ToValue(code), inst.vm.ToValue(fmt.Sprintf(format, args...)))
	if err != nil {
		panic(inst.vm.NewGoError(errors.New(code)))
	}
	panic(value)
}

// json 把 Go 的值变成插件里的普通对象。
func (inst *instance) json(value any) goja.Value {
	raw, err := json.Marshal(value)
	if err != nil {
		inst.throw("E_INVALID", "value cannot be represented as JSON")
	}
	out, err := inst.parse(goja.Undefined(), inst.vm.ToValue(string(raw)))
	if err != nil {
		inst.throw("E_INVALID", "value cannot be represented as JSON")
	}
	return out
}

// text 把插件里的值序列化成 JSON 文本；undefined 返回空串。
func (inst *instance) text(value goja.Value) string {
	if value == nil || goja.IsUndefined(value) {
		return ""
	}
	out, err := inst.stringify(goja.Undefined(), value)
	if err != nil {
		inst.throw("E_INVALID", "value cannot be serialized as JSON")
	}
	if goja.IsUndefined(out) {
		return ""
	}
	return out.String()
}

func (u *unit) newInstance() (*instance, error) {
	vm := goja.New()
	vm.SetMaxCallStackSize(maxCallStack)
	inst := &instance{u: u, vm: vm}
	helpers, err := vm.RunString(`({
		parse: JSON.parse, stringify: JSON.stringify,
		makeError: function (code, message) { var e = new Error(message); e.code = code; return e }
	})`)
	if err != nil {
		return nil, err
	}
	obj := helpers.ToObject(vm)
	inst.parse, _ = goja.AssertFunction(obj.Get("parse"))
	inst.stringify, _ = goja.AssertFunction(obj.Get("stringify"))
	inst.makeError, _ = goja.AssertFunction(obj.Get("makeError"))

	cs, console := inst.hostAPI()
	module := vm.NewObject()
	exports := vm.NewObject()
	_ = module.Set("exports", exports)
	inst.exports = exports
	if u.program == nil {
		return inst, nil
	}
	// 模块顶层代码也有时限：只应做定义，不做耗时操作。
	ctx, cancel := context.WithTimeout(u.ctx, loadTimeout)
	defer cancel()
	inst.now = &invocation{ctx: ctx, kind: "load", allowance: 0}
	stop := context.AfterFunc(ctx, func() { vm.Interrupt("timeout") })
	defer func() { stop(); vm.ClearInterrupt(); inst.now = nil }()
	wrapper, err := vm.RunProgram(u.program)
	if err != nil {
		return nil, inst.describe(err, ctx)
	}
	load, _ := goja.AssertFunction(wrapper)
	if _, err = load(goja.Undefined(), module, exports, cs, console); err != nil {
		return nil, inst.describe(err, ctx)
	}
	if final, ok := module.Get("exports").(*goja.Object); ok {
		inst.exports = final
	} else {
		return nil, callError("exception", "module.exports must be an object")
	}
	return inst, nil
}

// describe 把引擎返回的错误整理成面向管理员的说明。
func (inst *instance) describe(err error, ctx context.Context) *CallError {
	var interrupted *goja.InterruptedError
	var overflow *goja.StackOverflowError
	var exception *goja.Exception
	switch {
	case errors.As(err, &interrupted):
		if inst.u.ctx.Err() != nil {
			return callError("stopped", "the plugin was stopped")
		}
		if ctx != nil && errors.Is(ctx.Err(), context.Canceled) {
			return callError("stopped", "the call was cancelled")
		}
		return callError("timeout", "the call took too long and was interrupted")
	case errors.As(err, &overflow):
		return callError("exception", "call stack too deep")
	case errors.As(err, &exception):
		message := ""
		if obj, ok := exception.Value().(*goja.Object); ok {
			if m := obj.Get("message"); m != nil && !goja.IsUndefined(m) {
				message = m.String()
			}
		}
		if message == "" {
			message = exception.Value().String()
		}
		if inst.u.dev {
			message = strings.TrimSpace(exception.String())
		}
		return callError("exception", "%s", inst.u.diagnostic(message, 500))
	}
	return callError("exception", "%s", firstLine(err.Error()))
}

// lookup 沿着导出对象找一个函数，如 ["metadata","lookup"]。
func (inst *instance) lookup(path ...string) (goja.Callable, goja.Value, bool) {
	var holder goja.Value = inst.exports
	var current goja.Value = inst.exports
	for _, name := range path {
		obj, ok := current.(*goja.Object)
		if !ok {
			return nil, nil, false
		}
		holder, current = obj, obj.Get(name)
		if current == nil {
			return nil, nil, false
		}
	}
	fn, ok := goja.AssertFunction(current)
	return fn, holder, ok
}

func (u *unit) take() (*instance, error) {
	u.mu.Lock()
	if n := len(u.idle); n > 0 {
		inst := u.idle[n-1]
		u.idle = u.idle[:n-1]
		u.mu.Unlock()
		return inst, nil
	}
	u.mu.Unlock()
	return u.newInstance()
}

func (u *unit) give(inst *instance) {
	u.mu.Lock()
	if u.ctx.Err() == nil && len(u.idle) < maxInstances {
		u.idle = append(u.idle, inst)
	}
	u.mu.Unlock()
}

// argument 是一个需要在实例里现场构造的参数（例如带函数的对象）。
type argument func(inst *instance) goja.Value

// invoke 调用一个导出函数并返回其结果的 JSON；返回 null / undefined 时结果为 nil。
// 并发超过 4 个时排队，排队超过时限的一半即放弃。
func (u *unit) invoke(ctx context.Context, kind string, path []string, args ...any) (json.RawMessage, error) {
	timeout := callTimeouts[kind]
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	if u.program == nil {
		return nil, callError("exception", "the plugin has no server code")
	}
	queue := time.NewTimer(timeout / 2)
	select {
	case u.sem <- struct{}{}:
		queue.Stop()
	case <-queue.C:
		return nil, callError("busy", "the plugin is busy")
	case <-ctx.Done():
		queue.Stop()
		return nil, callError("stopped", "the call was cancelled")
	case <-u.ctx.Done():
		queue.Stop()
		return nil, callError("stopped", "the plugin was stopped")
	}
	defer func() { <-u.sem }()

	inst, err := u.take()
	if err != nil {
		var ce *CallError
		if errors.As(err, &ce) {
			return nil, ce
		}
		return nil, callError("exception", "%s", firstLine(err.Error()))
	}
	fn, this, ok := inst.lookup(path...)
	if !ok {
		u.give(inst)
		return nil, callError("exception", "%s is not exported as a function", strings.Join(path, "."))
	}

	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stopUnit := context.AfterFunc(u.ctx, cancel)
	defer stopUnit()
	allowance := maxHTTPPerCall
	if kind == Task {
		allowance = -1
	}
	inst.now = &invocation{ctx: callCtx, kind: kind, allowance: allowance}
	stop := context.AfterFunc(callCtx, func() { inst.vm.Interrupt("timeout") })
	reusable := false
	defer func() {
		stop()
		inst.vm.ClearInterrupt()
		inst.now = nil
		if reusable {
			u.give(inst)
		}
	}()

	var result json.RawMessage
	run := func() (err error) {
		// 宿主函数里的意外（不是插件抛出的错误）只算这一次调用失败。
		defer func() {
			if recover() != nil {
				err = callError("exception", "internal plugin error")
			}
		}()
		values := make([]goja.Value, 0, len(args))
		for _, arg := range args {
			if build, ok := arg.(argument); ok {
				values = append(values, build(inst))
				continue
			}
			raw, err := json.Marshal(arg)
			if err != nil {
				return callError("exception", "cannot encode arguments")
			}
			if len(raw) > maxTransfer {
				return callError("too_large", "arguments are larger than 4 MB")
			}
			value, err := inst.parse(goja.Undefined(), inst.vm.ToValue(string(raw)))
			if err != nil {
				return callError("exception", "cannot encode arguments")
			}
			values = append(values, value)
		}
		out, err := fn(this, values...)
		if err != nil {
			return err
		}
		if promise, ok := out.Export().(*goja.Promise); ok {
			switch promise.State() {
			case goja.PromiseStateRejected:
				reason := promise.Result()
				message := reason.String()
				if obj, ok := reason.(*goja.Object); ok {
					if m := obj.Get("message"); m != nil && !goja.IsUndefined(m) {
						message = m.String()
					}
				}
				return callError("exception", "%s", u.diagnostic(message, 500))
			case goja.PromiseStatePending:
				return callError("exception", "the returned promise never settles (there are no timers; host functions are synchronous)")
			}
			out = promise.Result()
		}
		if out == nil || goja.IsUndefined(out) || goja.IsNull(out) {
			return nil
		}
		text, err := inst.stringify(goja.Undefined(), out)
		if err != nil {
			return err
		}
		if goja.IsUndefined(text) {
			return nil
		}
		if len(text.String()) > maxTransfer {
			return callError("too_large", "the result is larger than 4 MB")
		}
		result = json.RawMessage(text.String())
		return nil
	}
	if err := run(); err != nil {
		var failure *CallError
		var ce *CallError
		if errors.As(err, &ce) {
			reusable = ce.Code == "too_large"
			failure = ce
		} else {
			failure = inst.describe(err, callCtx)
			// 抛出普通错误的实例可以继续用；被中断或栈溢出的丢弃重建。
			var exception *goja.Exception
			reusable = errors.As(err, &exception)
		}
		// 调用方中途取消了这次调用（比如这个分类的刮削被叫停）：插件里随之失败的联网请求
		// 不是它的故障，不记成"最近一次调用失败"，也不计入自动停用。
		if errors.Is(ctx.Err(), context.Canceled) {
			failure = callError("stopped", "the call was cancelled")
		}
		return nil, failure
	}
	reusable = true
	return result, nil
}

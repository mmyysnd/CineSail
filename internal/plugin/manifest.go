// Package plugin 是插件宿主：包校验、清单、运行时、宿主 API 与扩展点调度。协议见 docs/plugin-spec.md。
package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// APIVersion 是本程序实现的插件接口版本；MinAPIVersion 是仍然支持的最低版本。
const (
	APIVersion    = 1
	MinAPIVersion = 1
)

// 扩展点标识，见 docs/plugin-spec.md 1.1。
const (
	Analyzer  = "analyzer"
	MetadataX = "metadata"
	Artwork   = "artwork"
	Resolver  = "resolver"
	Subtitles = "subtitles"
	Task      = "task"
	Player    = "player"
)

var extensionPoints = []string{Analyzer, MetadataX, Artwork, Resolver, Subtitles, Task, Player}

// EventNames 是插件可以订阅的事件。
var EventNames = []string{"item.added", "item.removed", "scan.completed", "playback.started", "playback.stopped"}

var (
	idPattern     = regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9-]+)+$`)
	keyPattern    = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,47}$`)
	methodPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,63}$`)
	semverPattern = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(?:[-+][0-9A-Za-z.-]+)?$`)
	schemePattern = regexp.MustCompile(`^[a-z][a-z0-9+.-]{0,31}$`)
	hostPattern   = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	everyPattern  = regexp.MustCompile(`^(\d{1,4})(m|h|d)$`)
	clockPattern  = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)
	weeklyPattern = regexp.MustCompile(`^(sun|mon|tue|wed|thu|fri|sat) (([01]\d|2[0-3]):([0-5]\d))$`)
)

// ValidID 判断一个字符串是否符合插件标识的写法（plugin-spec 第 4 节）；不代表这个插件已安装。
func ValidID(id string) bool {
	return len(id) >= 3 && len(id) <= 64 && idPattern.MatchString(id)
}

// Text 是面向用户的文字：一个字符串，或按语言给出（必须含 en）。
type Text map[string]string

// UnmarshalJSON 接受字符串或 { "<语言>": "…" }。
func (t *Text) UnmarshalJSON(raw []byte) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '"' {
		var plain string
		if err := json.Unmarshal(raw, &plain); err != nil {
			return err
		}
		*t = Text{"": plain}
		return nil
	}
	values := map[string]string{}
	if err := json.Unmarshal(raw, &values); err != nil {
		return errors.New("must be a string or an object of strings")
	}
	if _, ok := values["en"]; !ok {
		return errors.New(`localized text must include "en"`)
	}
	*t = values
	return nil
}

// MarshalJSON 把单个字符串原样输出。
func (t Text) MarshalJSON() ([]byte, error) {
	if plain, ok := t[""]; ok && len(t) == 1 {
		return json.Marshal(plain)
	}
	return json.Marshal(map[string]string(t))
}

// In 取指定语言的文字，没有时用 en。
func (t Text) In(locale string) string {
	if plain, ok := t[""]; ok {
		return plain
	}
	if value, ok := t[locale]; ok {
		return value
	}
	if base, _, found := strings.Cut(locale, "-"); found {
		if value, ok := t[base]; ok {
			return value
		}
	}
	return t["en"]
}

// Option 是 select 配置项的一个选项。
type Option struct {
	Value string `json:"value"`
	Label Text   `json:"label"`
}

// Field 是清单里的一个配置项，见 plugin-spec 第 10 节。
type Field struct {
	Key         string   `json:"key"`
	Type        string   `json:"type"`
	Label       Text     `json:"label"`
	Hint        Text     `json:"hint,omitempty"`
	Placeholder Text     `json:"placeholder,omitempty"`
	Default     any      `json:"default,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Options     []Option `json:"options,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Step        *float64 `json:"step,omitempty"`
	MaxLength   int      `json:"maxLength,omitempty"`
	Public      bool     `json:"public,omitempty"`
	Group       Text     `json:"group,omitempty"`
}

// TaskSchedule 是定时任务的周期，三种写法取其一。
type TaskSchedule struct {
	Every  string `json:"every,omitempty"`
	Daily  string `json:"daily,omitempty"`
	Weekly string `json:"weekly,omitempty"`
}

// Interval 返回 every 写法的间隔；不是 every 写法时为 0。
func (s TaskSchedule) Interval() time.Duration {
	m := everyPattern.FindStringSubmatch(s.Every)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	unit := map[string]time.Duration{"m": time.Minute, "h": time.Hour, "d": 24 * time.Hour}[m[2]]
	return time.Duration(n) * unit
}

// TaskDecl 是清单声明的一个定时任务。
type TaskDecl struct {
	ID       string       `json:"id"`
	Name     Text         `json:"name"`
	Schedule TaskSchedule `json:"schedule"`
}

// Manifest 是 plugin.json。未定义的字段被忽略。
type Manifest struct {
	ID            string `json:"id"`
	Name          Text   `json:"name"`
	Version       string `json:"version"`
	APIVersion    int    `json:"apiVersion"`
	Description   Text   `json:"description,omitempty"`
	Author        string `json:"author,omitempty"`
	Homepage      string `json:"homepage,omitempty"`
	License       string `json:"license,omitempty"`
	MinAppVersion string `json:"minAppVersion,omitempty"`
	Icon          string `json:"icon,omitempty"`

	Provides []string `json:"provides"`
	Main     string   `json:"main,omitempty"`
	Web      *struct {
		Entry  string   `json:"entry"`
		Scopes []string `json:"scopes,omitempty"`
	} `json:"web,omitempty"`
	Permissions struct {
		Network []string `json:"network,omitempty"`
		Library bool     `json:"library,omitempty"`
	} `json:"permissions"`
	Resolver *struct {
		Schemes  []string `json:"schemes,omitempty"`
		Hosts    []string `json:"hosts,omitempty"`
		Patterns []string `json:"patterns,omitempty"`
	} `json:"resolver,omitempty"`
	Tasks  []TaskDecl `json:"tasks,omitempty"`
	Events []string   `json:"events,omitempty"`
	Config []Field    `json:"config,omitempty"`

	patterns []*regexp.Regexp
}

// Has 表示清单是否声明了这个扩展点。
func (m *Manifest) Has(point string) bool {
	for _, p := range m.Provides {
		if p == point {
			return true
		}
	}
	return false
}

// NeedsServer 表示插件有服务端代码。
func (m *Manifest) NeedsServer() bool {
	for _, p := range m.Provides {
		if p != Player {
			return true
		}
	}
	return m.Main != "" || len(m.Events) > 0
}

// MainFile 返回服务端入口的文件名。
func (m *Manifest) MainFile() string {
	if m.Main == "" {
		return "main.js"
	}
	return m.Main
}

// Field 按 key 找配置项。
func (m *Manifest) Field(key string) *Field {
	for i := range m.Config {
		if m.Config[i].Key == key {
			return &m.Config[i]
		}
	}
	return nil
}

func invalid(format string, args ...any) error {
	return &PackageError{Reason: fmt.Sprintf(format, args...)}
}

// PackageError 是插件包没有通过校验的原因，文字直接显示给管理员。
type PackageError struct{ Reason string }

func (e *PackageError) Error() string { return e.Reason }

// cleanRelative 检查清单引用的文件名：必须是包内的相对路径。
func cleanRelative(name string) bool {
	if name == "" || strings.ContainsAny(name, "\\:\x00") || strings.HasPrefix(name, "/") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func containsString(list []string, value string) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}

// ParseManifest 解析并校验清单的内容（不检查文件是否存在，也不判断是否与当前程序兼容）。
func ParseManifest(raw []byte) (*Manifest, error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	m := &Manifest{}
	if err := json.Unmarshal(raw, m); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) && typeErr.Field != "" {
			return nil, invalid("plugin.json: field %q has the wrong type", typeErr.Field)
		}
		return nil, invalid("plugin.json is not valid: %s", err.Error())
	}
	if !ValidID(m.ID) {
		return nil, invalid(`plugin.json: "id" must look like "yourname.plugin" (lowercase letters, digits, dots and hyphens, 3-64 characters)`)
	}
	if len(m.Name) == 0 || strings.TrimSpace(m.Name.In("en")) == "" {
		return nil, invalid(`plugin.json: "name" is required`)
	}
	if !semverPattern.MatchString(m.Version) {
		return nil, invalid(`plugin.json: "version" must be a semantic version such as 1.0.0`)
	}
	if m.APIVersion < 1 {
		return nil, invalid(`plugin.json: "apiVersion" is required`)
	}
	if m.MinAppVersion != "" && !semverPattern.MatchString(m.MinAppVersion) {
		return nil, invalid(`plugin.json: "minAppVersion" must be a semantic version`)
	}
	if len(m.Provides) == 0 {
		return nil, invalid(`plugin.json: "provides" must list at least one extension point`)
	}
	seen := map[string]bool{}
	for _, point := range m.Provides {
		if !containsString(extensionPoints, point) {
			return nil, invalid(`plugin.json: unknown extension point %q`, point)
		}
		if seen[point] {
			return nil, invalid(`plugin.json: extension point %q is listed twice`, point)
		}
		seen[point] = true
	}
	if m.Main != "" && !cleanRelative(m.Main) {
		return nil, invalid(`plugin.json: "main" must be a file inside the package`)
	}
	if m.Icon != "" {
		lower := strings.ToLower(m.Icon)
		if !cleanRelative(m.Icon) || !(strings.HasSuffix(lower, ".png") || strings.HasSuffix(lower, ".svg")) {
			return nil, invalid(`plugin.json: "icon" must be a PNG or SVG file inside the package`)
		}
	}
	if m.Has(Player) {
		if m.Web == nil || m.Web.Entry == "" {
			return nil, invalid(`plugin.json: "web.entry" is required for a player plugin`)
		}
	}
	if m.Web != nil {
		if !cleanRelative(m.Web.Entry) || !strings.HasPrefix(m.Web.Entry, "web/") || !strings.HasSuffix(m.Web.Entry, ".js") {
			return nil, invalid(`plugin.json: "web.entry" must be a .js file under web/`)
		}
		for _, scope := range m.Web.Scopes {
			if scope != "player" {
				return nil, invalid(`plugin.json: unsupported web scope %q`, scope)
			}
		}
		if !m.Has(Player) {
			return nil, invalid(`plugin.json: "web" requires "player" in "provides"`)
		}
	}
	for _, rule := range m.Permissions.Network {
		if rule == "*" {
			continue
		}
		if key, ok := strings.CutPrefix(rule, "config:"); ok {
			if f := m.Field(key); f == nil || f.Type != "text" {
				return nil, invalid(`plugin.json: network permission %q must refer to a text config field`, rule)
			}
			continue
		}
		if rule != strings.ToLower(rule) || !hostPattern.MatchString(rule) {
			return nil, invalid(`plugin.json: network permission %q is not a host name`, rule)
		}
	}
	if m.Has(Resolver) {
		r := m.Resolver
		if r == nil || len(r.Schemes)+len(r.Hosts)+len(r.Patterns) == 0 {
			return nil, invalid(`plugin.json: "resolver" must declare schemes, hosts or patterns`)
		}
	}
	if r := m.Resolver; r != nil {
		for _, scheme := range r.Schemes {
			if !schemePattern.MatchString(scheme) {
				return nil, invalid(`plugin.json: resolver scheme %q is not valid`, scheme)
			}
		}
		for _, host := range r.Hosts {
			if host != strings.ToLower(host) || !hostPattern.MatchString(host) {
				return nil, invalid(`plugin.json: resolver host %q is not valid`, host)
			}
		}
		for _, pattern := range r.Patterns {
			if len(pattern) > 500 {
				return nil, invalid(`plugin.json: a resolver pattern is too long`)
			}
			compiled, err := regexp.Compile(pattern)
			if err != nil {
				return nil, invalid(`plugin.json: resolver pattern %q is not a valid regular expression`, pattern)
			}
			m.patterns = append(m.patterns, compiled)
		}
	}
	if len(m.Tasks) > 0 && !m.Has(Task) {
		return nil, invalid(`plugin.json: "tasks" requires "task" in "provides"`)
	}
	if m.Has(Task) && len(m.Tasks) == 0 {
		return nil, invalid(`plugin.json: a task plugin must declare "tasks"`)
	}
	if len(m.Tasks) > 20 {
		return nil, invalid(`plugin.json: at most 20 tasks`)
	}
	taskIDs := map[string]bool{}
	for _, task := range m.Tasks {
		if !methodPattern.MatchString(task.ID) || taskIDs[task.ID] {
			return nil, invalid(`plugin.json: task id %q is not valid or is repeated`, task.ID)
		}
		taskIDs[task.ID] = true
		if len(task.Name) == 0 {
			return nil, invalid(`plugin.json: task %q needs a name`, task.ID)
		}
		s := task.Schedule
		set := 0
		for _, v := range []string{s.Every, s.Daily, s.Weekly} {
			if v != "" {
				set++
			}
		}
		switch {
		case set != 1:
			return nil, invalid(`plugin.json: task %q needs exactly one of every, daily, weekly`, task.ID)
		case s.Every != "" && (s.Interval() < 15*time.Minute || s.Interval() > 30*24*time.Hour):
			return nil, invalid(`plugin.json: task %q: "every" must be between 15m and 30d (for example 30m, 6h, 1d)`, task.ID)
		case s.Daily != "" && !clockPattern.MatchString(s.Daily):
			return nil, invalid(`plugin.json: task %q: "daily" must be HH:MM`, task.ID)
		case s.Weekly != "" && !weeklyPattern.MatchString(s.Weekly):
			return nil, invalid(`plugin.json: task %q: "weekly" must look like "sun 03:40"`, task.ID)
		}
	}
	for _, event := range m.Events {
		if !containsString(EventNames, event) {
			return nil, invalid(`plugin.json: unknown event %q`, event)
		}
	}
	if len(m.Config) > 40 {
		return nil, invalid(`plugin.json: at most 40 config fields`)
	}
	keys := map[string]bool{}
	for i := range m.Config {
		f := &m.Config[i]
		if !keyPattern.MatchString(f.Key) || keys[f.Key] {
			return nil, invalid(`plugin.json: config key %q is not valid or is repeated`, f.Key)
		}
		keys[f.Key] = true
		if len(f.Label) == 0 {
			return nil, invalid(`plugin.json: config field %q needs a label`, f.Key)
		}
		switch f.Type {
		case "text", "password", "textarea", "number", "switch":
		case "select":
			if len(f.Options) == 0 {
				return nil, invalid(`plugin.json: select field %q needs options`, f.Key)
			}
		default:
			return nil, invalid(`plugin.json: config field %q has an unknown type`, f.Key)
		}
		if f.Type == "password" && f.Public {
			return nil, invalid(`plugin.json: secret field %q cannot be public`, f.Key)
		}
		if f.MaxLength < 0 || f.MaxLength > 20000 {
			return nil, invalid(`plugin.json: config field %q has an invalid maxLength`, f.Key)
		}
		if f.Default != nil {
			value, err := f.coerce(f.Default)
			if err != nil {
				return nil, invalid(`plugin.json: default of config field %q does not match its type`, f.Key)
			}
			f.Default = value
		}
	}
	return m, nil
}

func (f *Field) maxLength() int {
	if f.MaxLength > 0 {
		return f.MaxLength
	}
	if f.Type == "textarea" {
		return 5000
	}
	return 500
}

// coerce 把一个值规范成配置项的类型；不合规时返回原因（面向管理员的短句代码）。
func (f *Field) coerce(value any) (any, error) {
	switch f.Type {
	case "switch":
		b, ok := value.(bool)
		if !ok {
			return nil, errors.New("invalid")
		}
		return b, nil
	case "number":
		n, ok := value.(float64)
		if !ok {
			return nil, errors.New("invalid")
		}
		if f.Min != nil && n < *f.Min || f.Max != nil && n > *f.Max {
			return nil, errors.New("range")
		}
		return n, nil
	case "select":
		s, ok := value.(string)
		if !ok {
			return nil, errors.New("invalid")
		}
		for _, option := range f.Options {
			if option.Value == s {
				return s, nil
			}
		}
		return nil, errors.New("invalid")
	}
	s, ok := value.(string)
	if !ok {
		return nil, errors.New("invalid")
	}
	if f.Type != "textarea" {
		if strings.ContainsAny(s, "\r\n") {
			return nil, errors.New("invalid")
		}
		if f.Type == "text" {
			s = strings.TrimSpace(s)
		}
	}
	if len([]rune(s)) > f.maxLength() {
		return nil, errors.New("too_long")
	}
	return s, nil
}

// Effective 返回插件代码看到的配置：已保存的值，加上没填时的默认值。
func (m *Manifest) Effective(saved map[string]any) map[string]any {
	out := map[string]any{}
	for i := range m.Config {
		f := &m.Config[i]
		if value, ok := saved[f.Key]; ok && !blank(value) {
			out[f.Key] = value
		} else if f.Default != nil {
			out[f.Key] = f.Default
		}
	}
	return out
}

func blank(value any) bool {
	s, ok := value.(string)
	return value == nil || ok && s == ""
}

// MissingRequired 列出没有填写的必填项。
func (m *Manifest) MissingRequired(saved map[string]any) []string {
	effective := m.Effective(saved)
	missing := []string{}
	for _, f := range m.Config {
		if _, ok := effective[f.Key]; f.Required && !ok {
			missing = append(missing, f.Key)
		}
	}
	return missing
}

// Claims 判断 .strm 的内容是否由这个解析插件认领（协议、主机或正则任一命中）。不执行插件代码。
func (m *Manifest) Claims(target string) bool {
	r := m.Resolver
	if r == nil {
		return false
	}
	for _, pattern := range m.patterns {
		if pattern.MatchString(target) {
			return true
		}
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return false
	}
	scheme, host := strings.ToLower(parsed.Scheme), strings.ToLower(parsed.Hostname())
	if scheme != "" && containsString(r.Schemes, scheme) {
		return true
	}
	if host != "" && (scheme == "http" || scheme == "https") {
		for _, rule := range r.Hosts {
			if hostMatches(rule, host) {
				return true
			}
		}
	}
	return false
}

// hostMatches 按 5.1 的写法比较：`a.b` 精确匹配，`*.a.b` 匹配任意级子域名（不含 a.b 本身）。
func hostMatches(rule, host string) bool {
	if suffix, ok := strings.CutPrefix(rule, "*."); ok {
		return strings.HasSuffix(host, "."+suffix)
	}
	return rule == host
}

// compareVersions 比较两个语义化版本的主、次、修订号。
func compareVersions(a, b string) int {
	parse := func(v string) [3]int {
		var out [3]int
		if m := semverPattern.FindStringSubmatch(strings.TrimPrefix(v, "v")); m != nil {
			for i := 0; i < 3; i++ {
				out[i], _ = strconv.Atoi(m[i+1])
			}
		}
		return out
	}
	x, y := parse(a), parse(b)
	for i := 0; i < 3; i++ {
		if x[i] != y[i] {
			if x[i] < y[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// Compatible 判断清单与当前程序是否兼容；不兼容时返回原因代码。
// 开发中的程序版本（不是语义化版本）不检查 minAppVersion。
func (m *Manifest) Compatible(appVersion string) (bool, string) {
	if m.APIVersion < MinAPIVersion || m.APIVersion > APIVersion {
		return false, "api_version"
	}
	if m.MinAppVersion != "" && semverPattern.MatchString(strings.TrimPrefix(appVersion, "v")) && compareVersions(appVersion, m.MinAppVersion) < 0 {
		return false, "app_version"
	}
	return true, ""
}

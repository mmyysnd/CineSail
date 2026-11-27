package plugin

import (
	"os"
	"strings"
)

// Report 是 `cinesail plugin validate` 的结果。
type Report struct {
	Manifest *Manifest
	Files    int
	Bytes    int64
	// Warnings 不妨碍安装，但值得作者留意。
	Warnings []string
}

// Validate 校验一个插件目录或压缩包：清单、文件、语法，以及声明与导出是否一致。
// 为了检查导出，它会在沙箱里加载一次服务端入口；加载阶段不能使用任何宿主功能。
func Validate(path, appVersion string) (*Report, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return nil, invalid("cannot read %s", path)
	}
	var pkg *Package
	if stat.IsDir() {
		pkg, err = ReadDir(path)
	} else {
		var data []byte
		if stat.Size() > MaxPackageBytes {
			return nil, invalid("the package is larger than 20 MB")
		}
		if data, err = os.ReadFile(path); err == nil {
			pkg, err = ReadZip(data)
		}
	}
	if err != nil {
		return nil, err
	}
	report := &Report{Manifest: pkg.Manifest, Files: len(pkg.Files), Warnings: []string{}}
	for _, body := range pkg.Files {
		report.Bytes += int64(len(body))
	}
	if ok, reason := pkg.Manifest.Compatible(appVersion); !ok {
		if reason == "api_version" {
			return nil, invalid("apiVersion %d is not supported by this CineSail (supported: %d-%d)", pkg.Manifest.APIVersion, MinAPIVersion, APIVersion)
		}
		report.Warnings = append(report.Warnings, "minAppVersion "+pkg.Manifest.MinAppVersion+" is newer than this CineSail ("+appVersion+")")
	}
	locales := map[string]map[string]string{}
	for name, body := range pkg.Files {
		if strings.HasPrefix(name, "locales/") && strings.HasSuffix(name, ".json") {
			if table, err := parseLocale(body); err == nil {
				locales[strings.TrimSuffix(strings.TrimPrefix(name, "locales/"), ".json")] = table
			}
		}
	}
	if _, ok := locales["en"]; !ok && len(locales) > 0 {
		report.Warnings = append(report.Warnings, "locales/en.json is missing: English is the fallback language")
	}
	if !pkg.Manifest.NeedsServer() {
		return report, nil
	}
	host := &Manager{version: appVersion, plugins: map[string]*record{}}
	u, err := newUnit(host, pkg.Manifest.ID, pkg.Manifest, pkg.Files[pkg.Manifest.MainFile()], locales, pkg.Manifest.Effective(nil), true)
	if err != nil {
		return nil, invalid("%s: %s", pkg.Manifest.MainFile(), err.Error())
	}
	defer u.close()
	inst, err := u.newInstance()
	if err != nil {
		return nil, invalid("%s failed to load: %s", pkg.Manifest.MainFile(), err.Error())
	}
	for _, path := range pkg.Manifest.requiredExports() {
		if _, _, ok := inst.lookup(path...); !ok {
			return nil, invalid("plugin.json declares %s, but %s does not export it as a function", strings.Join(path, "."), pkg.Manifest.MainFile())
		}
	}
	if _, _, ok := inst.lookup("validateConfig"); !ok && len(pkg.Manifest.Config) > 0 {
		report.Warnings = append(report.Warnings, "validateConfig is not exported: the settings panel will have no Test button")
	}
	return report, nil
}

// requiredExports 列出清单的声明要求服务端入口导出的函数。
func (m *Manifest) requiredExports() [][]string {
	checks := [][]string{}
	for _, point := range m.Provides {
		switch point {
		case Analyzer:
			checks = append(checks, []string{"analyzer", "identify"})
		case MetadataX:
			checks = append(checks, []string{"metadata", "lookup"})
		case Artwork:
			checks = append(checks, []string{"artwork", "lookup"})
		case Resolver:
			checks = append(checks, []string{"resolver", "resolve"})
		case Subtitles:
			checks = append(checks, []string{"subtitles", "search"}, []string{"subtitles", "download"})
		}
	}
	for _, task := range m.Tasks {
		checks = append(checks, []string{"tasks", task.ID})
	}
	for _, event := range m.Events {
		checks = append(checks, []string{"events", event})
	}
	return checks
}

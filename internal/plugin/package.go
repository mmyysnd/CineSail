package plugin

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/dop251/goja"
)

// 插件包的限额，见 plugin-spec 第 2 节。
const (
	MaxPackageBytes  = 20 << 20
	MaxUnpackedBytes = 50 << 20
	MaxPackageFiles  = 500
)

// Package 是读进内存、已通过校验的插件包。
type Package struct {
	Manifest *Manifest
	// Raw 是 plugin.json 的原文。
	Raw   []byte
	Files map[string][]byte
}

func safeName(name string) bool {
	if !utf8.ValidString(name) || name == "" || strings.ContainsAny(name, "\\\x00") || strings.HasPrefix(name, "/") || strings.Contains(name, ":") {
		return false
	}
	for _, part := range strings.Split(strings.TrimSuffix(name, "/"), "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// ReadZip 校验并读入一个插件压缩包。任何一项不通过都返回 *PackageError。
func ReadZip(data []byte) (*Package, error) {
	if len(data) > MaxPackageBytes {
		return nil, invalid("the package is larger than 20 MB")
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, invalid("the file is not a valid ZIP archive")
	}
	if len(reader.File) > MaxPackageFiles*2 {
		return nil, invalid("the package contains more than 500 files")
	}
	files := map[string][]byte{}
	total := int64(0)
	for _, entry := range reader.File {
		name := entry.Name
		if !safeName(name) {
			return nil, invalid("the package contains an unsafe path: %q", name)
		}
		mode := entry.Mode()
		if mode&fs.ModeSymlink != 0 || mode&(fs.ModeDevice|fs.ModeNamedPipe|fs.ModeSocket|fs.ModeCharDevice|fs.ModeIrregular) != 0 {
			return nil, invalid("the package contains a link or special file: %q", name)
		}
		if strings.HasSuffix(name, "/") || mode.IsDir() {
			continue
		}
		key := strings.ToLower(name)
		for existing := range files {
			if strings.ToLower(existing) == key {
				return nil, invalid("the package contains the same file twice: %q", name)
			}
		}
		if len(files) >= MaxPackageFiles {
			return nil, invalid("the package contains more than 500 files")
		}
		if entry.UncompressedSize64 > MaxUnpackedBytes {
			return nil, invalid("the package is larger than 50 MB when unpacked")
		}
		rc, err := entry.Open()
		if err != nil {
			return nil, invalid("the package is damaged: %q cannot be read", name)
		}
		// 不相信压缩包自己写的大小：按实际读出的字节数计。
		body, err := io.ReadAll(io.LimitReader(rc, MaxUnpackedBytes-total+1))
		_ = rc.Close()
		if err != nil {
			return nil, invalid("the package is damaged: %q cannot be read", name)
		}
		total += int64(len(body))
		if total > MaxUnpackedBytes {
			return nil, invalid("the package is larger than 50 MB when unpacked")
		}
		files[name] = body
	}
	return newPackage(files)
}

// ReadDir 读入一个未打包的插件目录（开发目录模式与 validate 命令）。
func ReadDir(dir string) (*Package, error) {
	files := map[string][]byte{}
	total := int64(0)
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || rel == "." {
			return err
		}
		name := filepath.ToSlash(rel)
		if entry.IsDir() {
			if strings.HasPrefix(entry.Name(), ".") || entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".") {
			return nil
		}
		if !entry.Type().IsRegular() {
			return invalid("the folder contains a link or special file: %q", name)
		}
		if !safeName(name) {
			return invalid("the folder contains an unsafe path: %q", name)
		}
		if len(files) >= MaxPackageFiles {
			return invalid("the folder contains more than 500 files")
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		total += int64(len(body))
		if total > MaxUnpackedBytes {
			return invalid("the folder is larger than 50 MB")
		}
		files[name] = body
		return nil
	})
	if err != nil {
		var pkgErr *PackageError
		if errors.As(err, &pkgErr) {
			return nil, err
		}
		return nil, invalid("the plugin folder cannot be read")
	}
	return newPackage(files)
}

func newPackage(files map[string][]byte) (*Package, error) {
	raw, ok := files["plugin.json"]
	if !ok {
		return nil, invalid("plugin.json is missing from the root of the package")
	}
	manifest, err := ParseManifest(raw)
	if err != nil {
		return nil, err
	}
	p := &Package{Manifest: manifest, Raw: raw, Files: files}
	if manifest.NeedsServer() {
		source, ok := files[manifest.MainFile()]
		if !ok {
			return nil, invalid("the server entry %q is missing", manifest.MainFile())
		}
		if err := CheckSyntax(manifest.MainFile(), source); err != nil {
			return nil, err
		}
	}
	if manifest.Web != nil {
		if _, ok := files[manifest.Web.Entry]; !ok {
			return nil, invalid("the browser entry %q is missing", manifest.Web.Entry)
		}
	}
	if manifest.Icon != "" {
		if _, ok := files[manifest.Icon]; !ok {
			return nil, invalid("the icon %q is missing", manifest.Icon)
		}
	}
	for name, body := range files {
		if strings.HasPrefix(name, "locales/") && strings.HasSuffix(name, ".json") {
			if _, err := parseLocale(body); err != nil {
				return nil, invalid("%s is not a flat JSON object of strings", name)
			}
		}
	}
	return p, nil
}

// CheckSyntax 只做语法检查，不执行代码。
func CheckSyntax(name string, source []byte) error {
	if !utf8.Valid(source) {
		return invalid("%s is not UTF-8 text", name)
	}
	if _, err := goja.Compile(name, wrapModule(string(source)), false); err != nil {
		return invalid("%s has a syntax error: %s", name, firstLine(err.Error()))
	}
	return nil
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	if len(line) > 300 {
		line = line[:300]
	}
	return line
}

// Extract 把包里的文件写进一个全新的目录。
func (p *Package) Extract(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	names := make([]string, 0, len(p.Files))
	for name := range p.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		target := filepath.Join(dir, filepath.FromSlash(name))
		// safeName 已经拒绝了越界的名字；这里再确认一次落点在目录之内。
		if rel, err := filepath.Rel(dir, target); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return invalid("the package contains an unsafe path: %q", name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(target, p.Files[name], 0o600); err != nil {
			return err
		}
	}
	return nil
}

// packplugin 把一个未打包的插件文件夹校验后压成 .csplugin 插件包。
// 验证脚本用它打包仓库里的示例插件；有 zip 命令的机器上也可以直接用 zip（docs/plugin-spec.md 15.2）。
package main

import (
	"archive/zip"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mmyysnd/CineSail/internal/plugin"
)

func main() {
	out := flag.String("out", "", "package file to write, e.g. my-plugin.csplugin")
	flag.Parse()
	if flag.NArg() != 1 || *out == "" {
		fmt.Fprintln(os.Stderr, "usage: packplugin --out <file.csplugin> <plugin folder>")
		os.Exit(2)
	}
	if err := pack(flag.Arg(0), *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func pack(dir, out string) error {
	if _, err := plugin.Validate(dir, ""); err != nil {
		return fmt.Errorf("%s is not a valid plugin: %w", dir, err)
	}
	file, err := os.Create(out)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(file)
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		writer, err := archive.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		_, err = writer.Write(body)
		return err
	})
	if closeErr := archive.Close(); err == nil {
		err = closeErr
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(out)
	}
	return err
}

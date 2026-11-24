// Package webui 把前端构建产物内嵌进程序。
// dist/ 由 web/ 下的 `npm run build` 生成，不入库（只保留占位文件）。
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS 返回以构建产物目录为根的只读文件系统。
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		// dist 是编译期确定的内嵌目录，这里不可能失败。
		panic(err)
	}
	return sub
}

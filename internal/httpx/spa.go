package httpx

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// SPA 提供内嵌的前端静态资源。
//
// 找不到对应文件的路径一律返回 index.html，由前端路由处理（包括 404 页）。
// 带内容哈希的 /assets/* 长期缓存；index.html 每次都向服务器确认，
// 这样升级程序后浏览器能立即拿到新版页面。
func SPA(root fs.FS) http.Handler {
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name != "" && name != "index.html" && isFile(root, name) {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			files.ServeHTTP(w, r)
			return
		}

		// 缺失的静态资源不回退到页面，否则浏览器会把 HTML 当脚本或样式解析。
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}

		index, err := fs.ReadFile(root, "index.html")
		if err != nil {
			http.Error(w, "web interface is not included in this build; run scripts/build.sh", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(index)
	})
}

// isFile 判断 name 是否是可以对外提供的文件。以点开头的文件（如目录占位文件）不对外提供。
func isFile(root fs.FS, name string) bool {
	if strings.HasPrefix(path.Base(name), ".") {
		return false
	}
	info, err := fs.Stat(root, name)
	return err == nil && !info.IsDir()
}

package web

// Web 端静态资源。
//
// 资源编进二进制（main 包的 //go:embed dist-web），按包内相对路径查表提供，
// **不做任何文件系统路径拼接**——从根上杜绝路径穿越（../../etc/passwd 之类）。
// 这不是「小心处理用户输入」的问题，而是让这类攻击在结构上不可能：
// fs.ValidPath 拒绝一切含 ".." 或以 "/" 开头的路径，embed.FS 也只认打包时的相对路径。

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// ContentType 按扩展名给出 MIME。
//
// 用白名单而不是猜测：配合 X-Content-Type-Options: nosniff，
// 避免浏览器把某个资源当成脚本执行。
func ContentType(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	default:
		return "application/octet-stream"
	}
}

// readAsset 按相对路径取文件；非法路径或目录一律视为不存在。
func readAsset(assets fs.FS, name string) ([]byte, bool) {
	if assets == nil || !fs.ValidPath(name) {
		return nil, false
	}
	st, err := fs.Stat(assets, name)
	if err != nil || st.IsDir() {
		return nil, false
	}
	b, err := fs.ReadFile(assets, name)
	return b, err == nil
}

// serveAssets 提供静态资源；未命中的路径一律回退到 index.html。
//
// 回退而非 404 是因为 Web 端是单页应用，刷新任意路径都该拿到入口页。
func serveAssets(assets fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		body, ok := readAsset(assets, name)
		if !ok {
			name = "index.html"
			if body, ok = readAsset(assets, name); !ok {
				http.Error(w, "Web 控制台资源缺失", http.StatusNotFound)
				return
			}
		}
		w.Header().Set("Content-Type", ContentType(name))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			w.Write(body)
		}
	})
}

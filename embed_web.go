package main

import (
	"embed"
	"io/fs"
)

// webDist 是 Web 远程控制台的前端产物（bun run build:console 生成）。
// 编译期就需要这个目录：缺了它 go build 直接失败，先构建一次即可。
//
//go:embed all:dist-web
var webDist embed.FS

func webAssets() fs.FS {
	sub, err := fs.Sub(webDist, "dist-web")
	if err != nil {
		panic(err)
	}
	return sub
}

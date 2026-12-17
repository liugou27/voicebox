// Package web 把前端构建产物 dist 嵌入二进制。
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS 返回以 dist 为根的文件系统。
func FS() (fs.FS, error) {
	return fs.Sub(dist, "dist")
}

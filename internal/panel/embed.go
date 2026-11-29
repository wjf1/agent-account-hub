package panel

import "embed"

// embedFS 内嵌面板静态资源。index.html 与 app.js 必须与本文件同目录。
//
//go:embed index.html app.js
var embedFS embed.FS

// staticFS 是包级别名，供 routes.go 使用。
var staticFS = embedFS

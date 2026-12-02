package panel

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"regexp"
	"sync"
)

// 静态资源的内容指纹缓存（参照 magpie 的 revalidated 中间件）。
//
// 问题：go:embed 的文件没有 mtime，`Cache-Control: no-cache` 让浏览器每次回源协商，
// 但服务端又不给 ETag / Last-Modified 可协商——等于每次全量下载；升级时浏览器若
// 启发式缓存了旧 app.js，与新 index.html 拼出半新半旧的界面。
//
// 解法分两段：
//   - 不带 ?v= 请求：ETag = sha256 前 12 字节 + `no-cache`，浏览器带 If-None-Match 来
//     协商，内容未变回 304（零 body）；
//   - 带 ?v= 且与当前内容 hash 一致：`max-age=31536000, immutable`，浏览器一年内不再
//     回源。index.html 里的 <script src="/app.js?v=xxxxxx"> 由 versionedPage 注入，
//     内容一变 hash 就变，URL 随之变化，旧缓存自然失效。
//
// go:embed 的内容在进程生命周期内不变，hash 算一次缓存在 sync.Map 里。

var assetHashes sync.Map // name(string) → hash(string)

// assetHash 返回嵌入资源的内容 hash（sha256 前 12 字节 hex），按名缓存。
func assetHash(name string) string {
	if v, ok := assetHashes.Load(name); ok {
		return v.(string)
	}
	b, err := staticFS.ReadFile(name)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	h := hex.EncodeToString(sum[:])[:12]
	assetHashes.Store(name, h)
	return h
}

// shortHash 是 ?v= 指纹用的更短形式（sha256 前 6 字节），与 magpie 口径一致。
func shortHash(name string) string {
	h := assetHash(name)
	if len(h) > 6 {
		return h[:6]
	}
	return h
}

// assetRe 匹配 index.html 里的本地脚本 / 样式引用，给它们加 ?v= 指纹。
var assetRe = regexp.MustCompile(`(src|href)="(/[A-Za-z0-9_.-]+\.(?:js|css"))"`)

// versionedPage 把 index.html 里引用的本地 js/css 加上 ?v=<hash>。
// 只匹配以 / 开头的本站路径，不碰外链。
func versionedPage() []byte {
	return assetRe.ReplaceAllFunc(indexPage, func(m []byte) []byte {
		sub := assetRe.FindSubmatch(m)
		name := string(sub[2]) // "/app.js"
		if v := shortHash(name[1:]); v != "" {
			return bytes.Replace(m, sub[2], append(sub[2], []byte("?v="+v)...), 1)
		}
		return m
	})
}

// serveAsset 输出一个嵌入资源，按 ?v= 是否匹配决定缓存策略。
//
//   - ?v= 匹配当前内容 hash → immutable 一年
//   - ?v= 不匹配（旧页面引用了已被替换的资源）→ no-cache + 200 全量
//   - 无 ?v= → no-cache + ETag，支持 If-None-Match 协商
func serveAsset(w http.ResponseWriter, r *http.Request, name, contentType string) {
	h := assetHash(name)
	if h == "" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if v := r.URL.Query().Get("v"); v != "" {
		if v == h[:6] {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			// 过期指纹：内容已变，绝不能让浏览器长期缓存这个响应。
			w.Header().Set("Cache-Control", "no-cache")
		}
	} else {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", `"`+h+`"`)
		if r.Header.Get("If-None-Match") == `"`+h+`"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	b, _ := staticFS.ReadFile(name)
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

// indexPage 是 index.html 的原文（versionedPage 每次基于它生成，不原地改）。
var indexPage []byte

func init() {
	indexPage, _ = staticFS.ReadFile("index.html")
}

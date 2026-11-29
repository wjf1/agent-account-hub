package panel

import (
	"regexp"
	"strings"
	"testing"
)

// TestIndexHTMLUniqueIDs 断言 index.html 中所有 id="…" 全局唯一。
// 背景：id 重名会让 getElementById 恒取文档顺序第一个，渲染进被遮住的旧容器
// 而自动化断言全绿假阳性（workbuddy2api-panel 1.13.1~1.13.3 事故）。
func TestIndexHTMLUniqueIDs(t *testing.T) {
	b, err := embedFS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("读取 index.html: %v", err)
	}
	re := regexp.MustCompile(`id="([^"]+)"`)
	seen := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(string(b), -1) {
		id := m[1]
		if seen[id] {
			t.Errorf("index.html 存在重复 id: %q", id)
		}
		seen[id] = true
	}
	if len(seen) < 10 {
		t.Errorf("id 数量异常（%d），可能正则未匹配", len(seen))
	}
}

// dynamicIDs 是 app.js 运行时动态渲染进 #addBody 的元素 id。
// 它们不在静态 index.html 里（模板唯一、无重名风险），测试按白名单放行；
// 若往 index.html 静态区新增同名 id，TestIndexHTMLUniqueIDs 之外的语义不变。
var dynamicIDs = map[string]bool{
	"addCookie":       true,
	"addCookieSubmit": true,
	"addCookieState":  true,
	"addImportBtn":    true,
	"addImportState":  true,
	"addCustomSvc":    true,
	"addCustomTotp":   true,
	"addCustomSubmit": true,
	"addCustomCred":   true,
	"addCustomState":  true,
}

// TestAppJSIDsExist 断言 app.js 里 getElementById 引用的 id 都在 index.html 里存在
// （动态渲染的 id 见 dynamicIDs 白名单）。
func TestAppJSIDsExist(t *testing.T) {
	html, _ := embedFS.ReadFile("index.html")
	js, _ := embedFS.ReadFile("app.js")
	h := string(html)
	re := regexp.MustCompile(`getElementById\('([A-Za-z0-9_-]+)'\)`)
	for _, m := range re.FindAllStringSubmatch(string(js), -1) {
		id := m[1]
		if dynamicIDs[id] {
			continue
		}
		if !strings.Contains(h, `id="`+id+`"`) {
			t.Errorf("app.js 引用了 index.html 中不存在的 id: %q", id)
		}
	}
	// $('xxx') 简写形式
	re2 := regexp.MustCompile(`\$\('([A-Za-z0-9_-]+)'\)`)
	for _, m := range re2.FindAllStringSubmatch(string(js), -1) {
		id := m[1]
		if dynamicIDs[id] {
			continue
		}
		if !strings.Contains(h, `id="`+id+`"`) {
			t.Errorf("app.js $() 引用了 index.html 中不存在的 id: %q", id)
		}
	}
}

// TestNoInlineHandlers 断言没有内联事件处理器（CSP 会拦截）。
func TestNoInlineHandlers(t *testing.T) {
	html, _ := embedFS.ReadFile("index.html")
	for _, attr := range []string{"onclick=", "onload=", "onchange=", "javascript:"} {
		if strings.Contains(strings.ToLower(string(html)), attr) {
			t.Errorf("index.html 含内联事件 %q，违反 CSP", attr)
		}
	}
}

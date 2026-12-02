package panel

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestAssetFingerprintCache 钉死内容指纹缓存的三条路径：
// 无 ?v= 走 ETag 协商；?v= 匹配走 immutable；?v= 过期回退 no-cache（绝不长期缓存）。
func TestAssetFingerprintCache(t *testing.T) {
	s := &Server{}
	get := func(path string, hdr map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		s.mux = nil // 不走 mux，直接调 handler
		if strings.HasPrefix(path, "/app.js") {
			s.appJS(rec, req)
		} else {
			s.index(rec, req)
		}
		return rec
	}

	h := assetHash("app.js")
	if len(h) != 12 {
		t.Fatalf("hash 应为 12 位 hex，得 %q", h)
	}

	// 1) 无 ?v=：200 + ETag + no-cache
	r := get("/app.js", nil)
	if r.Code != 200 || r.Header().Get("ETag") != `"`+h+`"` {
		t.Errorf("无 ?v= 应回 ETag %q，得 code=%d etag=%q", h, r.Code, r.Header().Get("ETag"))
	}
	if cc := r.Header().Get("Cache-Control"); !strings.Contains(cc, "no-cache") {
		t.Errorf("无 ?v= 应 no-cache，得 %q", cc)
	}
	if r.Body.Len() == 0 {
		t.Error("无 ?v= 应回完整 body")
	}

	// 2) If-None-Match 命中：304 零 body
	r = get("/app.js", map[string]string{"If-None-Match": `"` + h + `"`})
	if r.Code != http.StatusNotModified || r.Body.Len() != 0 {
		t.Errorf("ETag 命中应 304 且无 body，得 code=%d len=%d", r.Code, r.Body.Len())
	}

	// 3) ?v= 匹配：immutable 一年
	r = get("/app.js?v="+h[:6], nil)
	if cc := r.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") || !strings.Contains(cc, "max-age=31536000") {
		t.Errorf("?v= 匹配应 immutable 一年，得 %q", cc)
	}
	if r.Code != 200 {
		t.Errorf("?v= 匹配应 200，得 %d", r.Code)
	}

	// 4) ?v= 过期（内容已变）：必须回退 no-cache，绝不能 immutable
	r = get("/app.js?v=deadbe", nil)
	if cc := r.Header().Get("Cache-Control"); strings.Contains(cc, "immutable") || !strings.Contains(cc, "no-cache") {
		t.Errorf("?v= 过期应 no-cache 且绝不 immutable，得 %q", cc)
	}
	if r.Code != 200 || r.Body.Len() == 0 {
		t.Errorf("?v= 过期应 200 全量，得 code=%d", r.Code)
	}

	// 5) index.html 里注入了正确的 ?v=
	r = get("/", nil)
	body := r.Body.String()
	want := `src="/app.js?v=` + h[:6] + `"`
	if !strings.Contains(body, want) {
		t.Errorf("index.html 应注入 %q，得 %q", want, body[len(body)-200:])
	}
	if strings.Contains(body, `src="/app.js"`) {
		t.Error("index.html 不应残留无指纹的 app.js 引用")
	}
	// html 自身永远 no-cache（版本入口）
	if cc := r.Header().Get("Cache-Control"); !strings.Contains(cc, "no-cache") || strings.Contains(cc, "immutable") {
		t.Errorf("index.html 应始终 no-cache，得 %q", cc)
	}
}

// TestVersionedPageDoesNotMutateOriginal 钉死 versionedPage 不原地改 indexPage，
// 否则第二次调用会变成 ?v=xxx?v=xxx。
func TestVersionedPageDoesNotMutateOriginal(t *testing.T) {
	a := string(versionedPage())
	b := string(versionedPage())
	if a != b {
		t.Error("versionedPage 应幂等")
	}
	if strings.Count(a, "?v=") != strings.Count(string(indexPage), "/app.js") {
		t.Errorf("指纹数应等于 app.js 引用数，得 %d vs %d", strings.Count(a, "?v="), strings.Count(string(indexPage), "/app.js"))
	}
	if strings.Count(a, "?v=?v=") > 0 || strings.Count(a, "?v=abc?v=") > 0 {
		t.Error("不应重复注入指纹")
	}
}

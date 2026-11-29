package panel

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
	"github.com/wjf1/agent-account-hub/internal/providers/custom"
	"github.com/wjf1/agent-account-hub/internal/providers/doubao"
	"github.com/wjf1/agent-account-hub/internal/providers/qoder"
	"github.com/wjf1/agent-account-hub/internal/store"
)

// deviceSessions 管理进行中的 Qoder 设备授权会话（面板进程内）。
type deviceSessions struct {
	mu sync.Mutex
	m  map[string]*qoder.DeviceSession
}

var sessions = &deviceSessions{m: map[string]*qoder.DeviceSession{}}

// newSessionID 生成随机会话 ID。
func newSessionID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// qoderStart POST /api/qoder/device/start?region=cn|global：发起授权，返回 URL 与会话 ID。
func (s *Server) qoderStart(w http.ResponseWriter, r *http.Request) {
	p, ok := s.h.Registry().Get(core.PlatformQoder)
	if !ok {
		errJSON(w, http.StatusNotImplemented, "qoder provider 未注册")
		return
	}
	qp, qok := p.(*qoder.Provider)
	if !qok {
		errJSON(w, http.StatusInternalServerError, "provider 类型断言失败")
		return
	}
	region := core.RegionCN
	if strings.EqualFold(r.URL.Query().Get("region"), "global") ||
		strings.EqualFold(r.URL.Query().Get("region"), "intl") {
		region = core.RegionGlobal
	}
	sess, url, err := qp.StartDevice(region)
	if err != nil {
		errJSON(w, http.StatusInternalServerError, err.Error())
		return
	}
	id := newSessionID()
	sessions.mu.Lock()
	// 顺带清理过期会话。
	for k, v := range sessions.m {
		if v.Expired() {
			delete(sessions.m, k)
		}
	}
	sessions.m[id] = sess
	sessions.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": url, "session": id, "expires_in_sec": 600})
}

// qoderPoll GET /api/qoder/device/poll?session=xxx：轮询一次授权结果。
// done=true 时凭据已入池，返回 account_id。
func (s *Server) qoderPoll(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("session")
	sessions.mu.Lock()
	sess, ok := sessions.m[id]
	sessions.mu.Unlock()
	if !ok {
		errJSON(w, http.StatusNotFound, "会话不存在或已过期，请重新发起")
		return
	}
	p, ok := s.h.Registry().Get(core.PlatformQoder)
	if !ok {
		errJSON(w, http.StatusNotImplemented, "qoder provider 未注册")
		return
	}
	qp := p.(*qoder.Provider)
	cred, done, err := qp.PollDevice(r.Context(), sess)
	if err != nil {
		sessions.mu.Lock()
		delete(sessions.m, id)
		sessions.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "done": false, "error": err.Error()})
		return
	}
	if !done {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "done": false})
		return
	}
	// 授权完成：入池并清理会话。
	sessions.mu.Lock()
	delete(sessions.m, id)
	sessions.mu.Unlock()
	aid, err := s.saveQoderCred(cred)
	if err != nil {
		errJSON(w, http.StatusInternalServerError, "入池失败: "+err.Error())
		return
	}
	s.logBuf.add("INFO", "Qoder 账号已通过设备授权入池 [account="+cred.AccountID+"]")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "done": true, "account_id": cred.AccountID, "id": aid})
}

// saveQoderCred 把新凭据写入 store（已有账号只更新凭据）。
func (s *Server) saveQoderCred(cred *provider.Credential) (string, error) {
	return s.saveCred(cred, "Qoder ")
}

// saveCred 通用凭据入池：已有账号只更新凭据，新账号整条入池。
func (s *Server) saveCred(cred *provider.Credential, labelPrefix string) (string, error) {
	id := store.MakeID(cred.Platform, cred.Region, cred.AccountID)
	if _, ok := s.h.Store().Get(id); ok {
		return id, s.h.Store().UpdateCredential(id, cred)
	}
	acc := &store.Account{
		Platform:   cred.Platform,
		Region:     cred.Region,
		AccountID:  cred.AccountID,
		Label:      labelPrefix + cred.AccountID,
		Enabled:    true,
		Credential: cred,
	}
	if err := s.h.Store().Upsert(acc); err != nil {
		return "", err
	}
	return acc.ID, nil
}

// doubaoImportLocal POST /api/doubao/import-local：从本机豆包客户端 /
// Chrome / Edge / Brave 的 Cookie 库自动发现并导入全部豆包登录态。
func (s *Server) doubaoImportLocal(w http.ResponseWriter, r *http.Request) {
	p, ok := s.h.Registry().Get(core.PlatformDoubao)
	if !ok {
		errJSON(w, http.StatusNotImplemented, "豆包 provider 未启用（config.doubao.enabled）")
		return
	}
	dp, dok := p.(*doubao.Provider)
	if !dok {
		errJSON(w, http.StatusInternalServerError, "provider 类型断言失败")
		return
	}
	res := doubao.ImportLocal()
	if len(res.Cookies) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "imported": 0, "message": res.Message})
		return
	}
	imported := 0
	for _, ck := range res.Cookies {
		cred, lerr := dp.Login(r.Context(), "cookie", map[string]string{"cookie": ck}, nil)
		if lerr != nil {
			continue
		}
		if _, serr := s.saveCred(cred, "豆包 "); serr == nil {
			imported++
			s.logBuf.add("INFO", "豆包账号已从本机 Cookie 库导入 [account="+cred.AccountID+"]")
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "imported": imported, "found": len(res.Cookies)})
}

// doubaoLogin POST /api/doubao/login {"cookie": "..."}：校验 Cookie 并入池。
// Cookie 不落日志、不进错误信息。
func (s *Server) doubaoLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cookie string `json:"cookie"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil {
		errJSON(w, http.StatusBadRequest, "请求体非法")
		return
	}
	p, ok := s.h.Registry().Get(core.PlatformDoubao)
	if !ok {
		errJSON(w, http.StatusNotImplemented, "豆包 provider 未启用（config.doubao.enabled）")
		return
	}
	dp, dok := p.(*doubao.Provider)
	if !dok {
		errJSON(w, http.StatusInternalServerError, "provider 类型断言失败")
		return
	}
	cred, err := dp.Login(r.Context(), "cookie", map[string]string{"cookie": body.Cookie}, nil)
	if err != nil {
		errJSON(w, http.StatusBadRequest, err.Error())
		return
	}
	aid, err := s.saveCred(cred, "豆包 ")
	if err != nil {
		errJSON(w, http.StatusInternalServerError, "入池失败: "+err.Error())
		return
	}
	s.logBuf.add("INFO", "豆包账号已通过 Cookie 入池 [account="+cred.AccountID+"]")
	// 顺手回读一次余额，让面板立刻有数据（失败不影响入池）。
	if _, berr := dp.Balance(r.Context(), cred); berr != nil {
		s.logBuf.add("WARN", "豆包账号额度回读失败（可在面板重试）: "+berr.Error())
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "account_id": cred.AccountID, "id": aid})
}

// customServices GET /api/custom/services：自定义服务名列表。
func (s *Server) customServices(w http.ResponseWriter, r *http.Request) {
	p, ok := s.h.Registry().Get(core.PlatformCustom)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "services": []string{}})
		return
	}
	cp, cok := p.(*custom.Provider)
	if !cok {
		errJSON(w, http.StatusInternalServerError, "provider 类型断言失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "services": cp.Services()})
}

// customLogin POST /api/custom/login。
func (s *Server) customLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Service    string `json:"service"`
		Credential string `json:"credential"`
		TOTPSecret string `json:"totp_secret"`
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 32<<10))
	if err != nil || json.Unmarshal(b, &body) != nil {
		errJSON(w, http.StatusBadRequest, "请求体非法")
		return
	}
	p, ok := s.h.Registry().Get(core.PlatformCustom)
	if !ok {
		errJSON(w, http.StatusNotImplemented, "custom provider 未启用（config.custom_services 非空）")
		return
	}
	cp := p.(*custom.Provider)
	cred, lerr := cp.Login(r.Context(), "service", map[string]string{
		"service": body.Service, "credential": body.Credential, "totp_secret": body.TOTPSecret,
	}, nil)
	if lerr != nil {
		errJSON(w, http.StatusBadRequest, lerr.Error())
		return
	}
	aid, serr := s.saveCred(cred, "自定义 ")
	if serr != nil {
		errJSON(w, http.StatusInternalServerError, "入池失败: "+serr.Error())
		return
	}
	s.logBuf.add("INFO", "自定义服务账号已入池 [service="+body.Service+"]")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "account_id": cred.AccountID, "id": aid})
}

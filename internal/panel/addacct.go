package panel

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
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
	id := store.MakeID(cred.Platform, cred.Region, cred.AccountID)
	if _, ok := s.h.Store().Get(id); ok {
		return id, s.h.Store().UpdateCredential(id, cred)
	}
	acc := &store.Account{
		Platform:   cred.Platform,
		Region:     cred.Region,
		AccountID:  cred.AccountID,
		Label:      "Qoder " + cred.AccountID,
		Enabled:    true,
		Credential: cred,
	}
	if err := s.h.Store().Upsert(acc); err != nil {
		return "", err
	}
	return acc.ID, nil
}

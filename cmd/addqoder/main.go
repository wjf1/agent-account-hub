// addqoder 把一个 Qoder 中国版账号加入 hub 账号池。
//
// 用法（在仓库根目录）：
//
//	go run ./cmd/addqoder -config config.json                  # 设备授权流：打印 URL → 浏览器确认 → 自动轮询
//	go run ./cmd/addqoder -config config.json -pat pt-xxxx     # PAT 流
//	go run ./cmd/addqoder -config config.json -token dt-xxxx   # 手动贴 token（可选 -refresh drt-xxxx）
//
// 成功后账号写入 data_dir（凭据 AES-GCM 加密），并做一次额度回读验证。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/wjf1/agent-account-hub/internal/hub"
	"github.com/wjf1/agent-account-hub/internal/provider"
	"github.com/wjf1/agent-account-hub/internal/providers/qoder"
	"github.com/wjf1/agent-account-hub/internal/store"
)

// storeSaver 把凭据写进 store：已有账号只更新凭据，新账号整条入池。
type storeSaver struct{ st *store.Store }

// SaveCredential 实现 qoder.CredentialSaver。
func (s storeSaver) SaveCredential(cred *provider.Credential) error {
	id := store.MakeID(cred.Platform, cred.Region, cred.AccountID)
	if _, ok := s.st.Get(id); ok {
		return s.st.UpdateCredential(id, cred)
	}
	return s.st.Upsert(&store.Account{
		Platform:   cred.Platform,
		Region:     cred.Region,
		AccountID:  cred.AccountID,
		Label:      "Qoder " + shortID(cred.AccountID),
		Enabled:    true,
		Credential: cred,
	})
}

// shortID 账号 ID 太长时截尾显示。
func shortID(s string) string {
	if len(s) > 12 {
		return s[:8] + "…" + s[len(s)-4:]
	}
	return s
}

func main() {
	cfgPath := flag.String("config", "config.json", "hub 配置文件路径")
	pat := flag.String("pat", "", "个人访问令牌（pt- 开头）")
	token := flag.String("token", "", "手动 access token（dt- 开头）")
	refresh := flag.String("refresh", "", "手动 refresh token（drt- 开头，可选）")
	flag.Parse()

	cfg, err := hub.LoadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取配置失败:", err)
		os.Exit(1)
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "打开存储失败:", err)
		os.Exit(1)
	}
	defer st.Close()

	p := qoder.New("")
	saver := storeSaver{st: st}
	p.SetSaver(saver)

	kind := "device"
	var input map[string]string
	switch {
	case *pat != "":
		kind, input = "pat", map[string]string{"personal_token": *pat}
	case *token != "":
		kind, input = "manual", map[string]string{"access_token": *token, "refresh_token": *refresh}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()

	interact := func(prompt string) (string, error) {
		fmt.Println("================================================================")
		fmt.Println(prompt)
		fmt.Println("================================================================")
		fmt.Println("→ 在浏览器打开上面的链接并确认授权；本工具每 3 秒自动轮询，最多等 10 分钟。")
		return "ok", nil
	}

	fmt.Println("登录方式:", kind)
	cred, err := p.Login(ctx, kind, input, interact)
	if err != nil {
		fmt.Fprintln(os.Stderr, "登录失败:", err)
		os.Exit(1)
	}
	fmt.Println("登录成功: account_id =", cred.AccountID, " access 到期 =", cred.ExpiresAt.Format("2006-01-02 15:04"))

	if err := saver.SaveCredential(cred); err != nil {
		fmt.Fprintln(os.Stderr, "入池失败:", err)
		os.Exit(1)
	}

	// 额度回读验证整条链路。
	b, berr := p.Balance(ctx, cred)
	if berr != nil {
		if errors.Is(berr, qoder.ErrSessionDead()) {
			fmt.Fprintln(os.Stderr, "额度回读判定凭据失效（异常，刚登录的 token 不应失效）")
			os.Exit(1)
		}
		fmt.Println("⚠ 额度回读失败（不影响入池，稍后可在面板重试）:", berr)
	} else {
		fmt.Printf("额度回读成功: %.0f %s（构成 %v）\n", b.Total, b.Currency, b.Detail)
	}
	fmt.Println("✅ 已入池 id =", store.MakeID(cred.Platform, cred.Region, cred.AccountID))
	fmt.Println("   现在可启动 hub（go run ./cmd/hub -config config.json），调度器会按计划签到。")
}

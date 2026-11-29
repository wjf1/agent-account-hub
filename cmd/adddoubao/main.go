// adddoubao 把一个豆包账号加入 hub 账号池。
//
// 用法：
//
//	go run ./cmd/adddoubao -config config.json -cookie "sessionid=...; sessionid_ss=..."
//
// Cookie 在浏览器登录 doubao.com 后按 F12 → Network → 任意请求 → 复制整串
// Cookie 获得（必须含 sessionid 或 sessionid_ss）。Cookie 等同登录态，请勿
// 泄露；本工具只将其加密落盘到 data/，不打印明文。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/wjf1/agent-account-hub/internal/hub"
	"github.com/wjf1/agent-account-hub/internal/providers/doubao"
	"github.com/wjf1/agent-account-hub/internal/store"
)

func main() {
	cfgPath := flag.String("config", "config.json", "hub 配置文件路径")
	cookie := flag.String("cookie", "", "浏览器整串 Cookie（必须含 sessionid 或 sessionid_ss）")
	flag.Parse()
	if *cookie == "" {
		fmt.Fprintln(os.Stderr, "用法: adddoubao -config config.json -cookie \"sessionid=...; ...\"")
		os.Exit(1)
	}
	cfg, err := hub.LoadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取配置失败:", err)
		os.Exit(1)
	}
	if !cfg.Doubao.Enabled {
		fmt.Fprintln(os.Stderr, "⚠ config.json 的 doubao.enabled 为 false，账号能入池但不会被调度；如需启用请改为 true 后重启 hub。")
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "打开存储失败:", err)
		os.Exit(1)
	}
	defer st.Close()

	p := doubao.New("", cfg.Doubao.CheckinEnabled)
	cred, err := p.Login(context.Background(), "cookie", map[string]string{"cookie": *cookie}, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Cookie 校验失败:", err)
		os.Exit(1)
	}
	acc := &store.Account{
		Platform:   cred.Platform,
		Region:     cred.Region,
		AccountID:  cred.AccountID,
		Label:      "豆包 " + cred.AccountID,
		Enabled:    true,
		Credential: cred,
	}
	if err := st.Upsert(acc); err != nil {
		fmt.Fprintln(os.Stderr, "入池失败:", err)
		os.Exit(1)
	}
	// 顺手验证额度链路。
	if _, berr := p.Balance(context.Background(), cred); berr != nil {
		fmt.Println("⚠ 额度回读失败（不影响入池，可在面板重试）:", berr)
	} else {
		fmt.Println("额度回读成功")
	}
	fmt.Println("✅ 已入池 id =", store.MakeID(cred.Platform, cred.Region, cred.AccountID))
}

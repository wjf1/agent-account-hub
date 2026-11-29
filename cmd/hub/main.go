// Command hub 启动多平台账号池网关。
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/wjf1/agent-account-hub/internal/hub"
	"github.com/wjf1/agent-account-hub/internal/panel"
	versionpkg "github.com/wjf1/agent-account-hub/internal/version"
)

// version 从 internal/version 统一读取（面板 API 与前端徽章共用）。
var version = versionpkg.Version

func main() {
	cfgPath := flag.String("config", "config.json", "配置文件路径")
	showVer := flag.Bool("version", false, "输出版本号")
	flag.Parse()
	if *showVer {
		println("agent-account-hub " + version)
		return
	}

	cfg, err := hub.LoadConfig(*cfgPath)
	if err != nil {
		println("读取配置失败: " + err.Error())
		os.Exit(1)
	}
	if abs, err := filepath.Abs(cfg.DataDir); err == nil {
		cfg.DataDir = abs
	}
	cfgPathAbs := *cfgPath
	if abs, err := filepath.Abs(cfgPathAbs); err == nil {
		cfgPathAbs = abs // 面板热应用写盘必须落同一文件（相对路径会随 cwd 漂移）
	}

	log := hub.Logger()
	slog.SetDefault(log)

	h, err := hub.New(cfg, log)
	if err != nil {
		println("初始化失败: " + err.Error())
		os.Exit(1)
	}
	defer h.Stop()

	srv := panel.New(h, cfg.PanelKey, cfg.Listen, cfgPathAbs)
	// 日志同时写 stderr 与面板环形缓冲；Hub 内部的日志器在 New 之后替换。
	log = slog.New(multiHandler{hs: []slog.Handler{
		slog.NewTextHandler(os.Stderr, nil),
		srv.LogHandler(),
	}})
	slog.SetDefault(log)
	h.SetLogger(log)
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		println("监听失败 " + cfg.Listen + ": " + err.Error())
		os.Exit(1)
	}
	log.Info("面板已启动", "listen", cfg.Listen, "version", version)

	go h.Start(ctx)

	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("HTTP 服务退出", "err", err)
			cancel()
		}
	}()

	<-ctx.Done()
	log.Info("正在关闭…")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	_ = httpSrv.Shutdown(shutdownCtx)
}

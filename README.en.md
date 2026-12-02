[English](README.en.md) | [简体中文](README.md)

# agent-account-hub · Multi-Platform AI Tool Account Pool Gateway

> Unified management for AI coding tool accounts (WorkBuddy / Qoder / Doubao): credit check-ins, balance patrol, credential keep-alive, task scheduling. **Accounts only, no inference** — inference keeps going through each platform's own gateway.

![Version](https://img.shields.io/badge/version-0.2.2-blue) ![Go](https://img.shields.io/badge/Go-1.27.4-00ADD8) ![License](https://img.shields.io/badge/License-MIT-green)

Multi-platform account pool · unified check-in / credits / keep-alive · single binary · web panel

![Panel](docs/panel.png)

## Why

Existing open-source "multi-platform check-in" projects are either desktop account switchers (Rust/Tauri), inference gateways with check-in bolted on, or tiny one-off scripts. **The combination of "Go single binary + web panel + multi-dimension credit dashboard + inference/account separation + extensible providers" did not exist.**

Key design decisions:

1. **Inference and accounts are separated** — the hub never touches inference traffic.
2. **WorkBuddy runs in proxy mode** — it talks to your deployed wb2api over HTTP and holds no WorkBuddy credentials, so token refresh has exactly one owner (no refresh-token double-spend).
3. **Extensible providers** — adding a platform = implementing a 4-method interface + registering. Scheduler and panel stay untouched.

## Features

- **Provider contract**: `Login / Refresh / Run / Balance` + registry.
- **Unified result semantics**: seven states (`success / already / blocked / rate_limited / pending / session_dead / unknown`) — the panel only understands these.
- **Scheduler**: daily first run with per-account stable jitter, window catch-up rounds, serial per-account execution.
- **WorkBuddy adapter**: read-only account sync from wb2api; check-in / balance / keep-alive proxied.
- **Gateway view**: a "Gateway" card at the top of the panel proxies wb2api's pool status / usage aggregates / recent requests, so account health, credit burn, request success rate and latency on the gateway side are visible from the single hub entry point (24h / 72h / 7d / all windows), with a direct link to the wb2api panel. Includes per-model and per-account aggregate tables (requests / errors / tokens / credits / latency / prefix-cache hit rate, top 8 by request count).
- **Qoder adapter (CN)**: PKCE device-flow login, PAT exchange, campaign check-in, quota normalization, strict refresh-token rotation with forced persistence.
- **Web panel**: KPI overview, account table (per-platform filter, credits bar, inline actions), add-account via device flow, per-account credit trend, ring log.
- **Webhook notifications**: alert-only mode by default (session_dead / blocked / rate-limited / unknown).
- **Encrypted storage**: credentials sealed with AES-256-GCM, atomic writes, key never committed.
- **Zero dependencies**: pure Go standard library, single binary, frontend embedded.

## Quick Start

Prerequisite: Go 1.27.4+ (the `toolchain` directive downloads it automatically). For WorkBuddy, a deployed [wb2api](https://github.com/wjf1/workbuddy2api-panel) instance (default `127.0.0.1:7863`).

```bash
git clone https://github.com/wjf1/agent-account-hub.git
cd agent-account-hub
go build -o aah.exe ./cmd/hub
cp config.example.json config.json   # fill in wb2api api_key
./aah.exe -config config.json
# Panel: http://127.0.0.1:7870/
```

## Configuration

Copy `config.example.json` to `config.json`. Key fields:

| Field | Default | Notes |
|---|---|---|
| `listen` | `127.0.0.1:7870` | Keep loopback; non-loopback requires `panel_key` |
| `data_dir` | `data` | Use forward slashes in JSON on Windows |
| `workbuddy.base_url` / `api_key` | `http://127.0.0.1:7863` | wb2api address and its `api_key` |
| `webhook.enabled` / `url` / `secret` / `format` | empty | Notification channel; `format`: `json` / `dingtalk` / `feishu` / `telegram` |
| `webhook.only_alert` | `true` | Alert-only; `false` pushes every task result |
| `webhook.credit_thresholds` | `{}` | Per-platform credit minimum, e.g. `{"workbuddy": 500}`; alert once per account per day |
| `webhook.email` | off | SMTP channel: `host` (e.g. `smtp.qq.com:465`) / `user` / `pass` / `to` (comma-separated) |
| `scheduler.crons` | `[]` | Cron jobs: `{name, expr, kind, platform, group, enabled}`, 5-field expressions (UTC+8) |
| `doubao.enabled` / `checkin_enabled` | `true` / `false` | Doubao adapter registration / explicit check-in opt-in |
| `custom_services` | `[]` | Custom HTTP check-in services: `{name, url, method, auth_style, headers, body, success_keyword, fail_keywords, credits_path}` |

Add a Qoder account from the panel ("添加账号" → device flow), or via CLI:

```bash
go run ./cmd/addqoder -config config.json   # prints an authorization URL
```

## Risk Control

- Check-in times are jittered per account; multi-account operations are spaced ≥3s.
- Repeated failures cool the account down; upstream rejections map to `blocked` and are never retried; `session_dead` stops scheduling until re-login.
- Credentials stay on this machine; the panel listens on loopback by default and API responses never contain secrets.
- Use only accounts you are authorized to operate; you bear the consequences of platform ToS violations.

## Roadmap

- Shipped (since v0.2.0): Qoder dual region, Doubao, history & stats, threshold alerts, multi-channel notifications, custom platforms, cron scheduling, live config editing.
- **Next candidates**: TOTP pass-code support (differentiation pivot 2), browser automation fallback (HAR replay), multi-user permissions, email channel field test.

## Contributing

Issues and PRs welcome. Development conventions live in [AGENTS.md](AGENTS.md); current progress and TODOs in [HANDOFF.md](HANDOFF.md).

## License

[MIT](LICENSE) © 2026 wjf1

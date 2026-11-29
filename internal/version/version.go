// Package version 是版本号的单一事实来源：
// main.go 的 -version 输出、面板 API（/api/overview、/healthz）与前端徽章都从这里读。
// 发版时只改这一处（对照 CHANGELOG / tag）。
package version

// Version 是当前发布版本。
const Version = "0.2.1"

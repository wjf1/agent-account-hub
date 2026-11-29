// Package qoder 实现 Qoder（中国版优先）的账号池适配器。
//
// 协议要点（源自 qoder2api-hub / xu 面板 / Qoder-Daily 三个开源实现的交叉核对）：
//   - 活动平台用「最小请求头」：Accept / UA:Qoder / Bearer / cosy-clienttype:10 /
//     cosy-version:0.4.8。缺 UA 或 cosy 头会返回 200 + 空活动列表（不报错）；
//     CN 版发全套 cosy-machine* 反而被过滤。
//   - refresh token 严格轮换：每次 refresh 都会换新 RT，必须立即写回并串行化。
//   - 「今天」按东八区 10:00 换轮次：startAt 在本轮起点之前的 CLAIMED 是昨天的。
package qoder

import (
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// 中国版常量。
const (
	baseCN       = "https://openapi.qoder.com.cn"
	websiteCN    = "https://qoder.com.cn"
	clientIDCN   = "1c5e33e1-364d-4ce6-b02c-acaa81274a5c"
	redirectCN   = "qoder-work-cn://"
	uaBusinessCN = "QoderWork/1.1.75" // openapi 业务请求 UA（CN）
	uaCampaign   = "Qoder"            // 活动平台 UA（CN/Intl 相同）
	cosyVersion  = "0.4.8"            // 桌面端活动平台版本
	clientType   = "10"               // 桌面端
)

// 国际版常量。关键差异：无 redirect_uri、nonce 为 32-hex、
// 活动头需要完整设备身份（真指纹）、quota/usage 不稳定需候选矩阵。
const (
	baseIntl       = "https://openapi.qoder.sh"
	websiteIntl    = "https://qoder.com"
	clientIDIntl   = "e883ade2-e6e3-4d6d-adf7-f92ceff5fdcb"
	uaBusinessIntl = "Qoder/1.1.75"
	// envIntl / envCN 是官方 runtime-info 的环境码：给错码会派生另一套身份，
	// 上游静默不下发每日活动（2026-11-10 xu 面板实测结论）。
	envIntl = "3"
	envCN   = "0"
)

// realmCfg 按地域返回协议配置。
type realmCfg struct {
	base       string
	website    string
	clientID   string
	uaBusiness string
	redirect   string // 空 = 授权 URL 不发 redirect_uri（Intl）
	nonceHex   bool   // true = nonce 用 32-hex（Intl）；false = 带横线 uuid4（CN）
	envCode    string // runtime-info 环境码
	fullDevice bool   // 活动头带完整设备身份（Intl）；CN 只发最小头
}

func realmOf(r core.Region) realmCfg {
	if r == core.RegionGlobal {
		return realmCfg{
			base: baseIntl, website: websiteIntl, clientID: clientIDIntl,
			uaBusiness: uaBusinessIntl, redirect: "", nonceHex: true,
			envCode: envIntl, fullDevice: true,
		}
	}
	return realmCfg{
		base: baseCN, website: websiteCN, clientID: clientIDCN,
		uaBusiness: uaBusinessCN, redirect: redirectCN, nonceHex: false,
		envCode: envCN, fullDevice: false,
	}
}

// openapi 业务路径。
const (
	pathDevicePoll    = "/api/v1/deviceToken/poll"
	pathDeviceRefresh = "/api/v1/deviceToken/refresh"
	pathJobExchange   = "/api/v1/jobToken/exchange"
	pathJobRefresh    = "/api/v1/jobToken/refresh"
	pathUserinfo      = "/api/v1/userinfo"
	pathQuotaUsage    = "/api/v2/quota/usage"
	pathMeUsage       = "/api/v1/me/usage"
	pathCampaigns     = "/sash/api/v1/me/campaigns"
	pathClaimFmt      = "/sash/api/v1/me/campaigns/%s/claim"
	pathRewardFmt     = "/sash/api/v1/me/campaigns/%s/reward"
)

// 登录轮询参数。
const (
	loginTTL     = 10 * time.Minute
	loginPollGap = 3 * time.Second
	// refreshWindow 是本地到期前的续期提前量。
	refreshWindow = 2 * time.Minute
)

// campaign 的 actionType / claimStatus 取值。
const (
	actionClaimBenefit = "CLAIM_BENEFIT"
	claimStatusClaimed = "CLAIMED"
)

// failureCode 取值（BLOCKED 时的细分原因）。
const (
	failSamePerson = "SAME_PERSON_ALREADY_CLAIMED"
	failOutOfStock = "REDEMPTION_CODE_OUT_OF_STOCK"
	failNotActive  = "CAMPAIGN_NOT_ACTIVE"
)

// 会话死亡标记（响应体里出现即判凭据失效）。
var sessionDeadMarkers = []string{"TOKEN_EXPIRE", "12153", "Offline user session not found"}

// tzCST 是 Qoder 计算「今天」的东八区。
var tzCST = time.FixedZone("UTC+8", 8*60*60)

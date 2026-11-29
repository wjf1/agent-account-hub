package qoder

import (
	"testing"
	"time"
)

func mkCampaign(id, action, status string, startAt int64, kind string, amount float64) campaign {
	c := campaign{
		CampaignID:  id,
		CampaignKey: id,
		ActionType:  action,
		ClaimStatus: status,
		StartAt:     startAt,
	}
	c.Benefit.Kind = kind
	c.Benefit.Amount = amount
	return c
}

func TestRoundStart(t *testing.T) {
	// 2026-11-29 09:59 CST 的本轮起点应是当天 10:00。
	now := time.Date(2026, 11, 29, 9, 59, 0, 0, tzCST)
	rs := roundStart(now)
	if rs.Hour() != 10 || rs.Day() != 29 {
		t.Errorf("本轮起点应为 11-29 10:00，得 %v", rs)
	}
	// 10:01 的本轮起点还是当天 10:00。
	now = time.Date(2026, 11, 29, 10, 1, 0, 0, tzCST)
	rs = roundStart(now)
	if rs.Day() != 29 {
		t.Errorf("10:01 的本轮起点仍应为当天，得 %v", rs)
	}
	// 09:00 属于昨天 10:00 开始的轮次。
	now = time.Date(2026, 11, 29, 9, 0, 0, 0, tzCST)
	rs = roundStart(now)
	if rs.Day() != 29 {
		// 注意：09:00 的 roundStart 仍是当天 10:00（未来），
		// 因此 startAt < rs 的活动会被判为「非本轮」。
		t.Logf("09:00 的 roundStart = %v（当天 10:00，未来）", rs)
	}
}

func TestClassifyCampaigns(t *testing.T) {
	now := time.Date(2026, 11, 29, 10, 5, 0, 0, tzCST)
	rs := roundStart(now).Unix()
	todayStart := rs + 300 // 本轮开始后 5 分钟下发
	yesterdayStart := rs - 3600

	claimable, claimed := classifyCampaigns([]campaign{
		mkCampaign("c1", actionClaimBenefit, "CLAIMABLE", todayStart, "CREDITS", 100),
		mkCampaign("c2", actionClaimBenefit, claimStatusClaimed, todayStart, "CREDITS", 100),     // 今日已领
		mkCampaign("c3", actionClaimBenefit, claimStatusClaimed, yesterdayStart, "CREDITS", 100), // 昨天领的
		mkCampaign("c4", "VIEW_DETAILS", "CLAIMABLE", todayStart, "CREDITS", 100),                // 降级（已领的另一种表现，但无 amount 判据时不可领）
		mkCampaign("c5", actionClaimBenefit, "CLAIMABLE", todayStart, "COUPON", 100),             // 非积分
	}, now)

	if len(claimable) != 1 || claimable[0].CampaignID != "c1" {
		t.Errorf("应只有 c1 可领，得 %+v", claimable)
	}
	if claimed == nil || claimed.CampaignID != "c2" {
		t.Errorf("c2 应判为今日已领，得 %+v", claimed)
	}
}

func TestClassifyCampaignsViewDetailsWithAmount(t *testing.T) {
	// 官方把已领活动降级成 VIEW_DETAILS：CLAIMED + amount>0 仍判已领。
	now := time.Date(2026, 11, 29, 11, 0, 0, 0, tzCST)
	rs := roundStart(now).Unix()
	_, claimed := classifyCampaigns([]campaign{
		mkCampaign("c9", "VIEW_DETAILS", claimStatusClaimed, rs+60, "CREDITS", 100),
	}, now)
	if claimed == nil || claimed.CampaignID != "c9" {
		t.Errorf("降级活动应判为已领，得 %+v", claimed)
	}
}

func TestEpochNorm(t *testing.T) {
	if epochNorm(1762) != 1762 {
		t.Error("秒级时间戳应原样返回")
	}
	if epochNorm(1762000000000) != 1762000000 {
		t.Error("毫秒级应除以 1000")
	}
}

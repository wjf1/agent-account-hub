package doubao

import (
	"context"
	"fmt"
	"net/http"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// v3DetailResp 是签到状态接口（v3）。
type v3DetailResp struct {
	envelope
	Data struct {
		Tasks []struct {
			TaskKind     string `json:"task_kind"`
			DailyCheckin struct {
				CheckedInToday bool `json:"checked_in_today"`
				ContinuousDays int  `json:"continuous_days"`
				Reward         struct {
					RewardAmount int `json:"reward_amount"`
				} `json:"reward"`
			} `json:"daily_checkin"`
		} `json:"tasks"`
	} `json:"data"`
}

// landingResp 是领取接口响应。
type landingResp struct {
	envelope
	Data struct {
		Idempotent   bool `json:"idempotent"`
		RewardAmount int  `json:"reward_amount"`
	} `json:"data"`
}

// checkinOnce 执行一次签到：v3 状态 → 判定 → 领取 → 回读确认。
// 仅个人账号可用；工作版返回 710010702（归 blocked，不算故障）。
func (p *Provider) checkinOnce(ctx context.Context, view *credentialView) (*core.TaskResult, error) {
	hc := &httpClient{base: p.base, hc: sharedClient}
	// 1) 状态判定。
	var st v3DetailResp
	code, _, err := hc.do(ctx, http.MethodPost, pathCheckinV3, view.cookie,
		map[string]string{"campaign_group_code": checkinScene}, &st)
	if err != nil {
		return nil, err
	}
	if biz := codeOf(&st.envelope); biz != "" || code >= 400 {
		return classify(core.TaskCheckin, code, biz, st.Msg), nil
	}
	var task *struct {
		CheckedInToday bool
		Amount         int
		Days           int
	}
	for i := range st.Data.Tasks {
		if st.Data.Tasks[i].TaskKind == "daily_signin" {
			task = &struct {
				CheckedInToday bool
				Amount         int
				Days           int
			}{
				CheckedInToday: st.Data.Tasks[i].DailyCheckin.CheckedInToday,
				Amount:         st.Data.Tasks[i].DailyCheckin.Reward.RewardAmount,
				Days:           st.Data.Tasks[i].DailyCheckin.ContinuousDays,
			}
			break
		}
	}
	if task == nil {
		// 无 daily_signin 任务 = 工作版/企业号。
		return mk(core.TaskCheckin, core.StatusBlocked, "该账号无签到任务（工作版或活动未开放）", codeNoActivity), nil
	}
	if task.CheckedInToday {
		return mk(core.TaskCheckin, core.StatusAlready,
			fmt.Sprintf("今日已签到（连签 %d 天）", task.Days), ""), nil
	}
	// 2) 领取。
	var lp landingResp
	code, _, err = hc.do(ctx, http.MethodPost, pathCheckin, view.cookie,
		map[string]string{"scene": checkinScene}, &lp)
	if err != nil {
		return nil, err
	}
	if biz := codeOf(&lp.envelope); biz != "" || code >= 400 {
		return classify(core.TaskCheckin, code, biz, lp.Msg), nil
	}
	// 3) 回读确认（豆包判定两层：回执 + 回读；单看回执不算数）。
	var re v3DetailResp
	code, _, err = hc.do(ctx, http.MethodPost, pathCheckinV3, view.cookie,
		map[string]string{"campaign_group_code": checkinScene}, &re)
	if err != nil {
		return mk(core.TaskCheckin, core.StatusPending, "领取已提交，回读失败，稍后自动确认", ""), nil
	}
	for i := range re.Data.Tasks {
		if re.Data.Tasks[i].TaskKind == "daily_signin" && re.Data.Tasks[i].DailyCheckin.CheckedInToday {
			return mk(core.TaskCheckin, core.StatusSuccess,
				fmt.Sprintf("签到成功 +%d（连签 %d 天）", lp.Data.RewardAmount, re.Data.Tasks[i].DailyCheckin.ContinuousDays), ""), nil
		}
	}
	return mk(core.TaskCheckin, core.StatusPending, "领取已提交，回读未确认，稍后自动复查", ""), nil
}

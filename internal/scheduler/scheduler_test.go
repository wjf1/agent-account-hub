package scheduler

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
	"github.com/wjf1/agent-account-hub/internal/store"
)

// fakeProvider 是最小 Provider 桩。
type fakeProvider struct{ tasks []core.TaskKind }

func (f *fakeProvider) ID() core.Platform { return core.PlatformWorkBuddy }
func (f *fakeProvider) Capabilities() core.Capabilities {
	return core.Capabilities{Tasks: f.tasks, Regions: []core.Region{core.RegionCN}}
}
func (f *fakeProvider) Login(context.Context, string, map[string]string, func(string) (string, error)) (*provider.Credential, error) {
	return nil, nil
}
func (f *fakeProvider) Refresh(_ context.Context, c *provider.Credential) (*provider.Credential, error) {
	return c, nil
}
func (f *fakeProvider) Run(context.Context, *provider.Credential, core.TaskKind) (*core.TaskResult, error) {
	return &core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusSuccess, At: time.Now()}, nil
}
func (f *fakeProvider) Balance(context.Context, *provider.Credential) (*core.Balance, error) {
	return &core.Balance{Total: 1}, nil
}

// recordingRunner 记录被调用的任务，并把结果写回 store（模拟真实 runner 的落盘）。
type recordingRunner struct {
	mu    sync.Mutex
	st    *store.Store
	calls []struct {
		id   string
		kind core.TaskKind
	}
}

func (r *recordingRunner) RunTask(_ context.Context, a *store.Account, k core.TaskKind) (*core.TaskResult, error) {
	r.mu.Lock()
	r.calls = append(r.calls, struct {
		id   string
		kind core.TaskKind
	}{a.ID, k})
	r.mu.Unlock()
	res := &core.TaskResult{Kind: k, Status: core.StatusSuccess, At: time.Now()}
	if r.st != nil {
		_ = r.st.RecordResult(a.ID, *res)
	}
	return res, nil
}

func (r *recordingRunner) count(id string, k core.TaskKind) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.calls {
		if c.id == id && c.kind == k {
			n++
		}
	}
	return n
}

// fixedClock 固定 Now 到东八区某个时分。
func fixedClock(hh, mm int) func() {
	restore := Now
	Now = func() time.Time {
		return time.Date(2026, 11, 29, hh, mm, 0, 0, tzCST)
	}
	return func() { Now = restore }
}

func newTestSched(t *testing.T, cfg Config) (*Scheduler, *store.Store, *recordingRunner, *fakeProvider) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	reg := provider.NewRegistry()
	fp := &fakeProvider{tasks: []core.TaskKind{core.TaskCheckin, core.TaskBalance}}
	reg.Register(fp)
	rr := &recordingRunner{st: st}
	s := New(cfg, reg, st, rr, slog.New(slog.NewTextHandler(&discardWriter{}, nil)))
	return s, st, rr, fp
}

type discardWriter struct{}

func (*discardWriter) Write(p []byte) (int, error) { return len(p), nil }

func mkStoreAcc(uid string) *store.Account {
	return &store.Account{
		Platform: core.PlatformWorkBuddy, Region: core.RegionCN, AccountID: uid,
		Label: uid, Enabled: true,
		Credential: &provider.Credential{Platform: core.PlatformWorkBuddy, AccountID: uid, Secret: map[string]string{}},
	}
}

func TestParseHHMM(t *testing.T) {
	if parseHHMM("00:05") != 5 {
		t.Error("00:05 应为 5")
	}
	if parseHHMM("23:59") != 1439 {
		t.Error("23:59 应为 1439")
	}
	if parseHHMM("24:00") != -1 || parseHHMM("ab") != -1 || parseHHMM("") != -1 {
		t.Error("非法输入应返回 -1")
	}
}

func TestDailyFiresOncePerDay(t *testing.T) {
	defer fixedClock(9, 0)()
	cfg := Config{CheckinAt: "08:00", JitterMax: 0, BalanceIntervalMin: 0}
	s, st, rr, _ := newTestSched(t, cfg)
	a := mkStoreAcc("u1")
	_ = st.Upsert(a)
	s.onTick(context.Background())
	s.wg.Wait()
	if got := rr.count(a.ID, core.TaskCheckin); got != 1 {
		t.Fatalf("首轮应触发 1 次，得 %d", got)
	}
	s.onTick(context.Background())
	s.wg.Wait()
	if got := rr.count(a.ID, core.TaskCheckin); got != 1 {
		t.Errorf("同日第二轮不应再触发首轮，得 %d", got)
	}
}

func TestNotYetTime(t *testing.T) {
	defer fixedClock(7, 59)()
	s, st, rr, _ := newTestSched(t, Config{CheckinAt: "08:00", JitterMax: 0, BalanceIntervalMin: 0})
	a := mkStoreAcc("u1")
	_ = st.Upsert(a)
	s.onTick(context.Background())
	s.wg.Wait()
	if got := rr.count(a.ID, core.TaskCheckin); got != 0 {
		t.Errorf("未到时点不应触发，得 %d", got)
	}
}

func TestCatchUpSkipsWhenAlreadyChecked(t *testing.T) {
	defer fixedClock(8, 30)()
	s, st, rr, _ := newTestSched(t, Config{CheckinAt: "08:00", JitterMax: 0, CatchUpGapMin: 10, CatchUpRounds: 3, BalanceIntervalMin: 0})
	a := mkStoreAcc("u1")
	a.LastResult = map[core.TaskKind]core.TaskResult{
		core.TaskCheckin: {Kind: core.TaskCheckin, Status: core.StatusSuccess, At: time.Now()},
	}
	_ = st.Upsert(a)
	// 标记首轮已发（模拟同日已过首轮）。
	s.mu.Lock()
	s.firstDay[a.ID] = "2026-11-29"
	s.mu.Unlock()
	s.onTick(context.Background())
	s.wg.Wait()
	if got := rr.count(a.ID, core.TaskCheckin); got != 0 {
		t.Errorf("今日已签成功不应补拉，得 %d", got)
	}
}

func TestCatchUpFiresWhenUnfinished(t *testing.T) {
	defer fixedClock(8, 15)()
	s, st, rr, _ := newTestSched(t, Config{CheckinAt: "08:00", JitterMax: 0, CatchUpGapMin: 10, CatchUpRounds: 3, BalanceIntervalMin: 0})
	a := mkStoreAcc("u1")
	_ = st.Upsert(a)
	s.mu.Lock()
	s.firstDay[a.ID] = "2026-11-29"
	s.mu.Unlock()
	s.onTick(context.Background())
	s.wg.Wait()
	if got := rr.count(a.ID, core.TaskCheckin); got != 1 {
		t.Errorf("未签账号应触发补拉 1 次，得 %d", got)
	}
}

func TestSkipDisabledAndDead(t *testing.T) {
	defer fixedClock(9, 0)()
	s, st, rr, _ := newTestSched(t, Config{CheckinAt: "08:00", JitterMax: 0, BalanceIntervalMin: 0})
	off := mkStoreAcc("off")
	off.Enabled = false
	dead := mkStoreAcc("dead")
	dead.SessionDead = true
	_ = st.Upsert(off)
	_ = st.Upsert(dead)
	s.onTick(context.Background())
	s.wg.Wait()
	if rr.count(off.ID, core.TaskCheckin)+rr.count(dead.ID, core.TaskCheckin) != 0 {
		t.Error("停用 / 会话死的账号不应被调度")
	}
}

func TestBalanceInterval(t *testing.T) {
	defer fixedClock(9, 0)()
	// 签到时点设在 23:00（未到），隔离验证余额刷新逻辑。
	s, st, rr, _ := newTestSched(t, Config{CheckinAt: "23:00", JitterMax: 0, BalanceAt: "08:30", BalanceIntervalMin: 60})
	a := mkStoreAcc("u1")
	_ = st.Upsert(a)
	s.onTick(context.Background())
	s.wg.Wait()
	if got := rr.count(a.ID, core.TaskBalance); got != 1 {
		t.Fatalf("余额首轮应触发 1 次，得 %d", got)
	}
	// 同一分钟再 tick 不应重复刷。
	s.onTick(context.Background())
	s.wg.Wait()
	if got := rr.count(a.ID, core.TaskBalance); got != 1 {
		t.Errorf("间隔内不应重复刷余额，得 %d", got)
	}
}

func TestBalanceSkippedWhenCheckinDispatched(t *testing.T) {
	defer fixedClock(9, 0)()
	// 签到与余额同时到期：只发签到（签到完成后 Hub 会顺手刷余额）。
	s, st, rr, _ := newTestSched(t, Config{CheckinAt: "08:00", JitterMax: 0, BalanceAt: "08:30", BalanceIntervalMin: 60})
	a := mkStoreAcc("u1")
	_ = st.Upsert(a)
	s.onTick(context.Background())
	s.wg.Wait()
	if got := rr.count(a.ID, core.TaskCheckin); got != 1 {
		t.Errorf("签到应触发 1 次，得 %d", got)
	}
	if got := rr.count(a.ID, core.TaskBalance); got != 0 {
		t.Errorf("签到已发时不应单独发余额，得 %d", got)
	}
}

package hub

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// batchItemStatus 是批量任务的单项状态。
const (
	itemPending = "pending"
	itemRunning = "running"
	itemDone    = "done"
	itemSkipped = "skipped"
	itemError   = "error"
)

// batchItem 是批量任务的单账号条目。
type batchItem struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// batchState 是一次批量任务的状态（同一时刻至多一个在跑）。
type batchState struct {
	Seq     int         `json:"seq"`
	Kind    string      `json:"kind"`
	Total   int         `json:"total"`
	Done    int         `json:"done"`
	Items   []batchItem `json:"items"`
	Running bool        `json:"running"`
}

// batchRunner 是批量执行器：串行逐账号（风控间隔），可中途停止。
type batchRunner struct {
	mu   sync.Mutex
	cur  *batchState
	stop chan struct{}
}

// BatchOpts 是批量任务的过滤条件（空 = 全部）。
type BatchOpts struct {
	Platform string `json:"platform,omitempty"`
	Group    string `json:"group,omitempty"`
}

// StartBatch 启动一批任务；已有批次在跑时返回 false。
// 批量生命周期独立于 HTTP 请求（后台 goroutine 用 Background），停止只经 StopBatch。
func (h *Hub) StartBatch(kind string, ids []string) (int, int, bool, error) {
	return h.StartBatchFiltered(kind, ids, BatchOpts{})
}

// StartBatchFiltered 按平台/分组过滤后启动（ids 是候选全集）。
func (h *Hub) StartBatchFiltered(kind string, ids []string, opts BatchOpts) (int, int, bool, error) {
	h.batch.mu.Lock()
	if h.batch.cur != nil && h.batch.cur.Running {
		h.batch.mu.Unlock()
		return 0, 0, false, nil
	}
	h.batch.seq++
	items := make([]batchItem, 0, len(ids))
	for _, id := range ids {
		a, ok := h.st.Get(id)
		if ok {
			if opts.Platform != "" && string(a.Platform) != opts.Platform {
				continue
			}
			if opts.Group != "" && a.Group != opts.Group {
				continue
			}
		}
		label := id
		if a, ok := h.st.Get(id); ok && a.Label != "" {
			label = a.Label
		}
		items = append(items, batchItem{ID: id, Label: label, Status: itemPending})
	}
	st := &batchState{Seq: h.batch.seq, Kind: kind, Total: len(items), Items: items, Running: true}
	h.batch.cur = st
	h.batch.stop = make(chan struct{})
	stop := h.batch.stop
	seq := h.batch.seq
	h.batch.mu.Unlock()

	if len(items) == 0 {
		h.batch.mu.Lock()
		h.batch.cur = nil
		h.batch.seq--
		h.batch.mu.Unlock()
		return 0, 0, false, errEmptyBatch
	}
	go h.runBatch(context.Background(), kind, st, stop)
	return seq, len(items), true, nil
}

// errEmptyBatch 表示过滤后没有可执行的账号。
var errEmptyBatch = fmt.Errorf("所选范围内没有可执行任务的账号")

// runBatch 串行执行批次（账号间最小间隔 3s，风控红线）。
func (h *Hub) runBatch(ctx context.Context, kind string, st *batchState, stop chan struct{}) {
	defer func() {
		h.batch.mu.Lock()
		st.Running = false
		h.batch.mu.Unlock()
		h.log.Info("批量任务结束", "kind", kind, "done", st.Done, "total", st.Total)
	}()
	kindT := core.TaskKind(kind)
	for i := range st.Items {
		// 停止 / 生命周期结束：剩余全部标 skipped。
		select {
		case <-stop:
			h.markRemainingSkipped(st, i)
			return
		case <-ctx.Done():
			h.markRemainingSkipped(st, i)
			return
		default:
		}
		h.batch.mu.Lock()
		st.Items[i].Status = itemRunning
		h.batch.mu.Unlock()

		acc, ok := h.st.Get(st.Items[i].ID)
		var res *core.TaskResult
		var err error
		if !ok {
			h.batch.mu.Lock()
			st.Items[i].Status = itemSkipped
			st.Items[i].Message = "账号不存在"
			h.batch.mu.Unlock()
		} else {
			res, err = h.sched.RunNow(ctx, acc, kindT)
			h.batch.mu.Lock()
			switch {
			case err != nil && res == nil:
				st.Items[i].Status = itemError
				st.Items[i].Message = err.Error()
			case res != nil:
				st.Items[i].Status = itemDone
				st.Items[i].Message = res.Message
			default:
				st.Items[i].Status = itemError
				st.Items[i].Message = "未知错误"
			}
			h.batch.mu.Unlock()
		}
		h.batch.mu.Lock()
		st.Done++
		h.batch.mu.Unlock()

		// 账号间间隔（非最后一个时等待，可被停止打断）。
		if i < len(st.Items)-1 {
			select {
			case <-stop:
				h.markRemainingSkipped(st, i+1)
				return
			case <-ctx.Done():
				h.markRemainingSkipped(st, i+1)
				return
			case <-time.After(3 * time.Second):
			}
		}
	}
}

// markRemainingSkipped 把 start 起的剩余项标 skipped。
func (h *Hub) markRemainingSkipped(st *batchState, start int) {
	h.batch.mu.Lock()
	for i := start; i < len(st.Items); i++ {
		if st.Items[i].Status == itemPending || st.Items[i].Status == itemRunning {
			st.Items[i].Status = itemSkipped
			st.Items[i].Message = "已停止"
		}
	}
	st.Running = false
	h.batch.mu.Unlock()
}

// stopBatch 请求停止当前批次；无批次在跑返回 false。
func (h *Hub) StopBatch() bool {
	h.batch.mu.Lock()
	defer h.batch.mu.Unlock()
	if h.batch.cur == nil || !h.batch.cur.Running {
		return false
	}
	select {
	case <-h.batch.stop:
	default:
		close(h.batch.stop)
	}
	return true
}

// batchStatus 返回当前批次快照（无批次时 ok=false）。
func (h *Hub) BatchStatus() (*batchState, bool) {
	h.batch.mu.Lock()
	defer h.batch.mu.Unlock()
	if h.batch.cur == nil {
		return nil, false
	}
	cp := *h.batch.cur
	cp.Items = append([]batchItem(nil), h.batch.cur.Items...)
	return &cp, true
}

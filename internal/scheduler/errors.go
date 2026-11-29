package scheduler

import "errors"

// ErrBusy 表示该账号有任务正在执行，不能并发。
var ErrBusy = errors.New("scheduler: 账号任务正在执行中")

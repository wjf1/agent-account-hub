package store

import (
	"sort"
	"time"
)

// KindStat 是某平台某任务类型的统计行。
type KindStat struct {
	Platform string  `json:"platform"`
	Kind     string  `json:"kind"`
	Total    int     `json:"total"`
	OK       int     `json:"ok"` // success + already
	Fail     int     `json:"fail"`
	Rate     float64 `json:"rate"` // 0-1
}

// HistoryStats 统计最近 days 天的执行成功率（按平台 × 类型分组）。
// 统计口径：OK = success 或 already；pending / rate_limited 计入 total 但不算失败也不算成功。
func (s *Store) HistoryStats(days int) []KindStat {
	if s.hist == nil {
		return nil
	}
	s.hist.mu.Lock()
	defer s.hist.mu.Unlock()
	var cutoff time.Time
	if days > 0 {
		cutoff = time.Now().AddDate(0, 0, -days)
	}
	type key struct {
		p string
		k string
	}
	agg := map[key]*KindStat{}
	for _, r := range s.hist.records {
		if !cutoff.IsZero() && r.At.Before(cutoff) {
			continue
		}
		k := key{string(r.Platform), string(r.Kind)}
		st, ok := agg[k]
		if !ok {
			st = &KindStat{Platform: k.p, Kind: k.k}
			agg[k] = st
		}
		st.Total++
		switch r.Status {
		case "success", "already":
			st.OK++
		case "blocked", "session_dead", "unknown", "rate_limited":
			st.Fail++
		}
	}
	out := make([]KindStat, 0, len(agg))
	for _, st := range agg {
		if st.Total > 0 {
			st.Rate = float64(st.OK) / float64(st.Total)
		}
		out = append(out, *st)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Platform != out[j].Platform {
			return out[i].Platform < out[j].Platform
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

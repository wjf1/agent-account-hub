package hub

// ApplyConfig 热应用新配置，返回需要重启才能生效的字段名列表。
// 热应用：scheduler（时点/补拉参数）、webhook、workbuddy（base/key）。
// 需重启：listen / panel_key / data_dir / doubao.*。
func (h *Hub) ApplyConfig(cfg Config) []string {
	var restart []string
	old := h.cfg
	if old.Listen != cfg.Listen {
		restart = append(restart, "listen")
	}
	if old.PanelKey != cfg.PanelKey {
		restart = append(restart, "panel_key")
	}
	if old.DataDir != cfg.DataDir {
		restart = append(restart, "data_dir")
	}
	if old.Doubao != cfg.Doubao {
		restart = append(restart, "doubao.*")
	}
	if cfg.WorkBuddy != old.WorkBuddy {
		h.wb.UpdateConfig(cfg.WorkBuddy.BaseURL, cfg.WorkBuddy.APIKey)
	}
	h.sched.Reload(cfg.Scheduler)
	h.nm.UpdateConfig(cfg.Webhook)
	h.cfg = cfg
	return restart
}

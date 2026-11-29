package doubao

import (
	"os"
	"path/filepath"
)

// cookieStores 返回候选的 Chromium Cookie 库与对应 Local State 路径。
// 覆盖：豆包桌面客户端、Chrome、Edge、Brave 的全部 Profile。
// 只返回存在的文件；调用方逐个尝试，成功即止（也可收集多个账号）。
func cookieStores() []cookieStore {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	local := filepath.Join(home, "AppData", "Local")
	roaming := filepath.Join(home, "AppData", "Roaming")
	roots := []struct {
		userData string // User Data 根目录
		profiles []string
	}{
		{filepath.Join(local, "Doubao", "User Data"), []string{"Default", "Profile 1"}},
		{filepath.Join(roaming, "DoubaoWork", ""), []string{"Default"}}, // 旧布局兜底
		{filepath.Join(local, "Google", "Chrome", "User Data"), []string{"Default", "Profile 1", "Profile 2", "Profile 3"}},
		{filepath.Join(local, "Microsoft", "Edge", "User Data"), []string{"Default", "Profile 1", "Profile 2"}},
		{filepath.Join(local, "BraveSoftware", "Brave-Browser", "User Data"), []string{"Default", "Profile 1"}},
	}
	var out []cookieStore
	seen := map[string]bool{}
	for _, root := range roots {
		for _, prof := range root.profiles {
			// 新布局 Network\Cookies；旧布局直接 Cookies。
			for _, rel := range []string{filepath.Join(prof, "Network", "Cookies"), filepath.Join(prof, "Cookies")} {
				db := filepath.Join(root.userData, rel)
				if !dbReadable(db) || seen[db] {
					continue
				}
				seen[db] = true
				ls := filepath.Join(root.userData, "Local State")
				out = append(out, cookieStore{db: db, localState: ls})
			}
		}
	}
	return out
}

type cookieStore struct {
	db         string // Cookies SQLite
	localState string // os_crypt 密钥所在
}

// dbReadable 判断库文件存在且可读（客户端运行时会独占锁——副本策略由读取方处理）。
func dbReadable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Size() > 0
}

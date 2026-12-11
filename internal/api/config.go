package api

import (
	"errors"
	"net/http"

	"file-ledger/internal/config"
)

// configView GET/PUT /api/config 的响应形状（可展示的配置）：
//   - 数据库密码**永不回显**，只用 hasPassword 表示是否已设置；
//   - restartRequired 列出「这些字段改了要重启进程才生效」的固定清单（port 与 database 段）；
//   - restartPending 只出现在 PUT 响应里：本次保存实际改到的启动期字段（没改就是空），前端据此提示重启。
type configView struct {
	Host            string       `json:"host"`
	Port            int          `json:"port"`
	DefaultDrive    string       `json:"default_drive"`
	ThumbCache      string       `json:"thumb_cache"`
	Database        databaseView `json:"database"`
	RestartRequired []string     `json:"restartRequired"`
	RestartPending  []string     `json:"restartPending,omitempty"`
}

// databaseView database 段的可展示视图（不含密码）
type databaseView struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	DBName      string `json:"dbname"`
	HasPassword bool   `json:"hasPassword"`
}

// restartFields 改了要重启才生效的字段（前端据此提示）
var restartFields = []string{"port", "database"}

// toView 把配置快照转成可展示的视图
func toView(c config.Config) configView {
	return configView{
		Host:         c.Host,
		Port:         c.Port,
		DefaultDrive: c.DefaultDrive,
		ThumbCache:   c.ThumbCache,
		Database: databaseView{
			Host:        c.Database.Host,
			Port:        c.Database.Port,
			User:        c.Database.User,
			DBName:      c.Database.DBName,
			HasPassword: c.Database.Password != "",
		},
		RestartRequired: append([]string(nil), restartFields...),
	}
}

// RegisterConfigRoutes 挂载配置读写路由：
//
//	GET /api/config           读取（密码只回 hasPassword）
//	PUT /api/config           部分更新（只传要改的字段；database.password 为空 = 不改）
//
// 保存成功后返回更新后的 GET 形状，另带 restartPending（本次改了哪些启动期字段）；
// 字段不合法 400 {"error":中文}。
func RegisterConfigRoutes(mux *http.ServeMux, store *config.Store) {
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, toView(store.Get()))
	})

	mux.HandleFunc("PUT /api/config", func(w http.ResponseWriter, r *http.Request) {
		var patch config.Patch
		if !decodeBody(w, r, &patch) {
			return
		}
		updated, err := store.Apply(patch)
		if err != nil {
			var invalid *config.ValidationError
			switch {
			case errors.As(err, &invalid):
				writeError(w, r, http.StatusBadRequest, invalid.Error(), nil)
			default:
				writeError(w, r, http.StatusInternalServerError, "保存配置失败", err)
			}
			return
		}
		view := toView(updated.Config)
		// 只回本次实际改到的启动期字段：只改密码/盘符时不该提示重启
		view.RestartPending = updated.RestartRequired
		writeJSON(w, http.StatusOK, view)
	})
}

// 请求体只认 Patch 里的已知字段，其余字段被忽略（与其它接口的解码口径一致）。

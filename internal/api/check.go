package api

import (
	"context"
	"net/http"

	"file-ledger/internal/registry"
)

// PathChecker 路径巡检能力（api 依赖接口，便于单测 mock）
type PathChecker interface {
	CheckAll(ctx context.Context) (registry.CheckSummary, error)
	CheckEntry(ctx context.Context, id string) (*registry.Entry, error)
}

// RegisterCheckRoutes 挂载路径巡检路由：
//   - POST /api/registry/check      全量巡检所有带路径的条目，返回条数汇总
//   - POST /api/registry/{id}/check 单条巡检，返回更新后的条目
//
// 与 registry CRUD 路由（/api/registry/{id} 的 PUT/DELETE）方法+路径均不冲突。
func RegisterCheckRoutes(mux *http.ServeMux, checker PathChecker) {
	mux.HandleFunc("POST /api/registry/check", func(w http.ResponseWriter, r *http.Request) {
		summary, err := checker.CheckAll(r.Context())
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "路径巡检失败", err)
			return
		}
		writeJSON(w, http.StatusOK, summary)
	})

	mux.HandleFunc("POST /api/registry/{id}/check", func(w http.ResponseWriter, r *http.Request) {
		entry, err := checker.CheckEntry(r.Context(), r.PathValue("id"))
		if err != nil {
			writeStoreErr(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, entry)
	})
}

package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/huangchengsir/pipewright/internal/run"
)

// recentBranchesDTO 是项目最近触发分支的响应体。
type recentBranchesDTO struct {
	Branches []run.RecentBranch `json:"branches"`
}

// GET /api/projects/{id}/recent-branches — 最近使用过的触发分支(最多 3 条)。
func makeRecentBranchesHandler(svc run.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svc == nil {
			writeError(w, http.StatusServiceUnavailable, "internal", "运行服务未初始化")
			return
		}
		branches, err := svc.RecentBranches(r.Context(), chi.URLParam(r, "id"), 3)
		if err != nil {
			if errors.Is(err, run.ErrProjectNotFound) {
				writeError(w, http.StatusNotFound, "project_not_found", "项目不存在")
				return
			}
			accessError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, recentBranchesDTO{Branches: branches})
	}
}

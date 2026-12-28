package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/huangchengsir/pipewright/internal/audit"
	"github.com/huangchengsir/pipewright/internal/branchworkspace"
	"github.com/huangchengsir/pipewright/internal/project"
	"github.com/huangchengsir/pipewright/internal/run"
)

// branchWorkspaceDTO is GET /api/projects/{id}/branch-workspace.
type branchWorkspaceDTO struct {
	ProjectID    string   `json:"projectId"`
	TargetBranch string   `json:"targetBranch"`
	Branches     []string `json:"branches"`
	UpdatedAt    string   `json:"updatedAt,omitempty"`
}

func toBranchWorkspaceDTO(ws *branchworkspace.Workspace) branchWorkspaceDTO {
	branches := ws.Branches
	if branches == nil {
		branches = []string{}
	}
	return branchWorkspaceDTO{
		ProjectID:    ws.ProjectID,
		TargetBranch: ws.TargetBranch,
		Branches:     branches,
		UpdatedAt:    ws.UpdatedAt,
	}
}

func makeGetBranchWorkspaceHandler(svc *branchworkspace.Service, runs run.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svc == nil || runs == nil {
			writeError(w, http.StatusServiceUnavailable, "branch_workspace_unavailable", "多分支工作区服务未初始化")
			return
		}
		id := chi.URLParam(r, "id")
		if err := run.AuthorizeManualStart(r.Context(), runs, id); err != nil {
			writeRunError(w, err)
			return
		}
		ws, err := svc.Get(r.Context(), id)
		if err != nil {
			writeBranchWorkspaceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toBranchWorkspaceDTO(ws))
	}
}

// makeMergeBranchWorkspaceHandler merges selected branches into "test" and
// starts a normal run on "test". Either the merge (and its run) succeeds or the
// remote "test" branch is left untouched and the UI gets a conflict response.
func makeMergeBranchWorkspaceHandler(svc *branchworkspace.Service, runs run.Service, params run.ParameterService, aud audit.Recorder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svc == nil || runs == nil {
			writeError(w, http.StatusServiceUnavailable, "branch_workspace_unavailable", "多分支工作区服务未初始化")
			return
		}
		id := chi.URLParam(r, "id")
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		var req struct {
			Branches []string          `json:"branches"`
			Params   map[string]string `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "请求体格式错误")
			return
		}
		if err := run.AuthorizeManualStart(r.Context(), runs, id); err != nil {
			writeRunError(w, err)
			return
		}
		runParams := normalizeRunParams(req.Params)
		if params != nil {
			resolved, perr := params.Resolve(r.Context(), id, runParams)
			if perr != nil {
				if errors.Is(perr, run.ErrInvalidParamValue) {
					writeError(w, http.StatusUnprocessableEntity, "invalid_parameter", perr.Error())
					return
				}
				writeError(w, http.StatusInternalServerError, "internal", "参数校验失败")
				return
			}
			runParams = resolved
		}
		res, err := svc.MergeAndRun(r.Context(), id, branchworkspace.MergeInput{
			Branches: req.Branches,
			Params:   runParams,
			Actor:    auditActor,
		})
		if err != nil {
			writeBranchWorkspaceError(w, err)
			return
		}
		recordAudit(r.Context(), aud, audit.Entry{
			Actor:      auditActor,
			Action:     "branch_workspace.merge_run",
			TargetType: audit.TargetRun,
			TargetID:   res.RunID,
			Detail: map[string]any{
				"projectId":    id,
				"branches":     res.MergedBranches,
				"targetBranch": res.TargetBranch,
				"mergeCommit":  res.MergeCommit,
				"changed":      res.Changed,
			},
			IP: clientIP(r),
		})
		writeJSON(w, http.StatusCreated, res)
	}
}

func writeBranchWorkspaceError(w http.ResponseWriter, err error) {
	if writeAuthorizationError(w, err) {
		return
	}
	if errors.Is(err, project.ErrNotFound) {
		writeProjectError(w, err)
		return
	}
	var conflict *branchworkspace.ConflictError
	if errors.As(err, &conflict) {
		paths := conflict.Paths
		if paths == nil {
			paths = []string{}
		}
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": map[string]any{
				"code":         "merge_conflict",
				"message":      "自动合并失败",
				"failedBranch": conflict.Branch,
				"conflicts":    paths,
			},
		})
		return
	}
	var missing *branchworkspace.BranchNotFoundError
	if errors.As(err, &missing) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": map[string]any{
				"code":    "branch_not_found",
				"message": "分支不存在: " + missing.Branch,
				"branch":  missing.Branch,
			},
		})
		return
	}
	var runErr *branchworkspace.RunCreateError
	if errors.As(err, &runErr) {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error": map[string]any{
				"code":         "run_create_failed",
				"message":      "合并成功但创建运行失败",
				"targetBranch": runErr.Result.TargetBranch,
				"mergeCommit":  runErr.Result.MergeCommit,
			},
		})
		return
	}
	switch {
	case errors.Is(err, branchworkspace.ErrInvalid):
		writeError(w, http.StatusUnprocessableEntity, "invalid_branches", "请选择 1-20 个有效分支，且不能包含 test")
	case errors.Is(err, branchworkspace.ErrTargetDrift):
		writeError(w, http.StatusConflict, "target_drift", "远端 test 分支已被修改，请重试")
	case errors.Is(err, branchworkspace.ErrGitUnavailable):
		writeError(w, http.StatusServiceUnavailable, "git_unavailable", "服务器未安装 git 或 git 不可用")
	case errors.Is(err, branchworkspace.ErrGitAuth), errors.Is(err, branchworkspace.ErrGitAuthUnsupported):
		writeError(w, http.StatusUnprocessableEntity, "git_auth_unavailable", "仓库凭据不可用或类型不支持")
	case errors.Is(err, branchworkspace.ErrMergeConflict):
		writeError(w, http.StatusConflict, "merge_conflict", "自动合并失败")
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "merge_timeout", "合并超时，请重试")
	default:
		writeError(w, http.StatusBadGateway, "branch_workspace_repository_error", "仓库合并或推送失败")
	}
}

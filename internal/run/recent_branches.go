package run

import (
	"context"
	"fmt"
	"strings"

	"github.com/huangchengsir/pipewright/internal/store"
	"github.com/huangchengsir/pipewright/internal/tenancy"
)

// RecentBranch 是项目最近使用过的触发分支。
type RecentBranch struct {
	Branch     string `json:"branch"`
	LastUsedAt string `json:"lastUsedAt"`
}

const recentBranchLimit = 3

// RecentBranches 返回项目最近使用过的触发分支(按最近使用时间倒序,最多 3 条)。
// 只聚合用户有 run.read 权限的运行;空分支名不计入。
func (s *service) RecentBranches(ctx context.Context, projectID string, limit int) ([]RecentBranch, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return []RecentBranch{}, ErrProjectNotFound
	}
	if err := tenancy.Check(ctx, s.db, "project.read", "project", projectID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > recentBranchLimit {
		limit = recentBranchLimit
	}
	predicate, err := tenancy.QueryPredicate(ctx, s.db, "run.read", "r.id")
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.trigger_branch, MAX(r.created_at) AS last_used
		 FROM pipeline_runs r
		 WHERE r.project_id = ? AND r.trigger_branch <> '' AND (`+predicate.SQL+`)
		 GROUP BY r.trigger_branch
		 ORDER BY MAX(r.created_at) DESC, r.trigger_branch`+store.Limit(store.DialectOf(s.db), fmt.Sprintf("%d", limit)),
		append([]any{projectID}, predicate.Args...)...,
	)
	if err != nil {
		return nil, fmt.Errorf("run: query recent branches: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]RecentBranch, 0, limit)
	for rows.Next() {
		var item RecentBranch
		if err := rows.Scan(&item.Branch, &item.LastUsedAt); err != nil {
			return nil, fmt.Errorf("run: scan recent branch: %w", err)
		}
		item.Branch = strings.TrimSpace(item.Branch)
		if item.Branch == "" {
			continue
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("run: iterate recent branches: %w", err)
	}
	return out, nil
}

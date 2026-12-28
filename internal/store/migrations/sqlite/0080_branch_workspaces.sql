-- 0080 branch_workspaces: per-project multi-branch workspace (ordered branch list, target fixed to test).
CREATE TABLE IF NOT EXISTS project_branch_workspaces (
    project_id TEXT PRIMARY KEY,
    branches_json TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

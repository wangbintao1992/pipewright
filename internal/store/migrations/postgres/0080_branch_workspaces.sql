-- 0080 branch_workspaces: per-project multi-branch workspace (ordered branch list, target fixed to test).
CREATE TABLE IF NOT EXISTS project_branch_workspaces (
    project_id TEXT COLLATE "C" PRIMARY KEY,
    branches_json TEXT COLLATE "C" NOT NULL,
    updated_at TEXT COLLATE "C" NOT NULL
);

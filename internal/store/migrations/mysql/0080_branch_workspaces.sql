-- 0080 branch_workspaces: per-project multi-branch workspace (ordered branch list, target fixed to test).
CREATE TABLE IF NOT EXISTS project_branch_workspaces (
    project_id VARCHAR(64) NOT NULL,
    branches_json LONGTEXT NOT NULL,
    updated_at VARCHAR(32) NOT NULL,
    PRIMARY KEY (project_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

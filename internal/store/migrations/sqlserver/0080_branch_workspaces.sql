-- 0080 branch_workspaces: per-project multi-branch workspace.
CREATE TABLE [project_branch_workspaces] (
 [project_id] NVARCHAR(64) COLLATE Latin1_General_100_BIN2 NOT NULL,
 [branches_json] NVARCHAR(MAX) NOT NULL,
 [updated_at] NVARCHAR(32) NOT NULL,
 PRIMARY KEY NONCLUSTERED ([project_id])
);

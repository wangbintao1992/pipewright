-- 0078 project_tags(MySQL): project business tags (not Git tags) used for list filtering.
-- Explicit storage so the new table does not depend on server defaults.
CREATE TABLE IF NOT EXISTS project_tags (
    project_id VARCHAR(64) NOT NULL,
    tag        VARCHAR(64) NOT NULL,
    created_at VARCHAR(32) NOT NULL,
    PRIMARY KEY (project_id, tag),
    FOREIGN KEY (project_id) REFERENCES projects (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE INDEX idx_project_tags_tag ON project_tags (tag);

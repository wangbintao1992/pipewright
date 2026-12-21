-- 0078 project_tags: project business tags (not Git tags) used for list filtering.
-- Text is byte-preserving; the application enforces count/length limits.
CREATE TABLE IF NOT EXISTS project_tags (
    project_id TEXT COLLATE "C" NOT NULL,
    tag        TEXT COLLATE "C" NOT NULL,
    created_at TEXT COLLATE "C" NOT NULL,
    PRIMARY KEY (project_id, tag),
    FOREIGN KEY (project_id) REFERENCES projects (id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_project_tags_tag ON project_tags (tag);

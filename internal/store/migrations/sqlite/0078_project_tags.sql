-- 0078 project_tags:项目业务标签(非 Git tag),用于项目列表筛选。
-- 每个项目可挂多个标签;标签为纯文本,不参与鉴权、不含秘密。
--   project_id : FK → projects.id;删项目级联删标签
--   tag        : 标签文本(应用层限制数量与长度)
--   created_at : 首次挂载时间(RFC3339)

CREATE TABLE IF NOT EXISTS project_tags (
    project_id TEXT NOT NULL,
    tag        TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (project_id, tag),
    FOREIGN KEY (project_id) REFERENCES projects (id) ON DELETE CASCADE
);

-- 标签筛选按 tag 反查项目;建索引避免全表扫。
CREATE INDEX IF NOT EXISTS idx_project_tags_tag ON project_tags (tag);

-- 0079 run_concurrency_settings:全局流水线同时运行上限(单行 id=1)。
-- max_concurrent = 0 表示跟随 PIPEWRIGHT_MAX_CONCURRENT / 默认 worker 数;
-- 1..128 表示管理员自定义的全局上限。仅新增配置,不改写任何运行数据。

CREATE TABLE IF NOT EXISTS run_concurrency_settings (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    max_concurrent INTEGER NOT NULL DEFAULT 0,
    updated_at     TEXT NOT NULL
);

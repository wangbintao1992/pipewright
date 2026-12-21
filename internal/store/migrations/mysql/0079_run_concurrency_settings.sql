-- 0079 run_concurrency_settings(MySQL): global cap on concurrently running pipelines.
-- Explicit storage so the new table does not depend on server defaults.
CREATE TABLE IF NOT EXISTS run_concurrency_settings (
    id             INT NOT NULL,
    max_concurrent INT NOT NULL DEFAULT 0,
    updated_at     VARCHAR(32) NOT NULL,
    PRIMARY KEY (id),
    CHECK (id = 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

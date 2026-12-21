-- 0079 run_concurrency_settings: global cap on concurrently running pipelines (singleton id=1).
-- max_concurrent = 0 follows PIPEWRIGHT_MAX_CONCURRENT / the default worker count;
-- 1..128 is an explicit administrator override.
CREATE TABLE IF NOT EXISTS run_concurrency_settings (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    max_concurrent BIGINT NOT NULL DEFAULT 0,
    updated_at     TEXT COLLATE "C" NOT NULL
);

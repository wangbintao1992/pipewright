-- SQL Server 2019/2022/2025 explicit migration. Unicode BIN2 text; transactional DDL.
CREATE TABLE [run_concurrency_settings] (
 [id] INT NOT NULL,
 [max_concurrent] INT NOT NULL DEFAULT 0,
 [updated_at] NVARCHAR(32) COLLATE Latin1_General_100_BIN2 NOT NULL,
 PRIMARY KEY NONCLUSTERED ([id]),
 CHECK ([id] = 1)
);

-- DM8 standard mode explicit migration. VARCHAR character lengths and native FKs.
-- DDL implicitly commits: incomplete versions fail closed and require inspection.
CREATE TABLE "RUN_CONCURRENCY_SETTINGS" (
 "ID" BIGINT NOT NULL,
 "MAX_CONCURRENT" BIGINT DEFAULT 0 NOT NULL,
 "UPDATED_AT" VARCHAR(32 CHAR) NOT NULL,
 NOT CLUSTER PRIMARY KEY ("ID"),
 CHECK ("ID" = 1)
) STORAGE(USING LONG ROW);

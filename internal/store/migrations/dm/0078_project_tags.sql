-- DM8 standard mode explicit migration. VARCHAR character lengths and native FKs.
-- DDL implicitly commits: incomplete versions fail closed and require inspection.
CREATE TABLE "PROJECT_TAGS" (
 "PROJECT_ID" VARCHAR(64 CHAR) NOT NULL,
 "TAG" VARCHAR(64 CHAR) NOT NULL,
 "CREATED_AT" VARCHAR(32 CHAR) NOT NULL,
 NOT CLUSTER PRIMARY KEY ("PROJECT_ID", "TAG"),
 FOREIGN KEY ("PROJECT_ID") REFERENCES "PROJECTS" ("ID") ON DELETE CASCADE
) STORAGE(USING LONG ROW);
-- pipewright:statement
CREATE INDEX "IDX_PROJECT_TAGS_TAG" ON "PROJECT_TAGS" ("TAG");

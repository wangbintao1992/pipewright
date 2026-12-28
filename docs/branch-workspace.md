# 多分支工作区

> 状态：已实现。

本文描述独立的「多分支工作区」模块：在项目卡片点击运行打开弹窗后，展示当前工作区已有分支，可勾选一个或多个分支，由服务端使用本机 `git` 命令合并到固定的 `test` 分支；冲突时回退并提示，成功后推送 `test` 并自动创建部署运行。

## 1. 规则

- 目标分支固定为 `test`
- 不设合并基线（不额外引入 `main` 作为基线）；直接在当前远端 `test` 基础上合并所选分支
- 远端没有 `test` 时，以所选第一个分支创建 `test`，再合并其余分支
- 单分支也必须走「合并到 `test`」流程
- 合并失败（冲突）时整体失败：远端 `test` 不变，不创建运行
- 权限沿用现有运行权限：具备项目 `run.start` 即可，不额外限制为实例管理员
- 独立模块 `internal/branchworkspace`，不复用 `internal/integrationzone`

## 2. 数据模型

新增迁移 `0080_branch_workspaces.sql`（五套方言）：

```sql
CREATE TABLE project_branch_workspaces (
    project_id    TEXT PRIMARY KEY,
    branches_json TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);
```

保存每个项目最近一次成功合并的工作区分支列表（有序）。

## 3. 后端接口

### 读取工作区

```http
GET /api/projects/{id}/branch-workspace
```

响应：

```json
{
  "projectId": "...",
  "targetBranch": "test",
  "branches": ["feature/a", "feature/b"],
  "updatedAt": "2026-12-28T10:00:00Z"
}
```

### 合并并部署

```http
POST /api/projects/{id}/branch-workspace/merge-run
```

请求：

```json
{
  "branches": ["feature/a", "feature/b"],
  "params": {}
}
```

成功（201）：

```json
{
  "runId": "...",
  "targetBranch": "test",
  "mergeCommit": "<full sha>",
  "mergedBranches": ["feature/a", "feature/b"],
  "changed": true,
  "workspace": { "projectId": "...", "targetBranch": "test", "branches": ["feature/a", "feature/b"] }
}
```

冲突（409）：

```json
{
  "error": {
    "code": "merge_conflict",
    "message": "自动合并失败",
    "failedBranch": "feature/b",
    "conflicts": ["src/config.ts"]
  }
}
```

其他错误：

| HTTP | code | 含义 |
|---|---|---|
| 422 | `invalid_branches` | 分支列表非法（空、重复、包含 `test`、超过 20 个、非法名称） |
| 422 | `branch_not_found` | 远端不存在所选分支 |
| 409 | `target_drift` | 远端 `test` 在操作期间被修改，拒绝覆盖 |
| 409 | `merge_conflict` | 合并冲突，`test` 未改变 |
| 503 | `git_unavailable` | 宿主机未安装 git 或不可用 |
| 422 | `git_auth_unavailable` | 仓库凭据不可用或类型不支持 |
| 502 | `run_create_failed` | 合并成功但创建运行失败 |
| 502 | `branch_workspace_repository_error` | 仓库 fetch/merge/push 失败 |

## 4. 服务端 git 流程

模块：`internal/branchworkspace`

### 4.1 临时工作区

```text
<cacheRoot>/<projectHash>.git      持久 bare fetch 缓存（增量）
<cacheRoot>/work-<random>/repo      每次合并的临时工作树（结束删除）
```

流程：

1. 加项目级互斥锁，校验 `run.start`
2. 检查仓库凭据
3. `git fetch --prune --force <repoURL> +refs/heads/*:refs/heads/*` 刷新 bare 缓存
4. 校验所选分支存在，读取 `test` 当前 SHA（可能不存在）
5. 从缓存 `git clone --shared --no-checkout` 到临时工作树
6. `git checkout -B test <起始提交>`（`test` 不存在时用第一个所选分支）
7. 按选择顺序逐分支 `git merge --no-ff --no-edit -m "chore(workspace): merge <branch> into test" <branch>`
   - 已是祖先则跳过
8. 冲突：收集 `git diff --name-only --diff-filter=U`，执行 `git merge --abort`（失败则 `reset --hard` + `clean -fd`），删除临时工作区
9. 全部成功：`git push --force-with-lease=refs/heads/test:<expected_old> <repoURL> HEAD:refs/heads/test`
   - 期望旧值来自 fetch 时读到的 `test` SHA；`test` 不存在时为空，要求创建新分支
   - 推送失败时复查远端 `test`，被改动则返回 `target_drift`
10. 更新 `project_branch_workspaces`（所选顺序）
11. 调用现有 `run.Service` 创建运行：分支 `test`、提交为最终 merge commit，之后沿用现有流水线部署

### 4.2 git 安全环境

- `GIT_TERMINAL_PROMPT=0`、`GIT_CONFIG_NOSYSTEM=1`、`GIT_CONFIG_GLOBAL=/dev/null`
- `core.hooksPath=/dev/null`、`commit.gpgsign=false`、`core.autocrlf=false`
- 固定提交身份 `Pipewright <workspace@pipewright.local>`
- HTTPS 凭据经 `http.extraHeader` 环境配置传入；SSH 私钥写入临时 0600 文件；不进入 argv/URL/日志
- SSH 主机密钥校验使用 `StrictHostKeyChecking=accept-new`（首次记录，之后固定）
- 分支名严格校验，禁止 `test`、`HEAD`、`-` 开头及非法 ref 名称

## 5. 前端触发弹窗

`web/src/views/ProjectsContent.vue`：

- 打开弹窗时加载：
  - `GET /api/projects/{id}/branch-workspace`
  - `GET /api/projects/{id}/refs`
  - `GET /api/projects/{id}/recent-branches`
- 新增「多分支工作区」区块：
  - 显示「合并目标：test」
  - 「当前工作区已有分支」：已保存的工作区分支，默认勾选
  - 「仓库其他分支」：仓库其余分支，可勾选加入
  - 勾选的顺序即合并顺序
- 勾选 ≥1 个分支时提交按钮变为「合并并部署到 test」，调用合并接口，成功后跳转到运行详情
- 合并冲突时弹窗保持打开，顶部和详情展示失败分支与冲突文件列表
- 未勾选任何工作区分支时，保留原来的手动分支输入触发流程
- 原有「最近部署分支」chips 保留

前端 API：`web/src/api/branchWorkspace.ts`

## 6. 运行依赖

- 服务端主机需安装 `git` 命令（生产已验证 git 2.53.0）
- 当前发布 Docker 镜像为 distroless，不含 git；使用 Docker 部署时需改用带 git 的镜像，否则接口返回 `git_unavailable`

## 7. 测试

- `internal/branchworkspace/service_test.go`
  - 多分支合并成功并推送 `test`、创建运行、保存工作区
  - 单分支也合并到 `test`
  - 已是祖先的分支跳过并仍部署 `test`
  - 冲突时返回冲突文件、`test` 远端不变、不创建运行、临时目录清理
  - 远端无 `test` 时自动创建
  - 非法/重复/`test`/不存在分支校验
- `web/src/views/Projects.workspace.test.ts`
  - 展示当前工作区分支与其他分支
  - 多选后调用合并并跳转运行
  - 冲突响应展示冲突文件且不跳转
  - 单分支合并
  - 未选择工作区分支时保留原手动触发

## 8. 与 `integrationzone` 的关系

上游已有 `internal/integrationzone`（环境页集成区面板，使用 `git merge-tree`，默认目标 `test_common`），本模块与其独立、不共享表结构：

```text
project_integration_zones      上游集成区（保留）
project_branch_workspaces      新多分支工作区
```

两者接口和页面互不影响。

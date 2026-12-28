# 多分支集成与自动合并

> 状态：早期设计方案，尚未实施。当前独立的多分支工作区实现见 [branch-workspace.md](branch-workspace.md)。

本文定义「多个源分支自动合并到受管集成分支，再部署到对应环境」的完整设计。

最终确认的规则：

- 目标分支默认命名为 `common`（原 `test`）
- 基线分支固定为 `main`
- 一个项目允许**多个集成分支**
- 平台允许对集成分支执行 force push
- 仓库没有分支保护
- 合并冲突时**整个合并失败，不部署**
- 文本文件允许**行级三方自动合并**
- 合并成功后自动部署到该集成分支对应的环境

---

## 1. 概念模型

一个项目可以有多个集成配置，例如：

```text
common  -> test 环境
uat     -> uat 环境
release -> staging 环境
```

每个集成配置包含：

```text
target_branch : common / uat / release ...
base_branch   : 固定 main
members       : feature/a, feature/b, fix/c ...
auto_deploy   : 合并成功后是否自动部署
```

`target_branch` 是平台管理的机器分支：

- 由平台根据 `base + members` 计算
- 允许 force push
- 不建议人工直接提交
- 平台使用 force-with-lease，检测到远端被人工改动时拒绝覆盖

同一个源分支可以加入多个集成分支，互不影响。

---

## 2. 数据模型

### 2.1 集成配置

```sql
project_integrations (
    id                    TEXT PRIMARY KEY,
    project_id            TEXT NOT NULL,
    target_branch         TEXT NOT NULL,
    base_branch           TEXT NOT NULL DEFAULT 'main',
    auto_deploy           INTEGER NOT NULL DEFAULT 1,
    state                 TEXT NOT NULL DEFAULT 'idle',
    revision              INTEGER NOT NULL DEFAULT 1,
    last_good_commit      TEXT NOT NULL DEFAULT '',
    last_merge_commit     TEXT NOT NULL DEFAULT '',
    last_good_members_json TEXT NOT NULL DEFAULT '[]',
    last_error            TEXT NOT NULL DEFAULT '',
    last_operation_at     TEXT,
    created_at            TEXT NOT NULL,
    updated_at            TEXT NOT NULL,
    UNIQUE (project_id, target_branch)
)
```

`state`：

```text
idle | merging | deploying | conflict | error
```

### 2.2 成员分支

```sql
project_integration_members (
    integration_id  TEXT NOT NULL,
    branch          TEXT NOT NULL,
    position        INTEGER NOT NULL,
    state           TEXT NOT NULL DEFAULT 'active',
    last_commit     TEXT NOT NULL DEFAULT '',
    conflict_json   TEXT NOT NULL DEFAULT '[]',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    PRIMARY KEY (integration_id, branch)
)
```

`state`：

```text
active | conflict
```

### 2.3 迁移

新增迁移版本 `0075_project_integrations.sql`，五套方言同步：

```text
sqlite / postgres / mysql / dm / sqlserver
```

同时更新：

- `internal/dbmigration/schema.go`
- `internal/dbmigration/schema_check.go`
- `internal/dbmigration/copy_test.go`
- 迁移数量测试

---

## 3. 合并算法

### 3.1 计算流程

```text
读取 main 最新 commit
→ 按 position 顺序遍历成员分支
→ 若成员已是当前结果祖先，跳过
→ 对每个成员做三方合并
→ 有冲突：立即终止，不推送，不部署
→ 无冲突：生成 merge commit
→ 所有成员合并完成
→ force-with-lease 推送到 target_branch
→ 更新 last_good_commit / last_merge_commit
→ auto_deploy 时创建运行
```

### 3.2 文本文件行级合并

对每个文本文件执行 diff3 风格三方合并：

```text
base / current / member
```

规则：

- 只有一侧修改：直接采用修改侧
- 两侧修改完全一致：采用该结果
- 两侧修改不同但不重叠：自动合并
- 两侧修改同一行/同一区间：**冲突**
- 两侧都新增相同文件且内容一致：保留
- 两侧都新增同名文件但内容不同：冲突
- 删除 vs 修改：冲突
- 两侧都删除：删除

### 3.3 二进制与非文本文件

二进制或无法按文本解码的文件：

- 只有一侧修改：采用修改侧
- 两侧都修改：冲突
- 不尝试自动合并

### 3.4 第一版限制

- 不做重命名检测：删除 + 新增按保守冲突处理
- 不做子模块/LFS 特殊合并
- 文件权限双方都变更时冲突
- 冲突不写入 `common`，`common` 保持上一次成功状态

### 3.5 Merge commit

每个成员合并产生一个 merge commit：

```text
parents: [当前集成结果, 成员分支 head]
author:  Pipewright Integration <pipewright@local>
message: chore(integration): merge <branch> into <target>
```

最终 `common` 指向最后一个 merge commit。

---

## 4. 加入 / 退出分支

### 4.1 加入

```text
选择 feature/a
→ 加入成员集合
→ 重新计算
→ 成功：更新 common，成员 state=active
→ 冲突：成员 state=conflict，common 不变，部署停止
```

### 4.2 退出

```text
移除 feature/a
→ 用 main + 剩余成员重新计算
→ force-with-lease 推送新的 common
→ 可选自动部署
```

退出采用“重新计算”而不是 `git revert`：

- 不会残留该分支的 merge commit 影响
- 多次加入/退出结果确定
- 代价是 `common` 历史会被重写

### 4.3 部署时选择

部署弹窗支持：

```text
[ ] feature/a
[ ] feature/b
[ ] fix/c
[合并并部署到 common]
```

点击后整体替换成员集合：

1. 重新计算
2. 冲突：不推送、不部署
3. 成功：推送 `common`
4. 创建 `branch=common` 的运行
5. 运行进入现有构建/部署流程

---

## 5. 部署集成

新增运行触发类型：

```text
trigger_type = integration
```

运行字段：

```text
trigger_branch      = common
trigger_commit      = 最终 merge commit
resolved_environment = 分支映射 common -> test 环境
```

要求：

- 每个集成分支必须配置分支映射：

```text
common -> test
uat    -> uat
```

- 没有映射时：
  - 创建集成配置时提示
  - 部署时拒绝并返回 `environment_undefined`

复用现有 `run.Service`，不新增执行器。

---

## 6. API

```text
GET    /api/projects/{id}/integrations
POST   /api/projects/{id}/integrations
GET    /api/projects/{id}/integrations/{iid}
PATCH  /api/projects/{id}/integrations/{iid}
DELETE /api/projects/{id}/integrations/{iid}

PUT    /api/projects/{id}/integrations/{iid}/members
POST   /api/projects/{id}/integrations/{iid}/merge
POST   /api/projects/{id}/integrations/{iid}/deploy
POST   /api/projects/{id}/integrations/{iid}/rollback
```

### 创建

```json
POST /api/projects/{id}/integrations
{
  "targetBranch": "common",
  "autoDeploy": true
}
```

`baseBranch` 固定为 `main`，不通过 API 修改。

### 替换成员

```json
PUT /api/projects/{id}/integrations/{iid}/members
{
  "branches": ["feature/a", "feature/b"],
  "deploy": true
}
```

语义：

- 整体替换
- 数组顺序即合并顺序
- `deploy=true` 且合并成功 → 自动创建运行
- 冲突 → `409 merge_conflict`

### 冲突响应

```json
{
  "error": {
    "code": "merge_conflict",
    "message": "自动合并失败",
    "conflicts": [
      {
        "path": "src/config.ts",
        "branch": "feature/a",
        "reason": "overlapping_lines"
      }
    ]
  }
}
```

### 状态

```json
{
  "id": "...",
  "targetBranch": "common",
  "baseBranch": "main",
  "autoDeploy": true,
  "state": "idle",
  "revision": 3,
  "lastGoodCommit": "abc123",
  "lastMergeCommit": "def456",
  "members": [
    { "branch": "feature/a", "position": 0, "state": "active" },
    { "branch": "feature/b", "position": 1, "state": "conflict" }
  ],
  "conflicts": []
}
```

---

## 7. 并发与一致性

- 每个集成配置一把锁
- 同一集成分支同时只允许一个 merge/deploy
- 仓库 mirror 复用现有 `repocache` 锁
- 目标分支有活跃运行时，拒绝重新合并
- 推送使用 `ForceWithLease`：

```text
预期远端 common == last_good_commit
```

如果远端已被人工修改：

```text
409 target_drift
```

不会覆盖人工提交。

- 进程重启后若 `state=merging`：
  - 检查远端 `common`
  - 与 `last_good_commit` 对比
  - 不确定则标记 `error`，禁止自动重放

---

## 8. 权限与安全

| 操作 | 权限 |
|---|---|
| 查看集成分支 | `project.read` |
| 创建/修改/删除集成 | `project.edit` |
| 合并 | `project.edit` |
| 部署 | `run.start` |

仓库凭据要求：

- 必须具有 **push 权限**
- 只读 token 会在合并推送阶段失败
- token 只在进程内使用，不写日志/响应/数据库

分支校验：

- 长度上限 255
- 禁止 `..`、首字符 `-`、控制字符
- 禁止 `common`、`main` 作为成员
- 禁止把另一个集成目标分支作为成员
- 成员数上限建议 20

审计：

```text
integration_create
integration_update
integration_delete
integration_members_update
integration_merge
integration_deploy
integration_rollback
```

---

## 9. UI

项目页新增「集成分支」面板/页签。

### 列表

```text
集成分支
common  -> test 环境   3 个成员   idle
uat     -> uat 环境    2 个成员   conflict
```

### 详情

```text
目标分支：common
基线分支：main
环境映射：common -> test
自动部署：开

成员分支
[ ] feature/a   active
[ ] feature/b   conflict
[ ] fix/c       active

[添加分支] [重新合并] [合并并部署]
```

交互：

- 分支下拉来自现有 `GET /projects/{id}/refs`
- 支持拖拽调整合并顺序
- 冲突时展示文件列表
- 退出成员时提示：

```text
移除后 common 将基于剩余成员重新计算
```

- 状态：加载中 / 合并中 / 推送中 / 部署中 / 冲突 / 失败

---

## 10. 回滚

保存：

- `last_good_commit`
- `last_good_members_json`

接口：

```text
POST /integrations/{iid}/rollback
```

行为：

- 将 `common` 恢复到最后一次成功合并的 commit
- 恢复成员集合
- 可选重新部署
- force-with-lease 推送
- 写审计

如果从未成功合并：

```text
409 no_last_good
```

---

## 11. 测试计划

### 合并引擎

- 单侧修改
- 两侧相同修改
- 两侧不同但不重叠的行级自动合并
- 两侧修改同一区间 → 冲突
- 新增文件同名同内容
- 新增文件同名不同内容 → 冲突
- 删除 vs 修改 → 冲突
- 二进制单侧/双侧修改
- 多成员顺序合并
- 成员已是祖先时跳过
- 目标分支被人工修改 → target_drift
- force-with-lease 成功/失败

### API / 权限

- 创建多个集成分支
- 同名 target_branch 冲突
- 成员替换
- 冲突返回 409
- 非 project.edit 拒绝
- 非 run.start 拒绝部署
- 环境映射缺失
- 活跃运行阻止合并

### 前端

- 列表/创建/编辑
- 成员添加/删除/排序
- 冲突展示
- 合并并部署
- 回滚
- 8 语言文案

---

## 12. 实施顺序

1. `internal/branchmerge`
   - merge base
   - 文本行级 diff3
   - 二进制保守合并
   - merge commit
   - force-with-lease push
2. 迁移 + 领域服务
3. API + 权限 + 审计
4. 与 run 服务集成
5. UI
6. 测试
7. 文档

预计工作量：

```text
合并引擎：3–4 天
后端/API/部署：2–3 天
前端：2 天
测试与边界：2 天
合计：约 9–11 个工作日
```

---

## 13. 验收标准

- 一个项目可创建多个集成分支
- 默认目标分支为 `common`
- 基线固定 `main`
- 添加多个成员后自动行级合并
- 冲突时整个合并失败，`common` 不变，不部署
- 合并成功后自动部署对应环境
- 移除成员后重新计算，分支干净退出
- force-with-lease 保护人工提交
- 所有操作有审计
- 现有项目/分支映射不受影响

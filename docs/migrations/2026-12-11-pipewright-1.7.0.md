# Pipewright 1.7.0 生产迁移记录

- 日期：2026-12-11
- 目标版本：`1.7.0`
- 目标 commit：`cab935d`
- 迁移范围：`0049_deploy_batches` → `0074_run_concurrency_settings`
- 待执行迁移：25 条（`0050` – `0074`）
- 当前状态：**源码已同步、二进制已编译；尚未备份、未停止服务、未替换生产二进制**

---

## 1. 生产现状（升级前）

| 项 | 值 |
|---|---|
| 当前版本 | `1.6.2`（commit `848d29e`） |
| 服务 | `pipewright.service`，原生 systemd，运行中 |
| 数据库 | SQLite `/var/lib/pipewright/pipewright.db` |
| 当前 schema | `0049_deploy_batches`，48 条迁移 |
| 目标 schema | `0074_run_concurrency_settings`，73 条迁移 |
| 活跃运行 | 0（升级窗口检查时） |
| DB 完整性 | `quick_check = ok` |
| 磁盘 | 约 21G 可用 |
| 服务器源码 | `/opt/pipewright/pipewright` |

---

## 2. 源码同步

本地提交（从 `e327187` 快进 5 个提交）：

```text
9dab13d feat(projects): add project tags and AND filtering
20d12b4 docs: add build, run and native upgrade guide
2851108 style(projects): enlarge tag chips
988ce86 feat(runs): add runtime global concurrency limit
cab935d chore: ignore local agent skills
```

同步方式：

```bash
git bundle create /tmp/pipewright-5commits.bundle e327187..HEAD
scp ... /tmp/pipewright-5commits.bundle ubuntu@<production>:/tmp/
sudo -n git -C /opt/pipewright/pipewright pull --ff-only /tmp/pipewright-5commits.bundle HEAD
```

服务器源码已快进到：

```text
cab935d chore: ignore local agent skills
```

确认存在：

- `internal/store/migrations/sqlite/0073_project_tags.sql`
- `internal/store/migrations/sqlite/0074_run_concurrency_settings.sql`
- `internal/run/global_concurrency.go`

---

## 3. 服务器编译

服务器环境：

| 项 | 值 |
|---|---|
| OS | Linux amd64 |
| Go | `/usr/bin/go` 1.24.13；`GOTOOLCHAIN=auto` 自动使用 1.26.11 |
| Node | v22.22.1 |
| npm | 9.2.0 |

编译命令：

```bash
cd /opt/pipewright/pipewright
sudo -n env GOTOOLCHAIN=auto make build VERSION=1.7.0
```

编译结果：

```text
pipewright 1.7.0 (commit cab935d, built 2026-12-11T11:47:33Z, go1.26.11, linux/amd64)
```

二进制：

```text
/opt/pipewright/pipewright/pipewright
67M
ELF 64-bit LSB executable, x86-64, statically linked, stripped
SHA256: a9c38de30a7a7c5d94f627c0006665fda742a67cb976667691778e7745156b6c
```

生产服务状态（未变更）：

```text
pipewright.service: active
/usr/local/bin/pipewright: 1.6.2
```

---

## 4. 待执行步骤（需要单独确认）

1. 再次确认活跃运行数为 0
2. 停止 `pipewright.service`
3. 备份：
   - SQLite 主库（Python backup API）
   - 数据目录
   - `/etc/pipewright/pipewright.env`
   - 旧二进制
   - systemd unit
4. 替换 `/usr/local/bin/pipewright`
5. 启动服务
6. 验证：
   - `pipewright --version` = `1.7.0`
   - schema 最大迁移 = `0074_run_concurrency_settings`
   - `project_tags` / `run_concurrency_settings` 表存在
   - 项目、运行历史、凭据可读
   - 设置页出现「流水线并发」
7. 失败回滚：恢复旧二进制 + 升级前数据库备份

---

## 5. 风险提示

- 25 条迁移跨度较大
- `0062_platform_signin` 可能要求用户重新登录
- 必须保留 `/etc/pipewright/pipewright.env` 中的 master key
- SQLite 为 WAL 模式，备份必须包含 WAL/SHM 或使用 backup API
- 重启 `:8080` 期间会出现短暂 502
- 当前文档只记录到“编译完成”；部署结果需在部署后补充

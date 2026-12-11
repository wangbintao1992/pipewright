# Pipewright 1.7.0 生产迁移记录

- 日期：2026-12-11
- 目标版本：`1.7.0`
- 目标 commit：`cab935d`
- 迁移范围：`0049_deploy_batches` → `0074_run_concurrency_settings`
- 待执行迁移：25 条（`0050` – `0074`）
- 当前状态：**已完成升级并启动；生产版本 `1.7.0`，schema `0074`；已配置从自有仓库检查更新**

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

## 4. 备份完成

备份时间：2026-12-11 18:40（服务器本地时间）

备份目录：

```text
/root/pipewright-backup-20261211-184051
```

备份内容：

| 文件 | 大小 |
|---|---:|
| `pipewright.db` | 39 MB |
| `pipewright-1.6.2` | 40 MB |
| `pipewright.env` | 296 B |
| `master.key` | 64 B |
| `pipewright.service` | 333 B |
| `SHA256SUMS` | 406 B |

总大小：约 78 MB。

备份前确认活跃运行为 0；备份期间停止服务，备份完成后已恢复：

```text
pipewright.service: active
pipewright 1.6.2 (commit 848d29e)
/healthz: {"status":"ok"}
```

备份校验：

```text
PRAGMA quick_check = ok
schema = 48 / 0049_deploy_batches
projects = 22
pipeline_runs = 937
credentials = 4
```

`sha256sum -c SHA256SUMS` 全部通过。

未纳入本次备份：

```text
/var/lib/pipewright/artifacts  8.8G
/var/lib/pipewright/cache      23G
/var/lib/pipewright/repos      201M
```

原因：数据目录实际约 32G，磁盘剩余约 16G，无法在同盘做完整数据目录备份；升级回滚所需的核心数据是 SQLite、配置、旧二进制和 systemd unit。artifacts/cache 可由运行记录和仓库重新生成。

另有一个之前中断的临时备份目录（未清理）：

```text
/root/pipewright-backup-20261211-183859  约 1.9G
```

其中 `data-dir-no-db.tar.gz` 不完整，不应作为正式备份使用。

---

## 5. 替换与启动（已完成）

升级前再次确认活跃运行数为 0，然后执行：

```text
停止 pipewright.service
→ 生成 fresh DB 备份
→ 写入 PIPEWRIGHT_RELEASE_REPO
→ 安装 1.7.0 二进制
→ 启动服务
```

fresh 备份目录：

```text
/root/pipewright-backup-pre-1.7.0-20261211-184600
```

升级结果：

```text
pipewright 1.7.0 (commit cab935d, go1.26.11, linux/amd64)
pipewright.service: active
/healthz: {"status":"ok"}
```

数据库验证：

```text
PRAGMA quick_check = ok
schema = 73 / 0074_run_concurrency_settings
projects = 22
pipeline_runs = 937
credentials = 4
表：project_tags, run_concurrency_settings
```

启动日志无迁移错误，服务正常监听 `:8080`。

---

## 6. 自更新 Release 源

生产环境已增加：

```text
PIPEWRIGHT_RELEASE_REPO=wangbintao1992/pipewright
```

Git remote 也确认指向：

```text
git@github.com:wangbintao1992/pipewright.git
```

之后发布带 `checksums.txt` 的正式 Release，即可从自有仓库检查更新。

---

## 7. 回滚

如需回滚 1.6.2：

```bash
sudo systemctl stop pipewright
sudo rm -f /var/lib/pipewright/pipewright.db \
           /var/lib/pipewright/pipewright.db-wal \
           /var/lib/pipewright/pipewright.db-shm
sudo cp -a /root/pipewright-backup-pre-1.7.0-20261211-184600/pipewright.db \
  /var/lib/pipewright/pipewright.db
sudo install -m 0755 \
  /root/pipewright-backup-pre-1.7.0-20261211-184600/pipewright-1.6.2 \
  /usr/local/bin/pipewright
sudo cp -a /root/pipewright-backup-pre-1.7.0-20261211-184600/pipewright.env.before \
  /etc/pipewright/pipewright.env
sudo systemctl start pipewright
```

回滚会丢失升级后产生的运行记录和配置变更。

---

## 8. 风险提示

- 25 条迁移跨度较大
- `0062_platform_signin` 可能要求用户重新登录
- 必须保留 `/etc/pipewright/pipewright.env` 中的 master key
- SQLite 为 WAL 模式，备份必须包含 WAL/SHM 或使用 backup API
- 重启 `:8080` 期间会出现短暂 502
- 当前文档记录到“升级完成、服务恢复”；后续升级结果需继续补充

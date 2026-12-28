# 构建、启动与升级

本文覆盖从源码编译、开发模式启动、单二进制运行，以及原生（systemd / 手动进程）部署的升级、备份和回滚。

> Docker / docker compose 部署不在此文范围；容器升级只需替换镜像并保留数据卷。

---

## 1. 环境要求

| 工具 | 版本 |
|---|---|
| Go | 1.26 维护线最新安全修补版（≥ 1.26.10，语言版本见 `go.mod`） |
| Node.js | 22 LTS（≥ 22.12）或 24 LTS |
| npm | 随 Node 附带 |
| Docker | 可选；隔离构建 / 容器部署需要 |

后端为纯 Go，无 CGO。前端构建产物通过 `go:embed` 嵌入单一二进制。

---

## 2. 从源码编译

```bash
git clone https://github.com/huangchengsir/pipewright.git
cd pipewright

# 前端构建 → go:embed → 单个静态二进制 ./pipewright
make build

./pipewright --version
```

`make build` 实际执行：

```bash
cd web && npm ci && npm run build   # 前端 → web/dist
CGO_ENABLED=0 go build -ldflags "..." -o pipewright ./cmd/pipewright
```

只编译 Go 后端、不重建前端（`web/dist` 已存在时）：

```bash
CGO_ENABLED=0 go build -o pipewright ./cmd/pipewright
```

> 直接 `go build` 不会更新内嵌前端；页面改动仍需先执行 `cd web && npm run build`。

---

## 3. 开发模式启动（前端热更新）

终端 1，启动后端：

```bash
cd pipewright

# 首次启动设置管理员密码；master key 生成后保存好，后续必须沿用
export PIPEWRIGHT_ADMIN_PASSWORD=change-me
export PIPEWRIGHT_MASTER_KEY="$(openssl rand -base64 32)"

# 可选：使用独立开发库，避免污染正式 pipewright.db
export PIPEWRIGHT_DB="$PWD/pipewright-dev.db"

go run ./cmd/pipewright
```

终端 2，启动前端：

```bash
cd pipewright/web
npm ci          # 首次
npm run dev
```

打开：

```text
http://localhost:5173
```

Vite 会把 `/api`、`/healthz` 代理到后端 `http://localhost:8080`。

> 生产环境不建议每次重启都重新生成 `PIPEWRIGHT_MASTER_KEY`；换 key 会导致已有加密凭据无法解密。可将 key 写入文件并使用 `PIPEWRIGHT_MASTER_KEY_FILE`。

---

## 4. 单二进制启动

```bash
export PIPEWRIGHT_ADMIN_PASSWORD=change-me
export PIPEWRIGHT_MASTER_KEY="$(openssl rand -base64 32)"

./pipewright
```

默认行为：

| 项 | 默认值 |
|---|---|
| 监听地址 | `:8080` |
| SQLite 数据库 | 当前工作目录下的 `pipewright.db` |
| 数据目录 | 当前工作目录下的 `.pipewright` |
| 管理员用户名 | `admin` |
| 管理员密码 | 首次启动由 `PIPEWRIGHT_ADMIN_PASSWORD` 指定 |

打开 `http://localhost:8080`，首次使用 `admin / change-me` 登录。

常用环境变量：

```bash
PIPEWRIGHT_ADDR=:9000
PIPEWRIGHT_DB=/var/lib/pipewright/pipewright.db
PIPEWRIGHT_MASTER_KEY_FILE=/etc/pipewright/master.key
PIPEWRIGHT_PUBLIC_URL=https://ci.example.com
```

> SQLite 的相对路径以**进程工作目录**为基准。升级时务必从原来的工作目录启动，或显式设置 `PIPEWRIGHT_DB`，否则会创建一个新的空库。

---

## 5. 原生部署升级（systemd）

### 5.1 升级前确认

```bash
systemctl cat pipewright
```

重点确认：

- `ExecStart=`：当前二进制路径
- `WorkingDirectory=`：数据目录
- `Environment=PIPEWRIGHT_DB=...` / `PIPEWRIGHT_DB_DRIVER=...`
- `Environment=PIPEWRIGHT_MASTER_KEY_FILE=...`

通过 `install.sh` 安装的 systemd 服务，默认值通常是：

```text
WorkingDirectory=/var/lib/pipewright
PIPEWRIGHT_DB=/var/lib/pipewright/pipewright.db
PIPEWRIGHT_MASTER_KEY_FILE=/etc/pipewright/master.key
```

**不要更换 master key，也不要换工作目录 / DB 路径。**

### 5.2 停止服务并备份

```bash
sudo systemctl stop pipewright
```

SQLite：

```bash
# 复制主库；如有 -wal / -shm 也一起复制
sudo cp /var/lib/pipewright/pipewright.db \
  /var/lib/pipewright/pipewright.db.bak-$(date +%F-%H%M)

sudo cp /var/lib/pipewright/pipewright.db-wal \
  /var/lib/pipewright/pipewright.db-wal.bak-$(date +%F-%H%M) 2>/dev/null || true

sudo cp /var/lib/pipewright/pipewright.db-shm \
  /var/lib/pipewright/pipewright.db-shm.bak-$(date +%F-%H%M) 2>/dev/null || true
```

或使用 SQLite 在线备份命令：

```bash
sudo sqlite3 /var/lib/pipewright/pipewright.db \
  ".backup '/var/lib/pipewright/pipewright.db.bak'"
```

MySQL / PostgreSQL：

```bash
mysqldump -u USER -p DATABASE > pipewright-$(date +%F).sql

pg_dump -U USER DATABASE > pipewright-$(date +%F).sql
```

确认 master key 文件仍在：

```bash
sudo ls -l /etc/pipewright/master.key
```

### 5.3 替换二进制并启动

```bash
sudo systemctl stop pipewright

# 备份旧二进制
sudo cp /usr/local/bin/pipewright /usr/local/bin/pipewright.old

# 安装新二进制（路径以 systemd ExecStart 为准）
sudo cp ./pipewright /usr/local/bin/pipewright
sudo chmod +x /usr/local/bin/pipewright

sudo systemctl start pipewright
sudo systemctl status pipewright
```

> 升级期间不要同时启动新旧两个进程，避免端口冲突和 SQLite 迁移竞争。

### 5.4 验证升级

```bash
journalctl -u pipewright -n 100 --no-pager
```

查看最新已应用迁移：

```bash
sqlite3 /var/lib/pipewright/pipewright.db \
  "SELECT version FROM schema_migrations ORDER BY version DESC LIMIT 5;"
```

打开页面确认：

- 项目、流水线、运行记录、凭据仍在
- 新版本页面正常加载
- 编辑项目可以看到新增的标签输入区

### 5.5 数据兼容性

升级启动时会自动执行尚未应用的数据库迁移。

- 迁移只做增量变更（新增表 / 索引等），不改写已有业务数据
- 已有项目默认无标签，之后可在编辑项目时添加
- 凭据、运行历史、产物、流水线配置不受影响
- 升级不会重置管理员密码

---

## 6. 发布新版本（GitHub Release）

仓库自带一键发布脚本，交互输入版本号，只创建 GitHub Release，不部署任何环境。

```bash
make release
# 或直接指定版本
scripts/release.sh -v 1.8.2
```

脚本会：

1. 校验版本号、工作区、tag 与已有 Release
2. 推送当前分支和 annotated tag
3. 等待 GitHub Actions 的 `release` workflow
4. 若 workflow 未启动，回退到本机 `goreleaser`（跳过 Docker 镜像）
5. 校验 Release 资产包含 `checksums.txt`

常用参数：

| 参数 | 说明 |
|---|---|
| `-v, --version` | 直接指定版本，如 `1.8.2` / `v1.8.2` |
| `-y, --yes` | 跳过最终确认 |
| `--local` | 不等 Actions，直接用本机 GoReleaser |

依赖：git、已登录的 `gh`；回退模式还需要 `goreleaser`（以及 npm）。等待 Actions 启动的时长可用 `RELEASE_WAIT_SECONDS` 调整（默认 60 秒）。

> 发布完成后仍需按第 5 节手动升级生产；脚本不会重启或替换任何服务。

---

## 7. 回滚

### 7.1 回滚二进制

```bash
sudo systemctl stop pipewright
sudo cp /usr/local/bin/pipewright.old /usr/local/bin/pipewright
sudo systemctl start pipewright
```

新增的表 / 索引对旧版本无影响；旧版本可以正常启动，只是不显示新功能。

新版本期间写入的新数据会保留在数据库中（旧版本不读取）。如果再次升级，新功能数据仍可用。

### 7.2 完全恢复（含数据库）

如果必须恢复到升级前状态：

```bash
sudo systemctl stop pipewright
sudo cp /var/lib/pipewright/pipewright.db.bak-YYYY-MM-DD-HHMM \
  /var/lib/pipewright/pipewright.db
sudo cp /usr/local/bin/pipewright.old /usr/local/bin/pipewright
sudo systemctl start pipewright
```

> 恢复数据库会丢失备份之后产生的运行记录、项目修改和标签。

---

## 8. 常见问题

### 升级后页面像“空了”

先检查进程工作目录和 `PIPEWRIGHT_DB`：

```bash
systemctl cat pipewright
readlink /proc/$(pgrep -f '/pipewright' | head -1)/cwd
```

多数情况是从错误目录启动了新二进制，连到了新建的空 SQLite 库。旧库通常还在原位置。

### 凭据无法解密

`PIPEWRIGHT_MASTER_KEY` / `PIPEWRIGHT_MASTER_KEY_FILE` 与旧实例不一致。换回原 key 后重启。

### 启动失败：端口被占用

```bash
sudo ss -lptn 'sport = :8080'
```

通常是旧进程未退出。

### 启动失败：权限不足

确认二进制可执行、数据目录可写：

```bash
sudo chmod +x /usr/local/bin/pipewright
sudo chown -R root:root /var/lib/pipewright
```

实际用户以 systemd 单元中的 `User=` 为准；`install.sh` 安装的服务默认以 root 运行。

### 迁移失败

1. 停止服务
2. 查看 `journalctl -u pipewright -n 200 --no-pager`
3. 用备份恢复数据库
4. 换回旧二进制确认服务可用，再排查迁移问题

---

## 9. 迁移记录

- [2026-12-11 Pipewright 1.7.0 生产迁移](migrations/2026-12-11-pipewright-1.7.0.md)

## 10. 相关文档

- [多分支集成与自动合并](integration-branches.md)
- [多分支工作区](branch-workspace.md)
- [指向自有仓库的内置升级流程](self-update-from-fork.md)

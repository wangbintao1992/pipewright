# 指向自有仓库的内置升级流程

本文说明如何沿用 Pipewright 源码里的「一键检查更新 / 立即更新」机制，但把发布源指向自己的仓库：

```text
wangbintao1992/pipewright
```

本文只描述方案与步骤，不代表已经在生产执行。

---

## 1. 原内置升级原理

Pipewright 二进制部署模式的升级流程本质上是：

```text
查询 GitHub 最新正式 Release
→ 比较版本
→ 下载对应平台资产
→ 下载 checksums.txt
→ 校验 SHA256
→ 解压 pipewright 二进制
→ 原子替换 /usr/local/bin/pipewright
→ re-exec 重启
→ 新进程启动时执行数据库迁移
```

### 1.6.2 的实现特点

- 只支持 GitHub Release
- 通过 `PIPEWRIGHT_RELEASE_REPO` 可覆盖查询仓库
- 下载资产名固定：

```text
pipewright_<version>_<os>_<arch>.tar.gz
checksums.txt
```

- 更新时直接原子替换当前二进制
- 更新后 `syscall.Exec` 同 PID 重启
- **不备份数据库**
- **不保留旧二进制**
- **没有迁移预检和自动回滚**

### 当前版本（1.7.0+）的实现特点

- 自更新逻辑重构到 `internal/selfupdate`
- 支持持久化更新任务、断点恢复、readiness 检查
- 支持 GitHub / Gitee 发布源
- 仍建议在升级前自行备份数据库和旧二进制

---

## 2. 指向自有仓库的方式

### 推荐：使用环境变量，不改代码

在：

```text
/etc/pipewright/pipewright.env
```

增加：

```bash
PIPEWRIGHT_RELEASE_REPO=wangbintao1992/pipewright
```

然后重启一次，让旧进程加载该配置：

```bash
sudo systemctl restart pipewright
```

之后：

- 「检查更新」查询你的仓库
- 下载地址也指向你的仓库 Release
- 1.6.2 和 1.7.0 都支持这个变量

查看当前配置（不要打印其他敏感项）：

```bash
sudo grep '^PIPEWRIGHT_RELEASE_REPO=' /etc/pipewright/pipewright.env
```

### 备选：修改源码默认仓库

如果不希望依赖环境变量，可以改源码默认值。

#### 1.6.2 旧代码

文件：

```text
internal/version/update.go
```

修改：

```go
const defaultRepo = "wangbintao1992/pipewright"
```

#### 1.7.0+ 当前代码

需要同时修改两处默认值。

`internal/releasesource/source.go`：

```go
github := strings.TrimSpace(os.Getenv("PIPEWRIGHT_RELEASE_REPO"))
if github == "" {
    github = "wangbintao1992/pipewright"
}
```

`internal/selfupdate/service.go`：

```go
if opts.Repository == "" {
    opts.Repository = strings.TrimSpace(os.Getenv("PIPEWRIGHT_RELEASE_REPO"))
    if opts.Repository == "" {
        opts.Repository = "wangbintao1992/pipewright"
    }
}
```

注意：Go module 路径 `github.com/huangchengsir/pipewright` 不要改；只改“发布仓库”默认值。

不推荐把仓库 hardcode 进源码，原因是：

- fork 与上游合并时容易冲突
- 不同环境无法灵活切换
- 环境变量本来就是官方支持的配置方式

---

## 3. 仓库必须准备好的 Release

内置升级不会从源码目录读取二进制，它只从 GitHub Release 下载。

### 必须发布

```text
Tag: v1.7.0
Release: 正式版，不是 prerelease
```

### 必须包含的资产

以 Linux amd64 为例：

```text
pipewright_1.7.0_linux_amd64.tar.gz
checksums.txt
```

如果需要其他平台，也一并上传：

```text
pipewright_1.7.0_linux_arm64.tar.gz
pipewright_1.7.0_darwin_amd64.tar.gz
pipewright_1.7.0_darwin_arm64.tar.gz
pipewright_1.7.0_windows_amd64.zip
...
```

### 版本标签要求

- 建议使用 `v1.7.0`
- 必须是稳定版本号
- GitHub API 的 `releases/latest` 会忽略 prerelease
- `checksums.txt` 必须包含对应资产的 SHA256

### 发布命令示例

```bash
git tag v1.7.0
git push origin v1.7.0

goreleaser release --clean
```

或者使用仓库的 GitHub Actions release 工作流。

发布后检查：

```bash
curl -fsSL \
  https://api.github.com/repos/wangbintao1992/pipewright/releases/latest \
  | grep -E '"tag_name"|"prerelease"'
```

预期：

```text
"tag_name": "v1.7.0"
"prerelease": false
```

检查资产是否存在：

```bash
curl -fsSI \
  https://github.com/wangbintao1992/pipewright/releases/download/v1.7.0/pipewright_1.7.0_linux_amd64.tar.gz
```

---

## 4. 升级流程设计

### 方案 A：先手动引导一次，再启用内置升级（推荐）

适用：

```text
1.6.2 → 1.7.0
```

原因：

- 当前跨度是 25 条迁移
- 1.6.2 内置升级不备份数据库
- 失败后没有自动回滚

流程：

1. 发布 `v1.7.0` Release 到自有仓库
2. 在生产服务器手动备份：
   - SQLite 数据库
   - 数据目录
   - `pipewright.env`
   - 旧二进制
   - systemd unit
3. 停服务
4. 替换为已构建好的 `1.7.0` 二进制
5. 启动并验证 `0074`
6. 修改环境变量：

```bash
PIPEWRIGHT_RELEASE_REPO=wangbintao1992/pipewright
```

7. 重启一次，让 1.7.0 加载新仓库配置
8. 以后在「设置 → 系统 → 检查更新」中直接升级小版本

### 方案 B：直接从 1.6.2 使用内置升级到 1.7.0

技术上可行，但风险更高。

流程：

1. 发布 `v1.7.0` Release
2. 在 `/etc/pipewright/pipewright.env` 增加：

```bash
PIPEWRIGHT_RELEASE_REPO=wangbintao1992/pipewright
```

3. 重启 1.6.2：

```bash
sudo systemctl restart pipewright
```

4. 在外部先备份数据库
5. 打开：

```text
设置 → 系统 → 检查更新
```

6. 点击「立即更新」
7. 等待进程 re-exec 和迁移完成
8. 验证版本与 schema

注意：

- 1.6.2 更新前不会自动备份
- 更新过程不经过 systemd stop/start
- 迁移失败时只能手动恢复
- 必须提前保留旧二进制和数据库备份

---

## 5. 推荐的生产升级流程

### 5.1 发布前

确认：

- `PIPEWRIGHT_RELEASE_REPO` 指向正确仓库
- `v1.7.0` 是正式 Release
- 资产名和 checksums 正确
- Release 可匿名下载
- 当前生产版本低于目标版本

### 5.2 备份

```bash
BACKUP=/root/pipewright-backup-$(date +%Y%m%d-%H%M%S)
sudo install -d -m 700 "$BACKUP"

sudo python3 - <<'PY'
import sqlite3
src = sqlite3.connect('/var/lib/pipewright/pipewright.db')
dst = sqlite3.connect('/root/pipewright-backup-YYYYMMDD-HHMMSS/pipewright.db')
src.backup(dst)
dst.close()
src.close()
PY

sudo tar -C /var/lib/pipewright -czf "$BACKUP/data-dir.tar.gz" .
sudo cp -a /etc/pipewright/pipewright.env "$BACKUP/pipewright.env"
sudo cp -a /usr/local/bin/pipewright "$BACKUP/pipewright-1.6.2"
sudo cp -a /etc/systemd/system/pipewright.service "$BACKUP/pipewright.service"
```

### 5.3 配置升级源

```bash
sudo sh -c 'grep -q "^PIPEWRIGHT_RELEASE_REPO=" /etc/pipewright/pipewright.env || echo "PIPEWRIGHT_RELEASE_REPO=wangbintao1992/pipewright" >> /etc/pipewright/pipewright.env'
sudo systemctl restart pipewright
```

### 5.4 页面升级

```text
设置 → 系统 → 检查更新 → 立即更新
```

期间会短暂不可用。

### 5.5 升级后验证

```bash
/usr/local/bin/pipewright --version
```

预期：

```text
pipewright 1.7.0 ...
```

检查数据库：

```bash
python3 - <<'PY'
import sqlite3
con = sqlite3.connect('file:/var/lib/pipewright/pipewright.db?mode=ro', uri=True)
print(con.execute('select count(*), max(version) from schema_migrations').fetchone())
print(con.execute("select name from sqlite_master where type='table' and name in ('project_tags','run_concurrency_settings')").fetchall())
print(con.execute('pragma quick_check').fetchone())
PY
```

预期：

```text
(73, '0074_run_concurrency_settings')
[('project_tags',), ('run_concurrency_settings',)]
('ok',)
```

页面确认：

- 项目列表正常
- 运行历史正常
- 设置页出现「流水线并发」
- 项目编辑出现标签

---

## 6. 回滚

内置升级不会自动保留旧二进制，所以回滚依赖升级前备份。

```bash
sudo systemctl stop pipewright

sudo rm -f /var/lib/pipewright/pipewright.db \
           /var/lib/pipewright/pipewright.db-wal \
           /var/lib/pipewright/pipewright.db-shm

sudo cp -a /root/pipewright-backup-YYYYMMDD-HHMMSS/pipewright.db \
  /var/lib/pipewright/pipewright.db

sudo install -m 0755 \
  /root/pipewright-backup-YYYYMMDD-HHMMSS/pipewright-1.6.2 \
  /usr/local/bin/pipewright

sudo systemctl start pipewright
```

如果环境文件也被修改：

```bash
sudo cp -a /root/pipewright-backup-YYYYMMDD-HHMMSS/pipewright.env \
  /etc/pipewright/pipewright.env
```

---

## 7. 关键限制

- 内置升级只从 Release 下载，不从源码目录读取
- 私有仓库需要额外鉴权，当前实现不提供私人 token 配置，建议使用公开 Release
- `checksums.txt` 必须包含对应资产
- 1.6.2 的更新器不支持 Gitee，只支持 GitHub
- 1.6.2 更新前不会停服务、不会备份
- 生产升级前仍建议手动备份数据库
- 25 条迁移的大跨度升级不建议直接依赖 1.6.2 的内置更新

---

## 8. 推荐结论

```text
本次 1.6.2 → 1.7.0：手动备份 + 手动替换
发布 v1.7.0 到 wangbintao1992/pipewright
配置 PIPEWRIGHT_RELEASE_REPO=wangbintao1992/pipewright
之后的小版本：使用内置「设置 → 系统 → 检查更新」
```

这样既保留了源码自带的自更新体验，又把发布源切换到了自己的仓库，同时避免第一次大跨度迁移缺少备份风险。

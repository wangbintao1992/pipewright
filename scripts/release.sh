#!/usr/bin/env bash
# 一键发布 GitHub Release(只发布,不部署生产)。
#
# 用法:
#   scripts/release.sh                    # 交互输入版本号
#   scripts/release.sh -v 1.8.1           # 直接指定版本
#   scripts/release.sh -v v1.8.1 -y       # 跳过确认
#   scripts/release.sh -v 1.8.1 --local   # 不等 Actions,直接用本机 GoReleaser
#
# 流程:
#   1. 校验版本号 / 工作区 / tag / 是否已有 Release
#   2. 推送当前分支与 annotated tag
#   3. 等待 GitHub Actions 的 release workflow
#   4. 若 workflow 在等待时间内未启动,回退到本机 GoReleaser
#   5. 校验 Release 与 checksums.txt
#
# 依赖:git、GitHub CLI(gh,已登录);回退模式另需 goreleaser。
# 环境变量:RELEASE_WAIT_SECONDS 控制等待 Actions 启动的秒数(默认 60)。
set -euo pipefail

die() { printf '错误: %s\n' "$*" >&2; exit 1; }
info() { printf '==> %s\n' "$*"; }
warn() { printf '警告: %s\n' "$*" >&2; }

usage() {
  cat <<'EOF'
用法: scripts/release.sh [选项]

  -v, --version <版本>   发布版本号,如 1.8.1 或 v1.8.1
  -y, --yes              跳过最终确认
      --local            不等待 GitHub Actions,直接用本机 GoReleaser
  -h, --help             显示帮助

示例:
  scripts/release.sh
  scripts/release.sh -v 1.8.1
  scripts/release.sh -v 1.8.1 --local

脚本只创建 GitHub Release,不会部署或重启任何环境。
EOF
}

VERSION=""
ASSUME_YES=0
LOCAL=0
WAIT_SECONDS="${RELEASE_WAIT_SECONDS:-60}"
LOCAL_BUILD=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    -v|--version)
      [[ $# -ge 2 ]] || die "--version 缺少参数"
      VERSION="$2"; shift 2 ;;
    -y|--yes) ASSUME_YES=1; shift ;;
    --local) LOCAL=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; die "未知参数: $1" ;;
  esac
done

cleanup() {
  # GoReleaser 的前端构建会改写被跟踪的 web/dist/index.html;恢复它,避免污染工作区。
  if [[ "$LOCAL_BUILD" -eq 1 ]]; then
    git checkout -- web/dist 2>/dev/null || true
  fi
}
trap cleanup EXIT

command -v git >/dev/null 2>&1 || die "需要 git"
command -v gh >/dev/null 2>&1 || die "需要 GitHub CLI(gh)"
git rev-parse --is-inside-work-tree >/dev/null 2>&1 || die "当前目录不是 git 仓库"
gh auth status >/dev/null 2>&1 || die "gh 未登录,请先执行: gh auth login"

ROOT="$(git rev-parse --show-toplevel)"
cd "$ROOT"

REPO="$(gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null)" || die "无法识别 GitHub 仓库"
BRANCH="$(git rev-parse --abbrev-ref HEAD)"
[[ "$BRANCH" != "HEAD" ]] || die "当前是 detached HEAD,无法发布"
[[ "$BRANCH" == "master" ]] || warn "当前分支是 $BRANCH,不是 master"

# 部分是网络/代理环境会阻断 github.com:22;探测失败后改用 HTTPS + gh 凭据。
HTTPS_URL="https://github.com/$REPO.git"
USE_HTTPS=0
if ! GIT_SSH_COMMAND="${GIT_SSH_COMMAND:-ssh -o BatchMode=yes -o ConnectTimeout=10}" git ls-remote --exit-code origin HEAD >/dev/null 2>&1; then
  warn "无法通过 SSH 访问 origin,改用 HTTPS(gh 凭据)"
  USE_HTTPS=1
fi
gh_git() { git -c 'credential.helper=!gh auth git-credential' "$@"; }
remote_ls() {
  if [[ "$USE_HTTPS" -eq 1 ]]; then gh_git ls-remote "$HTTPS_URL" "$@"; else git ls-remote origin "$@"; fi
}
push_ref() {
  if [[ "$USE_HTTPS" -eq 1 ]]; then
    gh_git push "$HTTPS_URL" "$@"
    return
  fi
  if git push origin "$@"; then
    return 0
  fi
  warn "SSH 推送失败,改用 HTTPS(gh 凭据)重试"
  gh_git push "$HTTPS_URL" "$@"
}

if [[ -z "$VERSION" ]]; then
  printf '请输入发布版本号(如 1.8.1): '
  read -r VERSION
fi
VERSION="${VERSION#v}"
[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.-]+)?$ ]] \
  || die "版本号格式非法: $VERSION(应为 1.8.1 或 v1.8.1)"
TAG="v$VERSION"

# 忽略构建产物 web/dist 的改动;其余被跟踪文件必须干净。
DIRTY="$(git status --porcelain --untracked-files=no | grep -v '^.. web/dist/' || true)"
if [[ -n "$DIRTY" ]]; then
  printf '%s\n' "$DIRTY" >&2
  die "工作区有未提交的改动,请先提交或还原"
fi

HEAD_SHA="$(git rev-parse HEAD)"
TAG_EXISTS=0
if git rev-parse -q --verify "refs/tags/$TAG" >/dev/null; then
  TAG_EXISTS=1
  [[ "$(git rev-list -n1 "$TAG")" == "$HEAD_SHA" ]] \
    || die "tag $TAG 已存在且不指向当前 HEAD,请先删除或换版本号"
fi

# 远端 tag 必须指向同一提交(支持“tag 已推、Release 未建”的断点续跑)。
REMOTE_TAG_SHA="$(remote_ls --tags "refs/tags/$TAG^{}" | awk '{print $1}' | head -1)"
if [[ -z "$REMOTE_TAG_SHA" ]]; then
  REMOTE_TAG_SHA="$(remote_ls --tags "refs/tags/$TAG" | awk '{print $1}' | head -1)"
fi
if [[ -n "$REMOTE_TAG_SHA" && "$REMOTE_TAG_SHA" != "$HEAD_SHA" ]]; then
  die "远端 tag $TAG 指向 $REMOTE_TAG_SHA,不是当前 HEAD($HEAD_SHA)"
fi

if gh release view "$TAG" -R "$REPO" >/dev/null 2>&1; then
  die "Release $TAG 已存在: https://github.com/$REPO/releases/tag/$TAG"
fi

cat <<EOF

仓库:   $REPO
分支:   $BRANCH
提交:   $(git rev-parse --short HEAD) $(git log -1 --format=%s)
版本:   $TAG
模式:   $( [[ "$LOCAL" -eq 1 ]] && echo "本机 GoReleaser" || echo "优先 GitHub Actions" )

EOF

if [[ "$ASSUME_YES" -ne 1 ]]; then
  printf '确认发布? [y/N] '
  read -r ANSWER
  [[ "$ANSWER" =~ ^[Yy]$ ]] || { info "已取消"; exit 0; }
fi

info "推送分支 $BRANCH"
push_ref "$BRANCH"

if [[ "$TAG_EXISTS" -eq 0 ]]; then
  info "创建 tag $TAG"
  git tag -a "$TAG" -m "$TAG"
fi
info "推送 tag $TAG"
push_ref "$TAG"

find_release_run() {
  gh run list -R "$REPO" --workflow release.yml --limit 30 \
    --json databaseId,headSha,event \
    --jq ".[] | select(.headSha == \"$HEAD_SHA\") | .databaseId" 2>/dev/null | head -1
}

RUN_ID=""
if [[ "$LOCAL" -eq 0 ]]; then
  info "等待 GitHub Actions release workflow 启动(最多 ${WAIT_SECONDS}s)"
  DEADLINE=$((SECONDS + WAIT_SECONDS))
  while [[ $SECONDS -lt $DEADLINE ]]; do
    RUN_ID="$(find_release_run || true)"
    [[ -n "$RUN_ID" ]] && break
    sleep 3
  done
fi

if [[ -n "$RUN_ID" ]]; then
  info "release workflow 已启动: run $RUN_ID"
  if ! gh run watch "$RUN_ID" -R "$REPO" --exit-status; then
    RUN_URL="$(gh run view "$RUN_ID" -R "$REPO" --json url -q .url 2>/dev/null || true)"
    die "release workflow 失败${RUN_URL:+: $RUN_URL};可重试: scripts/release.sh -v $VERSION --local"
  fi
else
  [[ "$LOCAL" -eq 1 ]] || warn "Actions workflow 未在 ${WAIT_SECONDS}s 内启动,回退到本机 GoReleaser"
  command -v goreleaser >/dev/null 2>&1 \
    || die "本机未安装 goreleaser,且 Actions 未启动。安装后重试: brew install goreleaser"
  command -v npm >/dev/null 2>&1 || die "GoReleaser 构建前端需要 npm"
  info "本机 GoReleaser 发布(跳过 Docker 镜像)"
  LOCAL_BUILD=1
  GITHUB_TOKEN="$(gh auth token)" goreleaser release --clean --skip=docker
fi

info "校验 Release"
ASSETS="$(gh release view "$TAG" -R "$REPO" --json assets -q '.assets[].name' 2>/dev/null || true)"
if [[ -z "$ASSETS" ]]; then
  die "Release $TAG 不存在或没有资产"
fi
grep -qx 'checksums.txt' <<<"$ASSETS" || die "Release 缺少 checksums.txt"

cat <<EOF

发布完成 ✅
  https://github.com/$REPO/releases/tag/$TAG

资产:
$(printf '%s\n' "$ASSETS" | sed 's/^/  - /')

生产环境未做任何变更。
EOF

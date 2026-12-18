#!/bin/bash
# Nekomari —— 一键构建（monorepo）
#
# 目录约定：
#   ./                 服务端 + 面板（Go，内嵌默认主题）
#   ./frontend/        前端 SPA（TypeScript + Vite）
#   ./agent/           探针（Go，独立 module）
#   ./tools/zstdpack/  主题打包器（Go）
#
# 产物：
#   nekomari[.exe]                        服务端 + 面板
#   agent/nekomari-agent[.exe]            探针
#   web/public/defaultTheme/dist.tar.zst  内嵌主题（中间产物，必须先于服务端构建）
#
# 依赖：Go >= 1.25、Node >= 20 + npm；Linux 原生构建还需 gcc（sqlite 驱动走 CGO）
#
# 关于交叉编译：GOOS=linux CGO_ENABLED=0 会失败（sqlite 需要 CGO）。
# 请在目标平台原生构建，或用 zig cc 作为交叉编译器。

set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT"

GO_BIN="${GO_BIN:-go}"
SKIP_FRONTEND="${SKIP_FRONTEND:-0}"
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
export GOSUMDB="${GOSUMDB:-sum.golang.google.cn}"
export GOFLAGS="${GOFLAGS:--mod=mod}"

EXT=""
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*) EXT=".exe" ;;
esac

echo "==> [1/5] 构建主题打包器"
(cd tools/zstdpack && $GO_BIN build -o zstdpack$EXT .)

if [ "$SKIP_FRONTEND" != "1" ]; then
  echo "==> [2/5] 构建前端（frontend/）"
  (cd frontend && npm install --no-audit --no-fund && npm run build)
else
  echo "==> [2/5] 跳过前端构建（SKIP_FRONTEND=1）"
fi

if [ ! -f frontend/dist/index.html ]; then
  echo "!! frontend/dist/index.html 不存在，无法打包主题" >&2
  exit 1
fi

echo "==> [3/5] 打包内嵌默认主题 -> web/public/defaultTheme/{dist.tar.zst,komari-theme.json}"
# 装配规则（面板前台 + admin/ + standalone/ + 清单，以及 preview 为什么要重写）都在脚本里，
# 与 CI/发布走同一份，避免以前 build.sh 与工作流各打各的、产出两个不同的面板。
node script/embed-theme.mjs
# 提交在仓库里的那份归档与本仓库的前端源码不同步是常态，不是构建出错：rollup 的 chunk
# 切分不可复现（同一份源码两次构建会得到不同的 chunk 文件名），所以 CI 明确不做
# "归档 == 重建结果" 的断言，只保证发出去的二进制用当前源码重建（见 ci.yml 里
# Pack embedded theme 的注释）。这里把它说出来，免得下一次被 `git status` 里的
# 3.5 MiB 改动吓一跳。
if [ -d "$ROOT/.git" ] && ! git -C "$ROOT" diff --quiet -- web/public/defaultTheme/dist.tar.zst 2>/dev/null; then
  echo "   注意：提交的 dist.tar.zst 与本次重建不同（chunk 切分不可复现，属预期）。"
  echo "   没有改前端源码时：git checkout -- web/public/defaultTheme/dist.tar.zst"
  echo "   改了前端源码时：把重建后的归档一起提交。"
fi

echo "==> [4/5] 构建服务端"
# 注入版本与 hash：main.go 用「hash == unknown」判断这是不是开发构建，并据此决定
# 日志级别；不注入就会让本地/发布构建都跑在 Debug，且面板一直报 hash: unknown。
#
# 版本号必须是纯 X.Y.Z。插件门两端（internal/plugin/version.go 与面板市场 UI）都
# 按「点分整数」比较，带后缀的版本被判为无法比较并【拒绝】每一个带 komari 约束的
# 插件；所以这里取最近的 tag，而不是 describe 的 "v1.6.10-3-g4e7d389"。取不到就
# 退回 0.0.1（默认值，可比较）。见 FORK.md。
VERSION="$(git -C "$ROOT" describe --tags --abbrev=0 2>/dev/null || echo v0.0.1)"
# 用 grep 而不是 bash 的 [[ =~ ]]：脚本被 'sh build.sh' 调用时（Debian 的 /bin/sh 是
# dash）[[ 会 "not found"，于是这一整段版本校验被静默跳过 —— 检查没跑，但看起来跑过了。
if ! printf '%s' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
  echo "!! 最近的 tag '$VERSION' 不是纯 vX.Y.Z；插件门会拒绝所有带约束的插件。" >&2
  echo "   本次本地构建回退到 v0.0.1。" >&2
  VERSION="v0.0.1"
fi
VERSION_HASH="$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)"
$GO_BIN build -trimpath \
  -ldflags="-X github.com/Aone2233/nekomari/utils.CurrentVersion=$VERSION -X github.com/Aone2233/nekomari/utils.VersionHash=$VERSION_HASH" \
  -o nekomari$EXT .

echo "==> [5/5] 构建探针（agent/）"
# 探针的版本也必须注入。不注入时它停在 agent/update/update.go 的默认值 "0.0.1"，
# 而探针启动时会拿这个值去判断「有没有新版本」（update.CheckAndUpdate）——
# 0.0.1 是稳定旧版本，于是它会把刚构建出来的二进制替换成官方发布版并 os.Exit(42)。
# 发布工作流一直注入这个值；build.sh 此前漏了。
(cd agent && $GO_BIN build -trimpath \
  -ldflags="-X github.com/Aone2233/nekomari/agent/update.CurrentVersion=$VERSION" \
  -o nekomari-agent$EXT .)

echo
echo "构建完成："
ls -la nekomari$EXT 2>/dev/null || true
ls -la agent/nekomari-agent$EXT 2>/dev/null || true
echo
echo "启动：  ./nekomari$EXT server"
echo "自检：  ./nekomari$EXT netcheck 1.1.1.1"

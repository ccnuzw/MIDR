#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

if ! git rev-parse --show-prefix >/dev/null 2>&1; then
  printf '请先在项目目录初始化 Git。\n' >&2
  exit 1
fi
if [[ -n $(git rev-parse --show-prefix) ]]; then
  printf '请将 MIDR 初始化为独立仓库后再安装钩子。\n' >&2
  exit 1
fi

current=$(git config --get core.hooksPath || true)
if [[ -n "$current" && "$current" != .githooks ]]; then
  printf '已有 core.hooksPath=%s。保留现有配置，请手动整合 .githooks/pre-commit。\n' "$current" >&2
  exit 1
fi
if [[ -z "$current" && -x $(git rev-parse --git-path hooks/pre-commit) ]]; then
  printf '已有活动的 pre-commit 钩子，请手动整合 .githooks/pre-commit。\n' >&2
  exit 1
fi

git config --local core.hooksPath .githooks
printf '已启用 MIDR 预提交钩子。\n'

#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

select_changed() {
  local base file
  if ! git rev-parse --verify HEAD >/dev/null 2>&1; then
    scopes=' docs prototype workflow '
    return
  fi
  base=$(git merge-base HEAD origin/main 2>/dev/null || git merge-base HEAD main 2>/dev/null || git rev-parse HEAD)
  while IFS= read -r -d '' file; do
    case "$file" in
      scripts/*|.githooks/*|.github/*|.claude/settings.json|.node-version|VERSION|CHANGELOG.md) scopes+=' workflow ' ;;
      *.html) scopes+=' docs prototype ' ;;
      *.md|docs/*|.agents/*|.claude/skills/*) scopes+=' docs ' ;;
      *) scopes=' docs prototype workflow '; return ;;
    esac
  done < <(
    git diff --no-renames --name-only -z "$base" &&
      git diff --cached --no-renames --name-only -z &&
      git ls-files --others --exclude-standard -z || printf '\0'
  )
}

scopes=''
changed=0
fix=0
for argument in "$@"; do
  case "$argument" in
    docs|prototype|workflow) scopes+=" $argument " ;;
    --all) scopes+=' docs prototype workflow ' ;;
    --changed) changed=1 ;;
    --fix) fix=1 ;;
    *) printf '用法：bash scripts/check.sh [--all | --changed | docs prototype workflow] [--fix]\n' >&2; exit 2 ;;
  esac
done
if [[ "$changed" == 1 ]]; then
  if [[ -n "$scopes" ]]; then
    printf '%s\n' '--changed 需要独立选择检查范围。' >&2
    exit 2
  fi
  select_changed
elif [[ -z "$scopes" ]]; then
  scopes=' docs prototype workflow '
fi

if ! command -v node >/dev/null || ! node -e 'process.exit(Number(process.versions.node.split(".")[0]) < 22 ? 1 : 0)'; then
  printf '检查需要 Node.js 22 或更新版本。\n' >&2
  exit 1
fi
if [[ "$fix" == 1 ]]; then
  node scripts/check-hygiene.mjs --fix
fi
node scripts/check-hygiene.mjs

check_workflow() {
  local script linter=${ACTIONLINT:-actionlint}
  for script in scripts/*.sh .githooks/pre-commit; do
    bash -n "$script" || return
  done
  for script in scripts/*.mjs scripts/ai-hooks/*.mjs; do
    node --check "$script" || return
  done
  if [[ -z ${ACTIONLINT:-} && -x .tools/actionlint ]]; then
    linter=.tools/actionlint
  fi
  if ! command -v "$linter" >/dev/null; then
    printf '缺少 actionlint。请按 README 的说明安装后重试。\n' >&2
    return 1
  fi
  "$linter" -shellcheck= -pyflakes= .github/workflows/*.yml || return
  printf '脚本和 GitHub Actions 检查通过。\n'
}

failed=''
for scope in docs prototype workflow; do
  [[ "$scopes" == *" $scope "* ]] || continue
  if [[ "$scope" == workflow ]]; then
    check_workflow || failed+=" $scope"
  else
    node scripts/check-content.mjs "$scope" || failed+=" $scope"
  fi
done
if [[ -n "$failed" ]]; then
  printf '检查未通过：%s\n' "$failed" >&2
  exit 1
fi
if [[ -z "$scopes" ]]; then
  printf '没有需要执行分项检查的改动。\n'
fi

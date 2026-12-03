#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

validate_only=0
if [[ ${1:-} == --validate-only ]]; then
  validate_only=1
  shift
fi
tag=${1:-}
output=${2:-dist}
if [[ $# -gt 2 || ! "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  printf '用法：bash scripts/package-release.sh [--validate-only] vMAJOR.MINOR.PATCH [输出目录]\n' >&2
  exit 2
fi

version=${tag#v}
if [[ $(cat VERSION) != "$version" ]]; then
  printf '版本标签 %s 与 VERSION 不一致。\n' "$tag" >&2
  exit 1
fi

temp=$(mktemp -d)
trap 'rm -rf "$temp"' EXIT
if ! awk -v heading="## [$version]" '
  found && /^## / { exit }
  found && /[^[:space:]]/ { body = 1 }
  found { print }
  $0 == heading { found = 1 }
  END { if (!body) exit 1 }
' CHANGELOG.md > "$temp/release-notes.md"; then
  printf 'CHANGELOG.md 缺少 %s 的版本说明。\n' "$version" >&2
  exit 1
fi

if [[ "$validate_only" == 1 ]]; then
  printf '发布版本与日志检查通过：%s\n' "$tag"
  exit 0
fi

if [[ ! -f '玉米价格推演.html' ]]; then
  printf '%s\n' '当前工作区缺少静态原型。公开发布前请配置可公开的原型入口。' >&2
  exit 1
fi

cp '玉米价格推演.html' "$temp/index.html"
archive="MIDR-$tag.zip"
(
  cd "$temp"
  zip -q "$archive" index.html
  if command -v sha256sum >/dev/null; then
    sha256sum "$archive" > "$archive.sha256"
  else
    shasum -a 256 "$archive" > "$archive.sha256"
  fi
)
mkdir -p -- "$output"
mv -- "$temp/$archive" "$temp/$archive.sha256" "$temp/release-notes.md" "$output/"
printf '已生成 %s/%s\n' "$output" "$archive"

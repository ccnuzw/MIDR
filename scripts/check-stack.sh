#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

export MIDR_DB_PASSWORD=midr_stack_check_local
export MIDR_WEB_PORT=0
stack=(docker compose -p "midr-check-$$-$RANDOM")
cleanup() {
  local status=$?
  if [[ "$status" != 0 ]]; then
    "${stack[@]}" logs --no-color --tail=40 || true
  fi
  "${stack[@]}" down --volumes --rmi local || true
}
trap cleanup EXIT

"${stack[@]}" up --build --wait --wait-timeout 120
origin="http://$("${stack[@]}" port web 80)"
node --input-type=module - "$origin" <<'JS'
import assert from 'node:assert/strict';

const origin = process.argv[2];
const page = await fetch(origin, { signal: AbortSignal.timeout(10000) });
assert.equal(page.status, 200);
assert.match(await page.text(), /<title>MIDR<\/title>/);
const response = await fetch(`${origin}/api/readyz`, { signal: AbortSignal.timeout(10000) });
assert.equal(response.status, 200);
assert.deepEqual(await response.json(), {
  status: 'ok',
  services: { postgres: 'ok', redis: 'ok', agent: 'ok' },
});
console.log('Web → API → PostgreSQL / Redis / Agent 检查通过。');
JS

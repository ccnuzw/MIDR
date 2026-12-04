#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

export MIDR_DB_PASSWORD=midr_stack_check_local
export MIDR_WEB_PORT=0
export MIDR_GO_TO_AGENT_TOKEN=midr_smoke_go_to_agent_fixture_only
export MIDR_AGENT_TO_GO_TOKEN=midr_smoke_agent_to_go_fixture_only
export MIDR_PUBLIC_ORIGIN=''
export MIDR_PROVIDER_ENDPOINTS='{"openai":"http://127.0.0.1:19081/v1/chat/completions","anthropic":"http://127.0.0.1:19081/v1/messages","openai-responses":"http://127.0.0.1:19081/v1/responses","openai-image":"http://127.0.0.1:19081/openai-image/v1/images/generations","agnes-image":"http://127.0.0.1:19081/agnes/v1/images/generations","doubao-image":"http://127.0.0.1:19081/api/v3/images/generations","openai-chat-image":"http://127.0.0.1:19081/chat-image/v1/chat/completions","doubao-audio":"http://127.0.0.1:19081/api/v3/tts/create","alibaba-image":"http://127.0.0.1:19081/api/v1/services/aigc/text2image/image-synthesis"}'
export MIDR_PROVIDER_CREDENTIALS='{"fixture":"midr-provider-fixture-only"}'
export MIDR_MEDIA_RESULT_ORIGINS='{"agnes-image":"http://127.0.0.1:19081","doubao-image":"http://127.0.0.1:19081","openai-chat-image":"http://127.0.0.1:19081","doubao-audio":"http://127.0.0.1:19081","alibaba-image":"http://127.0.0.1:19081"}'
export MIDR_PROVIDER_ENDPOINTS="${MIDR_PROVIDER_ENDPOINTS%\}},\"alibaba-video\":\"http://127.0.0.1:19081/api/v1/services/aigc/video-generation/video-synthesis\"}"
export MIDR_MEDIA_RESULT_ORIGINS="${MIDR_MEDIA_RESULT_ORIGINS%\}},\"alibaba-video\":\"http://127.0.0.1:19081\"}"
export MIDR_PROVIDER_ENDPOINTS="${MIDR_PROVIDER_ENDPOINTS%\}},\"sunoapi-music\":\"http://127.0.0.1:19081/suno/submit/MUSIC\",\"sunoapi-lyrics\":\"http://127.0.0.1:19081/suno/submit/LYRICS\"}"
export MIDR_MEDIA_RESULT_ORIGINS="${MIDR_MEDIA_RESULT_ORIGINS%\}},\"sunoapi-music\":\"http://127.0.0.1:19081\"}"
export MIDR_MEDIA_ENABLED=1
export MIDR_MEDIA_TASKS_ENABLED=1
project="midr-check-$$-$RANDOM"
stack=(docker compose -p "$project")
provider_fixture="${project}-provider"
cleanup() {
  local status=$?
  if [[ "$status" != 0 ]]; then
    docker logs "$provider_fixture" 2>/dev/null || true
    "${stack[@]}" logs --no-color --tail=40 || true
  fi
  docker rm -f "$provider_fixture" >/dev/null 2>&1 || true
  "${stack[@]}" down --volumes --rmi local || true
}
trap cleanup EXIT

"${stack[@]}" up --build --wait --wait-timeout 120
backend_id=$("${stack[@]}" ps -q backend)
agent_image=$("${stack[@]}" images -q agent)
docker run -d --rm --name "$provider_fixture" --network "container:$backend_id" \
  --mount "type=bind,source=$PWD/scripts/fixtures,target=/tmp/midr-fixtures,readonly" \
  --entrypoint node "$agent_image" /tmp/midr-fixtures/provider-upstream.mjs >/dev/null
"${stack[@]}" exec -T backend sh -ec 'for attempt in 1 2 3 4 5; do if wget -q -O /dev/null http://127.0.0.1:19081/health; then exit 0; fi; sleep 1; done; exit 1'
bootstrap() {
  printf '%s\n' 'MIDR smoke organization' 'owner@example.test' 'midr smoke passphrase' |
    "${stack[@]}" exec -T backend midr-bootstrap -password-stdin
}
bootstrap
if bootstrap; then
  printf '%s\n' 'Bootstrap unexpectedly created a second organization.' >&2
  exit 1
else
  bootstrap_status=$?
  if [[ "$bootstrap_status" != 2 ]]; then
    printf 'Expected bootstrap conflict exit code 2, got %s.\n' "$bootstrap_status" >&2
    exit 1
  fi
fi

origin="http://$("${stack[@]}" port web 80)"
node --input-type=module - "$origin" "${stack[@]}" <<'JS'
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';

const origin = process.argv[2];
const page = await fetch(origin, { signal: AbortSignal.timeout(10000) });
assert.equal(page.status, 200);
assert.match(await page.text(), /<title>MIDR<\/title>/);
const health = await fetch(`${origin}/api/healthz`, { signal: AbortSignal.timeout(10000) });
assert.equal(health.status, 200);
assert.deepEqual(await health.json(), { status: 'ok' });
const response = await fetch(`${origin}/api/readyz`, { signal: AbortSignal.timeout(10000) });
assert.equal(response.status, 200);
assert.deepEqual(await response.json(), {
  status: 'ok',
  services: { postgres: 'ok', redis: 'ok', agent: 'ok' },
});

const api = (path, options = {}) => fetch(`${origin}/api/v1${path}`, {
  ...options,
  headers: { Origin: origin, ...options.headers },
  signal: AbortSignal.timeout(10000),
});
const credentials = (email, password) => ({
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ email, password }),
});
const login = await api('/auth/login', credentials('owner@example.test', 'midr smoke passphrase'));
assert.equal(login.status, 200);
const cookie = login.headers.get('set-cookie')?.split(';', 1)[0];
const owner = await login.json();
assert.ok(cookie && owner.csrf_token);
assert.equal(owner.role, 'owner');
assert.equal((await api('/me', { headers: { Cookie: cookie } })).status, 200);
const sessions = await api('/me/sessions', { headers: { Cookie: cookie } });
assert.equal(sessions.status, 200);
assert.equal((await sessions.json()).items[0]?.current, true);
const logout = await api('/auth/logout', { method: 'POST', headers: { Cookie: cookie, 'X-CSRF-Token': owner.csrf_token } });
assert.equal(logout.status, 204);
assert.equal((await api('/me', { headers: { Cookie: cookie } })).status, 401);

const adminLogin = await api('/auth/login', credentials('owner@example.test', 'midr smoke passphrase'));
assert.equal(adminLogin.status, 200);
const admin = await adminLogin.json();
const adminCookie = adminLogin.headers.get('set-cookie').split(';', 1)[0];
const signed = (identity, path, method = 'GET', body, extra = {}) => api(path, {
  method,
  headers: { Cookie: identity.cookie, 'X-CSRF-Token': identity.csrf, ...(body === undefined ? {} : { 'Content-Type': 'application/json' }), ...extra },
  body: body === undefined ? undefined : JSON.stringify(body),
});
const ownerIdentity = { cookie: adminCookie, csrf: admin.csrf_token };
const checked = async (promise, status) => {
  const reply = await promise;
  assert.equal(reply.status, status, `${reply.url} returned ${reply.status}, expected ${status}`);
  if (status !== 204) return reply.json();
};
const invitation = await checked(signed(ownerIdentity, '/admin/invitations', 'POST', { email: 'member@example.test' }), 201);
const token = new URLSearchParams(new URL(invitation.action_url).hash.slice(1)).get('token');
assert.ok(token);
await checked(signed({ cookie: '', csrf: '' }, '/auth/accept-invitation', 'POST', { token, display_name: 'Smoke member', password: 'midr smoke passphrase' }), 204);
const memberLogin = await api('/auth/login', credentials('member@example.test', 'midr smoke passphrase'));
assert.equal(memberLogin.status, 200);
const member = await memberLogin.json();
const memberIdentity = { cookie: memberLogin.headers.get('set-cookie').split(';', 1)[0], csrf: member.csrf_token };
assert.equal(member.role, 'member');

const channel = await checked(signed(ownerIdentity, '/admin/channels', 'POST', { key: 'smoke', adapter_id: 'mock', adapter_version: '1.0.0', timeout_ms: 2000 }), 201);
await checked(signed(ownerIdentity, '/admin/channels/smoke/state', 'PUT', { enabled: true }), 200);
const revision = () => checked(signed(ownerIdentity, '/admin/models', 'POST', { alias: 'smoke-text', channel_revision_id: channel.id, upstream_model: 'mock-text', max_output_tokens: 64 }), 201);
const model = await revision();
const activate = (revisionID, expected, status = 200) => checked(signed(ownerIdentity, '/admin/models/smoke-text/active', 'PUT', { revision_id: revisionID, expected_revision_id: expected }), status);
await activate(model.id, null, 409);
await checked(signed(ownerIdentity, `/admin/models/${model.id}/test`, 'POST'), 200);
await activate(model.id, null);

const session = await checked(signed(memberIdentity, '/agent/sessions', 'POST', { title: 'Smoke run' }), 201);
const run = (sessionID, key, message = 'Check service status') => signed(memberIdentity, `/agent/sessions/${sessionID}/runs`, 'POST', { model_alias: 'smoke-text', message }, { 'Idempotency-Key': key });
const first = await checked(run(session.id, 'first'), 202);
assert.equal(first.snapshot_id, model.id);
const nextModel = await revision();
await checked(signed(ownerIdentity, `/admin/models/${nextModel.id}/test`, 'POST'), 200);
await activate(nextModel.id, model.id);
const repeated = await checked(run(session.id, 'first'), 202);
assert.equal(repeated.id, first.id);
assert.equal(repeated.snapshot_id, model.id);
await checked(run(session.id, 'first', 'Different input'), 409);
const otherSession = await checked(signed(memberIdentity, '/agent/sessions', 'POST', { title: 'Next revision' }), 201);
const next = await checked(run(otherSession.id, 'second'), 202);
assert.equal(next.snapshot_id, nextModel.id);
await checked(signed(ownerIdentity, `/agent/sessions/${session.id}/events`), 404);
let history;
for (let attempt = 0; attempt < 30; attempt++) {
  history = await checked(signed(memberIdentity, `/agent/sessions/${session.id}/events`), 200);
  if (history.items.some((event) => event.type === 'run.succeeded')) break;
  assert.equal(history.items.some((event) => event.type === 'run.failed'), false, 'Mock run failed');
  await new Promise((resolve) => setTimeout(resolve, 100));
}
assert.deepEqual(history.items.map((event) => event.type), ['run.queued', 'run.running', 'tool.completed', 'run.succeeded']);
assert.deepEqual(history.items.map((event) => event.seq), [1, 2, 3, 4]);
const increment = await checked(signed(memberIdentity, `/agent/sessions/${session.id}/events?after=2&limit=1`), 200);
assert.equal(increment.items[0]?.seq, 3);
assert.equal(increment.next_after, 3);
const summary = await checked(signed(ownerIdentity, '/admin/agent/runs?state=succeeded'), 200);
const summaryItem = summary.items.find((item) => item.id === first.id);
assert.deepEqual(Object.keys(summaryItem).sort(), ['created_at','elapsed_ms','id','model_alias','request_id','state']);
await checked(signed(memberIdentity, '/admin/agent/runs'), 403);
const [compose, ...composeArgs] = process.argv.slice(3);
execFileSync(compose, [...composeArgs, 'stop', 'agent'], { stdio: 'inherit' });
await checked(signed(ownerIdentity, '/admin/agent/runs'), 503);
execFileSync(compose, [...composeArgs, 'up', '--wait', '--wait-timeout', '30', 'agent'], { stdio: 'inherit' });
const restoredHistory = await checked(signed(memberIdentity, `/agent/sessions/${session.id}/events`), 200);
assert.deepEqual(restoredHistory, history);

const catalog = await checked(signed(ownerIdentity, '/admin/adapters'), 200);
assert.deepEqual(catalog.items.map(({ id }) => id).sort(), [
  'agnes-image', 'agnes-video', 'alibaba-image', 'alibaba-video', 'anthropic', 'doubao-audio', 'doubao-image', 'doubao-video',
  'google', 'hailuo', 'incho', 'jimeng', 'kling', 'mock', 'mock-async-image', 'mock-image', 'new-api-video', 'openai',
  'openai-chat-image', 'openai-image', 'openai-responses', 'sora', 'sunoapi-lyrics', 'sunoapi-music', 'vertex-ai', 'vidu', 'xai',
]);
const protocolResult = async (sessionID) => {
  for (let attempt = 0; attempt < 50; attempt++) {
    const events = await checked(signed(memberIdentity, `/agent/sessions/${sessionID}/events`), 200);
    const terminal = events.items.find((event) => ['run.succeeded', 'run.failed', 'run.cancelled'].includes(event.type));
    if (terminal) {
      assert.equal(terminal.type, 'run.succeeded', JSON.stringify(terminal.payload));
      return terminal.payload;
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error('Timed out waiting for protocol run');
};
let active = nextModel.id;
const protocols = [];
for (const [adapterID, expectedText] of [
  ['openai', 'Fixture Chat Completions'],
  ['anthropic', 'Fixture Anthropic Messages'],
  ['openai-responses', 'Fixture OpenAI Responses'],
]) {
  const adapter = catalog.items.find(({ id }) => id === adapterID);
  assert.deepEqual(adapter.capabilities, ['text']);
  const configured = await checked(signed(ownerIdentity, '/admin/channels', 'POST', {
    key: adapterID, adapter_id: adapterID, adapter_version: adapter.version,
    endpoint_ref: adapterID, credential_ref: 'fixture', timeout_ms: 2000,
  }), 201);
  assert.equal(configured.configured, true);
  await checked(signed(ownerIdentity, `/admin/channels/${adapterID}/state`, 'PUT', { enabled: true }), 200);
  const compatibleRevision = await checked(signed(ownerIdentity, '/admin/models', 'POST', {
    alias: 'smoke-text', channel_revision_id: configured.id, upstream_model: `fixture-${adapterID}`, max_output_tokens: 64,
  }), 201);
  await activate(compatibleRevision.id, active, 409);
  await checked(signed(ownerIdentity, `/admin/models/${compatibleRevision.id}/test`, 'POST'), 200);
  await activate(compatibleRevision.id, active);
  active = compatibleRevision.id;
  const thread = await checked(signed(memberIdentity, '/agent/sessions', 'POST', { title: adapterID }), 201);
  const execution = await checked(run(thread.id, 'protocol'), 202);
  assert.equal(execution.snapshot_id, compatibleRevision.id);
  assert.deepEqual(await protocolResult(thread.id), { text: expectedText, finish_reason: 'stop' });
  protocols.push({ revision: compatibleRevision.id, session: thread.id, execution: execution.id });
}
await activate(protocols[0].revision, active);
for (const protocol of protocols.slice(1)) {
  const original = await checked(run(protocol.session, 'protocol'), 202);
  assert.equal(original.id, protocol.execution);
  assert.equal(original.snapshot_id, protocol.revision);
}
const rollbackSession = await checked(signed(memberIdentity, '/agent/sessions', 'POST', { title: 'Protocol rollback' }), 201);
const rollbackRun = await checked(run(rollbackSession.id, 'rollback'), 202);
assert.equal(rollbackRun.snapshot_id, protocols[0].revision);
assert.deepEqual(await protocolResult(rollbackSession.id), { text: 'Fixture Chat Completions', finish_reason: 'stop' });

for (const adapterID of ['mock-image', 'openai-image', 'agnes-image', 'doubao-image', 'openai-chat-image', 'doubao-audio']) {
  const capability = adapterID === 'doubao-audio' ? 'audio' : 'image';
  const adapter = catalog.items.find(({ id }) => id === adapterID);
  assert.deepEqual(adapter.capabilities, [capability]);
  const isMock = adapterID === 'mock-image';
  const channel = await checked(signed(ownerIdentity, '/admin/channels', 'POST', {
    key: adapterID, adapter_id: adapterID, adapter_version: adapter.version,
    endpoint_ref: isMock ? '' : adapterID, credential_ref: isMock ? '' : 'fixture', timeout_ms: 3000,
  }), 201);
  await checked(signed(ownerIdentity, `/admin/channels/${adapterID}/state`, 'PUT', { enabled: true }), 200);
  const model = await checked(signed(ownerIdentity, '/admin/models', 'POST', {
    alias: adapterID, channel_revision_id: channel.id, upstream_model: `fixture-${adapterID}`, max_output_tokens: 64,
  }), 201);
  await checked(signed(ownerIdentity, `/admin/models/${model.id}/test`, 'POST'), 200);
  await checked(signed(ownerIdentity, `/admin/models/${adapterID}/active`, 'PUT', { revision_id: model.id, expected_revision_id: null }), 200);
  const asset = await checked(signed(memberIdentity, '/media/assets', 'POST', { model_alias: adapterID, prompt: 'Synthetic media' }), 201);
  assert.deepEqual(Object.keys(asset).sort(), ['created_at', 'expires_at', 'id', 'mime', 'model_alias', 'size']);
  const assetPath = `/media/assets/${asset.id}`;
  const download = await signed(memberIdentity, `${assetPath}/content?download=1`);
  assert.equal(download.status, 200);
  assert.equal(download.headers.get('content-type'), capability === 'audio' ? 'audio/mpeg' : 'image/png');
  assert.equal(download.headers.get('cache-control'), 'no-store');
  assert.match(download.headers.get('content-disposition'), /^attachment;/);
  assert.equal((await download.arrayBuffer()).byteLength, asset.size);
  await checked(signed(ownerIdentity, `${assetPath}/content`), 404);
  await checked(signed(memberIdentity, assetPath, 'DELETE'), 204);
  await checked(signed(memberIdentity, `${assetPath}/content`), 404);
}
assert.deepEqual((await checked(signed(memberIdentity, '/media/assets'), 200)).items, []);
assert.equal((await checked(signed(memberIdentity, '/media/models'), 200)).items.length, 6);
assert.deepEqual((await checked(signed(memberIdentity, '/agent/models'), 200)).items.map(({ alias }) => alias), ['smoke-text']);
const mixedWorkspace = await checked(signed(memberIdentity, '/agent/sessions', 'POST', { title: 'Mixed media and text' }), 201);
const rejectedMedia = await checked(signed(memberIdentity, `/agent/sessions/${mixedWorkspace.id}/runs`, 'POST', {
  model_alias: 'mock-image', message: 'Synthetic text boundary',
}, { 'Idempotency-Key': 'reject-media' }), 409);
assert.equal(rejectedMedia.code, 'CONFLICT');
await checked(run(mixedWorkspace.id, 'text-with-media'), 202);
assert.deepEqual(await protocolResult(mixedWorkspace.id), { text: 'Fixture Chat Completions', finish_reason: 'stop' });
console.log('六种同步媒体适配器试跑、生成、下载、隔离及删除检查通过。');

async function awaitTask(task, identity = memberIdentity) {
  for (let attempt = 0; attempt < 50; attempt++) {
    const current = await checked(signed(identity, `/media/tasks/${task.id}`), 200);
    if (['succeeded', 'failed', 'unknown', 'cancelled'].includes(current.state)) return current;
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
  throw new Error(`Timed out waiting for task ${task.id}`);
}
const submitTask = (alias, prompt, key) => signed(memberIdentity, '/media/tasks', 'POST', { model_alias: alias, prompt }, { 'Idempotency-Key': key });
const queuedFixtures = [
  ['mock-async-image', 'async-image', 'image/png'], ['alibaba-image', 'async-image', 'image/png'],
  ['alibaba-video', 'async-video', 'video/mp4'], ['sunoapi-music', 'async-audio', 'audio/mpeg'],
  ['sunoapi-lyrics', 'async-lyrics', 'text/plain'],
];
for (const [adapterID, capability, mime] of queuedFixtures) {
  const isVideo = capability === 'async-video';
  const adapter = catalog.items.find(({ id }) => id === adapterID);
  assert.deepEqual(adapter.capabilities, [capability]);
  const isMock = adapterID === 'mock-async-image';
  const channel = await checked(signed(ownerIdentity, '/admin/channels', 'POST', {
    key: adapterID, adapter_id: adapterID, adapter_version: adapter.version,
    endpoint_ref: isMock ? '' : adapterID, credential_ref: isMock ? '' : 'fixture', timeout_ms: 3000,
  }), 201);
  await checked(signed(ownerIdentity, `/admin/channels/${adapterID}/state`, 'PUT', { enabled: true }), 200);
  const model = await checked(signed(ownerIdentity, '/admin/models', 'POST', {
    alias: adapterID, channel_revision_id: channel.id, upstream_model: isVideo ? 'wan2.7-t2v' : `fixture-${adapterID}`, max_output_tokens: 64,
  }), 201);
  await checked(signed(ownerIdentity, `/admin/models/${model.id}/test`, 'POST'), 200);
  await checked(signed(ownerIdentity, `/admin/models/${adapterID}/active`, 'PUT', { revision_id: model.id, expected_revision_id: null }), 200);
  const task = await checked(submitTask(adapterID, 'synthetic scene', adapterID), 202);
  const duplicate = await checked(submitTask(adapterID, 'synthetic scene', adapterID), 202);
  assert.equal(duplicate.id, task.id);
  await checked(signed(ownerIdentity, `/media/tasks/${task.id}`), 404);
  const completed = await awaitTask(task);
  assert.equal(completed.state, 'succeeded', JSON.stringify(completed));
  assert.ok(completed.asset_id);
  assert.ok(!JSON.stringify(completed).includes('signature=fixture'));
  const assetPath = `/media/assets/${completed.asset_id}`;
  const download = await signed(memberIdentity, `${assetPath}/content?download=1`);
  assert.equal(download.status, 200);
  assert.equal(completed.asset_mime, mime);
  assert.equal(download.headers.get('content-type'), mime === 'text/plain' ? 'text/plain; charset=utf-8' : mime);
  if (mime === 'text/plain') {
    assert.match(download.headers.get('content-disposition'), /\.txt"$/);
    assert.equal(download.headers.get('x-content-type-options'), 'nosniff');
    assert.equal(await download.clone().text(), '合成歌词\n第一行 <b>\n第二行');
  }
  if (isVideo) {
    assert.match(download.headers.get('content-disposition'), /\.mp4"$/);
    const range = await signed(memberIdentity, `${assetPath}/content`, 'GET', undefined, { Range: 'bytes=0-15' });
    assert.equal(range.status, 206);
    assert.match(range.headers.get('content-range'), /^bytes 0-15\//);
    assert.equal((await range.arrayBuffer()).byteLength, 16);
    await checked(signed(ownerIdentity, `${assetPath}/content`, 'GET', undefined, { Range: 'bytes=0-15' }), 404);
  }
  assert.ok((await download.arrayBuffer()).byteLength > 0);
  await checked(signed(ownerIdentity, `${assetPath}/content`), 404);
  await checked(signed(memberIdentity, assetPath, 'DELETE'), 204);
}
for (const adapterID of ['alibaba-image', 'alibaba-video']) {
  const uncertain = await awaitTask(await checked(submitTask(adapterID, 'unknown fixture', `uncertain-${adapterID}`), 202));
  assert.equal(uncertain.state, 'unknown');
  assert.equal(uncertain.error_code, 'SUBMISSION_UNKNOWN');
  const waitTask = await checked(submitTask(adapterID, 'browser cancel', `cancelled-${adapterID}`), 202);
  assert.equal((await checked(signed(memberIdentity, `/media/tasks/${waitTask.id}/cancel`, 'POST'), 200)).state, 'cancelled');
}
for (const [prompt, code] of [['oversize fixture', 'MEDIA_TOO_LARGE'], ['invalid fixture', 'UPSTREAM_INVALID_RESPONSE']]) {
  const failed = await awaitTask(await checked(submitTask('alibaba-video', prompt, code), 202));
  assert.equal(failed.state, 'failed');
  assert.equal(failed.error_code, code);
  assert.equal(failed.asset_id, undefined);
}
assert.deepEqual((await checked(signed(memberIdentity, '/media/assets'), 200)).items, []);
assert.deepEqual((await checked(signed(memberIdentity, '/media/task-models'), 200)).items,
  queuedFixtures.map(([alias, capability]) => ({ alias, capability })).sort((left, right) => left.alias.localeCompare(right.alias)));
assert.equal((await checked(signed(memberIdentity, '/media/models'), 200)).items.length, 6);
assert.deepEqual((await checked(signed(memberIdentity, '/agent/models'), 200)).items.map(({ alias }) => alias), ['smoke-text']);
const preservedLyrics = await checked(signed(ownerIdentity, '/media/tasks', 'POST', { model_alias: 'sunoapi-lyrics', prompt: 'rollback lyrics' }, { 'Idempotency-Key': 'rollback-lyrics' }), 202);
assert.equal((await awaitTask(preservedLyrics, ownerIdentity)).asset_mime, 'text/plain');
console.log('异步图片、视频、音乐和歌词提交、查询、幂等与授权下载通过。视频范围读取、超限和格式失败符合预期。');

await checked(signed(ownerIdentity, `/admin/members/${member.id}/state`, 'PUT', { state: 'disabled' }), 200);
await checked(signed(memberIdentity, '/me'), 401);

for (let attempt = 0; attempt < 9; attempt++) {
  const denial = await api('/auth/login', credentials('unknown@example.test', 'midr smoke passphrase'));
  assert.equal(denial.status, attempt < 8 ? 401 : 429);
  if (attempt === 8) assert.ok(Number(denial.headers.get('retry-after')) > 0);
}
console.log('初始化、邀请、登录、模型试跑及切换、小灵运行与权限撤销检查通过。');
console.log('Chat Completions、Anthropic Messages、OpenAI Responses 试跑、小灵执行及跨协议回切检查通过。');
JS

if [[ ${MIDR_CHECK_MEDIA_BROWSER:-0} == 1 ]]; then
  node scripts/fixtures/media-browser.cjs "$origin"
fi

task_snapshot() {
  "${stack[@]}" exec -T postgres psql -U midr -d midr -Atc \
    'SELECT id,state,asset_id FROM media_tasks ORDER BY id'
}
task_records=$(task_snapshot)
[[ -n "$task_records" ]]
docker rm -f "$provider_fixture" >/dev/null
MIDR_MEDIA_TASKS_ENABLED=0 "${stack[@]}" up --no-deps --wait --wait-timeout 60 backend
"${stack[@]}" restart web
origin="http://$("${stack[@]}" port web 80)"
node --input-type=module - "$origin" <<'JS'
import assert from 'node:assert/strict';

const origin = process.argv[2];
const request = (path, options) => fetch(`${origin}/api${path}`, { signal: AbortSignal.timeout(10000), ...options });
assert.equal((await request('/readyz')).status, 200);
const login = await request('/v1/auth/login', {
  method: 'POST',
  headers: { Origin: origin, 'Content-Type': 'application/json' },
  body: JSON.stringify({ email: 'owner@example.test', password: 'midr smoke passphrase' }),
});
assert.equal(login.status, 200);
const headers = { Origin: origin, Cookie: login.headers.get('set-cookie').split(';', 1)[0] };
for (const [path, status] of [['/media/task-models', 404], ['/media/tasks', 404], ['/media/models', 200], ['/agent/models', 200]]) {
  assert.equal((await request(`/v1${path}`, { headers })).status, status, path);
}
const assets = await request('/v1/media/assets', { headers });
assert.equal(assets.status, 200);
const lyrics = (await assets.json()).items.find((asset) => asset.mime === 'text/plain');
assert.ok(lyrics);
const protectedPath = `/v1/media/assets/${lyrics.id}/content`;
assert.equal((await request(protectedPath)).status, 401);
const content = await request(protectedPath, { headers });
assert.equal(content.status, 200);
assert.equal(await content.text(), '合成歌词\n第一行 <b>\n第二行');
JS
[[ $(task_snapshot) == "$task_records" ]]
printf '%s\n' '异步开关回退检查通过，任务记录保留，同步媒体与小灵模型目录可访问。'

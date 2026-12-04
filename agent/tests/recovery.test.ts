import assert from 'node:assert/strict';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import { test } from 'node:test';
import { RunStore } from '../dist/storage/runs.js';

test('reopening preserves history and interrupts claimed work only once', () => {
  const directory = mkdtempSync(join(tmpdir(), 'midr-agent-recovery-'));
  const path = join(directory, 'agent.sqlite');
  const actor = { organization_id: 'fixture-org', account_id: 'fixture-owner', auth_version: 1, request_id: 'request' };
  const request = { model_alias: 'mock', message: 'fixture text', idempotency_key: 'once' };
  let database = new DatabaseSync(path);
  try {
    let store = new RunStore(database);
    const first = store.addSession(actor, 'Claimed session');
    const second = store.addSession(actor, 'Queued session');
    store.enqueue(actor, first.id, request, 'snapshot');
    assert.equal(store.claim()?.session_id, first.id);
    store.enqueue(actor, second.id, request, 'snapshot');
    database.close();
    database = new DatabaseSync(path);
    store = new RunStore(database);
    store.recover();
    store.recover();
    const history = store.events(actor, first.id, 0, 10);
    assert.deepEqual(history.items.map((event) => event.type), ['run.queued', 'run.running', 'run.failed']);
    assert.deepEqual(history.items.at(-1)?.payload, { code: 'RUN_INTERRUPTED' });
    assert.equal(store.claim()?.session_id, second.id);
  } finally {
    database.close();
    rmSync(directory, { recursive: true, force: true });
  }
});

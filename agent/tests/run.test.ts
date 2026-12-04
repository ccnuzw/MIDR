import assert from 'node:assert/strict';
import { DatabaseSync } from 'node:sqlite';
import { test } from 'node:test';
import { AgentError, RunStore } from '../dist/storage/runs.js';

const actor = { organization_id: 'fixture-org', account_id: 'fixture-member', auth_version: 1, request_id: 'fixture-request' };
const input = { model_alias: 'mock', message: 'fixture text', idempotency_key: 'once' };

test('idempotent retries, ownership, and one terminal event', () => {
  const database = new DatabaseSync(':memory:');
  try {
    const store = new RunStore(database);
    const session = store.addSession(actor, 'Session');
    const initial = store.enqueue(actor, session.id, input, 'original');
    assert.deepEqual(store.enqueue(actor, session.id, input, 'replacement'), initial);
    assert.throws(() => store.existing(actor, session.id, { ...input, message: 'changed' }), { code: 'CONFLICT' });
    assert.throws(() => store.enqueue(actor, session.id, { ...input, idempotency_key: 'second' }, 'original'), { code: 'CONFLICT' });
    assert.throws(() => store.events({ ...actor, account_id: 'someone-else' }, session.id, 0, 10), (error) => error instanceof AgentError && error.status === 404);
    const running = store.claim();
    assert.ok(running);
    assert.equal(store.cancel(actor, running.id), 'cancelled');
    assert.equal(store.finish(running, 'succeeded', { text: 'late' }), 'cancelled');
    assert.equal(store.cancel(actor, running.id), 'cancelled');
    assert.deepEqual(store.events(actor, session.id, 0, 10).items.map((event) => event.type), ['run.queued', 'run.running', 'run.cancelled']);
    assert.equal(store.summary('foreign-org', '', '', '', '', '', 10).length, 0);
    assert.deepEqual(Object.keys(store.summary(actor.organization_id, '', '', '', '', '', 10)[0]).sort(), ['created_at', 'elapsed_ms', 'id', 'model_alias', 'request_id', 'state']);
  } finally {
    database.close();
  }
});

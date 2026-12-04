import { timingSafeEqual } from 'node:crypto';
import type { FastifyInstance, FastifyRequest } from 'fastify';
import { AgentError } from '../storage/runs.js';
import type { Actor, RunStore } from '../storage/runs.js';
import type { Runner } from '../engine/runner.js';
import type { PlatformClient } from '../clients/platform.js';

const invalid = () => new AgentError(400, 'INVALID_INPUT');
const validScope = (value: unknown) => typeof value === 'string' && /^[a-z0-9_-]{1,128}$/i.test(value);

function actor(request: FastifyRequest): Actor {
  const organization = request.headers['x-midr-organization'];
  const account = request.headers['x-midr-account'];
  const version = Number(request.headers['x-midr-auth-version']);
  const requestId = request.headers['x-request-id'];
  if (!validScope(organization) || !validScope(account) || !Number.isSafeInteger(version) || version < 1 || !validScope(requestId)) throw invalid();
  return { organization_id: organization as string, account_id: account as string, auth_version: version, request_id: requestId as string };
}

function limitValue(value: unknown) {
  const limit = value === undefined ? 20 : Number(value);
  if (!Number.isSafeInteger(limit) || limit < 1 || limit > 100) throw invalid();
  return limit;
}

function position(cursor: unknown, scope: string): [string, string] {
  if (cursor === undefined || cursor === '') return ['', ''];
  if (typeof cursor !== 'string' || cursor.length > 2048) throw invalid();
  const [key, when, id, extra] = Buffer.from(cursor, 'base64url').toString().split('\n');
  if (key !== scope || !Number.isFinite(Date.parse(when ?? '')) || !validScope(id) || extra !== undefined) throw invalid();
  return [when, id];
}

function page<Item extends { id: string }>(items: Item[], limit: number, scope: string, timestamp: (item: Item) => string) {
  const last = items.length > limit ? items[limit - 1] : undefined;
  return { items: items.slice(0, limit), next_cursor: last ? Buffer.from(`${scope}\n${timestamp(last)}\n${last.id}`).toString('base64url') : '' };
}

function validTime(value: unknown) {
  if (value === undefined || value === '') return '';
  if (typeof value !== 'string' || !Number.isFinite(Date.parse(value))) throw invalid();
  return new Date(value).toISOString();
}

export async function internalRoutes(server: FastifyInstance, store: RunStore, platform: PlatformClient, runner: Runner, token: string) {
  server.addHook('onRequest', async (request) => {
    const provided = Buffer.from(request.headers.authorization ?? '');
    const expected = Buffer.from(`Bearer ${token}`);
    if (!token || provided.length !== expected.length || !timingSafeEqual(provided, expected)) throw new AgentError(403, 'FORBIDDEN');
  });
  server.setErrorHandler((error, request, response) => {
    const status = error instanceof AgentError ? error.status : error instanceof Error && 'statusCode' in error && error.statusCode === 400 ? 400 : 503;
    const code = error instanceof AgentError ? error.code : status === 400 ? 'INVALID_INPUT' : 'UNAVAILABLE';
    void response.status(status).send({ code, message: code, request_id: request.id });
  });

  server.get<{ Querystring: { limit?: string; cursor?: string } }>('/sessions', async (request) => {
    const identity = actor(request);
    const limit = limitValue(request.query.limit);
    const scope = `${identity.organization_id}:${identity.account_id}:sessions`;
    const [before, id] = position(request.query.cursor, scope);
    return page(store.sessions(identity, limit + 1, before, id), limit, scope, (item) => item.updated_at);
  });
  server.post<{ Body: { title?: string } }>('/sessions', async (request, response) => {
    const title = typeof request.body?.title === 'string' ? request.body.title.trim() : '';
    if (!title || Array.from(title).length > 120) throw invalid();
    return response.code(201).send(store.addSession(actor(request), title));
  });
  server.get<{ Params: { id: string }; Querystring: { limit?: string; after?: string } }>('/sessions/:id/events', async (request) => {
    const after = Number(request.query.after ?? 0);
    if (!Number.isSafeInteger(after) || after < 0) throw invalid();
    return store.events(actor(request), request.params.id, after, limitValue(request.query.limit));
  });
  server.post<{ Params: { id: string }; Body: { model_alias?: string; message?: string; idempotency_key?: string } }>('/sessions/:id/runs', async (request, response) => {
    const identity = actor(request);
    const model = request.body?.model_alias?.trim();
    const message = request.body?.message?.trim();
    const key = request.body?.idempotency_key;
    if (!model || !message || Array.from(message).length > 8000 || typeof key !== 'string' || !key.trim() || key.length > 128) throw invalid();
    const input = { model_alias: model, message, idempotency_key: key };
    const existing = store.existing(identity, request.params.id, input);
    if (existing) return response.code(202).send(existing);
    const { snapshot_id } = await platform.call<{ snapshot_id: string }>('POST', '/model/resolve', identity, { model_alias: model });
    if (!validScope(snapshot_id)) throw new AgentError(503, 'UNAVAILABLE');
    const created = store.enqueue(identity, request.params.id, input, snapshot_id);
    queueMicrotask(() => runner.wake());
    return response.code(202).send(created);
  });
  server.post<{ Params: { id: string } }>('/runs/:id/cancel', async (request) => {
    const state = store.cancel(actor(request), request.params.id);
    if (state === 'cancelled') runner.cancel(request.params.id);
    return { id: request.params.id, state };
  });
  server.get<{ Params: { id: string } }>('/runs/:id/execution-context', async (request) => store.execution(actor(request), request.params.id));
  server.get<{ Querystring: { state?: string; from?: string; to?: string; cursor?: string; limit?: string } }>('/admin/runs', async (request) => {
    const identity = actor(request);
    const { state = '', from, to, cursor } = request.query;
    const start = validTime(from);
    const end = validTime(to);
    const limit = limitValue(request.query.limit);
    if (!['', 'queued', 'running', 'succeeded', 'failed', 'cancelled'].includes(state) || (start && end && start >= end)) throw invalid();
    const scope = `${identity.organization_id}:runs:${state}:${start}:${end}`;
    const [before, id] = position(cursor, scope);
    return page(store.summary(identity.organization_id, state, start, end, before, id, limit + 1), limit, scope, (item) => item.created_at);
  });
}

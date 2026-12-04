import { createHash, randomUUID } from 'node:crypto';
import type { DatabaseSync } from 'node:sqlite';

export type Actor = { organization_id: string; account_id: string; auth_version: number; request_id: string };
export type RunInput = { model_alias: string; message: string; idempotency_key: string };
export type RunState = 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled';
export type Run = { id: string; session_id: string; organization_id: string; account_id: string; auth_version: number; request_id: string; snapshot_id: string; model_alias: string; state: RunState; message: string; request_digest: string };
export type Session = { id: string; title: string; created_at: string; updated_at: string };
type Summary = { id: string; model_alias: string; state: RunState; elapsed_ms: number | null; request_id: string; created_at: string };

export class AgentError extends Error {
  constructor(public status: number, public code: string) { super(code); }
}

const missing = () => new AgentError(404, 'NOT_FOUND');
const conflict = () => new AgentError(409, 'CONFLICT');
const now = () => new Date().toISOString();
const safeContext = (run: Run) => ({ id: run.id, state: run.state, snapshot_id: run.snapshot_id });

export class RunStore {
  constructor(private database: DatabaseSync) {
    database.exec('PRAGMA journal_mode=WAL; PRAGMA busy_timeout=3000; PRAGMA foreign_keys=ON');
    this.atomic(() => {
      database.exec('CREATE TABLE IF NOT EXISTS agent_schema (version INTEGER PRIMARY KEY)');
      const version = database.prepare('SELECT coalesce(max(version), 0) AS version FROM agent_schema').get()?.version;
      if (version === 1) return;
      if (version !== 0) throw new Error('Unsupported Agent database version');
      database.exec(`
        CREATE TABLE agent_sessions (
          id TEXT PRIMARY KEY, organization_id TEXT NOT NULL, account_id TEXT NOT NULL,
          title TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
        );
        CREATE INDEX agent_sessions_owner ON agent_sessions (organization_id, account_id, updated_at DESC, id DESC);
        CREATE TABLE agent_runs (
          id TEXT PRIMARY KEY, session_id TEXT NOT NULL REFERENCES agent_sessions(id),
          organization_id TEXT NOT NULL, account_id TEXT NOT NULL, auth_version INTEGER NOT NULL,
          snapshot_id TEXT NOT NULL, model_alias TEXT NOT NULL, request_id TEXT NOT NULL,
          idempotency_key TEXT NOT NULL, request_digest TEXT NOT NULL, message TEXT NOT NULL,
          state TEXT NOT NULL CHECK(state IN ('queued','running','succeeded','failed','cancelled')),
          created_at TEXT NOT NULL, finished_at TEXT, UNIQUE(session_id,idempotency_key)
        );
        CREATE UNIQUE INDEX agent_runs_one_active ON agent_runs (session_id) WHERE state IN ('queued','running');
        CREATE INDEX agent_runs_organization ON agent_runs (organization_id, created_at DESC, id DESC);
        CREATE TABLE agent_events (
          session_id TEXT NOT NULL REFERENCES agent_sessions(id), seq INTEGER NOT NULL,
          run_id TEXT NOT NULL REFERENCES agent_runs(id), type TEXT NOT NULL, payload TEXT NOT NULL, created_at TEXT NOT NULL,
          PRIMARY KEY (session_id,seq)
        );
        INSERT INTO agent_schema (version) VALUES (1);
      `);
    });
  }

  private atomic<Result>(work: () => Result): Result {
    this.database.exec('BEGIN IMMEDIATE');
    try {
      const result = work();
      this.database.exec('COMMIT');
      return result;
    } catch (error) {
      this.database.exec('ROLLBACK');
      throw error;
    }
  }

  private session(actor: Actor, id: string) {
    const item = this.database.prepare('SELECT id,title,created_at,updated_at FROM agent_sessions WHERE organization_id=? AND account_id=? AND id=?').get(actor.organization_id, actor.account_id, id);
    if (!item) throw missing();
    return item as Session;
  }

  private run(actor: Actor, id: string): Run {
    const item = this.database.prepare('SELECT * FROM agent_runs WHERE organization_id=? AND account_id=? AND id=?').get(actor.organization_id, actor.account_id, id);
    if (!item) throw missing();
    return item as Run;
  }

  sessions(actor: Actor, limit: number, before = '', id = '') {
    return this.database.prepare(`SELECT id,title,created_at,updated_at FROM agent_sessions WHERE organization_id=? AND account_id=?
      AND (?='' OR (updated_at,id)<(?,?)) ORDER BY updated_at DESC,id DESC LIMIT ?`).all(actor.organization_id, actor.account_id, before, before, id, limit) as Session[];
  }

  addSession(actor: Actor, title: string): Session {
    const item = { id: randomUUID(), title, created_at: now(), updated_at: now() };
    this.database.prepare('INSERT INTO agent_sessions (id,organization_id,account_id,title,created_at,updated_at) VALUES (?,?,?,?,?,?)').run(item.id, actor.organization_id, actor.account_id, item.title, item.created_at, item.updated_at);
    return item;
  }

  events(actor: Actor, id: string, after: number, limit: number) {
    this.session(actor, id);
    const rows = this.database.prepare('SELECT seq,type,run_id,payload,created_at FROM agent_events WHERE session_id=? AND seq>? ORDER BY seq LIMIT ?').all(id, after, limit);
    const items = rows.map((row) => ({ ...row, payload: JSON.parse(String(row.payload)) as unknown }));
    return { items, next_after: Number(rows.at(-1)?.seq ?? after) };
  }

  private event(run: Run, type: string, payload: Record<string, unknown>) {
    const at = now();
    this.database.prepare(`INSERT INTO agent_events (session_id,seq,run_id,type,payload,created_at)
      SELECT ?,coalesce(max(seq),0)+1,?,?,?,? FROM agent_events WHERE session_id=?`).run(run.session_id, run.id, type, JSON.stringify(payload), at, run.session_id);
    this.database.prepare('UPDATE agent_sessions SET updated_at=? WHERE id=?').run(at, run.session_id);
  }

  private digest(input: RunInput) {
    return createHash('sha256').update(JSON.stringify([input.model_alias, input.message])).digest('hex');
  }

  existing(actor: Actor, sessionID: string, input: RunInput) {
    this.session(actor, sessionID);
    const row = this.database.prepare('SELECT * FROM agent_runs WHERE session_id=? AND idempotency_key=?').get(sessionID, input.idempotency_key) as Run | undefined;
    if (!row) return undefined;
    if (row.request_digest !== this.digest(input)) throw conflict();
    return safeContext(row);
  }

  enqueue(actor: Actor, sessionID: string, input: RunInput, snapshot: string) {
    return this.atomic(() => {
      const existing = this.existing(actor, sessionID, input);
      if (existing) return existing;
      if (this.database.prepare("SELECT 1 FROM agent_runs WHERE session_id=? AND state IN ('queued','running')").get(sessionID)) throw conflict();
      const run: Run = { ...actor, ...input, id: randomUUID(), session_id: sessionID, snapshot_id: snapshot, state: 'queued', request_digest: this.digest(input) };
      this.database.prepare(`INSERT INTO agent_runs (id,session_id,organization_id,account_id,auth_version,request_id,snapshot_id,model_alias,idempotency_key,request_digest,message,state,created_at)
        VALUES (?,?,?,?,?,?,?,?,?,?,?,'queued',?)`).run(run.id, sessionID, actor.organization_id, actor.account_id, actor.auth_version, actor.request_id, snapshot, input.model_alias, input.idempotency_key, run.request_digest, input.message, now());
      this.event(run, 'run.queued', { message: input.message, model_alias: input.model_alias });
      return safeContext(run);
    });
  }

  claim() {
    return this.atomic(() => {
      const run = this.database.prepare("SELECT * FROM agent_runs WHERE state='queued' ORDER BY created_at,id LIMIT 1").get() as Run | undefined;
      if (!run) return undefined;
      this.database.prepare("UPDATE agent_runs SET state='running' WHERE id=?").run(run.id);
      this.event(run, 'run.running', {});
      return { ...run, state: 'running' as const };
    });
  }

  progress(run: Run, type: string, payload: Record<string, unknown>) {
    this.atomic(() => {
      if (this.database.prepare("SELECT 1 FROM agent_runs WHERE id=? AND state='running'").get(run.id)) this.event(run, type, payload);
    });
  }

  private terminal(run: Run, state: 'succeeded' | 'failed' | 'cancelled', payload: Record<string, unknown>) {
    const eligible = state === 'cancelled' ? ['queued', 'running'] : ['running', 'running'];
    const changed = this.database.prepare('UPDATE agent_runs SET state=?,finished_at=? WHERE id=? AND state IN (?,?)').run(state, now(), run.id, ...eligible).changes;
    if (changed) this.event(run, `run.${state}`, payload);
    return changed ? state : this.run(run, run.id).state;
  }

  finish(run: Run, state: 'succeeded' | 'failed', payload: Record<string, unknown>) {
    return this.atomic(() => this.terminal(run, state, payload));
  }

  cancel(actor: Actor, id: string) {
    return this.atomic(() => this.terminal(this.run(actor, id), 'cancelled', {}));
  }

  recover() {
    this.atomic(() => {
      const interrupted = this.database.prepare("SELECT * FROM agent_runs WHERE state='running'").all() as Run[];
      for (const run of interrupted) this.terminal(run, 'failed', { code: 'RUN_INTERRUPTED' });
    });
  }

  execution(actor: Actor, id: string) {
    const run = this.run(actor, id);
    return { state: run.state, snapshot_id: run.snapshot_id, auth_version: run.auth_version };
  }

  summary(org: string, state: string, from: string, to: string, before: string, id: string, limit: number) {
    return this.database.prepare(`SELECT id,model_alias,state,request_id,created_at,
      CASE WHEN finished_at IS NULL THEN NULL ELSE CAST(ROUND((julianday(finished_at)-julianday(created_at))*86400000) AS INTEGER) END AS elapsed_ms
      FROM agent_runs WHERE organization_id=? AND (?='' OR state=?) AND (?='' OR created_at>=?) AND (?='' OR created_at<?)
      AND (?='' OR (created_at,id)<(?,?)) ORDER BY created_at DESC,id DESC LIMIT ?`).all(org, state, state, from, from, to, to, before, before, id, limit) as Summary[];
  }
}

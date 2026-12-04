import type { ListPage } from './members';
import { platformRequest } from './platform';

export type AgentSession = { id: string; title: string; created_at: string; updated_at: string };
export type RunState = 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled';
export type AgentRun = { id: string; state: RunState; snapshot_id: string };
export type AgentEvent = { seq: number; run_id: string; type: string; payload: { message?: string; model_alias?: string; text?: string; code?: string; services?: Record<string, string> }; created_at: string };
export type RunSummary = { id: string; model_alias: string; state: RunState; elapsed_ms: number | null; request_id: string; created_at: string };

export const runNames: Record<RunState, string> = { queued: '排队中', running: '运行中', succeeded: '已完成', failed: '失败', cancelled: '已取消' };

export const agentApi = {
  sessions: (cursor = '') => platformRequest<ListPage<AgentSession>>(`/agent/sessions?${new URLSearchParams({ cursor })}`),
  create: (title: string) => platformRequest<AgentSession>('/agent/sessions', { method: 'POST', body: JSON.stringify({ title }) }),
  events: (id: string, after: number, signal: AbortSignal) => platformRequest<{ items: AgentEvent[]; next_after: number }>(`/agent/sessions/${encodeURIComponent(id)}/events?after=${after}&limit=100`, { signal }),
  run: (id: string, key: string, model_alias: string, message: string) => platformRequest<AgentRun>(`/agent/sessions/${encodeURIComponent(id)}/runs`, { method: 'POST', headers: { 'Idempotency-Key': key }, body: JSON.stringify({ model_alias, message }) }),
  cancel: (id: string) => platformRequest<Pick<AgentRun, 'id' | 'state'>>(`/agent/runs/${encodeURIComponent(id)}/cancel`, { method: 'POST' }),
  summary: (filters: Record<string, string>) => platformRequest<ListPage<RunSummary>>(`/admin/agent/runs?${new URLSearchParams(Object.entries(filters).filter(([, value]) => Boolean(value)))}`),
};

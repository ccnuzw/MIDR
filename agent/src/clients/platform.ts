import { AgentError } from '../storage/runs.js';
import type { Actor } from '../storage/runs.js';

export class PlatformClient {
  constructor(private origin: string, private token: string) {}

  async call<Result>(method: string, path: string, actor: Actor, payload?: unknown, signal?: AbortSignal): Promise<Result> {
    const headers = new Headers({
      Authorization: `Bearer ${this.token}`,
      'X-MIDR-Organization': actor.organization_id,
      'X-MIDR-Account': actor.account_id,
      'X-MIDR-Auth-Version': String(actor.auth_version),
      'X-Request-ID': actor.request_id,
    });
    if (payload !== undefined) headers.set('Content-Type', 'application/json');
    const timeout = AbortSignal.timeout(125000);
    try {
      const response = await fetch(new URL(`/internal/v1${path}`, this.origin), {
        method, headers, redirect: 'error', signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
        body: payload === undefined ? undefined : JSON.stringify(payload),
      });
      const data = await response.json() as Result & { code?: string };
      if (!response.ok) throw new AgentError(response.status, data.code ?? 'UNAVAILABLE');
      return data;
    } catch (error) {
      if (error instanceof AgentError) throw error;
      throw new AgentError(503, 'UNAVAILABLE');
    }
  }
}

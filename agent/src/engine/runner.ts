import { AgentError } from '../storage/runs.js';
import type { Run, RunStore } from '../storage/runs.js';
import type { PlatformClient } from '../clients/platform.js';

export class Runner {
  private current?: { id: string; controller: AbortController; work: Promise<void> };
  private closed = false;

  constructor(private store: RunStore, private platform: PlatformClient) {}

  wake() {
    if (this.closed || this.current) return;
    const run = this.store.claim();
    if (!run) return;
    const controller = new AbortController();
    const budget = AbortSignal.timeout(60000);
    const work = this.execute(run, AbortSignal.any([controller.signal, budget])).finally(() => {
      this.current = undefined;
      this.wake();
    });
    this.current = { id: run.id, controller, work };
  }

  cancel(id: string) {
    if (this.current?.id === id) this.current.controller.abort();
  }

  async close() {
    this.closed = true;
    this.current?.controller.abort();
    await this.current?.work;
  }

  private async execute(run: Run, signal: AbortSignal) {
    try {
      const tools = await this.platform.call<{ services: Record<string, string> }>('GET', `/tools/service-status?run_id=${run.id}`, run, undefined, signal);
      this.store.progress(run, 'tool.completed', { name: 'service-status', services: tools.services });
      signal.throwIfAborted();
      const result = await this.platform.call<{ text: string; finish_reason: string }>('POST', '/model/complete', run, {
        run_id: run.id,
        messages: [
          { role: 'system', content: `You are 小灵, a read-only assistant. Service availability: ${JSON.stringify(tools.services)}` },
          { role: 'user', content: run.message },
        ],
      }, signal);
      this.store.finish(run, 'succeeded', result);
    } catch (error) {
      if (this.closed) return;
      this.store.finish(run, 'failed', { code: error instanceof AgentError ? error.code : 'UNAVAILABLE' });
    }
  }
}

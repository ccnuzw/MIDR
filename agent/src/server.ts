import { mkdirSync } from 'node:fs';
import { dirname } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import { BACKGROUND_CONTEXT } from '@earendil-works/chord/context';
import { openNodeSqliteStorage } from '@earendil-works/pi-durable/storage/sqlite/node';
import Fastify from 'fastify';
import { RunStore } from './storage/runs.js';
import { PlatformClient } from './clients/platform.js';
import { Runner } from './engine/runner.js';
import { internalRoutes } from './routes/internal.js';

const databasePath = process.env.AGENT_DB_PATH ?? '.data/agent.sqlite';
mkdirSync(dirname(databasePath), { recursive: true });
const storage = await openNodeSqliteStorage(databasePath, { prefix: 'pi_' });
const database = new DatabaseSync(databasePath);
const runs = new RunStore(database);
runs.recover();
const platform = new PlatformClient(process.env.PLATFORM_INTERNAL_URL ?? 'http://127.0.0.1:8080', process.env.MIDR_AGENT_TO_GO_TOKEN ?? '');
const runner = new Runner(runs, platform);
const probe = database.prepare('SELECT 1');
const server = Fastify({ logger: true, disableRequestLogging: true, bodyLimit: 128 * 1024 });

server.get('/healthz', async () => {
  probe.get();
  return { status: 'ok' };
});

await server.register(async (scope) => internalRoutes(scope, runs, platform, runner, process.env.MIDR_GO_TO_AGENT_TOKEN ?? ''), { prefix: '/internal/v1' });

server.addHook('onClose', async () => {
  await runner.close();
  database.close();
  await storage.close(BACKGROUND_CONTEXT);
});

for (const signal of ['SIGINT', 'SIGTERM'] as const) {
  process.once(signal, () => {
    server.close().catch((error: unknown) => {
      server.log.error(error);
      process.exitCode = 1;
    });
  });
}

try {
  await server.listen({
    host: process.env.AGENT_HOST ?? '127.0.0.1',
    port: Number(process.env.AGENT_PORT ?? '8090'),
  });
  runner.wake();
} catch (error) {
  server.log.error(error);
  await server.close();
  process.exitCode = 1;
}

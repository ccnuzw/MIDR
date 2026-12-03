import { mkdirSync } from 'node:fs';
import { dirname } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import { BACKGROUND_CONTEXT } from '@earendil-works/chord/context';
import { openNodeSqliteStorage } from '@earendil-works/pi-durable/storage/sqlite/node';
import Fastify from 'fastify';

const databasePath = process.env.AGENT_DB_PATH ?? '.data/agent.sqlite';
mkdirSync(dirname(databasePath), { recursive: true });
const storage = await openNodeSqliteStorage(databasePath, { prefix: 'pi_' });
const database = new DatabaseSync(databasePath, { readOnly: true });
const probe = database.prepare('SELECT 1');
const server = Fastify({ logger: true });

server.get('/healthz', async () => {
  probe.get();
  return { status: 'ok' };
});

server.addHook('onClose', async () => {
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
} catch (error) {
  server.log.error(error);
  await server.close();
  process.exitCode = 1;
}

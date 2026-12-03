#!/usr/bin/env node

const [command, address = 'http://127.0.0.1:8088', ...extra] = process.argv.slice(2);

if (command !== 'status' || extra.length > 0) {
  console.error('用法：midr status [站点地址]');
  process.exitCode = 2;
} else {
  try {
    const endpoint = new URL('/api/readyz', address);
    const response = await fetch(endpoint, { signal: AbortSignal.timeout(8000) });
    const result: unknown = await response.json();
    console.log(JSON.stringify(result, null, 2));
    if (!response.ok) process.exitCode = 1;
  } catch (error) {
    console.error(error instanceof Error ? error.message : String(error));
    process.exitCode = 1;
  }
}

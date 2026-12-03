import { lstatSync, readFileSync, realpathSync } from 'node:fs';
import { extname, relative, resolve } from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const root = realpathSync(fileURLToPath(new URL('../..', import.meta.url)));
const event = JSON.parse(readFileSync(0, 'utf8'));
const input = event.tool_input;
const problems = [];

function editedPaths() {
  if (typeof input?.file_path === 'string' && input.file_path) return [input.file_path];
  if (event.tool_name !== 'apply_patch' || typeof input?.command !== 'string') return [];
  const headers = /^\*\*\* (?:Add File|Update File|Move to): (.+)\r?$/gm;
  return Array.from(input.command.matchAll(headers), (match) => match[1].trim());
}

function runCheck(command, args, fallback) {
  const result = spawnSync(command, args, { cwd: root, encoding: 'utf8' });
  if (result.status !== 0) problems.push(fallback ?? (result.stderr?.trim() || '无法执行文件检查。'));
  return result.status === 0;
}

const checked = new Set();
for (const path of editedPaths()) {
  const requestedFile = resolve(event.cwd || root, path);
  if (!lstatSync(requestedFile, { throwIfNoEntry: false })?.isFile()) continue;
  const file = realpathSync(requestedFile);
  if (!file.startsWith(`${root}/`) || checked.has(file)) continue;
  checked.add(file);

  if (!runCheck(process.execPath, ['scripts/check-hygiene.mjs', file])) continue;
  const extension = extname(file);
  const name = relative(root, file);
  if (extension === '.sh' || name === '.githooks/pre-commit') {
    runCheck('bash', ['-n', file], `${name} 的 Shell 语法检查失败，请运行 bash -n 查看位置。`);
  }
  if (['.js', '.mjs', '.cjs'].includes(extension)) {
    runCheck(process.execPath, ['--check', file], `${name} 的 JavaScript 语法检查失败，请运行 node --check 查看位置。`);
  }
}

if (problems.length) {
  console.log(JSON.stringify({
    hookSpecificOutput: {
      hookEventName: 'PostToolUse',
      additionalContext: `MIDR 编辑后检查发现以下问题。请修复并重新检查。\n${problems.join('\n')}`,
    },
  }));
}

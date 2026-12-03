import { lstatSync, readFileSync, readdirSync, realpathSync, writeFileSync } from 'node:fs';
import { extname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = realpathSync(fileURLToPath(new URL('..', import.meta.url)));
const ignored = new Set(['.git', '.tools', '.DS_Store', '.traces', 'node_modules', 'dist', 'coverage']);
const textExtensions = new Set(['.md', '.html', '.css', '.js', '.mjs', '.cjs', '.json', '.yml', '.yaml', '.sh', '.toml']);
const textNames = new Set(['VERSION', '.gitattributes', '.gitignore', '.editorconfig', '.node-version', 'pre-commit']);

function skipped(file) {
  return file.split('/').some((part) => ignored.has(part) || /^\.env(?:$|\.)/.test(part)) ||
    file === '.claude/settings.local.json';
}

function* filesFrom(directory) {
  for (const item of readdirSync(join(root, directory), { withFileTypes: true })) {
    const file = join(directory, item.name);
    if (skipped(file)) continue;
    if (item.isDirectory()) yield* filesFrom(file);
    else if (item.isFile()) yield file;
  }
}

const fix = process.argv.includes('--fix');
const targets = process.argv.slice(2).filter((argument) => argument !== '--fix');
const problems = [];
for (const input of targets.length ? targets : filesFrom('.')) {
  const fullPath = resolve(root, input);
  const file = relative(root, fullPath);
  if (!file || file === '..' || file.startsWith('../') || skipped(file)) continue;
  const stat = lstatSync(fullPath, { throwIfNoEntry: false });
  if (!stat?.isFile() || !realpathSync(fullPath).startsWith(`${root}/`)) continue;
  if (stat.size > 1024 * 1024) {
    problems.push(`${file} 超过文件大小检查上限（1 MiB）。`);
    continue;
  }
  const extension = extname(file);
  if (!textExtensions.has(extension) && !textNames.has(file.split('/').at(-1))) continue;
  const source = readFileSync(fullPath, 'utf8');
  if (/^<{7} .*\n[\s\S]*?^={7}\s*$[\s\S]*?^>{7} /m.test(source)) problems.push(`${file} 含未解决的合并冲突。`);
  if (/-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----/.test(source)) problems.push(`${file} 疑似包含私钥。`);
  if (extension === '.json') {
    try {
      JSON.parse(source);
    } catch {
      problems.push(`${file} 的 JSON 语法无效。`);
    }
  }
  if (source && !source.endsWith('\n')) {
    if (fix) writeFileSync(fullPath, `${source}\n`);
    else problems.push(`${file} 缺少末尾换行。`);
  }
}
if (problems.length) {
  console.error(problems.join('\n'));
  process.exitCode = 1;
}

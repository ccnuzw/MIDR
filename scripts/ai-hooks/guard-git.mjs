import { readFileSync } from 'node:fs';

const event = JSON.parse(readFileSync(0, 'utf8'));
const command = event.tool_input?.command;
if (typeof command !== 'string') process.exit(0);

const gitCommand = /^\s*(?:[A-Za-z_][A-Za-z_\d]*=\S+\s+)*(?:[^\s]*[\\/])?git(?:\.exe)?\s/i;
const risky = command.split(/&&|\|\||\n|[;|]/).some((segment) => {
  if (!gitCommand.test(segment)) return false;
  const unquoted = segment.replace(/"[^"]*"|'[^']*'/g, '');
  if (/\b(?:commit|push)\b\s.*--no-verify(?=\s|$)/.test(unquoted) && /\s--no-verify(?=\s|$)/.test(unquoted)) return true;
  if (/\bcommit\b[^\n]*\s-[A-Za-z]*n[A-Za-z]*(?=\s|$)/.test(unquoted)) return true;
  if (/\bcore\.hooksPath\s*=\s*(?:\/dev\/null|NUL|""|''|$)/i.test(segment)) return true;
  return /\bconfig\b.*(?:--unset(?:-all)?\s+core\.hooksPath|core\.hooksPath\s+(?:\/dev\/null|NUL|""|''))/i.test(segment);
});
if (risky) {
  console.error('命令尝试绕过项目 Git 钩子。请运行 bash scripts/check.sh 并修复具体报错。');
  process.exitCode = 2;
}

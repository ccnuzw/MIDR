import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { dirname, isAbsolute, join, relative, resolve, sep } from 'node:path';
import { Script } from 'node:vm';

const root = resolve('.');
const issues = [];

function filesWithExtension(directory, extension) {
  return readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
    const file = join(directory, entry.name);
    if (entry.isDirectory()) return filesWithExtension(file, extension);
    return entry.isFile() && file.endsWith(extension) ? [file] : [];
  });
}

function checkLinks(file) {
  let fence;
  const lines = readFileSync(file, 'utf8').split(/\r?\n/);
  for (const [index, line] of lines.entries()) {
    const marker = /^ {0,3}(`{3,}|~{3,})(.*)/.exec(line);
    if (marker && !fence) {
      fence = marker[1];
      continue;
    }
    if (fence) {
      if (marker && marker[1].startsWith(fence) && marker[2].trim() === '') fence = undefined;
      continue;
    }
    const withoutCode = line.replace(/(`+).*?\1/g, '');
    for (const link of withoutCode.matchAll(/\[[^\]]*\]\(\s*(?:<([^>]+)>|([^\s)]+))/g)) {
      const href = link[1] ?? link[2];
      if (/^(?:[a-z][a-z\d+.-]*:|\/\/|#)/i.test(href)) continue;
      const location = `${file}:${index + 1}`;
      try {
        const target = decodeURIComponent(href.split(/[?#]/, 1)[0]);
        const resolved = resolve(dirname(file), target);
        const fromRoot = relative(root, resolved);
        if (isAbsolute(target) || fromRoot === '..' || fromRoot.startsWith(`..${sep}`)) {
          issues.push(`${location} 使用仓库相对链接：${href}`);
        } else if (!existsSync(resolved)) {
          issues.push(`${location} 链接目标不存在：${href}`);
        }
      } catch {
        issues.push(`${location} 链接编码无效：${href}`);
      }
    }
  }
}

function checkPrototype(file, requiresScript = false) {
  const html = readFileSync(file, 'utf8');
  if (!/^\s*<!doctype html>/i.test(html) || !/<title>[^<]+<\/title>/i.test(html)) {
    issues.push(`${file} 缺少 HTML 文档声明或标题。`);
  }
  const scripts = [...html.matchAll(/<script\s*>([\s\S]*?)<\/script\s*>/gi)];
  if (requiresScript && scripts.length === 0) issues.push(`${file} 缺少内联推演脚本。`);
  for (const script of scripts) {
    const lineOffset = html.slice(0, script.index).split('\n').length - 1;
    try {
      new Script(script[1], { filename: file, lineOffset });
    } catch (error) {
      issues.push(error.stack);
    }
  }
}

const scope = process.argv[2];
if (scope === 'docs' || scope === '--all') {
  const projectDocuments = ['README.md', 'AGENTS.md', 'CLAUDE.md', 'CONTRIBUTING.md', 'CHANGELOG.md'];
  const moduleDocuments = ['web', 'backend', 'agent', 'cli']
    .flatMap((folder) => ['AGENTS.md', 'CLAUDE.md'].map((name) => join(folder, name)));
  const skillAndToolDocs = ['docs', '.agents', '.claude', 'scripts'];
  const supportingDocuments = skillAndToolDocs.flatMap((folder) => filesWithExtension(folder, '.md'));
  for (const file of [...projectDocuments, ...moduleDocuments, ...supportingDocuments]) {
    checkLinks(file);
  }
  JSON.parse(readFileSync('docs/spec-docs.config.json', 'utf8'));
}
if (scope === 'prototype' || scope === '--all') {
  if (existsSync('玉米价格推演.html')) checkPrototype('玉米价格推演.html', true);
  for (const file of filesWithExtension('docs/design', '.html')) checkPrototype(file);
}

if (issues.length > 0) {
  console.error(issues.join('\n'));
  process.exitCode = 1;
} else {
  console.log('文档链接与原型静态检查通过（按所选范围）。');
}

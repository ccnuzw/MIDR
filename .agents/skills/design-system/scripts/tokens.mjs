import { readFileSync } from 'node:fs';

const tokens = new Map();

function collect(group, path = []) {
  if (!group || typeof group !== 'object' || Array.isArray(group) || !Object.keys(group).length) {
    throw new Error(`无效的令牌组：${path.join('.') || '(根)'}`);
  }
  if (Object.hasOwn(group, '$value')) {
    if (typeof group.$value !== 'string' || !group.$value.trim()) {
      throw new Error(`令牌必须为非空字符串：${path.join('.')}`);
    }
    tokens.set(path.join('.'), group.$value.trim());
    return;
  }
  for (const [key, value] of Object.entries(group)) {
    if (!/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(key)) throw new Error(`无效的令牌名称：${key}`);
    collect(value, [...path, key]);
  }
}

function resolve(key, chain = []) {
  if (chain.includes(key)) throw new Error(`循环引用：${[...chain, key].join(' → ')}`);
  const value = tokens.get(key);
  if (value === undefined) throw new Error(`找不到令牌：${key}`);
  const reference = value.match(/^\{([a-z0-9.-]+)\}$/);
  if (reference) return resolve(reference[1], [...chain, key]);
  if (/[;{}\r\n]|\/\*|\*\//.test(value)) throw new Error(`无效的 CSS 令牌值：${key}`);
  return value;
}

try {
  if (process.argv.length !== 3) throw new Error('用法：node tokens.mjs <tokens.json>');
  collect(JSON.parse(readFileSync(process.argv[2], 'utf8')));
  if (!tokens.size || tokens.has('')) throw new Error('至少提供一项有名称的令牌');
  const properties = new Map();
  for (const key of tokens.keys()) {
    const property = `--${key.replaceAll('.', '-')}`;
    if (properties.has(property)) throw new Error(`重复的 CSS 变量：${property}`);
    properties.set(property, resolve(key));
  }
  console.log(`:root {\n${[...properties].map(([property, value]) => `  ${property}: ${value};`).join('\n')}\n}`);
} catch (error) {
  console.error(error.message);
  process.exitCode = 1;
}

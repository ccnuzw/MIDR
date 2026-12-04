import { createServer } from 'node:http';
import { readFileSync } from 'node:fs';

const credential = 'midr-provider-fixture-only';
const fixtureOrigin = 'http://127.0.0.1:19081';
const picture = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAABAAAAAQCAIAAACQkWg2AAAACXBIWXMAAAABAAAAAQBPJcTWAAAAGUlEQVR4nGNkYPjPQApgIUn1qIZRDUNKAwBsIAE94xryDgAAAABJRU5ErkJggg==', 'base64');
const frame = Buffer.alloc(417);
frame.set([0xff, 0xfb, 0x90, 0x00]);
const audio = Buffer.concat([frame, frame, frame]);
const video = Buffer.from(readFileSync(new URL('./media-video.mp4.b64', import.meta.url), 'utf8'), 'base64');
const hasBearer = (headers) => headers.authorization === `Bearer ${credential}` && !headers['x-api-key'];
const asynchronous = new Map();
let taskSequence = 0;

const fixtures = {
  '/v1/chat/completions': {
    id: 'openai',
    isAuthorized: (headers) => headers.authorization === `Bearer ${credential}` && !headers['x-api-key'],
    isValid: (body) => validMessages(body.messages) && Number.isInteger(body.max_tokens),
    result: { choices: [{ message: { content: 'Fixture Chat Completions' }, finish_reason: 'stop' }] },
  },
  '/v1/messages': {
    id: 'anthropic',
    isAuthorized: (headers) => headers['x-api-key'] === credential && headers['anthropic-version'] === '2023-06-01' && !headers.authorization,
    isValid: (body) => validMessages(body.messages) && body.messages.every(({ role }) => role !== 'system') &&
      Number.isInteger(body.max_tokens) && (body.messages[0].content === 'Reply with OK.' || body.system?.startsWith('You are 小灵')),
    result: { content: [{ type: 'text', text: 'Fixture Anthropic Messages' }], stop_reason: 'end_turn' },
  },
  '/v1/responses': {
    id: 'openai-responses',
    isAuthorized: (headers) => headers.authorization === `Bearer ${credential}` && !headers['x-api-key'],
    isValid: (body) => validMessages(body.input) && Number.isInteger(body.max_output_tokens) && body.store === false,
    result: { status: 'completed', output: [{ type: 'message', role: 'assistant', content: [{ type: 'output_text', text: 'Fixture OpenAI Responses' }] }] },
  },
  '/openai-image/v1/images/generations': {
    id: 'openai-image', isAuthorized: hasBearer,
    isValid: (body) => body.n === 1 && typeof body.prompt === 'string' && !('response_format' in body),
    result: { data: [{ b64_json: picture.toString('base64') }] },
  },
  '/agnes/v1/images/generations': {
    id: 'agnes-image', isAuthorized: hasBearer,
    isValid: (body) => body.extra_body?.response_format === 'url' && typeof body.prompt === 'string' && !('response_format' in body),
    result: { data: [{ url: `${fixtureOrigin}/result.png?fixture=1` }] },
  },
  '/api/v3/images/generations': {
    id: 'doubao-image', isAuthorized: hasBearer,
    isValid: (body) => body.response_format === 'url' && typeof body.prompt === 'string' && body.watermark === false,
    result: { data: [{ url: `${fixtureOrigin}/result.png` }] },
  },
  '/chat-image/v1/chat/completions': {
    id: 'openai-chat-image', isAuthorized: hasBearer,
    isValid: (body) => validMessages(body.messages) && body.stream === false && !('max_tokens' in body),
    result: { choices: [{ message: { content: [{ type: 'image_url', image_url: { url: `${fixtureOrigin}/result.png` } }] } }] },
  },
  '/api/v3/tts/create': {
    id: 'doubao-audio', isAuthorized: (headers) => headers['x-api-key'] === credential && !headers.authorization,
    isValid: (body) => body.audio_config?.format === 'mp3' && typeof body.text_prompt === 'string',
    result: { code: 20000000, url: `${fixtureOrigin}/result.mp3` },
  },
  '/api/v1/services/aigc/text2image/image-synthesis': {
    id: 'alibaba-image',
    isAuthorized: (headers) => hasBearer(headers) && headers['x-dashscope-async'] === 'enable',
    isValid: (body) => typeof body.input?.prompt === 'string' && body.parameters?.n === 1,
    result: (body) => {
      const id = `fixture-${++taskSequence}`;
      asynchronous.set(id, { polls: 0, pending: body.input.prompt === 'browser cancel', unknown: body.input.prompt === 'unknown fixture' });
      return body.input.prompt === 'unknown fixture' ? { status: 503, payload: {} } : { status: 200, payload: { output: { task_id: id, task_status: 'PENDING' } } };
    },
  },
  '/api/v1/services/aigc/video-generation/video-synthesis': {
    id: 'alibaba-video', model: 'wan2.7-t2v',
    isAuthorized: (headers) => hasBearer(headers) && headers['x-dashscope-async'] === 'enable',
    isValid: (body) => typeof body.input?.prompt === 'string' && body.parameters?.resolution === '720P' &&
      body.parameters?.ratio === '16:9' && body.parameters?.duration === 5,
    result: (body) => {
      const id = `fixture-${++taskSequence}`;
      const prompt = body.input.prompt;
      if (prompt === 'unknown fixture') return { status: 503, payload: {} };
      const resultPath = { 'oversize fixture': '/large.mp4', 'invalid fixture': '/result.png' }[prompt] ?? '/result.mp4';
      asynchronous.set(id, { polls: 0, pending: prompt === 'browser cancel', videoPath: resultPath });
      return { status: 200, payload: { output: { task_id: id, task_status: 'PENDING' } } };
    },
  },
};

function validMessages(messages) {
  return Array.isArray(messages) && messages.length > 0 && messages.at(-1)?.role === 'user' &&
    messages.every(({ role, content }) => ['system', 'user', 'assistant'].includes(role) && typeof content === 'string' && content.length > 0);
}

createServer(async (request, response) => {
  if (request.url === '/health') return response.writeHead(204).end();
  const path = new URL(request.url, fixtureOrigin).pathname;
  if (request.method === 'POST' && ['/suno/submit/MUSIC', '/suno/submit/LYRICS', '/suno/fetch'].includes(path)) {
    if (!hasBearer(request.headers)) return response.writeHead(401).end();
    let raw = '';
    for await (const chunk of request) {
      raw += chunk;
      if (raw.length > 8192) return response.writeHead(413).end();
    }
    let body;
    try { body = JSON.parse(raw); }
    catch { return response.writeHead(400).end(); }
    if (path === '/suno/fetch') {
      const id = body.ids?.[0];
      const task = asynchronous.get(id);
      if (!task?.clips) return response.writeHead(404).end();
      const status = task.polls++ === 0 ? 'IN_PROGRESS' : 'SUCCESS';
      return response.writeHead(200).end(JSON.stringify({ code: 'success', data: [{ task_id: id, status, data: task.clips }] }));
    }
    const music = path.endsWith('/MUSIC');
    const prompt = music ? body.gpt_description_prompt : body.prompt;
    if (typeof prompt !== 'string' || !prompt.trim() || (music && body.mv !== 'chirp-v3-0')) return response.writeHead(422).end();
    const id = `suno-${asynchronous.size + 1}`;
    const clips = music ? [{ audio_url: `${fixtureOrigin}/result.mp3` }] : [{ title: '合成歌词', text: '第一行 <b>\n第二行' }];
    asynchronous.set(id, { polls: 0, clips });
    return response.writeHead(200).end(JSON.stringify({ code: 'success', data: id }));
  }
  if (request.method === 'GET' && (path === '/compatible-mode/v1/models' || path.startsWith('/api/v1/tasks/'))) {
    if (!hasBearer(request.headers) || request.headers['x-dashscope-async']) return response.writeHead(401).end();
    if (path === '/compatible-mode/v1/models') return response.writeHead(200).end(JSON.stringify({ data: [{ id: 'fixture-alibaba-image' }] }));
    const id = path.split('/').at(-1);
    const task = asynchronous.get(id);
    if (!task || task.unknown) return response.writeHead(404).end();
    const output = task.pending || task.polls++ === 0
      ? { task_id: id, task_status: 'PENDING' }
      : { task_id: id, task_status: 'SUCCEEDED', ...(task.videoPath
        ? { video_url: `${fixtureOrigin}${task.videoPath}?signature=fixture` }
        : { results: [{ url: `${fixtureOrigin}/result.png?signature=fixture` }] }) };
    return response.writeHead(200).end(JSON.stringify({ output }));
  }
  if (request.method === 'GET' && ['/result.png', '/result.mp3', '/result.mp4', '/large.mp4'].includes(path)) {
    if (request.headers.authorization || request.headers['x-api-key'] || request.headers.cookie) return response.writeHead(400).end();
    if (path === '/result.mp4') return response.writeHead(200, { 'Content-Type': 'video/mp4' }).end(video);
    if (path === '/large.mp4') return response.writeHead(200, { 'Content-Type': 'video/mp4', 'Content-Length': 8 * 1024 * 1024 + 1 }).end();
    const isPicture = path === '/result.png';
    return response.writeHead(200, { 'Content-Type': isPicture ? 'image/png' : 'audio/mpeg' }).end(isPicture ? picture : audio);
  }
  const fixture = Object.hasOwn(fixtures, request.url) ? fixtures[request.url] : undefined;
  if (!fixture || request.method !== 'POST') return response.writeHead(404).end();
  if (!fixture.isAuthorized(request.headers)) return response.writeHead(401).end();
  try {
    let raw = '';
    request.setEncoding('utf8');
    for await (const chunk of request) {
      raw += chunk;
      if (raw.length > 16384) return response.writeHead(413).end();
    }
    const body = JSON.parse(raw);
    if (body.model !== (fixture.model ?? `fixture-${fixture.id}`) || !fixture.isValid(body)) return response.writeHead(400).end();
    const result = typeof fixture.result === 'function' ? fixture.result(body) : { status: 200, payload: fixture.result };
    response.writeHead(result.status, { 'Content-Type': 'application/json' }).end(JSON.stringify(result.payload));
  } catch {
    response.writeHead(400).end();
  }
}).listen(19081, '127.0.0.1');

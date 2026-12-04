let csrfToken = '';

export class PlatformError extends Error {
  constructor(public readonly code: string, public readonly status: number, public readonly requestId = '') {
    super(code);
  }
}

const errorMessages: Record<string, string> = {
  INVALID_CREDENTIALS: '邮箱或密码不匹配。',
  UNAUTHENTICATED: '会话已结束，请重新登录。',
  CSRF_REJECTED: '请求校验未通过，请刷新页面后重试。',
  RATE_LIMITED: '尝试次数过多，请稍后再试。',
  INVALID_INPUT: '请检查输入后重试。',
  FORBIDDEN: '当前角色无法执行此操作。',
  CONFLICT: '状态已变化，请刷新后重试。',
  LINK_EXPIRED: '此链接已失效，请联系管理员重新签发。',
  NOT_FOUND: '找不到该记录，请刷新后重试。',
  UNAVAILABLE: '服务暂时不可用，请稍后重试。',
  UPSTREAM_TIMEOUT: '上游模型响应超时。',
  UPSTREAM_RATE_LIMITED: '上游模型限流，请稍后重试。',
  UPSTREAM_REJECTED: '上游模型拒绝请求，请核对配置。',
  UPSTREAM_INVALID_RESPONSE: '上游模型返回了无法读取的响应。',
  MEDIA_QUEUE_FULL: '进行中的任务已达上限，请等待任务结束后重试。',
};

export function platformMessage(error: unknown) {
  return error instanceof PlatformError ? errorMessages[error.code] ?? '操作未完成，请重试。' : '无法连接服务，请检查网络后重试。';
}

export async function platformRequest<Result>(path: string, options: RequestInit = {}): Promise<Result> {
  const headers = new Headers(options.headers);
  if (options.body !== undefined) headers.set('Content-Type', 'application/json');
  if (options.method && options.method !== 'GET' && csrfToken) headers.set('X-CSRF-Token', csrfToken);
  const response = await fetch(`/api/v1${path}`, { ...options, headers, credentials: 'same-origin', signal: options.signal ?? AbortSignal.timeout(15000) });
  if (!response.ok) {
    const error = await response.json().catch(() => ({})) as { code?: string; request_id?: string };
    if (error.code === 'UNAUTHENTICATED' && csrfToken) {
      clearSession();
      window.dispatchEvent(new Event('midr-session-ended'));
    }
    throw new PlatformError(error.code ?? 'UNAVAILABLE', response.status, error.request_id);
  }
  if (response.status === 204) return undefined as Result;
  const payload = await response.json() as Result & { csrf_token?: string };
  if (payload.csrf_token) csrfToken = payload.csrf_token;
  return payload;
}

export function clearSession() {
  csrfToken = '';
}

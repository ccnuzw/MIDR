import type { ListPage } from './members';
import { platformRequest } from './platform';

export type Adapter = { id: string; version: string; capabilities: string[]; probe_scope?: 'connectivity' | 'credential' | 'configuration' };
export type ChannelInput = { key: string; adapter_id: string; adapter_version: string; endpoint_ref: string; credential_ref: string; timeout_ms: number };
export type Channel = ChannelInput & { id: string; revision: number; enabled: boolean; configured: boolean };
export type ModelInput = { alias: string; channel_revision_id: string; upstream_model: string; max_output_tokens: number };
export type ModelTest = { test_id: string; state: string; latency_ms: number; request_id: string; error_code?: string };
export type Model = ModelInput & { id: string; revision: number; validation_state: string; active: boolean; last_test?: ModelTest };
export type ModelOption = { alias: string; label: string };

export const adapterNames: Record<string, string> = {
  mock: 'Mock 文本',
  openai: 'OpenAI Chat Completions',
  anthropic: 'Anthropic Messages',
  'openai-responses': 'OpenAI Responses',
  'mock-image': 'Mock 图片',
  'openai-image': 'OpenAI Images',
  'agnes-image': 'Agnes Image',
  'doubao-image': '豆包图片',
  'openai-chat-image': 'OpenAI Chat Image',
  'doubao-audio': '豆包音频',
  'mock-async-image': 'Mock 异步图片',
  'alibaba-image': 'Alibaba Image',
  'alibaba-video': 'Alibaba Video',
  'agnes-video': 'Agnes Video',
  'doubao-video': '豆包视频',
  google: 'Gemini Veo 兼容网关',
  hailuo: '海螺视频',
  jimeng: '即梦视频',
  kling: '可灵视频',
  'new-api-video': 'New API 视频',
  sora: 'Sora 兼容网关',
  'vertex-ai': 'Vertex AI Veo',
  vidu: 'Vidu 视频',
  xai: 'xAI 视频',
  incho: 'Incho 音乐',
  'sunoapi-music': 'Suno 兼容音乐',
  'sunoapi-lyrics': 'Suno 兼容歌词',
};

export const capabilityNames: Record<string, string> = { text: '文本', image: '图片', audio: '音频', 'async-image': '异步图片', 'async-video': '异步视频', 'async-audio': '异步音乐', 'async-lyrics': '异步歌词' };

const write = (method: string, body?: unknown) => ({ method, body: body === undefined ? undefined : JSON.stringify(body) });

export const modelsApi = {
  adapters: () => platformRequest<ListPage<Adapter>>('/admin/adapters'),
  channels: () => platformRequest<ListPage<Channel>>('/admin/channels'),
  models: () => platformRequest<ListPage<Model>>('/admin/models'),
  options: () => platformRequest<ListPage<ModelOption>>('/agent/models'),
  createChannel: (input: ChannelInput) => platformRequest<Channel>('/admin/channels', write('POST', input)),
  channelState: (key: string, enabled: boolean) => platformRequest<void>(`/admin/channels/${encodeURIComponent(key)}/state`, write('PUT', { enabled })),
  createModel: (input: ModelInput) => platformRequest<Model>('/admin/models', write('POST', input)),
  test: (id: string) => platformRequest<ModelTest>(`/admin/models/${encodeURIComponent(id)}/test`, { method: 'POST', signal: AbortSignal.timeout(130000) }),
  activate: (alias: string, revision_id: string | null, expected_revision_id: string | null) => platformRequest<void>(`/admin/models/${encodeURIComponent(alias)}/active`, write('PUT', { revision_id, expected_revision_id })),
};

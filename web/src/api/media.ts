import { platformRequest } from './platform';

export type MediaModel = { alias: string; capability: 'image' | 'audio' };
export type MediaTaskModel = { alias: string; capability: 'async-image' | 'async-video' | 'async-audio' | 'async-lyrics' };
export type MediaAsset = { id: string; model_alias: string; mime: string; size: number; created_at: string; expires_at: string };
export type MediaTaskState = 'queued' | 'submitting' | 'polling' | 'succeeded' | 'failed' | 'cancelled' | 'unknown';
export type MediaTask = { id: string; model_alias: string; state: MediaTaskState; error_code?: string; asset_id?: string; asset_mime?: string; created_at: string; updated_at: string };

const assetPath = (id: string) => `/media/assets/${encodeURIComponent(id)}`;

export const mediaApi = {
  models: () => platformRequest<{ items: MediaModel[] }>('/media/models'),
  assets: () => platformRequest<{ items: MediaAsset[] }>('/media/assets'),
  generate: (model_alias: string, prompt: string) => platformRequest<MediaAsset>('/media/assets', {
    method: 'POST', body: JSON.stringify({ model_alias, prompt }), signal: AbortSignal.timeout(130000),
  }),
  delete: (id: string) => platformRequest<void>(assetPath(id), { method: 'DELETE' }),
  content: (id: string, download = false) => `/api/v1${assetPath(id)}/content${download ? '?download=1' : ''}`,
  lyrics: async (id: string, signal: AbortSignal) => {
    const response = await fetch(`/api/v1${assetPath(id)}/content`, { credentials: 'same-origin', signal });
    if (!response.ok || !response.headers.get('Content-Type')?.startsWith('text/plain;')) throw new Error('Lyrics unavailable');
    return response.text();
  },
  taskModels: () => platformRequest<{ items: MediaTaskModel[] }>('/media/task-models'),
  tasks: () => platformRequest<{ items: MediaTask[] }>('/media/tasks'),
  submitTask: (model_alias: string, prompt: string, key: string) => platformRequest<MediaTask>('/media/tasks', {
    method: 'POST', headers: { 'Idempotency-Key': key }, body: JSON.stringify({ model_alias, prompt }),
  }),
  cancelTask: (id: string) => platformRequest<MediaTask>(`/media/tasks/${encodeURIComponent(id)}/cancel`, { method: 'POST' }),
};

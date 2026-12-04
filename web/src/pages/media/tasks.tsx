import { useEffect, useId, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { mediaApi } from '@/api/media';
import type { MediaTask, MediaTaskModel, MediaTaskState } from '@/api/media';
import { capabilityNames } from '@/api/models';
import { PlatformError, platformMessage } from '@/api/platform';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { MediaPreview } from './preview';

const states: Record<MediaTaskState, string> = {
  queued: '排队中', submitting: '正在提交', polling: '正在生成', succeeded: '已完成',
  failed: '失败', cancelled: '已取消', unknown: '提交结果未知',
};

const reasons: Record<string, string> = {
  SUBMISSION_UNKNOWN: '上游可能已接单。请核实后再提交新任务。',
  TASK_TIMEOUT: '任务超过等待时限。',
  AUTHORIZATION_REVOKED: '提交任务的会话或成员权限已失效。',
  MODEL_UNAVAILABLE: '所用模型渠道已停用或配置不可用。',
  STORAGE_UNAVAILABLE: '生成结果保存失败。',
  UPSTREAM_RATE_LIMITED: '上游限流。',
  UPSTREAM_REJECTED: '上游拒绝或终止了任务。',
  UPSTREAM_INVALID_RESPONSE: '上游返回了无法读取的结果。',
  MEDIA_TOO_LARGE: '视频超过 8 MiB，未保存为资产。',
};

const active = (task: MediaTask) => ['queued', 'submitting', 'polling'].includes(task.state);
const taskTime = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'short' });

export function MediaTasks() {
  const modelLabel = useId();
  const [models, setModels] = useState<MediaTaskModel[]>([]);
  const [tasks, setTasks] = useState<MediaTask[]>([]);
  const [model, setModel] = useState('');
  const [prompt, setPrompt] = useState('');
  const [loading, setLoading] = useState(true);
  const [available, setAvailable] = useState(true);
  const [loadAttempt, setLoadAttempt] = useState(0);
  const [submitting, setSubmitting] = useState(false);
  const [cancelling, setCancelling] = useState('');
  const [status, setStatus] = useState('');
  const [error, setError] = useState('');
  const [refreshError, setRefreshError] = useState('');
  const [preview, setPreview] = useState<MediaTask>();
  const [previewError, setPreviewError] = useState(false);
  const submitKey = useRef<{ model: string; prompt: string; key: string } | undefined>(undefined);
  const latestRead = useRef(0);

  useEffect(() => {
    let current = true;
    const read = ++latestRead.current;
    Promise.all([mediaApi.taskModels(), mediaApi.tasks()]).then(([options, history]) => {
      if (!current) return;
      setModels(options.items);
      setModel((value) => options.items.some((item) => item.alias === value) ? value : options.items[0]?.alias ?? '');
      if (read === latestRead.current) setTasks(history.items);
      setRefreshError('');
    }).catch((failure: unknown) => {
      if (!current) return;
      if (failure instanceof PlatformError && failure.status === 404) setAvailable(false);
      else setRefreshError(platformMessage(failure));
    }).finally(() => { if (current) setLoading(false); });
    return () => { current = false; };
  }, [loadAttempt]);

  const hasActive = tasks.some(active);
  useEffect(() => {
    if (!hasActive) return;
    let current = true;
    let timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      const read = ++latestRead.current;
      try {
        const reply = await mediaApi.tasks();
        if (!current || read !== latestRead.current) return;
        setTasks(reply.items);
        setRefreshError('');
      } catch (failure) {
        if (current && read === latestRead.current) setRefreshError(platformMessage(failure));
      } finally {
        if (current) timer = setTimeout(poll, 2000);
      }
    };
    timer = setTimeout(poll, 1000);
    return () => { current = false; clearTimeout(timer); };
  }, [hasActive]);

  function saveTask(task: MediaTask) {
    latestRead.current++;
    setTasks((previous) => [task, ...previous.filter((item) => item.id !== task.id)].slice(0, 50));
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const entry = prompt.trim();
    if (submitting || !model || !entry) return;
    if (submitKey.current?.model !== model || submitKey.current.prompt !== entry) {
      submitKey.current = { model, prompt: entry, key: crypto.randomUUID() };
    }
    setSubmitting(true);
    setError('');
    try {
      saveTask(await mediaApi.submitTask(model, entry, submitKey.current.key));
      submitKey.current = undefined;
      setPrompt('');
      setStatus('任务已提交。');
    } catch (failure) {
      setError(platformMessage(failure));
    } finally {
      setSubmitting(false);
    }
  }

  async function cancel(task: MediaTask) {
    setCancelling(task.id);
    setError('');
    try {
      saveTask(await mediaApi.cancelTask(task.id));
      setStatus('任务已取消。');
    } catch (failure) {
      setError(platformMessage(failure));
    } finally {
      setCancelling('');
    }
  }

  if (!available) return null;
  const capability = models.find((item) => item.alias === model)?.capability ?? 'async-image';
  const mediaLabel = { 'async-image': '图片', 'async-video': '视频', 'async-audio': '音乐', 'async-lyrics': '歌词' }[capability];
  return <section className="platform-card form-stack" aria-label="异步媒体任务">
    <div className="platform-row"><h2>异步媒体任务</h2><button type="button" className="secondary-button" onClick={() => setLoadAttempt((attempt) => attempt + 1)}>刷新任务</button></div>
    {loading && <p className="muted" role="status">正在读取任务…</p>}
    {refreshError && <p className="field-error" role="alert">{refreshError}</p>}
    {!loading && !refreshError && !models.length && <p className="muted">请由组织所有者启用异步媒体模型。</p>}
    {models.length > 0 && <form className="form-stack media-task-launcher" onSubmit={submit}>
      <label><span id={modelLabel}>异步模型</span><select aria-labelledby={modelLabel} value={model} disabled={submitting} onChange={(event) => setModel(event.target.value)}>
        {models.map((item) => <option key={item.alias} value={item.alias}>{item.alias} · {capabilityNames[item.capability]}</option>)}
      </select></label>
      <label>{mediaLabel}提示词<textarea value={prompt} rows={3} required maxLength={3000} disabled={submitting} onChange={(event) => setPrompt(event.target.value)} /></label>
      {capability === 'async-video' && <p className="muted">MP4 · 最大 8 MiB</p>}
      {capability === 'async-audio' && <p className="muted">MP3 · 最大 8 MiB</p>}
      <Button type="submit" disabled={submitting || !model || !prompt.trim()}>{submitting ? '正在接单…' : `提交${mediaLabel}任务`}</Button>
    </form>}
    {error && <p className="field-error" role="alert">{error}</p>}
    {status && <p className="muted" role="status">{status}</p>}
    {!loading && !refreshError && !tasks.length && <p className="muted">暂无异步媒体任务。</p>}
    <ul className="media-list">{tasks.map((task) => <li key={task.id} data-task-id={task.id} className="media-item">
      <div><strong>{task.model_alias}</strong><p className="muted">{states[task.state]} · {taskTime.format(new Date(task.created_at))}</p>
        {task.error_code && <p className="muted">{reasons[task.error_code] ?? '任务未完成。'}</p>}
      </div>
      <div className="platform-actions">
        {active(task) && <button type="button" className="icon-button" title="取消任务" aria-label="取消任务" disabled={Boolean(cancelling)} onClick={() => void cancel(task)}>×</button>}
        {task.asset_id && <>
          <button type="button" className="icon-button" title="预览任务结果" aria-label="预览任务结果" onClick={() => { setPreviewError(false); setPreview(task); }}>◉</button>
          <a className="icon-button" aria-label="下载任务结果" title="下载任务结果" href={mediaApi.content(task.asset_id, true)} download>↓</a>
        </>}
      </div>
    </li>)}</ul>
    {preview?.asset_id && <Dialog title="预览任务结果" onClose={() => setPreview(undefined)}>
      {previewError ? <p role="alert" className="field-error">无法预览此资产。</p> : <MediaPreview id={preview.asset_id} mime={preview.asset_mime} label="任务生成的媒体" onError={() => setPreviewError(true)} />}
    </Dialog>}
  </section>;
}

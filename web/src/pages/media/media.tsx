import { useEffect, useState } from 'react';
import type { FormEvent } from 'react';
import { mediaApi } from '@/api/media';
import type { MediaAsset, MediaModel } from '@/api/media';
import { capabilityNames } from '@/api/models';
import { platformMessage } from '@/api/platform';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { MediaTasks } from './tasks';
import { MediaPreview } from './preview';

const dateFormat = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' });

export function MediaPage() {
  const [models, setModels] = useState<MediaModel[]>([]);
  const [assets, setAssets] = useState<MediaAsset[]>([]);
  const [selection, setSelection] = useState('');
  const [prompt, setPrompt] = useState('');
  const [preview, setPreview] = useState<MediaAsset>();
  const [pendingDelete, setPendingDelete] = useState<MediaAsset>();
  const [generating, setGenerating] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState('');
  const [error, setError] = useState('');
  const [deleteError, setDeleteError] = useState('');
  const [previewError, setPreviewError] = useState(false);
  const [notice, setNotice] = useState('');
  const [reload, setReload] = useState(0);

  useEffect(() => {
    let current = true;
    Promise.all([mediaApi.models(), mediaApi.assets()]).then(([available, existing]) => {
      if (!current) return;
      setModels(available.items);
      setSelection((alias) => available.items.some((model) => model.alias === alias) ? alias : available.items[0]?.alias ?? '');
      setAssets(existing.items);
    }).catch((failure: unknown) => {
      if (current) setLoadError(platformMessage(failure));
    }).finally(() => { if (current) setLoading(false); });
    return () => { current = false; };
  }, [reload]);

  async function generate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (generating || !selection || !prompt.trim()) return;
    setGenerating(true);
    setError('');
    setNotice('');
    try {
      const asset = await mediaApi.generate(selection, prompt);
      setAssets((previous) => [asset, ...previous].slice(0, 50));
      setPreviewError(false);
      setPreview(asset);
      setNotice('已生成媒体资产。');
    } catch (failure) {
      setError(platformMessage(failure));
    } finally {
      setGenerating(false);
    }
  }

  async function remove() {
    if (!pendingDelete || deleting) return;
    setDeleting(true);
    setDeleteError('');
    try {
      await mediaApi.delete(pendingDelete.id);
      setAssets((previous) => previous.filter((asset) => asset.id !== pendingDelete.id));
      setPendingDelete(undefined);
      setNotice('已删除媒体资产。');
    } catch (failure) {
      setDeleteError(platformMessage(failure));
    } finally {
      setDeleting(false);
    }
  }

  return <section className="form-stack media-page">
    <h1 className="page-title">媒体资产</h1>
    {loading && <p className="muted" role="status">正在读取资产与可用模型…</p>}
    {loadError && <div className="platform-row"><p role="alert" className="field-error">{loadError}</p><button className="secondary-button" onClick={() => { setLoading(true); setLoadError(''); setReload(reload + 1); }}>重试</button></div>}
    <div className="media-layout">
      <form className="platform-card form-stack" onSubmit={generate}>
        <h2>生成媒体</h2>
        {!loading && !loadError && !models.length && <p className="muted">没有可用的媒体模型。请由组织所有者在模型渠道试跑并上线。</p>}
        <label><span id="media-model-label">模型</span><select aria-labelledby="media-model-label" value={selection} disabled={loading || generating || !models.length} onChange={(event) => setSelection(event.target.value)}>
          {!models.length && <option value="">无可用模型</option>}
          {models.map((model) => <option key={model.alias} value={model.alias}>{model.alias} · {capabilityNames[model.capability]}</option>)}
        </select></label>
        <label>提示词<textarea value={prompt} rows={5} required maxLength={3000} disabled={generating} onChange={(event) => setPrompt(event.target.value)} /></label>
        <Button type="submit" disabled={!selection || !prompt.trim() || generating || loading}>{generating ? '正在生成…' : '生成'}</Button>
        {error && <p role="alert" className="field-error">{error}</p>}
        <p role="status" className="muted">{generating ? '正在等待模型返回媒体。' : notice}</p>
      </form>
      <div className="platform-card form-stack">
        <h2>我的资产</h2>
        <p className="muted">资产仅创建者可访问，保存 7 天。</p>
        {!loading && !loadError && !assets.length && <p className="muted">暂无资产。</p>}
        <ul className="media-list">
          {assets.map((asset) => <li key={asset.id} className="media-item">
            <div><strong>{asset.model_alias}</strong><p className="muted">{asset.mime} · {Math.ceil(asset.size / 1024)} KiB</p><p className="muted">{dateFormat.format(new Date(asset.expires_at))} 到期</p></div>
            <div className="platform-actions">
              <button type="button" className="icon-button" aria-label="预览资产" title="预览资产" onClick={() => { setPreviewError(false); setPreview(asset); }}>◉</button>
              <a className="icon-button" aria-label="下载资产" title="下载资产" href={mediaApi.content(asset.id, true)} download>↓</a>
              <button type="button" className="icon-button" aria-label="删除资产" title="删除资产" onClick={() => { setDeleteError(''); setPendingDelete(asset); }}>×</button>
            </div>
          </li>)}
        </ul>
      </div>
    </div>
    <MediaTasks />
    {preview && <Dialog title="预览资产" onClose={() => setPreview(undefined)}>
      <div className="form-stack">
        {previewError ? <p role="alert" className="field-error">此资产已不可访问，请关闭预览后刷新页面。</p> :
          <MediaPreview id={preview.id} mime={preview.mime} label={`${preview.model_alias} 生成的媒体`} onError={() => setPreviewError(true)} />}
        {!previewError && <a className="secondary-button" href={mediaApi.content(preview.id, true)} download>下载原文件</a>}
      </div>
    </Dialog>}
    {pendingDelete && <Dialog title="删除媒体资产" busy={deleting} onClose={() => setPendingDelete(undefined)}>
      <div className="form-stack">
        <p>删除后将无法预览或下载此文件。</p>
        {deleteError && <p role="alert" className="field-error">{deleteError}</p>}
        <Button disabled={deleting} onClick={() => void remove()}>{deleting ? '正在删除…' : '确认删除'}</Button>
      </div>
    </Dialog>}
  </section>;
}

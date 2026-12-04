import { useEffect, useState } from 'react';
import type { FormEvent } from 'react';
import { adapterNames, capabilityNames, modelsApi } from '@/api/models';
import type { Adapter, Channel, Model } from '@/api/models';
import { PlatformError, platformMessage } from '@/api/platform';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';

type Editor = { type: 'channel'; source?: Channel } | { type: 'model'; source?: Model };
const statuses: Record<string, string> = { draft: '待试跑', failed: '试跑失败', passed: '试跑通过' };
const probeLabels = { configuration: '配置校验', credential: '凭据校验', connectivity: '连通性检查' };

export function ModelsPage({ owner, catalog = false }: { owner: boolean; catalog?: boolean }) {
  const [adapters, setAdapters] = useState<Adapter[]>([]);
  const [channels, setChannels] = useState<Channel[]>([]);
  const [models, setModels] = useState<Model[]>([]);
  const [channelKey, setChannelKey] = useState('');
  const [channelQuery, setChannelQuery] = useState('');
  const [modelQuery, setModelQuery] = useState('');
  const [editor, setEditor] = useState<Editor>();
  const [protocol, setProtocol] = useState('mock');
  const [diagnostic, setDiagnostic] = useState<Model>();
  const [failure, setFailure] = useState('');
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState('');

  async function refresh() {
    setLoading(true);
    setLoadError('');
    try {
      const directory = await modelsApi.adapters();
      setAdapters(directory.items);
      if (catalog) return;
      const [channelPage, modelPage] = await Promise.all([modelsApi.channels(), modelsApi.models()]);
      setChannels(channelPage.items);
      setModels(modelPage.items);
      setChannelKey((key) => key || channelPage.items[0]?.key || '');
    } catch (error) { setLoadError(platformMessage(error)); }
    finally { setLoading(false); }
  }

  useEffect(() => { void refresh(); }, [catalog]);

  async function act(command: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setFailure('');
    setNotice('');
    try { await command(); }
    catch (error) { setFailure(`${platformMessage(error)}${error instanceof PlatformError && error.requestId ? ` 请求 ID ${error.requestId}` : ''}`); }
    finally { await refresh(); setBusy(false); }
  }

  function openEditor(edit: Editor) {
    setFailure('');
    setProtocol(edit.type === 'channel' ? edit.source?.adapter_id ?? 'mock' : 'mock');
    setEditor(edit);
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const text = (name: string) => String(data.get(name) ?? '').trim();
    void act(async () => {
      if (editor?.type === 'channel') {
        const adapter = adapters.find((entry) => entry.id === protocol);
        const saved = await modelsApi.createChannel({ key: text('key'), adapter_id: protocol, adapter_version: adapter?.version ?? '', endpoint_ref: text('endpoint'), credential_ref: text('credential'), timeout_ms: Number(data.get('timeout')) });
        setChannelKey(saved.key);
      } else {
        await modelsApi.createModel({ alias: text('alias'), channel_revision_id: text('channel'), upstream_model: text('upstream'), max_output_tokens: Number(data.get('limit') ?? 512) });
      }
      setNotice('配置修订已保存。');
      setEditor(undefined);
    });
  }

  const selected = channels.filter((channel) => channel.key === channelKey);
  const latest = selected[0];
  const channelRows = channels.filter((channel, index) => channels.findIndex((item) => item.key === channel.key) === index && channel.key.includes(channelQuery.trim()));
  const modelRows = models.filter((model) => selected.some((channel) => channel.id === model.channel_revision_id) && model.alias.includes(modelQuery.trim()));

  function publish(model: Model) {
    void act(async () => {
      const current = models.find((entry) => entry.alias === model.alias && entry.active);
      await modelsApi.activate(model.alias, model.active ? null : model.id, current?.id ?? null);
      setNotice(model.active ? '模型已停用。' : '模型修订已启用。');
    });
  }

  return <section className="form-stack">
    <div className="platform-row"><h1 className="page-title">{catalog ? '适配器' : '模型渠道'}</h1>{owner && !catalog && <Button onClick={() => openEditor({ type: 'channel' })}>＋ 新增渠道</Button>}</div>
    {loading && <p className="muted" role="status">正在读取配置…</p>}
    {loadError && <div className="platform-row"><p role="alert" className="field-error">{loadError}</p><button className="secondary-button" onClick={() => void refresh()}>重试</button></div>}
    {catalog ? <div className="settings-grid">{adapters.map((adapter) => <article key={adapter.id} className="platform-card form-stack">
      <h2>{adapterNames[adapter.id] ?? adapter.id}</h2><p className="muted">{adapter.id} · v{adapter.version}</p><div>{adapter.capabilities.map((capability) => <span key={capability} className="capability-tag" data-capability={capability}>{capabilityNames[capability] ?? capability}</span>)}</div>
    </article>)}</div> : <div className="model-layout">
      <aside className="platform-card form-stack"><h2>渠道</h2><label>搜索渠道<input value={channelQuery} onChange={(event) => setChannelQuery(event.target.value)} /></label>
        {channelRows.map((channel) => <button key={channel.key} className="secondary-button text-start" aria-current={channel.key === channelKey ? 'true' : undefined} onClick={() => setChannelKey(channel.key)}>{channel.key} <span className="muted">{channel.enabled ? '启用' : '停用'}</span></button>)}
        {!loading && !channelRows.length && <p className="muted">没有匹配的渠道。</p>}
      </aside>
      {latest && <article className="platform-card form-stack">
        <div className="platform-row"><div><h2>{latest.key}</h2><p className="muted">{adapterNames[latest.adapter_id] ?? latest.adapter_id} · 修订 {latest.revision} · {latest.configured ? '配置就绪' : '缺少部署配置'}</p></div>
          {owner && <div className="platform-actions"><label className="switch-label"><input type="checkbox" role="switch" checked={latest.enabled} disabled={busy} onChange={(event) => { const checked = event.target.checked; void act(() => modelsApi.channelState(latest.key, checked)); }} />渠道启用</label><button className="icon-button" aria-label="编辑渠道" onClick={() => openEditor({ type: 'channel', source: latest })}>✎</button></div>}
        </div>
        <details><summary>渠道修订</summary><ul className="session-list">{selected.map((channel) => <li key={channel.id}>修订 {channel.revision} · {adapterNames[channel.adapter_id]} · {channel.timeout_ms} ms</li>)}</ul></details>
        <div className="platform-row"><label>搜索模型<input value={modelQuery} onChange={(event) => setModelQuery(event.target.value)} /></label>{owner && <Button onClick={() => openEditor({ type: 'model' })}>＋ 新增模型</Button>}</div>
        <div className="table-scroll"><table className="platform-table"><thead><tr><th>模型</th><th>修订</th><th>状态</th><th>操作</th></tr></thead><tbody>
          {modelRows.map((model) => {
            const adapter = adapters.find((entry) => entry.id === selected.find((channel) => channel.id === model.channel_revision_id)?.adapter_id);
            const check = adapter?.probe_scope ? probeLabels[adapter.probe_scope] : '试跑模型';
            const passed = adapter?.probe_scope ? `${check}通过` : '试跑通过';
            return <tr key={model.id}><td>{model.alias}<p className="muted">{model.upstream_model}</p></td><td>{model.revision}</td><td>{model.active ? '已启用' : model.validation_state === 'passed' ? passed : statuses[model.validation_state]}</td><td><div className="platform-actions">
            {model.last_test && <button className="icon-button" aria-label="试跑记录" onClick={() => setDiagnostic(model)}>ⓘ</button>}
            {owner && <><button className="icon-button" disabled={busy} aria-label={check} title={check} onClick={() => void act(async () => { const result = await modelsApi.test(model.id); setNotice(`${passed}，耗时 ${result.latency_ms} ms。`); })}>▷</button><button className="icon-button" aria-label="编辑模型" onClick={() => openEditor({ type: 'model', source: model })}>✎</button><label className="switch-label"><input type="checkbox" role="switch" aria-label={`上线 ${model.alias} 修订 ${model.revision}`} checked={model.active} disabled={busy || (!model.active && model.validation_state !== 'passed')} onChange={() => publish(model)} />上线</label></>}
          </div></td></tr>;
          })}
          {!modelRows.length && <tr><td colSpan={4}>没有匹配的模型。</td></tr>}
        </tbody></table></div>
      </article>}
    </div>}
    <p role="status" className={failure ? 'field-error' : 'muted'}>{editor ? '' : failure || notice}</p>
    {editor && <Dialog title={editor.type === 'channel' ? editor.source ? '编辑渠道配置' : '新增渠道' : editor.source ? '编辑模型配置' : '新增模型'} busy={busy} onClose={() => setEditor(undefined)}>
      <form className="form-stack" onSubmit={save}>
        {editor.type === 'channel' ? <>
          <label>渠道键<input name="key" defaultValue={editor.source?.key} readOnly={Boolean(editor.source)} pattern="[a-z0-9][a-z0-9._\-]{0,79}" required /></label>
          <label>适配器<select value={protocol} onChange={(event) => setProtocol(event.target.value)}>{adapters.map((adapter) => <option key={adapter.id} value={adapter.id}>{adapterNames[adapter.id]} · v{adapter.version}</option>)}</select></label>
          {!['mock', 'mock-image', 'mock-async-image'].includes(protocol) && <><label>端点引用<input name="endpoint" defaultValue={editor.source?.endpoint_ref} required /></label><label>凭据引用<input name="credential" defaultValue={editor.source?.credential_ref} required /></label></>}
          <label>超时（毫秒）<input name="timeout" type="number" min={100} max={120000} defaultValue={editor.source?.timeout_ms ?? 10000} required /></label>
        </> : <>
          <label>模型别名<input name="alias" defaultValue={editor.source?.alias} readOnly={Boolean(editor.source)} pattern="[a-z0-9][a-z0-9._\-]{0,79}" required /></label>
          <label>渠道修订<select name="channel" defaultValue={editor.source?.channel_revision_id ?? latest?.id}>{selected.map((channel) => <option value={channel.id} key={channel.id}>{channel.key} · 修订 {channel.revision}</option>)}</select></label>
          <label>上游模型<input name="upstream" defaultValue={editor.source?.upstream_model} required /></label>
          <label>最大输出 Token<input name="limit" type="number" min={1} max={32768} defaultValue={editor.source?.max_output_tokens ?? 512} required /></label>
        </>}
        <p role="status" className="field-error">{failure}</p><Button type="submit" disabled={busy}>{busy ? '正在保存…' : '保存为新修订'}</Button>
      </form>
    </Dialog>}
    {diagnostic?.last_test && <Dialog title="试跑记录" onClose={() => setDiagnostic(undefined)}><dl className="record-grid"><div><dt>状态</dt><dd>{statuses[diagnostic.last_test.state]}</dd></div><div><dt>耗时</dt><dd>{diagnostic.last_test.latency_ms} ms</dd></div><div><dt>请求 ID</dt><dd>{diagnostic.last_test.request_id}</dd></div>{diagnostic.last_test.error_code && <div><dt>错误</dt><dd>{diagnostic.last_test.error_code}</dd></div>}</dl></Dialog>}
  </section>;
}

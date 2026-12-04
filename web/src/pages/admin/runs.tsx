import { useState } from 'react';
import type { FormEvent } from 'react';
import { agentApi, runNames } from '@/api/agent';
import { Button } from '@/components/ui/button';
import { usePaged } from './use-paged';

export function RunsPage() {
  const [filters, setFilters] = useState({ state: '', from: '', to: '' });
  const page = usePaged(agentApi.summary, filters);

  function filter(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const input = new FormData(event.currentTarget);
    const time = (key: string) => input.get(key) ? new Date(String(input.get(key))).toISOString() : '';
    setFilters({ state: String(input.get('state')), from: time('from'), to: time('to') });
  }

  return <section className="form-stack"><h1 className="page-title">运行记录</h1><div className="platform-card form-stack">
    <form className="form-stack filter-row" onSubmit={filter}><label>状态<select name="state"><option value="">全部状态</option>{Object.entries(runNames).map(([state, title]) => <option key={state} value={state}>{title}</option>)}</select></label><label>起始时间<input name="from" type="datetime-local" /></label><label>结束时间<input name="to" type="datetime-local" /></label><Button type="submit">筛选</Button></form>
    {page.busy && <p role="status" className="muted">正在加载…</p>}
    {page.error && <div className="platform-row"><p role="alert" className="field-error">{page.error}</p><button className="secondary-button" onClick={() => void page.load()}>重试</button></div>}
    {!page.busy && !page.error && !page.items.length && <p className="muted">没有匹配的运行记录。</p>}
    {page.items.length > 0 && <div className="table-scroll"><table className="platform-table"><thead><tr><th>开始时间</th><th>模型</th><th>状态</th><th>耗时</th><th>请求 ID</th></tr></thead><tbody>{page.items.map((run) => <tr key={run.id}><td>{new Date(run.created_at).toLocaleString('zh-CN')}</td><td>{run.model_alias}</td><td>{runNames[run.state]}</td><td>{run.elapsed_ms === null ? '—' : `${run.elapsed_ms} ms`}</td><td>{run.request_id}</td></tr>)}</tbody></table></div>}
    {page.cursor && <button className="secondary-button" disabled={page.busy} onClick={() => void page.load(page.cursor)}>加载更多</button>}
  </div></section>;
}

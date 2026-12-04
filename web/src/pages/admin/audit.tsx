import { useState } from 'react';
import type { FormEvent } from 'react';
import { membersApi } from '@/api/members';
import { Button } from '@/components/ui/button';
import { usePaged } from './use-paged';

const actions = {
  'invitation.issue': '签发邀请', 'invitation.revoke': '撤销邀请', 'invitation.accept': '接受邀请',
  'password_reset.issue': '签发重置链接', 'password_reset.consume': '重置密码',
  'member.display_name': '修改显示名', 'member.role': '调整角色', 'member.state': '调整状态', 'member.transfer_ownership': '转移所有权',
};

export function AuditPage() {
  const [filters, setFilters] = useState({ action: '', target_id: '', from: '', to: '' });
  const page = usePaged(membersApi.audit, filters);

  function filter(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const moment = (field: string) => form.get(field) ? new Date(String(form.get(field))).toISOString() : '';
    setFilters({ action: String(form.get('action')), target_id: String(form.get('target')), from: moment('from'), to: moment('to') });
  }

  return <section className="form-stack"><h1 className="page-title">审计记录</h1><div className="platform-card form-stack">
    <form className="form-stack filter-row" onSubmit={filter}><label>动作<select name="action"><option value="">全部动作</option>{Object.entries(actions).map(([action, title]) => <option key={action} value={action}>{title}</option>)}</select></label><label>目标 ID<input name="target" /></label><label>起始时间<input name="from" type="datetime-local" /></label><label>结束时间<input name="to" type="datetime-local" /></label><Button type="submit">筛选</Button></form>
    {page.busy && <p role="status" className="muted">正在加载…</p>}
    {page.error && <div className="platform-row"><p role="alert" className="field-error">{page.error}</p><button className="secondary-button" onClick={() => void page.load()}>重试</button></div>}
    {!page.busy && !page.error && !page.items.length && <p className="muted">没有匹配的审计记录。</p>}
    {page.items.length > 0 && <div className="table-scroll"><table className="platform-table"><thead><tr><th>时间</th><th>动作</th><th>操作者 ID</th><th>目标 ID</th><th>结果</th></tr></thead><tbody>{page.items.map((event) => <tr key={event.id}><td>{new Date(event.created_at).toLocaleString('zh-CN')}</td><td>{actions[event.action as keyof typeof actions] ?? event.action}</td><td>{event.actor_id ?? '系统'}</td><td>{event.target_id}</td><td>{event.result === 'success' ? '成功' : event.result}</td></tr>)}</tbody></table></div>}
    {page.cursor && <button className="secondary-button" disabled={page.busy} onClick={() => void page.load(page.cursor)}>加载更多</button>}
  </div></section>;
}

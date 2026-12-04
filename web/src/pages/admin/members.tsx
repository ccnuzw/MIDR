import { useState } from 'react';
import type { FormEvent } from 'react';
import { roleNames } from '@/api/account';
import type { Account } from '@/api/account';
import { membersApi } from '@/api/members';
import type { ActionLink, Member } from '@/api/members';
import { platformMessage } from '@/api/platform';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { usePaged } from './use-paged';

const invitationStates = { pending: '待接受', accepted: '已接受', revoked: '已撤销', expired: '已过期' };
const date = (value: string) => new Date(value).toLocaleString('zh-CN');

type Operation = { title: string; description?: string; field?: 'email' | 'password' | 'name'; value?: string; submit: (value: string) => Promise<void> };

export function MembersPage({ account, onEnd }: { account: Account; onEnd: (notice: string) => void }) {
  const [tab, setTab] = useState<'members' | 'invitations'>('members');
  const [memberFilters, setMemberFilters] = useState({ q: '', role: '', state: '' });
  const [inviteFilters, setInviteFilters] = useState({ q: '', state: '' });
  const members = usePaged(membersApi.members, memberFilters);
  const invites = usePaged(membersApi.invitations, inviteFilters);
  const [detail, setDetail] = useState<Member>();
  const [operation, setOperation] = useState<Operation>();
  const [link, setLink] = useState<ActionLink>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  const page = tab === 'members' ? members : invites;

  function start(operation: Operation) {
    setError('');
    setOperation(operation);
  }

  function issue(email = '') {
    start({ title: email ? '重新签发邀请' : '邀请成员', field: 'email', value: email, description: '邀请链接 48 小时内有效。重新签发会撤销旧链接。', submit: async (address) => {
      setLink(await membersApi.invite(address));
      await invites.load();
    } });
  }

  function manage(member: Member, field: 'state' | 'role' | 'display_name') {
    const value = field === 'state' ? member.state === 'active' ? 'disabled' : 'active' : member.role === 'admin' ? 'member' : 'admin';
    const title = field === 'display_name' ? '编辑显示名' : field === 'state' ? value === 'active' ? '恢复成员' : '停用成员' : value === 'admin' ? '设为管理员' : '降为普通成员';
    start({ title, field: field === 'display_name' ? 'name' : undefined, value: member.display_name, description: `${member.email}${field === 'state' && value === 'disabled' ? ' 的会话和未使用重置链接将失效。' : field === 'role' ? ' 需要重新登录。' : ''}`, submit: async (input) => {
      const updated = await membersApi.change(member.id, field, field === 'display_name' ? input : value);
      setDetail(updated);
      await members.load();
    } });
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!operation || pending) return;
    setError('');
    setPending(true);
    try {
      await operation.submit(String(new FormData(event.currentTarget).get('value') ?? ''));
      setOperation(undefined);
    } catch (failure) { setError(platformMessage(failure)); }
    finally { setPending(false); }
  }

  function filter(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const q = String(fields.get('q')).trim();
    const state = String(fields.get('state'));
    if (tab === 'members') setMemberFilters({ q, state, role: String(fields.get('role')) });
    else setInviteFilters({ q, state });
  }

  const canManage = detail && (detail.role === 'member' || account.role === 'owner' && detail.role === 'admin');
  return <section className="form-stack">
    <div className="platform-row"><h1 className="page-title">成员管理</h1><Button onClick={() => issue()}>＋ 邀请成员</Button></div>
    <nav className="platform-tabs" aria-label="成员管理"><button aria-current={tab === 'members' ? 'page' : undefined} onClick={() => setTab('members')}>成员</button><button aria-current={tab === 'invitations' ? 'page' : undefined} onClick={() => setTab('invitations')}>邀请</button></nav>
    <div className="platform-card form-stack">
      <form key={tab} className="form-stack filter-row" onSubmit={filter}>
        <label>搜索<input name="q" defaultValue={tab === 'members' ? memberFilters.q : inviteFilters.q} placeholder={tab === 'members' ? '显示名或邮箱' : '邮箱'} /></label>
        {tab === 'members' && <label>角色<select name="role" defaultValue={memberFilters.role}><option value="">全部角色</option>{Object.entries(roleNames).map(([value, title]) => <option key={value} value={value}>{title}</option>)}</select></label>}
        <label>状态<select name="state" defaultValue={tab === 'members' ? memberFilters.state : inviteFilters.state}><option value="">全部状态</option>{Object.entries(tab === 'members' ? { active: '启用', disabled: '停用' } : invitationStates).map(([value, title]) => <option key={value} value={value}>{title}</option>)}</select></label>
        <Button type="submit">筛选</Button>
      </form>
      {page.busy && <p role="status" className="muted">正在加载…</p>}
      {page.error && <div className="platform-row"><p role="alert" className="field-error">{page.error}</p><button className="secondary-button" onClick={() => void page.load()}>重试</button></div>}
      {!page.busy && !page.error && !page.items.length && <p className="muted">没有匹配的{tab === 'members' ? '成员' : '邀请'}。</p>}
      {tab === 'members' && members.items.length > 0 && <div className="table-scroll"><table className="platform-table"><thead><tr><th>成员</th><th>角色</th><th>状态</th><th>更新时间</th><th>操作</th></tr></thead><tbody>
        {members.items.map((member) => <tr key={member.id}><td><button className="member-name" onClick={() => setDetail(member)}>{member.display_name}<small>{member.email}</small></button></td><td>{roleNames[member.role]}</td><td><span className="role-tag">{member.state === 'active' ? '启用' : '停用'}</span></td><td>{date(member.updated_at)}</td><td><button className="icon-button" aria-label={`查看成员 ${member.display_name}`} onClick={() => setDetail(member)}>⋯</button></td></tr>)}
      </tbody></table></div>}
      {tab === 'invitations' && invites.items.length > 0 && <div className="table-scroll"><table className="platform-table"><thead><tr><th>邮箱</th><th>状态</th><th>有效期</th><th>操作</th></tr></thead><tbody>
        {invites.items.map((invite) => <tr key={invite.id}><td>{invite.email}</td><td>{invitationStates[invite.state]}</td><td>{date(invite.expires_at)}</td><td><div className="platform-actions">
          {invite.state !== 'accepted' && <button className="icon-button" title="重发邀请" aria-label={`重发邀请 ${invite.email}`} onClick={() => issue(invite.email)}>↻</button>}
          {invite.state === 'pending' && <button className="icon-button" title="撤销邀请" aria-label={`撤销邀请 ${invite.email}`} onClick={() => start({ title: '撤销邀请', description: `${invite.email} 的邀请链接将失效。`, submit: async () => { await membersApi.revoke(invite.id); await invites.load(); } })}>×</button>}
        </div></td></tr>)}
      </tbody></table></div>}
      {page.cursor && <button className="secondary-button" disabled={page.busy} onClick={() => void page.load(page.cursor)}>加载更多</button>}
    </div>
    {detail && <Dialog title={detail.display_name} onClose={() => setDetail(undefined)}><div className="form-stack"><p>{detail.email}</p><dl className="record-grid"><div><dt>组织角色</dt><dd>{roleNames[detail.role]}</dd></div><div><dt>状态</dt><dd>{detail.state === 'active' ? '启用' : '停用'}</dd></div></dl>
      {canManage && <div className="platform-actions flex-wrap">
        <button className="secondary-button" onClick={() => manage(detail, 'display_name')}>编辑显示名</button>
        <button className="secondary-button" onClick={() => manage(detail, 'state')}>{detail.state === 'active' ? '停用成员' : '恢复成员'}</button>
        {account.role === 'owner' && <button className="secondary-button" onClick={() => manage(detail, 'role')}>{detail.role === 'admin' ? '降为普通成员' : '设为管理员'}</button>}
        {detail.state === 'active' && <button className="secondary-button" onClick={() => start({ title: '签发重置链接', description: `${detail.email} 的重置链接有效期为 30 分钟。`, submit: async () => setLink(await membersApi.reset(detail.id)) })}>签发重置链接</button>}
        {account.role === 'owner' && detail.state === 'active' && <button className="secondary-button" onClick={() => start({ title: '转移所有权', field: 'password', description: `向 ${detail.email} 转移所有权。你的角色将变为管理员，双方需重新登录。`, submit: async (password) => { await membersApi.transfer(detail.id, password); onEnd('所有权已转移，请重新登录。'); } })}>转移所有权</button>}
      </div>}
    </div></Dialog>}
    {operation && <Dialog title={operation.title} busy={pending} onClose={() => setOperation(undefined)}><form className="form-stack" onSubmit={submit}>
      {operation.description && <p>{operation.description}</p>}
      {operation.field && <label>{operation.field === 'email' ? '工作邮箱' : operation.field === 'name' ? '显示名' : '当前密码'}<input name="value" type={operation.field === 'name' ? 'text' : operation.field} autoComplete={operation.field === 'password' ? 'current-password' : undefined} defaultValue={operation.value} required /></label>}
      <p role="status" className="field-error">{error}</p><div className="platform-actions"><button type="button" className="secondary-button" disabled={pending} onClick={() => setOperation(undefined)}>取消</button><Button type="submit" disabled={pending}>{pending ? '处理中…' : '确认'}</Button></div>
    </form></Dialog>}
    {link && !operation && <Dialog title="行动链接" onClose={() => setLink(undefined)}><div className="form-stack"><label>复制并通过可信渠道交付<input value={link.action_url} readOnly onFocus={(event) => event.currentTarget.select()} /></label><p className="muted">有效期至 {date(link.expires_at)}</p></div></Dialog>}
  </section>;
}

import { useEffect, useState } from 'react';
import type { FormEvent } from 'react';
import { accountApi, roleNames } from '@/api/account';
import type { Account, LoginSession } from '@/api/account';
import { clearSession, platformMessage } from '@/api/platform';
import { Button } from '@/components/ui/button';

const tabs = [['overview', '概览'], ['profile', '资料'], ['security', '安全']] as const;
const dates = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'short', timeStyle: 'short' });

export function SettingsPage({ account, onUpdate, onEnd }: { account: Account; onUpdate: (account: Account) => void; onEnd: (notice: string) => void }) {
  const [tab, setTab] = useState<(typeof tabs)[number][0]>('overview');
  const [sessions, setSessions] = useState<LoginSession[]>([]);
  const [cursor, setCursor] = useState('');
  const [sessionError, setSessionError] = useState('');
  const [loading, setLoading] = useState(false);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  const [pending, setPending] = useState(false);

  async function loadSessions(next = '') {
    setLoading(true);
    setSessionError('');
    try {
      const page = await accountApi.sessions(next);
      setSessions((current) => next ? [...current, ...page.items] : page.items);
      setCursor(page.next_cursor);
    } catch (failure) {
      setSessionError(platformMessage(failure));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => { if (tab === 'security') void loadSessions(); }, [tab]);

  function show(next: typeof tab) {
    setMessage('');
    setError('');
    setTab(next);
  }

  async function act(operation: () => Promise<void>) {
    if (pending) return;
    setPending(true);
    setError('');
    setMessage('');
    try { await operation(); }
    catch (failure) { setError(platformMessage(failure)); }
    finally { setPending(false); }
  }

  function saveProfile(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    void act(async () => {
      onUpdate(await accountApi.updateProfile(String(form.get('name'))));
      setMessage('资料已保存。');
    });
  }

  function savePassword(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    if (form.get('next') !== form.get('confirm')) {
      setError('两次输入的新密码不一致。');
      return;
    }
    void act(async () => {
      await accountApi.updatePassword(String(form.get('current')), String(form.get('next')));
      onEnd('密码已修改，请重新登录。');
    });
  }

  function revoke(session: LoginSession) {
    void act(async () => {
      await accountApi.revoke(session.id);
      if (session.current) {
        clearSession();
        onEnd('当前会话已撤销。');
      } else {
        await loadSessions();
        setMessage('会话已撤销。');
      }
    });
  }

  return (
    <div className="form-stack">
      <section className="platform-card identity-card" aria-label="账户资料">
        <span className="identity-avatar" aria-hidden="true">{Array.from(account.display_name)[0]}</span>
        <div><div className="identity-name"><h1>{account.display_name}</h1><span className="role-tag">{roleNames[account.role]}</span></div><p className="muted">{account.email}</p></div>
        <div className="platform-actions">
          <button className="secondary-button" onClick={() => show('profile')} disabled={pending}>编辑资料</button>
          <button className="secondary-button" disabled={pending} onClick={() => void act(async () => { await accountApi.logout(); onEnd('已退出登录。'); })}>退出登录</button>
        </div>
      </section>
      <nav className="platform-tabs" aria-label="账户设置">
        {tabs.map(([key, title]) => <button key={key} aria-current={tab === key ? 'page' : undefined} onClick={() => show(key)} disabled={pending}>{title}</button>)}
      </nav>
      {tab === 'overview' && <section className="platform-card form-stack"><h2>账户概览</h2><dl className="record-grid"><div><dt>角色</dt><dd>{roleNames[account.role]}</dd></div><div><dt>登录邮箱</dt><dd>{account.email}</dd></div></dl></section>}
      {tab === 'profile' && <div className="settings-grid">
        <form className="platform-card form-stack" onSubmit={saveProfile}>
          <label>显示名<input name="name" defaultValue={account.display_name} required maxLength={160} /></label>
          <label>登录邮箱<input value={account.email} readOnly /></label>
          <div><Button type="submit" disabled={pending}>保存资料</Button></div>
        </form>
        <section className="platform-card form-stack"><h2>头像</h2><span className="identity-avatar" aria-hidden="true">{Array.from(account.display_name)[0]}</span><p className="muted">当前使用显示名首字。</p></section>
      </div>}
      {tab === 'security' && <div className="settings-grid">
        <form className="platform-card form-stack" onSubmit={savePassword}>
          <div><h2>修改密码</h2><p className="muted">修改后，所有设备需重新登录。</p></div>
          <label>当前密码<input type="password" name="current" autoComplete="current-password" required /></label>
          <label>新密码<input type="password" name="next" autoComplete="new-password" required /></label>
          <label>确认新密码<input type="password" name="confirm" autoComplete="new-password" required /></label>
          <div><Button type="submit" disabled={pending}>修改密码</Button></div>
        </form>
        <section className="platform-card form-stack" aria-busy={loading}>
          <h2>登录会话</h2>
          {loading && <p role="status" className="muted">正在读取会话…</p>}
          {sessionError && <div className="platform-row"><p role="status" className="field-error">{sessionError}</p><button className="secondary-button" onClick={() => void loadSessions()}>重试</button></div>}
          {!loading && !sessionError && sessions.length === 0 && <p className="muted">暂无有效会话。</p>}
          {sessions.length > 0 && <ul className="session-list">
            {sessions.map((session) => <li className="platform-row" key={session.id}>
              <div><strong>{session.current ? '当前会话' : '其他设备'}</strong><p className="muted">最近访问 {dates.format(new Date(session.last_seen_at))}</p></div>
              <button className="secondary-button" disabled={pending} onClick={() => revoke(session)} aria-label={session.current ? '撤销当前会话' : `撤销会话 ${dates.format(new Date(session.created_at))}`}>撤销</button>
            </li>)}
          </ul>}
          {cursor && <button className="secondary-button" disabled={loading} onClick={() => void loadSessions(cursor)}>加载更多</button>}
        </section>
      </div>}
      <p role="status" className={error ? 'field-error' : 'muted'}>{error || message}</p>
    </div>
  );
}

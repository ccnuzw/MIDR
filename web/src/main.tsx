import { useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { accountApi, roleNames } from '@/api/account';
import type { Account } from '@/api/account';
import type { MouseEvent } from 'react';
import { PlatformError, platformMessage } from '@/api/platform';
import { Button } from '@/components/ui/button';
import { LoginPage } from '@/pages/login/login';
import { ActionLinkPage } from '@/pages/login/action-link';
import { SettingsPage } from '@/pages/settings/settings';
import { MembersPage } from '@/pages/admin/members';
import { AuditPage } from '@/pages/admin/audit';
import { ModelsPage } from '@/pages/admin/models';
import { RunsPage } from '@/pages/admin/runs';
import { MediaPage } from '@/pages/media/media';
import { Conversation } from '@/pages/agent/conversation';
import { useConversation } from '@/pages/agent/use-conversation';
import { useXiaolingWindows } from '@/pages/agent/windows';
import './styles.css';

type Readiness = { status: 'ok' | 'unavailable'; services: Record<string, string> };

const actionPath = ['/accept-invitation', '/reset-password'].includes(location.pathname) ? location.pathname : '';
const actionToken = actionPath ? new URLSearchParams(location.hash.slice(1)).get('token') ?? '' : '';
if (actionPath && location.hash) history.replaceState(null, '', actionPath);

function ServiceStatus() {
  const [attempt, setAttempt] = useState(0);
  const [result, setResult] = useState<Readiness>();
  const [error, setError] = useState(false);
  const pending = !result && !error;

  useEffect(() => {
    const controller = new AbortController();
    fetch('/api/readyz', { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(8000)]) })
      .then(async (response) => {
        if (!response.ok && response.status !== 503) throw new Error('Readiness request failed');
        setResult(await response.json() as Readiness);
      })
      .catch(() => {
        if (!controller.signal.aborted) setError(true);
      });
    return () => controller.abort();
  }, [attempt]);

  return (
    <main className="mx-auto max-w-xl px-6 py-16 sm:py-24">
      <header className="mb-10">
        <h1 className="text-5xl font-semibold tracking-tight">MIDR</h1>
      </header>
      <section className="rounded-xl border border-border bg-card p-5 sm:p-6" aria-labelledby="service-title">
        <h2 id="service-title" className="text-lg font-semibold">服务状态</h2>
        <p role="status" className="mt-2 text-sm text-muted-foreground">
          {pending ? '正在检查连接…' : error ? '无法连接 API' : result?.status === 'ok' ? '服务就绪' : '部分服务未就绪'}
        </p>
        {result && (
          <dl className="mt-5 divide-y divide-border border-y border-border text-sm">
            {Object.entries(result.services).sort().map(([name, state]) => (
              <div className="flex justify-between gap-4 py-3" key={name}>
                <dt>{name}</dt>
                <dd>{state === 'ok' ? '正常' : '不可用'}</dd>
              </div>
            ))}
          </dl>
        )}
        <Button className="mt-5" disabled={pending} onClick={() => {
          setError(false);
          setResult(undefined);
          setAttempt((value) => value + 1);
        }}>刷新状态</Button>
      </section>
      <a className="mt-4 inline-block underline" href="/">返回工作区</a>
    </main>
  );
}

function App() {
  const [account, setAccount] = useState<Account | null>();
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [attempt, setAttempt] = useState(0);
  const statusPage = location.pathname === '/status';

  useEffect(() => {
    if (statusPage || actionPath) return;
    let active = true;
    accountApi.current().then((result) => {
      if (active) setAccount(result);
    }).catch((failure: unknown) => {
      if (!active) return;
      if (failure instanceof PlatformError && failure.code === 'UNAUTHENTICATED') setAccount(null);
      else setError(platformMessage(failure));
    });
    return () => { active = false; };
  }, [attempt, statusPage]);

  useEffect(() => {
    const end = () => endSession('会话已结束，请重新登录。');
    window.addEventListener('midr-session-ended', end);
    return () => window.removeEventListener('midr-session-ended', end);
  }, []);

  function endSession(message: string) {
    history.replaceState(null, '', '/login');
    setNotice(message);
    setAccount(null);
  }

  function login(result: Account) {
    if (location.pathname === '/login') history.replaceState(null, '', '/');
    setNotice('');
    setAccount(result);
  }

  if (statusPage) return <ServiceStatus />;
  if (actionPath) return <ActionLinkPage reset={actionPath === '/reset-password'} token={actionToken} />;
  if (error) return <main className="auth-main"><div role="alert">{error} <Button onClick={() => { setError(''); setAttempt(attempt + 1); }}>重试</Button></div></main>;
  if (account === undefined) return <main className="auth-main"><p role="status">正在检查登录状态…</p></main>;
  if (account === null) return <LoginPage onLogin={login} notice={notice} />;
  return <Workspace key={account.id} account={account} onUpdate={setAccount} onEnd={endSession} />;
}

const basePages = [['/', '个人设置'], ['/agent', '小灵会话'], ['/media', '媒体资产']] as const;
const adminPages = [['/admin/members', '成员管理'], ['/admin/audit', '审计记录'], ['/admin/models', '模型渠道'], ['/admin/adapters', '适配器'], ['/admin/agent/runs', '运行记录']] as const;

function Workspace({ account, onUpdate, onEnd }: { account: Account; onUpdate: (account: Account) => void; onEnd: (message: string) => void }) {
  const [theme, setTheme] = useState(() => localStorage.getItem('midr-theme') === 'light' ? 'light' : 'dark');
  const [path, setPath] = useState(location.pathname);
  const conversation = useConversation();
  const windows = useXiaolingWindows(conversation);

  useEffect(() => {
    const restore = () => setPath(location.pathname);
    window.addEventListener('popstate', restore);
    return () => window.removeEventListener('popstate', restore);
  }, []);

  function navigate(event: MouseEvent<HTMLAnchorElement>, target: string) {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    if (path === target) return;
    history.pushState(null, '', target);
    setPath(target);
    if (target === '/agent' && !conversation.models.length) void conversation.refresh();
  }

  function toggleTheme() {
    const next = theme === 'dark' ? 'light' : 'dark';
    setTheme(next);
    localStorage.setItem('midr-theme', next);
  }

  const canAdmin = account.role !== 'member';
  const owner = account.role === 'owner';
  const pages = canAdmin ? [...basePages, ...adminPages] : basePages;
  function content() {
    if (path.startsWith('/admin/') && !canAdmin) return <p role="alert" className="field-error">当前角色无法访问管理后台。</p>;
    switch (path) {
      case '/admin/members': return <MembersPage account={account} onEnd={onEnd} />;
      case '/admin/audit': return <AuditPage />;
      case '/admin/models': return <ModelsPage key="models" owner={owner} />;
      case '/admin/adapters': return <ModelsPage key="adapters" owner={owner} catalog />;
      case '/admin/agent/runs': return <RunsPage />;
      case '/media': return <MediaPage />;
      case '/agent': return <section className="agent-page form-stack"><h1 className="page-title">小灵会话</h1><Conversation controller={conversation} /></section>;
      default: return <SettingsPage account={account} onUpdate={onUpdate} onEnd={onEnd} />;
    }
  }
  return (
    <div className="platform-shell" data-theme={theme} data-assistant={windows.mode}>
      <header className="platform-bar">
        <a className="platform-brand" href="/" onClick={(event) => navigate(event, '/')}><span aria-hidden="true">M</span> MIDR</a>
        <div className="platform-actions">
          <a className="status-link" href="/status">服务状态</a>
          <button className="icon-button" type="button" onClick={toggleTheme} aria-label={theme === 'dark' ? '切换到浅色主题' : '切换到深色主题'}>{theme === 'dark' ? '☀' : '☾'}</button>
          <span className="role-tag">{roleNames[account.role]}</span>
          {windows.toolbar}
        </div>
      </header>
      {windows.layout(<>
        <nav className="platform-tabs workspace-nav" aria-label="工作区">
          {pages.map(([target, title]) => <a key={target} href={target} aria-current={path === target ? 'page' : undefined} onClick={(event) => navigate(event, target)}>{title}</a>)}
        </nav>
        <main className="platform-main">{content()}</main>
      </>)}
    </div>
  );
}

const root = document.getElementById('root');
if (root) createRoot(root).render(<App />);

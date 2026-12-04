import { useEffect, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { accountApi } from '@/api/account';
import type { Account } from '@/api/account';
import { platformMessage } from '@/api/platform';
import { Button } from '@/components/ui/button';

export function LoginPage({ onLogin, notice }: { onLogin: (account: Account) => void; notice: string }) {
  const [open, setOpen] = useState(Boolean(notice) || location.pathname === '/login');
  const [visible, setVisible] = useState(false);
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState('');
  const emailField = useRef<HTMLInputElement>(null);
  const opener = useRef<HTMLButtonElement>(null);
  const restoreFocus = useRef(false);

  useEffect(() => {
    if (open) emailField.current?.focus();
    else if (restoreFocus.current) opener.current?.focus();
  }, [open]);

  function close() {
    if (pending) return;
    restoreFocus.current = true;
    setVisible(false);
    setMessage('');
    setOpen(false);
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending) return;
    const fields = new FormData(event.currentTarget);
    setPending(true);
    setMessage('');
    try {
      onLogin(await accountApi.login(String(fields.get('email')), String(fields.get('password'))));
    } catch (error) {
      setMessage(platformMessage(error));
    } finally {
      setPending(false);
    }
  }

  return (
    <div className="auth-shell">
      <header className="auth-bar">
        <span className="platform-brand"><span aria-hidden="true">M</span> MIDR</span>
        <a href="/status">服务状态</a>
      </header>
      <main className="auth-main">
        <section className="auth-stage" data-open={open}>
          <h1>进入你的<em>工作区</em></h1>
          {open ? (
            <section className="auth-card" aria-labelledby="login-title" onKeyDown={(event) => { if (event.key === 'Escape') close(); }}>
              <div className="platform-row">
                <h2 id="login-title">登录</h2>
                <button className="icon-button" type="button" onClick={close} disabled={pending} aria-label="收起登录表单">×</button>
              </div>
              <form className="form-stack" onSubmit={submit} aria-busy={pending}>
                <label><span className="sr-only">工作邮箱</span><input ref={emailField} name="email" type="email" autoComplete="username" placeholder="工作邮箱" required /></label>
                <div className="secret-field">
                  <label><span className="sr-only">密码</span><input name="password" type={visible ? 'text' : 'password'} autoComplete="current-password" placeholder="密码" maxLength={256} aria-describedby="login-feedback" required /></label>
                  <button type="button" aria-label="显示密码" aria-pressed={visible} onClick={() => setVisible(!visible)}>{visible ? '隐藏' : '显示'}</button>
                </div>
                <p id="login-feedback" className={message ? 'field-error' : 'muted'} role="status">{message || notice}</p>
                <Button type="submit" disabled={pending}>{pending ? '登录中…' : '登录 →'}</Button>
              </form>
            </section>
          ) : (
            <div className="auth-dock"><span>登录组织工作区</span><Button ref={opener} onClick={() => setOpen(true)}>进入工作区 →</Button></div>
          )}
        </section>
      </main>
    </div>
  );
}

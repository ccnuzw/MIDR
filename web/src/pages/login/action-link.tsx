import { useState } from 'react';
import type { FormEvent } from 'react';
import { membersApi } from '@/api/members';
import { clearSession, platformMessage } from '@/api/platform';
import { Button } from '@/components/ui/button';

export function ActionLinkPage({ reset, token }: { reset: boolean; token: string }) {
  const [status, setStatus] = useState<'idle' | 'busy' | 'done'>('idle');
  const [error, setError] = useState('');
  const title = reset ? '重置密码' : '接受邀请';

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (status !== 'idle') return;
    const values = new FormData(event.currentTarget);
    const password = String(values.get('password'));
    if (Array.from(password).length < 15 || Array.from(password).length > 128) { setError('密码需为 15–128 个字符。'); return; }
    if (password !== values.get('confirm')) { setError('两次输入的密码不一致。'); return; }
    setError('');
    setStatus('busy');
    try {
      await membersApi.consume(reset, token, String(values.get('name') ?? ''), password);
      clearSession();
      setStatus('done');
    } catch (failure) {
      setError(platformMessage(failure));
      setStatus('idle');
    }
  }

  return <div className="auth-shell">
    <header className="auth-bar"><a className="platform-brand" href="/"><span aria-hidden="true">M</span> MIDR</a></header>
    <main className="auth-main"><section className="auth-card form-stack">
      <h1 className="text-xl font-semibold">{title}</h1>
      {!token && <p role="alert" className="field-error">此链接已失效，请联系管理员重新签发。</p>}
      {status === 'done' && <p role="status">{reset ? '密码已重置。' : '账户已开通。'} <a className="underline" href="/login">前往登录</a></p>}
      {token && status !== 'done' && <form className="form-stack" onSubmit={submit} aria-busy={status === 'busy'}>
        {!reset && <label>显示名<input name="name" autoComplete="name" required maxLength={160} /></label>}
        <label>新密码<input name="password" type="password" autoComplete="new-password" required /></label>
        <label>确认密码<input name="confirm" type="password" autoComplete="new-password" required /></label>
        <p role="status" className="field-error">{error}</p>
        <Button type="submit" disabled={status === 'busy'}>{status === 'busy' ? '提交中…' : title}</Button>
      </form>}
    </section></main>
  </div>;
}

import { useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { Button } from '@/components/ui/button';
import './styles.css';

type Readiness = { status: 'ok' | 'unavailable'; services: Record<string, string> };

function App() {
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
    </main>
  );
}

const root = document.getElementById('root');
if (root) createRoot(root).render(<App />);

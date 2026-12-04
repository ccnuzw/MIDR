import { useEffect, useRef } from 'react';
import type { AgentEvent } from '@/api/agent';
import { PlatformError, platformMessage } from '@/api/platform';
import { Button } from '@/components/ui/button';
import type { ConversationController } from './use-conversation';

export function XiaolingMark() {
  return <span className="xiaoling-mark" aria-hidden="true"><span>✦</span></span>;
}

function eventContent(event: AgentEvent) {
  switch (event.type) {
    case 'run.queued': return <p className="xiaoling-user">{event.payload.message}</p>;
    case 'run.running': return <p className="muted">小灵开始处理</p>;
    case 'tool.completed': return <details className="xiaoling-tool"><summary>读取了服务状态</summary><ul>{Object.entries(event.payload.services ?? {}).map(([name, state]) => <li key={name}>{name} · {state === 'ok' ? '正常' : '不可用'}</li>)}</ul></details>;
    case 'run.succeeded': return <p className="xiaoling-reply">{event.payload.text}</p>;
    case 'run.cancelled': return <p className="muted">运行已取消</p>;
    case 'run.failed': {
      const code = event.payload.code ?? 'UNAVAILABLE';
      return <p className="field-error">{code === 'RUN_INTERRUPTED' ? '服务重启中断了这次运行。' : platformMessage(new PlatformError(code, 503))} ({code})</p>;
    }
    default: return null;
  }
}

export function Conversation({ controller, compact = false }: { controller: ConversationController; compact?: boolean }) {
  const discussion = useRef<HTMLDivElement>(null);
  const { activeRun, busy, model, selected, state } = controller;

  useEffect(() => {
    const container = discussion.current;
    if (container) container.scrollTop = container.scrollHeight;
  }, [selected, state.after]);

  return <div className={`xiaoling-conversation${compact ? ' compact' : ''}`}>
    <div className="xiaoling-switcher">
      <label><span className="sr-only">小灵会话</span><select value={selected} onChange={(event) => controller.select(event.target.value)} disabled={busy}>
        {!selected && <option value="">开始对话</option>}
        {controller.sessions.map((session) => <option key={session.id} value={session.id}>{session.title}</option>)}
      </select></label>
      <button className="icon-button" aria-label="新建会话" title="新建会话" disabled={busy} onClick={controller.create}>＋</button>
      {controller.cursor && <button className="icon-button" aria-label="加载更多会话" title="加载更多会话" disabled={busy} onClick={controller.more}>⋯</button>}
    </div>
    <div ref={discussion} className="xiaoling-discussion" role="log" aria-label="小灵运行历史" tabIndex={0}>
      {controller.loading && <p className="muted">正在加载会话…</p>}
      {!controller.loading && !state.events.length && <div className="xiaoling-welcome"><XiaolingMark /><h2>你好，我是小灵</h2><button className="secondary-button" onClick={() => controller.draft('检查当前服务状态')}>检查当前服务状态</button></div>}
      {state.events.map((event) => <div key={event.seq} className="xiaoling-event">{eventContent(event)}</div>)}
      {activeRun && <p className="muted" role="status">正在运行…</p>}
    </div>
    <form className="xiaoling-composer" onSubmit={(event) => { event.preventDefault(); controller.send(); }}>
      <label><span className="sr-only">小灵消息</span><textarea placeholder="给小灵发消息…" value={state.draft} onChange={(event) => controller.draft(event.target.value)} onKeyDown={(event) => {
        if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); controller.send(); }
      }} maxLength={16000} /></label>
      <div className="platform-row">
        <label><span className="sr-only">小灵模型</span><select value={model} onChange={(event) => controller.setModel(event.target.value)} disabled={busy || !controller.models.length}>
          {!controller.models.length && <option value="">暂未启用模型</option>}
          {controller.models.map((entry) => <option key={entry.alias} value={entry.alias}>{entry.label}</option>)}
        </select></label>
        {activeRun ? <Button disabled={busy} onClick={controller.cancel}>停止</Button> : <Button type="submit" disabled={busy || !model || !state.draft.trim() || Array.from(state.draft.trim()).length > 8000}>{busy ? '提交中…' : '发送 ↑'}</Button>}
      </div>
      {(controller.error || controller.pollError || !controller.models.length) && <div className="platform-row"><p role="status" className={controller.error || controller.pollError ? 'field-error' : 'muted'}>{controller.error || controller.pollError || '请让管理员启用文本模型。'}</p><button type="button" className="icon-button" aria-label="刷新小灵" title="刷新小灵" onClick={() => void controller.refresh()}>↻</button></div>}
    </form>
  </div>;
}

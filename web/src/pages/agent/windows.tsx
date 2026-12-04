import { useEffect, useRef, useState } from 'react';
import type { CSSProperties, PointerEvent, ReactNode } from 'react';
import { Conversation, XiaolingMark } from './conversation';
import type { ConversationController } from './use-conversation';

type Mode = 'closed' | 'drawer' | 'floating';
type Point = { left: number; top: number };

function limits() {
  const max = Math.max(0, Math.min(560, window.innerWidth - (window.innerWidth < 768 ? 112 : 480)));
  return { min: Math.min(window.innerWidth < 768 ? 180 : 320, max), max };
}

export function useXiaolingWindows(controller: ConversationController) {
  const [mode, setMode] = useState<Mode>('closed');
  const [width, setWidth] = useState(460);
  const [position, setPosition] = useState<Point>();
  const [, refresh] = useState(0);
  const trigger = useRef<HTMLButtonElement>(null);
  const switching = useRef<HTMLButtonElement>(null);
  const shouldFocus = useRef(false);
  const effective = Math.min(limits().max, Math.max(limits().min, width));

  function show(next: Mode) {
    shouldFocus.current = true;
    setMode(next);
  }

  useEffect(() => {
    if (!shouldFocus.current) return;
    shouldFocus.current = false;
    if (mode === 'closed') trigger.current?.focus();
    else switching.current?.focus();
  }, [mode]);

  useEffect(() => {
    const handleResize = () => { refresh((value) => value + 1); setPosition(undefined); };
    const keyboard = (event: KeyboardEvent) => {
      if (document.querySelector('dialog[open]')) return;
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'j' && !event.shiftKey && !event.altKey) {
        event.preventDefault(); show(mode === 'drawer' ? 'closed' : 'drawer');
      }
      if (event.key === 'Escape' && mode !== 'closed' && document.querySelector('.xiaoling-panel')?.contains(document.activeElement)) {
        if (controller.activeRun) controller.cancel();
        else show('closed');
      }
    };
    window.addEventListener('resize', handleResize);
    window.addEventListener('keydown', keyboard);
    return () => { window.removeEventListener('resize', handleResize); window.removeEventListener('keydown', keyboard); };
  }, [mode, controller.activeRun]);

  function resize(event: PointerEvent<HTMLElement>) {
    if (event.button !== 0) return;
    const handle = event.currentTarget;
    const initial = event.clientX;
    const start = effective;
    handle.setPointerCapture(event.pointerId);
    const move = (pointer: globalThis.PointerEvent) => setWidth(Math.max(limits().min, Math.min(limits().max, start + initial - pointer.clientX)));
    handle.addEventListener('pointermove', move);
    handle.addEventListener('lostpointercapture', () => handle.removeEventListener('pointermove', move), { once: true });
  }

  function drag(event: PointerEvent<HTMLElement>) {
    if (mode !== 'floating' || event.button !== 0 || window.innerWidth < 768 || (event.target as HTMLElement).closest('button')) return;
    const handle = event.currentTarget;
    const bounds = handle.parentElement?.getBoundingClientRect();
    if (!bounds) return;
    const startX = event.clientX - bounds.left;
    const startY = event.clientY - bounds.top;
    handle.setPointerCapture(event.pointerId);
    const move = (pointer: globalThis.PointerEvent) => setPosition({
      left: Math.max(8, Math.min(window.innerWidth - bounds.width - 8, pointer.clientX - startX)),
      top: Math.max(8, Math.min(window.innerHeight - bounds.height - 8, pointer.clientY - startY)),
    });
    handle.addEventListener('pointermove', move);
    handle.addEventListener('lostpointercapture', () => handle.removeEventListener('pointermove', move), { once: true });
  }

  const toolbar = <>
    <button ref={trigger} className="xiaoling-trigger" type="button" aria-expanded={mode !== 'closed'} aria-label="小灵助手" onClick={() => show(mode === 'closed' ? 'drawer' : 'closed')}><XiaolingMark /><span>小灵</span></button>
    {mode === 'closed' && <button className="xiaoling-fab" aria-label="打开小灵悬浮窗" title="打开小灵悬浮窗" onClick={() => show('floating')}><XiaolingMark />{controller.activeRun && <span className="xiaoling-live" />}</button>}
  </>;

  function layout(main: ReactNode) {
    const drawer = mode === 'drawer';
    const panel = mode === 'closed' ? null : <aside className={`xiaoling-panel ${mode}`} aria-label={drawer ? '小灵侧滑抽屉' : '小灵悬浮窗'} style={(drawer ? { width: effective } : position ? { ...position, right: 'auto', bottom: 'auto' } : undefined) as CSSProperties | undefined}>
      {drawer && <div className="xiaoling-resizer" role="separator" aria-label="调整小灵抽屉宽度" aria-orientation="vertical" aria-valuemin={limits().min} aria-valuemax={limits().max} aria-valuenow={effective} tabIndex={0} onPointerDown={resize} onDoubleClick={() => setWidth(460)} onKeyDown={(event) => {
        if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') { event.preventDefault(); setWidth(Math.min(limits().max, Math.max(limits().min, effective + (event.key === 'ArrowLeft' ? 16 : -16)))); }
      }} />}
      <header className="xiaoling-heading" onPointerDown={drag}><span><XiaolingMark /> 小灵</span><div className="platform-actions">
        <button ref={switching} className="icon-button" aria-label={drawer ? '切换为悬浮窗' : '切换为侧滑抽屉'} title={drawer ? '切换为悬浮窗' : '切换为侧滑抽屉'} onClick={() => show(drawer ? 'floating' : 'drawer')}>{drawer ? '↗' : '⇥'}</button>
        <button className="icon-button" aria-label="收起小灵" title="收起小灵" onClick={() => show('closed')}>×</button>
      </div></header>
      <Conversation controller={controller} compact />
    </aside>;
    return <div className="workspace-layout"><div className="workspace-content">{main}</div>{panel}</div>;
  }

  return { toolbar, layout, mode };
}

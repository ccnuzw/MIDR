import { useEffect, useMemo, useRef, useState } from 'react';
import { agentApi } from '@/api/agent';
import type { AgentEvent, AgentSession, RunState } from '@/api/agent';
import { modelsApi } from '@/api/models';
import type { ModelOption } from '@/api/models';
import { platformMessage } from '@/api/platform';

type Conversation = { events: AgentEvent[]; after: number; draft: string; model: string; accepted?: { id: string; state: RunState } };
const empty: Conversation = { events: [], after: 0, draft: '', model: '' };

export function useConversation() {
  const [sessions, setSessions] = useState<AgentSession[]>([]);
  const [models, setModels] = useState<ModelOption[]>([]);
  const [cursor, setCursor] = useState('');
  const [selected, setSelected] = useState('');
  const [conversations, setConversations] = useState<Record<string, Conversation>>({});
  const [error, setError] = useState('');
  const [pollError, setPollError] = useState('');
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const [poll, setPoll] = useState(0);
  const lock = useRef(false);
  const state = conversations[selected] ?? empty;
  const pendingKeys = useRef<Record<string, { key: string; message: string; model: string }>>({});

  function change(id: string, modify: (previous: Conversation) => Conversation) {
    setConversations((previous) => ({ ...previous, [id]: modify(previous[id] ?? empty) }));
  }

  async function refresh() {
    setLoading(true);
    setError('');
    try {
      const [list, available] = await Promise.all([agentApi.sessions(), modelsApi.options()]);
      setSessions(list.items);
      setCursor(list.next_cursor);
      setModels(available.items);
      setSelected((current) => current || list.items[0]?.id || '');
      setPoll((value) => value + 1);
    } catch (failure) { setError(platformMessage(failure)); }
    finally { setLoading(false); }
  }

  useEffect(() => { void refresh(); }, []);

  useEffect(() => {
    if (!selected) return;
    const controller = new AbortController();
    let last = state.after;
    let timer: number | undefined;
    async function read() {
      try {
        const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(10000)]);
        const response = await agentApi.events(selected, last, signal);
        if (controller.signal.aborted) return;
        last = response.next_after;
        setPollError('');
        if (response.items.length) change(selected, (previous) => ({
          ...previous,
          after: Math.max(previous.after, response.next_after),
          events: [...previous.events, ...response.items.filter((event) => event.seq > previous.after)],
        }));
        timer = window.setTimeout(read, response.items.length === 100 ? 0 : 2000);
      } catch (failure) {
        if (controller.signal.aborted) return;
        setPollError(platformMessage(failure));
        timer = window.setTimeout(read, 2000);
      }
    }
    void read();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [selected, poll]);

  async function action(work: () => Promise<void>) {
    if (lock.current) return;
    lock.current = true;
    setBusy(true);
    setError('');
    try { await work(); }
    catch (failure) { setError(platformMessage(failure)); }
    finally { lock.current = false; setBusy(false); }
  }

  function select(id: string) {
    setError('');
    setPollError('');
    setSelected(id);
  }

  const model = models.some((item) => item.alias === state.model) ? state.model : models[0]?.alias ?? '';
  const activeRun = useMemo(() => {
    const recent = [...state.events].reverse().find((event) => event.type.startsWith('run.'));
    if (state.accepted && !state.events.some((event) => event.run_id === state.accepted?.id)) {
      return state.accepted.state === 'queued' || state.accepted.state === 'running' ? state.accepted.id : '';
    }
    return recent && (recent.type === 'run.queued' || recent.type === 'run.running') ? recent.run_id : '';
  }, [state.events, state.accepted]);

  function send() {
    const message = state.draft.trim();
    if (!model || !message || Array.from(message).length > 8000 || activeRun) return;
    void action(async () => {
      let id = selected;
      if (!id) {
        const title = Array.from(message).slice(0, 36).join('');
        const session = await agentApi.create(title);
        id = session.id;
        change(id, () => ({ ...empty, draft: message, model }));
        setSessions((previous) => [session, ...previous]);
        setSelected(id);
      }
      let pending = pendingKeys.current[id];
      if (!pending || pending.message !== message || pending.model !== model) {
        pending = { key: globalThis.crypto.randomUUID(), message, model };
        pendingKeys.current[id] = pending;
      }
      const run = await agentApi.run(id, pending.key, model, message);
      delete pendingKeys.current[id];
      change(id, (previous) => ({ ...previous, draft: previous.draft.trim() === message ? '' : previous.draft, accepted: run }));
      if (!selected) change('', () => empty);
      setPoll((value) => value + 1);
    });
  }

  return {
    sessions, selected, select, cursor, models, model, state, busy, loading, error, pollError, activeRun, refresh, send,
    draft: (draft: string) => change(selected, (previous) => ({ ...previous, draft })),
    setModel: (value: string) => change(selected, (previous) => ({ ...previous, model: value })),
    create: () => void action(async () => {
      const session = await agentApi.create('新会话');
      setSessions((previous) => [session, ...previous]);
      select(session.id);
    }),
    more: () => void action(async () => {
      const next = await agentApi.sessions(cursor);
      setSessions((previous) => [...previous, ...next.items.filter((item) => !previous.some((session) => session.id === item.id))]);
      setCursor(next.next_cursor);
    }),
    cancel: () => { if (activeRun) void action(async () => { await agentApi.cancel(activeRun); setPoll((value) => value + 1); }); },
  };
}

export type ConversationController = ReturnType<typeof useConversation>;

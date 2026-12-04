import { useEffect, useRef, useState } from 'react';
import { platformMessage } from '@/api/platform';
import type { ListPage } from '@/api/members';

export function usePaged<Item>(fetchPage: (input: Record<string, string>) => Promise<ListPage<Item>>, filters: Record<string, string>) {
  const [items, setItems] = useState<Item[]>([]);
  const [cursor, setCursor] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const generation = useRef(0);

  async function load(next = '') {
    const request = ++generation.current;
    setBusy(true);
    setError('');
    if (!next) { setItems([]); setCursor(''); }
    try {
      const response = await fetchPage({ ...filters, cursor: next });
      if (request !== generation.current) return;
      setItems((previous) => next ? [...previous, ...response.items] : response.items);
      setCursor(response.next_cursor);
    } catch (failure) {
      if (request === generation.current) setError(platformMessage(failure));
    } finally {
      if (request === generation.current) setBusy(false);
    }
  }

  useEffect(() => {
    void load();
    return () => { generation.current++; };
  }, [filters, fetchPage]);

  return { items, cursor, busy, error, load };
}

import { useCallback, useEffect, useRef, useState } from 'react';
import { demoSnapshot } from './data';
import type { PipelineDraft, Snapshot } from './types';

export type ConnectionState = 'connecting' | 'connected' | 'offline';

async function responseError(response: Response) {
  const text = await response.text();
  try {
    const payload = JSON.parse(text) as { error?: string };
    return payload.error ?? `API ${response.status}`;
  } catch {
    return text || `API ${response.status}`;
  }
}

export function useLakeview() {
  const [snapshot, setSnapshot] = useState<Snapshot>(demoSnapshot);
  const [connection, setConnection] = useState<ConnectionState>('connecting');
  const [lastUpdated, setLastUpdated] = useState(new Date());
  const mounted = useRef(true);

  const refresh = useCallback(async () => {
    try {
      const response = await fetch('/api/v1/overview', { signal: AbortSignal.timeout(4000) });
      if (!response.ok) throw new Error(`API ${response.status}`);
      const next = await response.json() as Snapshot;
      if (!mounted.current) return;
      setSnapshot(next);
      setConnection('connected');
      setLastUpdated(new Date());
    } catch {
      if (mounted.current) setConnection('offline');
    }
  }, []);

  useEffect(() => {
    mounted.current = true;
    void refresh();
    const stream = new EventSource('/api/v1/stream');
    stream.addEventListener('snapshot', (message) => {
      if (!mounted.current) return;
      setSnapshot(JSON.parse((message as MessageEvent).data) as Snapshot);
      setConnection('connected');
      setLastUpdated(new Date());
    });
    stream.onerror = () => {
      if (mounted.current) setConnection('offline');
    };
    const timer = window.setInterval(() => void refresh(), 30000);
    return () => {
      mounted.current = false;
      stream.close();
      window.clearInterval(timer);
    };
  }, [refresh]);

  const createPipeline = useCallback(async (draft: PipelineDraft) => {
    const response = await fetch('/api/v1/pipelines', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(draft),
    });
    if (!response.ok) throw new Error(await responseError(response));
    const next = await response.json() as Snapshot;
    setSnapshot(next);
    setLastUpdated(new Date());
  }, []);

  const setPipelineStatus = useCallback(async (id: string, action: 'pause' | 'resume') => {
    const response = await fetch(`/api/v1/pipelines/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action }),
    });
    if (!response.ok) throw new Error(await responseError(response));
    setSnapshot(await response.json() as Snapshot);
  }, []);

  return { snapshot, connection, lastUpdated, refresh, createPipeline, setPipelineStatus };
}

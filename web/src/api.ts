import { useCallback, useEffect, useRef, useState } from 'react';
import type { FederationPlan, FederationPlanDraft, GeneratorConfig, GeneratorFault, GeneratorScenario, PipelineDraft, Snapshot } from './types';
import { normalizeSnapshot } from './snapshotCompatibility';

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

async function requestSnapshot(input: string, init?: RequestInit) {
  const response = await fetch(input, { ...init, signal: AbortSignal.timeout(5000) });
  if (!response.ok) throw new Error(await responseError(response));
  return await response.json() as Snapshot;
}

export function useLakeview() {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [connection, setConnection] = useState<ConnectionState>('connecting');
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);
  const mounted = useRef(true);
  const lastSampleId = useRef(0);

  const acceptSnapshot = useCallback((next: Snapshot) => {
    const current = normalizeSnapshot(next);
    if (!mounted.current || current.sampleId < lastSampleId.current) return;
    setConnection('connected');
    if (current.sampleId === lastSampleId.current) return;
    lastSampleId.current = current.sampleId;
    setSnapshot(current);
    setLastUpdated(new Date());
  }, []);

  const refresh = useCallback(async () => {
    try {
      acceptSnapshot(await requestSnapshot('/api/v1/overview'));
    } catch {
      if (mounted.current) setConnection('offline');
    }
  }, [acceptSnapshot]);

  useEffect(() => {
    mounted.current = true;
    void refresh();
    const stream = new EventSource('/api/v1/stream');
    stream.onopen = () => {
      if (mounted.current) setConnection('connected');
    };
    stream.addEventListener('snapshot', (message) => {
      try {
        acceptSnapshot(JSON.parse((message as MessageEvent).data) as Snapshot);
      } catch {
        if (mounted.current) setConnection('offline');
      }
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
  }, [acceptSnapshot, refresh]);

  const mutate = useCallback(async (input: string, init?: RequestInit) => {
    const next = await requestSnapshot(input, init);
    acceptSnapshot(next);
  }, [acceptSnapshot]);

  const createPipeline = useCallback(async (draft: PipelineDraft) => {
    await mutate('/api/v1/pipelines', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(draft),
    });
  }, [mutate]);

  const setPipelineStatus = useCallback(async (id: string, action: 'pause' | 'resume') => {
    await mutate(`/api/v1/pipelines/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action }),
    });
  }, [mutate]);

  const setGeneratorConfig = useCallback(async (config: GeneratorConfig) => {
    await mutate('/api/v1/generator', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(config),
    });
  }, [mutate]);

  const setGeneratorScenario = useCallback(async (scenario: Exclude<GeneratorScenario, 'custom'>) => {
    await mutate('/api/v1/generator/scenario', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ scenario }),
    });
  }, [mutate]);

  const setGeneratorFault = useCallback(async (fault: GeneratorFault, active: boolean) => {
    await mutate('/api/v1/generator/faults', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ...fault, active }),
    });
  }, [mutate]);

  const clearGeneratorFaults = useCallback(async () => {
    await mutate('/api/v1/generator/faults', { method: 'DELETE' });
  }, [mutate]);

  const previewFederationPlan = useCallback(async (draft: FederationPlanDraft) => {
    const response = await fetch('/api/v1/federation/plans/preview', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(draft),
      signal: AbortSignal.timeout(5000),
    });
    if (!response.ok) throw new Error(await responseError(response));
    return await response.json() as FederationPlan;
  }, []);

  const saveFederationPlan = useCallback(async (draft: FederationPlanDraft) => {
    await mutate('/api/v1/federation/plans', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(draft),
    });
  }, [mutate]);

  const deleteFederationPlan = useCallback(async (id: string) => {
    await mutate(`/api/v1/federation/plans/${encodeURIComponent(id)}`, { method: 'DELETE' });
  }, [mutate]);

  return {
    snapshot,
    connection,
    lastUpdated,
    refresh,
    createPipeline,
    setPipelineStatus,
    setGeneratorConfig,
    setGeneratorScenario,
    setGeneratorFault,
    clearGeneratorFaults,
    previewFederationPlan,
    saveFederationPlan,
    deleteFederationPlan,
  };
}

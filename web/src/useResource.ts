import { useCallback, useEffect, useRef, useState } from 'react';
import type { Collection, DataState, EvidenceMeta } from './types.ts';

export interface ResourceClassification<T> {
  state: DataState;
  data: T[] | null;
  reason: string;
  evidence?: EvidenceMeta;
  observedAt?: string | null;
}

export interface ResourceResult<T> {
  data: T[] | null;
  state: DataState;
  reason: string;
  evidence?: EvidenceMeta;
  reload: () => Promise<void>;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isCollectionEnvelope(value: unknown): value is Collection<unknown> {
  return isRecord(value) && typeof value.state === 'string' && 'items' in value;
}

const STATES: DataState[] = ['collected', 'not-collected', 'not-connected', 'permission-denied', 'empty', 'collection-failed'];

function normalizeState(value: unknown): DataState | null {
  return typeof value === 'string' && (STATES as string[]).includes(value) ? value as DataState : null;
}

/**
 * 把 HTTP 结果映射为六种数据状态：
 * 404 → 未接入，401/403 → 权限受限，5xx/网络错误 → 采集失败，
 * 空数组 → 空集合，正常 → 已采集。
 * 后端若返回 Collection[T] 外壳，则尊重其自带的 state/reason/evidence。
 */
export function classifyResourceResult<T>(status: number | null, payload: unknown): ResourceClassification<T> {
  if (status === null || status === 0) {
    return { state: 'collection-failed', data: null, reason: '请求未完成 · 网络或控制面不可达' };
  }
  if (status === 404) {
    return { state: 'not-connected', data: null, reason: '接口尚未接入或尚未部署' };
  }
  if (status === 401 || status === 403) {
    return { state: 'permission-denied', data: null, reason: `当前身份无权读取该数据（HTTP ${status}）` };
  }
  if (status >= 500) {
    return { state: 'collection-failed', data: null, reason: `采集服务返回 HTTP ${status}` };
  }
  if (status < 200 || status >= 300) {
    return { state: 'collection-failed', data: null, reason: `请求被拒绝（HTTP ${status}）` };
  }
  if (isCollectionEnvelope(payload)) {
    const items = Array.isArray(payload.items) ? payload.items : [];
    const declared = normalizeState(payload.state);
    let state = declared ?? (items.length ? 'collected' : 'empty');
    if (state === 'collected' && items.length === 0) state = 'empty';
    return {
      state,
      data: items as T[],
      reason: typeof payload.reason === 'string' ? payload.reason : state === 'empty' ? '已采集，但当前范围内没有任何记录' : '',
      evidence: isRecord(payload.evidence) ? payload.evidence as unknown as EvidenceMeta : undefined,
      observedAt: typeof payload.observedAt === 'string' ? payload.observedAt : null,
    };
  }
  if (Array.isArray(payload)) {
    return {
      state: payload.length ? 'collected' : 'empty',
      data: payload as T[],
      reason: payload.length ? '' : '已采集，但当前范围内没有任何记录',
    };
  }
  return { state: 'collection-failed', data: null, reason: '响应格式无法识别' };
}

/**
 * 按需 GET 数据的 hook。业务明细接口一律走独立 GET + Collection[T]，
 * 不塞进 2 秒一次的 SSE 快照。
 */
export function useResource<T>(url: string | null, options: { enabled?: boolean } = {}): ResourceResult<T> {
  const { enabled = true } = options;
  const [result, setResult] = useState<ResourceClassification<T>>({ state: 'not-collected', data: null, reason: '尚未发起请求' });
  const controller = useRef<AbortController | null>(null);

  const reload = useCallback(async () => {
    if (!url) {
      setResult({ state: 'not-collected', data: null, reason: '未配置数据接口' });
      return;
    }
    controller.current?.abort();
    const current = new AbortController();
    controller.current = current;
    try {
      const response = await fetch(url, { signal: current.signal, headers: { Accept: 'application/json' } });
      const payload = await response.json().catch(() => null);
      if (!current.signal.aborted) setResult(classifyResourceResult<T>(response.status, payload));
    } catch (error) {
      if (current.signal.aborted) return;
      setResult({
        state: 'collection-failed',
        data: null,
        reason: error instanceof Error ? error.message || '请求失败' : '请求失败',
      });
    }
  }, [url]);

  useEffect(() => {
    if (!enabled) {
      setResult({ state: 'not-collected', data: null, reason: '未启用该数据接口' });
      return;
    }
    void reload();
    return () => controller.current?.abort();
  }, [enabled, reload]);

  return { data: result.data, state: result.state, reason: result.reason, evidence: result.evidence, reload };
}

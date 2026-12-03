import { useCallback, useEffect, useRef, useState } from 'react';
import type { Collection, DataState, EvidenceMeta, RecordEnvelope } from './types.ts';

export type ResourceShape = 'collection' | 'record';

export interface ResourceClassification<T> {
  state: DataState;
  data: T[] | null;
  reason: string;
  evidence?: EvidenceMeta;
  observedAt?: string | null;
}

/** 单对象接口（Record[T]）的分类结果；与集合结果共用同一套 DataState 语义。 */
export interface RecordClassification<T> {
  state: DataState;
  value: T | null;
  reason: string;
  evidence?: EvidenceMeta;
  observedAt?: string | null;
}

export interface ResourceResult<T> {
  data: T[] | null;
  /** 单对象接口返回的 value；集合接口为 null。 */
  record: T | null;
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

function isRecordEnvelope(value: unknown): value is RecordEnvelope<unknown> {
  return isRecord(value) && typeof value.state === 'string' && 'value' in value;
}

const STATES: DataState[] = ['collected', 'not-collected', 'not-connected', 'permission-denied', 'empty', 'collection-failed'];

function normalizeState(value: unknown): DataState | null {
  return typeof value === 'string' && (STATES as string[]).includes(value) ? value as DataState : null;
}

function declaredReason(envelope: RecordEnvelope<unknown> | null): string {
  return envelope && typeof envelope.reason === 'string' ? envelope.reason.trim() : '';
}

function declaredEvidence(envelope: RecordEnvelope<unknown> | null): EvidenceMeta | undefined {
  return envelope && isRecord(envelope.evidence) ? envelope.evidence as unknown as EvidenceMeta : undefined;
}

function declaredObservedAt(envelope: RecordEnvelope<unknown> | null): string | null {
  if (!envelope) return null;
  if (typeof envelope.observedAt === 'string') return envelope.observedAt;
  if (isRecord(envelope.evidence) && typeof envelope.evidence.observedAt === 'string') return envelope.evidence.observedAt;
  return null;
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
 * 单对象接口分类：与集合分类共用 HTTP 状态映射，但只接受 Record[T] 外壳。
 * - 404/401/403 等仍按传输语义落状态，并优先采用后端写明的 reason；
 * - 2xx 但没有外壳 → 采集失败，不能把任意对象当画像；
 * - 外壳声明 collected 却没有 value → 空值，不伪造对象。
 */
export function classifyRecordResult<T>(status: number | null, payload: unknown): RecordClassification<T> {
  const envelope = isRecordEnvelope(payload) ? payload : null;
  const reason = declaredReason(envelope);
  const evidence = declaredEvidence(envelope);
  const observedAt = declaredObservedAt(envelope);
  if (status === null || status === 0 || status === 404 || status === 401 || status === 403 || status >= 500 || status < 200 || status >= 300) {
    const base = classifyResourceResult<T>(status, payload);
    return {
      state: base.state,
      value: null,
      reason: reason || base.reason,
      evidence: evidence ?? base.evidence,
      observedAt: observedAt ?? base.observedAt ?? null,
    };
  }
  if (!envelope) {
    return { state: 'collection-failed', value: null, reason: '响应格式无法识别' };
  }
  const value = envelope.value === null || envelope.value === undefined ? null : envelope.value as T;
  const declared = normalizeState(envelope.state);
  let state = declared ?? (value ? 'collected' : 'empty');
  if (state === 'collected' && value === null) state = 'empty';
  return {
    state,
    value,
    reason: reason || (state === 'empty' ? '已采集，但没有返回该资产的画像内容' : ''),
    evidence,
    observedAt,
  };
}

interface ResourceState<T> {
  state: DataState;
  data: T[] | null;
  record: T | null;
  reason: string;
  evidence?: EvidenceMeta;
}

/**
 * 按需 GET 数据的 hook。业务明细接口一律走独立 GET：
 * 集合数据使用 Collection[T]，单对象明细（如资产画像）使用 Record[T]，
 * 都不塞进 2 秒一次的 SSE 快照。
 */
export function useResource<T>(url: string | null, options: { enabled?: boolean; shape?: ResourceShape } = {}): ResourceResult<T> {
  const { enabled = true, shape = 'collection' } = options;
  const [result, setResult] = useState<ResourceState<T>>({ state: 'not-collected', data: null, record: null, reason: '尚未发起请求' });
  const controller = useRef<AbortController | null>(null);

  const reload = useCallback(async () => {
    if (!url) {
      setResult({ state: 'not-collected', data: null, record: null, reason: '未配置数据接口' });
      return;
    }
    controller.current?.abort();
    const current = new AbortController();
    controller.current = current;
    try {
      const response = await fetch(url, { signal: current.signal, headers: { Accept: 'application/json' } });
      const payload = await response.json().catch(() => null);
      if (current.signal.aborted) return;
      if (shape === 'record') {
        const classified = classifyRecordResult<T>(response.status, payload);
        setResult({ state: classified.state, data: null, record: classified.value, reason: classified.reason, evidence: classified.evidence });
      } else {
        const classified = classifyResourceResult<T>(response.status, payload);
        setResult({ state: classified.state, data: classified.data, record: null, reason: classified.reason, evidence: classified.evidence });
      }
    } catch (error) {
      if (current.signal.aborted) return;
      setResult({
        state: 'collection-failed',
        data: null,
        record: null,
        reason: error instanceof Error ? error.message || '请求失败' : '请求失败',
      });
    }
  }, [url, shape]);

  useEffect(() => {
    if (!enabled) {
      setResult({ state: 'not-collected', data: null, record: null, reason: '未启用该数据接口' });
      return;
    }
    void reload();
    return () => controller.current?.abort();
  }, [enabled, reload]);

  return { data: result.data, record: result.record, state: result.state, reason: result.reason, evidence: result.evidence, reload };
}

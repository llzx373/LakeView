import type { Capacity, CapacityFigure, EvidenceMeta, Snapshot } from './types';

/**
 * 旧版 payload 没有证据字段。来源无法确定时不能冒充 runtime 或 demo，
 * 统一标记为 unknown：前端按“来源未标注 / 未采集”语义展示，而不是当作已采集。
 */
export const LEGACY_EVIDENCE: EvidenceMeta = {
  origin: 'unknown',
  observedAt: null,
  source: '',
  window: '',
  isEstimate: false,
};

/** 补齐证据字段：缺少 origin 一律回到“来源未标注”。 */
export function normalizeEvidence(evidence?: Partial<EvidenceMeta> | null): EvidenceMeta {
  if (!evidence || !evidence.origin) return { ...LEGACY_EVIDENCE };
  return {
    origin: evidence.origin,
    observedAt: evidence.observedAt ?? null,
    source: typeof evidence.source === 'string' ? evidence.source : '',
    window: typeof evidence.window === 'string' ? evidence.window : '',
    unit: evidence.unit,
    isEstimate: evidence.isEstimate === true,
    retention: evidence.retention,
  };
}

/** 容量数值缺失或非法时返回 null，让前端显示“未采集 / 未声明”而不是 0。 */
function normalizeFigure(figure?: Partial<CapacityFigure> | null): CapacityFigure | null {
  if (!figure || typeof figure.value !== 'number' || !Number.isFinite(figure.value)) return null;
  return {
    value: figure.value,
    unit: typeof figure.unit === 'string' ? figure.unit : '',
    evidence: normalizeEvidence(figure.evidence),
  };
}

/** 旧快照没有 capacity 时返回空对象：配置/观测/模拟全部按缺失处理。 */
export function normalizeCapacity(capacity?: Partial<Capacity> | null): Capacity {
  if (!capacity) return {};
  return {
    configured: normalizeFigure(capacity.configured),
    observed: normalizeFigure(capacity.observed),
    used: normalizeFigure(capacity.used),
    simulated: normalizeFigure(capacity.simulated),
    available: normalizeFigure(capacity.available),
  };
}

export function normalizeSnapshot(snapshot: Snapshot): Snapshot {
  const federation = snapshot.federation;
  const workspace = !federation || !Array.isArray(federation.connections) || !Array.isArray(federation.plans)
    ? { connections: [], plans: [] }
    : {
      connections: federation.connections.map((connection) => ({
        ...connection,
        capabilities: connection.capabilities ?? [],
        health: connection.health ?? [],
        mappings: connection.mappings ?? [],
        query: connection.query ? { ...connection.query, stages: connection.query.stages ?? [] } : undefined,
      })),
      plans: federation.plans.map((plan) => ({ ...plan, steps: plan.steps ?? [], warnings: plan.warnings ?? [] })),
    };
  return {
    ...snapshot,
    metrics: (snapshot.metrics ?? []).map((metric) => ({ ...metric, evidence: normalizeEvidence(metric.evidence) })),
    capacity: normalizeCapacity(snapshot.capacity),
    federation: workspace,
  };
}

import type { Asset, AssetField, Capacity, CapacityFigure, EvidenceMeta, QualityAssetSummary, Snapshot } from './types';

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

/** 未知字段直接丢弃：没有字段名就无法对应任何列，也不能伪造默认 Schema。 */
function normalizeAssetField(field?: Partial<AssetField> | null): AssetField | null {
  if (!field || typeof field.name !== 'string' || !field.name.trim()) return null;
  return {
    name: field.name,
    type: typeof field.type === 'string' ? field.type : '',
    nullable: field.nullable === true,
    ...(typeof field.comment === 'string' && field.comment.trim() ? { comment: field.comment } : {}),
  };
}

/** 非数值、NaN 与 Infinity 一律剔除，避免快照时间条画出不存在的柱子。 */
function normalizeSnapshotActivity(values?: number[] | null): number[] {
  if (!Array.isArray(values)) return [];
  return values.filter((value) => typeof value === 'number' && Number.isFinite(value));
}

/** 提交时间必须是可解析的 ISO 时间；否则按“未采集”处理，不猜测时间。 */
function normalizeTimestamp(value?: string | null): string | null {
  if (typeof value !== 'string' || !value.trim()) return null;
  return Number.isNaN(Date.parse(value)) ? null : value;
}

function finiteCount(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) && value > 0 ? Math.floor(value) : 0;
}

/**
 * 旧版资产把质量写成固定数字（例如 99.8）。这类数字既无法解释也没有规则证据，
 * 迁移时一律丢弃为“未采集”，不能为了兼容继续展示固定分数。
 */
function normalizeQualitySummary(value?: Partial<QualityAssetSummary> | number | null): QualityAssetSummary {
  if (!value || typeof value !== 'object') {
    return {
      scoreState: 'not-collected',
      score: null,
      ruleCount: 0,
      failedRuleCount: 0,
      warningRuleCount: 0,
      openIncidentCount: 0,
      isEstimate: false,
      evidence: { ...LEGACY_EVIDENCE, window: '旧版快照没有质量规则摘要' },
    };
  }
  const declared = typeof value.scoreState === 'string' ? value.scoreState : 'not-collected';
  const state: QualityAssetSummary['scoreState'] = declared === 'calculated' || declared === 'not-run' || declared === 'not-collected'
    ? declared
    : 'not-collected';
  const score = state === 'calculated' && typeof value.score === 'number' && Number.isFinite(value.score)
    ? value.score
    : null;
  return {
    scoreState: state === 'calculated' && score === null ? 'not-collected' : state,
    score,
    ruleCount: finiteCount(value.ruleCount),
    failedRuleCount: finiteCount(value.failedRuleCount),
    warningRuleCount: finiteCount(value.warningRuleCount),
    openIncidentCount: finiteCount(value.openIncidentCount),
    isEstimate: value.isEstimate === true && score !== null,
    evidence: normalizeEvidence(value.evidence),
  };
}

/**
 * 旧版资产 payload 没有目录元数据。这里只补齐空容器并把证据归一为“来源未标注”，
 * 不生成默认 Schema、默认快照号或默认压缩格式——缺失必须保持缺失。
 */
export function normalizeAssets(assets?: Asset[] | null): Asset[] {
  if (!Array.isArray(assets)) return [];
  return assets.map((asset) => ({
    ...asset,
    schemaVersion: typeof asset.schemaVersion === 'string' ? asset.schemaVersion : undefined,
    schemaFields: (Array.isArray(asset.schemaFields) ? asset.schemaFields : [])
      .map(normalizeAssetField)
      .filter((field): field is AssetField => field !== null),
    currentSnapshotId: typeof asset.currentSnapshotId === 'string' ? asset.currentSnapshotId : undefined,
    snapshotCommittedAt: normalizeTimestamp(asset.snapshotCommittedAt),
    compression: typeof asset.compression === 'string' ? asset.compression : undefined,
    fileFormat: typeof asset.fileFormat === 'string' ? asset.fileFormat : undefined,
    maintenanceStatus: typeof asset.maintenanceStatus === 'string' ? asset.maintenanceStatus : undefined,
    snapshotActivity: normalizeSnapshotActivity(asset.snapshotActivity),
    quality: normalizeQualitySummary(asset.quality as Partial<QualityAssetSummary> | number | null | undefined),
    evidence: normalizeEvidence(asset.evidence),
  }));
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
    assets: normalizeAssets(snapshot.assets),
    capacity: normalizeCapacity(snapshot.capacity),
    federation: workspace,
  };
}

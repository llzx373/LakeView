import type {
  DeclarativeBackfill,
  DeclarativeBackfillStatus,
  DeclarativeConsistency,
  DeclarativeConsistencyMember,
  DeclarativeConsistencyMemberState,
  DeclarativeConsistencyStatus,
  DeclarativeDetail,
  DeclarativeFreezeRange,
  DeclarativeFreshness,
  DeclarativeObjectSummary,
  DeclarativeObjectType,
  DeclarativeRefreshMode,
  DeclarativeRefreshModeInfo,
  DeclarativeRefreshResult,
  DeclarativeRefreshSummary,
  DeclarativeRefreshTrigger,
  DeclarativeRequest,
  DeclarativeRequestAction,
  DeclarativeRequestImpact,
  DeclarativeStatus,
  RefreshRun,
} from './types.ts';

/**
 * 声明式刷新页的纯函数：新鲜度与违约文案、刷新模式与原因、
 * 一致性三态、刷新结果与跳过原因、成本 / 行数 / 字节格式化、
 * 操作申请影响摘要与冻结区间文案。
 *
 * 四条不可破坏的规则：
 *  1. 没有数据就写未采集，不能把 null 当成 0 秒新鲜度或 0 成本；
 *  2. 定义、执行、验证分开：refreshed 不等于业务结果已验证；
 *  3. 刷新 / 暂停 / 恢复只登记待审批申请，任何文案都不能暗示已经执行；
 *  4. 未知枚举必须显示未知，不猜成正常状态。
 */

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

function isKnown<T extends string>(value: unknown, labels: Record<T, string>): value is T {
  return typeof value === 'string' && Object.prototype.hasOwnProperty.call(labels, value);
}

// ---------------------------------------------------------------------------
// 枚举标签
// ---------------------------------------------------------------------------

export const DECLARATIVE_TYPE_LABELS: Record<DeclarativeObjectType, string> = {
  'dynamic-table': '动态表',
  'materialized-view': '物化视图',
  'streaming-table': 'Streaming Table',
};

export function declarativeTypeLabel(value: unknown): string {
  return isKnown(value, DECLARATIVE_TYPE_LABELS) ? DECLARATIVE_TYPE_LABELS[value] : '未知声明式对象';
}

export const DECLARATIVE_STATUS_LABELS: Record<DeclarativeStatus, string> = {
  active: '运行中',
  paused: '已暂停',
  failed: '刷新失败',
  initializing: '初始化中',
};

export type DeclarativeTone = 'healthy' | 'warning' | 'danger' | 'neutral';

export function declarativeStatusLabel(value: unknown): string {
  return isKnown(value, DECLARATIVE_STATUS_LABELS) ? DECLARATIVE_STATUS_LABELS[value] : '未知状态';
}

export function declarativeStatusTone(value: unknown): DeclarativeTone {
  switch (value) {
    case 'active':
      return 'healthy';
    case 'initializing':
      return 'warning';
    case 'failed':
      return 'danger';
    default:
      return 'neutral';
  }
}

export const REFRESH_MODE_LABELS: Record<DeclarativeRefreshMode, string> = {
  incremental: '增量刷新',
  full: '全量刷新',
  auto: '自动刷新',
  adaptive: '自适应刷新',
};

export function refreshModeLabel(value: unknown): string {
  return isKnown(value, REFRESH_MODE_LABELS) ? REFRESH_MODE_LABELS[value] : '未知刷新模式';
}

export function refreshModeTone(value: unknown): DeclarativeTone {
  switch (value) {
    case 'incremental':
    case 'adaptive':
      return 'healthy';
    case 'full':
      return 'warning';
    case 'auto':
      return 'neutral';
    default:
      return 'neutral';
  }
}

export const REFRESH_TRIGGER_LABELS: Record<DeclarativeRefreshTrigger, string> = {
  automatic: '自动',
  manual: '手动',
  backfill: '回填',
};

export function refreshTriggerLabel(value: unknown): string {
  return isKnown(value, REFRESH_TRIGGER_LABELS) ? REFRESH_TRIGGER_LABELS[value] : '未知触发方式';
}

export const REFRESH_RESULT_LABELS: Record<DeclarativeRefreshResult, string> = {
  succeeded: '成功',
  failed: '失败',
  skipped: '跳过',
};

export function refreshResultLabel(value: unknown): string {
  return isKnown(value, REFRESH_RESULT_LABELS) ? REFRESH_RESULT_LABELS[value] : '未知结果';
}

export function refreshResultTone(value: unknown): DeclarativeTone {
  switch (value) {
    case 'succeeded':
      return 'healthy';
    case 'failed':
      return 'danger';
    case 'skipped':
      return 'warning';
    default:
      return 'neutral';
  }
}

export const CONSISTENCY_STATUS_LABELS: Record<DeclarativeConsistencyStatus, string> = {
  consistent: '组内一致性已达成',
  partial: '组内部分落后',
  'not-collected': '一致性未采集',
};

export function consistencyStatusLabel(value: unknown): string {
  return isKnown(value, CONSISTENCY_STATUS_LABELS) ? CONSISTENCY_STATUS_LABELS[value] : '未知一致性状态';
}

export function consistencyStatusTone(value: unknown): DeclarativeTone {
  switch (value) {
    case 'consistent':
      return 'healthy';
    case 'partial':
      return 'warning';
    default:
      return 'neutral';
  }
}

export const CONSISTENCY_MEMBER_STATE_LABELS: Record<DeclarativeConsistencyMemberState, string> = {
  consistent: '与组快照一致',
  lagging: '落后于组快照',
  'not-collected': '未采集',
};

export function consistencyMemberStateLabel(value: unknown): string {
  return isKnown(value, CONSISTENCY_MEMBER_STATE_LABELS)
    ? CONSISTENCY_MEMBER_STATE_LABELS[value]
    : '未知成员状态';
}

export function consistencyMemberStateTone(value: unknown): DeclarativeTone {
  switch (value) {
    case 'consistent':
      return 'healthy';
    case 'lagging':
      return 'warning';
    default:
      return 'neutral';
  }
}

export const BACKFILL_STATUS_LABELS: Record<DeclarativeBackfillStatus, string> = {
  none: '未登记回填',
  'pending-approval': '等待审批',
  running: '回填中',
  completed: '回填完成',
  rejected: '审批拒绝',
};

export function backfillStatusLabel(value: unknown): string {
  return isKnown(value, BACKFILL_STATUS_LABELS) ? BACKFILL_STATUS_LABELS[value] : '未知回填状态';
}

export function backfillStatusTone(value: unknown): DeclarativeTone {
  switch (value) {
    case 'completed':
      return 'healthy';
    case 'running':
      return 'warning';
    case 'pending-approval':
      return 'warning';
    case 'rejected':
      return 'danger';
    default:
      return 'neutral';
  }
}

export const REQUEST_ACTION_LABELS: Record<DeclarativeRequestAction, string> = {
  refresh: '手动刷新',
  pause: '暂停刷新',
  resume: '恢复刷新',
};

export function requestActionLabel(value: unknown): string {
  return isKnown(value, REQUEST_ACTION_LABELS) ? REQUEST_ACTION_LABELS[value] : '未知操作';
}

// ---------------------------------------------------------------------------
// 数值与时间格式化
// ---------------------------------------------------------------------------

const COUNT_FORMATTER = new Intl.NumberFormat('zh-CN');

/** 行数：缺失写未采集；真实 0 必须显示 0。 */
export function formatRefreshRows(value?: number | null): string {
  if (!isFiniteNumber(value)) return '未采集';
  if (value < 0) return '无效行数';
  return `${COUNT_FORMATTER.format(Math.round(value))} 行`;
}

/** 计数（含分区数）：缺失写未采集，0 是有效值。 */
export function formatDeclarativeCount(value?: number | null): string {
  if (!isFiniteNumber(value)) return '未采集';
  return COUNT_FORMATTER.format(Math.round(value));
}

const BYTE_UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];

/** 字节：缺失写未采集；0 显示 0 B，不使用 0.00 单位。 */
export function formatRefreshBytes(value?: number | null): string {
  if (!isFiniteNumber(value)) return '未采集';
  if (value < 0) return '无效字节数';
  if (value === 0) return '0 B';
  let current = value;
  let unit = 0;
  while (current >= 1024 && unit < BYTE_UNITS.length - 1) {
    current /= 1024;
    unit++;
  }
  return `${current >= 10 ? current.toFixed(1) : current.toFixed(2)} ${BYTE_UNITS[unit]}`;
}

/** 时长：缺失写未采集；0 毫秒是有效值。 */
export function formatRefreshDuration(ms?: number | null): string {
  if (!isFiniteNumber(ms)) return '未采集';
  if (ms < 0) return '无效时长';
  if (ms < 1000) return `${Math.round(ms)} 毫秒`;
  const seconds = Math.round(ms / 1000);
  if (seconds < 60) return `${seconds} 秒`;
  const minutes = Math.floor(seconds / 60);
  const remainSeconds = seconds % 60;
  if (minutes < 60) return remainSeconds ? `${minutes} 分 ${remainSeconds} 秒` : `${minutes} 分钟`;
  const hours = Math.floor(minutes / 60);
  const remainMinutes = minutes % 60;
  return remainMinutes ? `${hours} 小时 ${remainMinutes} 分` : `${hours} 小时`;
}

/** 新鲜度秒数：缺失写未采集；0 秒表示刚刚刷新。 */
export function formatLagSeconds(seconds?: number | null): string {
  if (!isFiniteNumber(seconds)) return '未采集';
  if (seconds < 0) return '时钟偏差（负数）';
  if (seconds < 60) return `${Math.round(seconds)} 秒`;
  if (seconds < 3600) {
    const minutes = Math.floor(seconds / 60);
    const remain = Math.round(seconds % 60);
    return remain ? `${minutes} 分 ${remain} 秒` : `${minutes} 分钟`;
  }
  if (seconds < 86400) {
    const hours = Math.floor(seconds / 3600);
    const remain = Math.round((seconds % 3600) / 60);
    return remain ? `${hours} 小时 ${remain} 分` : `${hours} 小时`;
  }
  const days = Math.floor(seconds / 86400);
  const remainHours = Math.round((seconds % 86400) / 3600);
  return remainHours ? `${days} 天 ${remainHours} 小时` : `${days} 天`;
}

function pad(value: number): string {
  return String(value).padStart(2, '0');
}

/** 绝对时间：本地时区 YYYY-MM-DD HH:mm:ss；缺失与非法值必须显式说明。 */
export function formatDeclarativeTimestamp(value?: string | null): string {
  if (!value) return '未采集';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '时间无法解析';
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

const CURRENCY_SYMBOLS: Record<string, string> = { USD: 'US$', CNY: '¥', EUR: '€', GBP: '£', JPY: 'JP¥' };

/** 成本：缺失写未采集；0 是有效成本，显示为零；始终带币种。 */
export function formatRefreshCost(value?: number | null, currency = 'USD'): string {
  if (!isFiniteNumber(value)) return '未采集';
  const code = currency?.trim() || '未声明币种';
  const formatted = value.toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  const symbol = CURRENCY_SYMBOLS[code.toUpperCase()];
  return symbol ? `${symbol}${formatted}` : `${code} ${formatted}`;
}

/** 成本文案永远附估算与非账单口径。 */
export function describeRefreshCost(value?: number | null, currency = 'USD'): string {
  if (!isFiniteNumber(value)) return '未采集刷新成本';
  return `${formatRefreshCost(value, currency)}（估算 · 非账单）`;
}

// ---------------------------------------------------------------------------
// 新鲜度
// ---------------------------------------------------------------------------

export interface FreshnessDescription {
  label: string;
  tone: DeclarativeTone;
  actualText: string;
  targetText: string;
  thresholdText: string;
  sourceText: string;
  detail: string;
  violated: boolean;
  collected: boolean;
}

export function describeFreshness(freshness?: DeclarativeFreshness | null): FreshnessDescription {
  if (!freshness) {
    return {
      label: '实际新鲜度未采集',
      tone: 'neutral',
      actualText: '未采集',
      targetText: '未声明目标新鲜度',
      thresholdText: '未声明阈值',
      sourceText: '未声明推导口径',
      detail: '没有新鲜度证据，不能判断是否违约。',
      violated: false,
      collected: false,
    };
  }
  const targetText = freshness.targetLagText?.trim() ? `目标 ${freshness.targetLagText.trim()}` : '目标新鲜度未声明';
  const sourceText = freshness.actualLagSource?.trim() || '未声明实际新鲜度推导口径';
  if (freshness.state !== 'collected' || !isFiniteNumber(freshness.actualLagSeconds)) {
    return {
      label: '实际新鲜度未采集',
      tone: 'neutral',
      actualText: '未采集',
      targetText,
      thresholdText: freshness.thresholdText?.trim() || '未采集时不做违约判定',
      sourceText,
      detail: freshness.reason?.trim() || freshness.note?.trim() || '没有最近成功刷新时间，无法推导实际新鲜度。',
      violated: false,
      collected: false,
    };
  }
  const actualText = formatLagSeconds(freshness.actualLagSeconds);
  return {
    label: freshness.violated ? '新鲜度违约' : '新鲜度达标',
    tone: freshness.violated ? 'danger' : 'healthy',
    actualText,
    targetText,
    thresholdText: freshness.thresholdText?.trim() || '未声明违约阈值',
    sourceText,
    detail: freshness.note?.trim() || (freshness.violated
      ? '实际新鲜度超过目标新鲜度，需要检查刷新失败或调度延迟。'
      : '实际新鲜度在目标之内；这只说明刷新时间，不验证数据内容。'),
    violated: Boolean(freshness.violated),
    collected: true,
  };
}

// ---------------------------------------------------------------------------
// 刷新模式与原因
// ---------------------------------------------------------------------------

export interface RefreshModeDescription {
  label: string;
  tone: DeclarativeTone;
  reason: string;
  reasonMissing: boolean;
  fullRefreshReason: string;
  reinitializeReason: string;
  notes: string[];
}

export function describeRefreshMode(info?: DeclarativeRefreshModeInfo | null): RefreshModeDescription {
  if (!info) {
    return {
      label: '未知刷新模式',
      tone: 'neutral',
      reason: '未提供刷新模式证据',
      reasonMissing: true,
      fullRefreshReason: '',
      reinitializeReason: '',
      notes: ['没有刷新模式说明，不能推断系统如何选择增量或全量。'],
    };
  }
  const reason = info.reason?.trim() || '未说明为什么选择该模式';
  const fullRefreshReason = info.fullRefreshReason?.trim() || (info.mode === 'full' ? '未登记全量刷新原因（必须补充）' : '');
  const reinitializeReason = info.reinitialized
    ? info.reinitializeReason?.trim() || '未登记重新初始化原因（必须补充）'
    : '';
  const notes = [info.note?.trim()].filter((note): note is string => Boolean(note));
  if (fullRefreshReason) notes.push(`全量刷新原因：${fullRefreshReason}`);
  if (reinitializeReason) notes.push(`重新初始化原因：${reinitializeReason}`);
  return {
    label: refreshModeLabel(info.mode),
    tone: refreshModeTone(info.mode),
    reason,
    reasonMissing: !info.reason?.trim(),
    fullRefreshReason,
    reinitializeReason,
    notes,
  };
}

// ---------------------------------------------------------------------------
// 一致性快照
// ---------------------------------------------------------------------------

export interface ConsistencyDescription {
  label: string;
  tone: DeclarativeTone;
  countsText: string;
  snapshotText: string;
  targetSnapshotText: string;
  sourceText: string;
  detail: string;
  collected: boolean;
}

export function describeConsistency(group?: DeclarativeConsistency | null): ConsistencyDescription {
  if (!group) {
    return {
      label: '一致性未采集',
      tone: 'neutral',
      countsText: '未采集',
      snapshotText: '未采集',
      targetSnapshotText: '未采集',
      sourceText: '未采集',
      detail: '没有一致性快照组证据。',
      collected: false,
    };
  }
  if (group.state !== 'collected') {
    return {
      label: consistencyStatusLabel('not-collected'),
      tone: 'neutral',
      countsText: '未采集',
      snapshotText: '未采集',
      targetSnapshotText: '未采集',
      sourceText: group.snapshotSource?.trim() || '未声明快照来源',
      detail: group.reason?.trim() || group.note?.trim() || '一致性快照未采集。',
      collected: false,
    };
  }
  const countsText = `一致 ${group.consistentCount} / 落后 ${group.laggingCount} / 未采集 ${group.missingCount}，共 ${group.memberCount} 个成员`;
  const snapshotText = group.consistentSnapshotAt
    ? formatDeclarativeTimestamp(group.consistentSnapshotAt)
    : '未达成共享快照';
  const targetSnapshotText = group.targetSnapshotAt
    ? formatDeclarativeTimestamp(group.targetSnapshotAt)
    : '无目标快照时间';
  return {
    label: consistencyStatusLabel(group.status),
    tone: consistencyStatusTone(group.status),
    countsText,
    snapshotText,
    targetSnapshotText,
    sourceText: group.snapshotSource?.trim() || '未声明快照来源',
    detail: group.note?.trim() || '一致性由成员最近一次成功刷新时间推导。',
    collected: true,
  };
}

export function describeConsistencyMember(member?: DeclarativeConsistencyMember | null): string {
  if (!member) return '未采集';
  const stateLabel = consistencyMemberStateLabel(member.state);
  const refreshed = member.lastRefreshAt
    ? formatDeclarativeTimestamp(member.lastRefreshAt)
    : '最近刷新时间未采集';
  const lag = member.actualLagSeconds === null ? '实际新鲜度未采集' : `实际新鲜度 ${formatLagSeconds(member.actualLagSeconds)}`;
  return `${stateLabel} · ${refreshed} · ${lag}`;
}

// ---------------------------------------------------------------------------
// 刷新结果
// ---------------------------------------------------------------------------

export interface RefreshResultDescription {
  label: string;
  tone: DeclarativeTone;
  reasonText: string;
  excerptText: string;
  detail: string;
}

export function describeRefreshResult(run?: RefreshRun | null): RefreshResultDescription {
  if (!run) {
    return { label: '未采集刷新结果', tone: 'neutral', reasonText: '未采集', excerptText: '', detail: '没有刷新记录。' };
  }
  switch (run.result) {
    case 'succeeded':
      return {
        label: refreshResultLabel(run.result),
        tone: 'healthy',
        reasonText: '未记录失败或跳过原因',
        excerptText: '',
        detail: `处理 ${formatRefreshRows(run.rowsProcessed)} · ${formatRefreshBytes(run.bytesProcessed)} · ${formatRefreshDuration(run.durationMs)}`,
      };
    case 'failed':
      return {
        label: refreshResultLabel(run.result),
        tone: 'danger',
        reasonText: run.failureReason?.trim() || '未说明失败原因',
        excerptText: run.errorExcerpt?.trim() || '',
        detail: '失败记录只说明本次执行失败，不代表对象定义无效。',
      };
    case 'skipped':
      return {
        label: refreshResultLabel(run.result),
        tone: 'warning',
        reasonText: run.skipReason?.trim() || '未说明跳过原因',
        excerptText: '',
        detail: '跳过不是成功刷新：实际新鲜度不会因此更新。',
      };
    default:
      return {
        label: refreshResultLabel(run.result),
        tone: 'neutral',
        reasonText: '未知结果，不能按成功处理',
        excerptText: '',
        detail: '刷新结果枚举未知，请检查控制面版本。',
      };
  }
}

// ---------------------------------------------------------------------------
// 刷新历史聚合
// ---------------------------------------------------------------------------

export interface RefreshHistorySummary {
  hasData: boolean;
  count: number;
  succeeded: number;
  failed: number;
  skipped: number;
  totalRows: number;
  totalBytes: number;
  totalCost: number;
  currency: string;
  costText: string;
  rowsText: string;
  bytesText: string;
  latest: RefreshRun | null;
}

export function summarizeRefreshHistory(runs?: RefreshRun[] | null): RefreshHistorySummary {
  const items = Array.isArray(runs) ? runs : [];
  let succeeded = 0;
  let failed = 0;
  let skipped = 0;
  let totalRows = 0;
  let totalBytes = 0;
  let totalCost = 0;
  for (const run of items) {
    if (run.result === 'succeeded') succeeded++;
    else if (run.result === 'failed') failed++;
    else if (run.result === 'skipped') skipped++;
    totalRows += isFiniteNumber(run.rowsProcessed) ? run.rowsProcessed : 0;
    totalBytes += isFiniteNumber(run.bytesProcessed) ? run.bytesProcessed : 0;
    totalCost += isFiniteNumber(run.estimatedCost) ? run.estimatedCost : 0;
  }
  const currency = items[0]?.currency?.trim() || 'USD';
  return {
    hasData: items.length > 0,
    count: items.length,
    succeeded,
    failed,
    skipped,
    totalRows,
    totalBytes,
    totalCost,
    currency,
    costText: items.length ? describeRefreshCost(totalCost, currency) : '未采集',
    rowsText: items.length ? formatRefreshRows(totalRows) : '未采集',
    bytesText: items.length ? formatRefreshBytes(totalBytes) : '未采集',
    latest: items[0] ?? null,
  };
}

// ---------------------------------------------------------------------------
// 冻结与回填
// ---------------------------------------------------------------------------

export function describeFreezeRange(range?: DeclarativeFreezeRange | null): string {
  if (!range) return '未采集冻结范围';
  const declared = range.text?.trim();
  if (declared) return declared;
  if (range.kind === 'none') return '未声明冻结范围';
  if (range.from || range.to) {
    const from = range.from ? formatDeclarativeTimestamp(range.from) : '未记录起点';
    const to = range.to ? formatDeclarativeTimestamp(range.to) : '未记录终点';
    return `${from} ~ ${to}`;
  }
  if (range.partitions?.length) {
    const first = range.partitions[0];
    const last = range.partitions[range.partitions.length - 1];
    return `${range.partitions.length} 个分区（${first} ~ ${last}）`;
  }
  return '未声明冻结范围';
}

export interface BackfillDescription {
  label: string;
  tone: DeclarativeTone;
  progressText: string;
  rangeText: string;
  idempotencyText: string;
  detail: string;
  collected: boolean;
}

export function describeBackfill(backfill?: DeclarativeBackfill | null): BackfillDescription {
  if (!backfill) {
    return {
      label: '未采集冻结与回填',
      tone: 'neutral',
      progressText: '未采集',
      rangeText: '未采集冻结范围',
      idempotencyText: '未采集幂等说明',
      detail: '没有冻结与回填证据。',
      collected: false,
    };
  }
  if (backfill.state !== 'collected') {
    return {
      label: backfillStatusLabel(backfill.status),
      tone: 'neutral',
      progressText: '未采集',
      rangeText: '未采集冻结范围',
      idempotencyText: '未采集幂等说明',
      detail: backfill.reason?.trim() || backfill.note?.trim() || '冻结与回填未采集。',
      collected: false,
    };
  }
  const progressText = backfill.progressPercent === null
    ? `${formatDeclarativeCount(backfill.processedPartitions)} / ${formatDeclarativeCount(backfill.totalPartitions)} 分区`
    : `${formatDeclarativeCount(backfill.progressPercent)}% · ${formatDeclarativeCount(backfill.processedPartitions)} / ${formatDeclarativeCount(backfill.totalPartitions)} 分区`;
  return {
    label: backfillStatusLabel(backfill.status),
    tone: backfillStatusTone(backfill.status),
    progressText,
    rangeText: describeFreezeRange(backfill.range),
    idempotencyText: backfill.idempotencyNote?.trim() || '未说明幂等与重复写入防护',
    detail: backfill.note?.trim() || '冻结与回填状态来自演示编排。',
    collected: true,
  };
}

// ---------------------------------------------------------------------------
// 对象筛选与选中
// ---------------------------------------------------------------------------

export interface DeclarativeFilter {
  type: 'all' | DeclarativeObjectType;
  status: 'all' | DeclarativeStatus;
}

export const DEFAULT_DECLARATIVE_FILTER: DeclarativeFilter = { type: 'all', status: 'all' };

export function filterDeclarativeObjects(
  items: readonly DeclarativeObjectSummary[] | null | undefined,
  filter: DeclarativeFilter = DEFAULT_DECLARATIVE_FILTER,
): DeclarativeObjectSummary[] {
  const source = Array.isArray(items) ? items : [];
  return source.filter((item) => {
    if (filter.type !== 'all' && item.type !== filter.type) return false;
    if (filter.status !== 'all' && item.status !== filter.status) return false;
    return true;
  });
}

/** 选中对象：显式选择存在时保留；否则回落到第一项。 */
export function resolveDeclarativeSelection(
  items: readonly DeclarativeObjectSummary[] | null | undefined,
  requested?: string | null,
): string | null {
  const source = Array.isArray(items) ? items : [];
  const id = requested?.trim();
  if (id && source.some((item) => item.id === id)) return id;
  return source[0]?.id ?? null;
}

/** 暂停对象的解释：优先使用服务端给出的未采集原因，不伪造“无问题”。 */
export function describePausedObject(detail?: DeclarativeDetail | null): string | null {
  if (!detail || detail.object.status !== 'paused') return null;
  const reasons = [
    detail.schedule.reason,
    detail.failure.reason,
    detail.consistency.reason,
    detail.costs.reason,
    detail.refreshSummary.reason,
    detail.object.note,
  ]
    .map((reason) => reason?.trim())
    .filter((reason): reason is string => Boolean(reason));
  return reasons[0] ?? '对象已暂停，除定义与依赖外的运行区块均为未采集。';
}

export function describeObjectFreshness(row: Pick<DeclarativeObjectSummary, 'actualLagSeconds' | 'freshnessViolated' | 'freshnessState' | 'targetLagText'>): string {
  if (row.freshnessState !== 'collected' || !isFiniteNumber(row.actualLagSeconds)) return '实际新鲜度未采集';
  const target = row.targetLagText?.trim() || '目标未声明';
  return row.freshnessViolated
    ? `${formatLagSeconds(row.actualLagSeconds)} · 超过 ${target}`
    : `${formatLagSeconds(row.actualLagSeconds)} · 在 ${target} 内`;
}

// ---------------------------------------------------------------------------
// 操作申请
// ---------------------------------------------------------------------------

const ACTION_RISK_NOTES: Record<DeclarativeRequestAction, string[]> = {
  refresh: [
    '手动刷新会抢占 Warehouse 资源，可能推迟同仓库的其他刷新。',
    '刷新会改变下游读到的快照时间；下游缓存与仪表盘可能短时间读到新旧两个快照。',
  ],
  pause: [
    '暂停后对象停止刷新，实际新鲜度会持续增长并可能违反 Target Lag。',
    '下游仍可读取最后一次成功快照，但不会自动感知新数据缺口。',
  ],
  resume: [
    '恢复后首次刷新可能触发全量重新初始化，持续时间和成本高于增量刷新。',
    '暂停期间的数据缺口不会自动回填，需要单独提交回填申请。',
  ],
};

export function declarativeRiskNotes(action: DeclarativeRequestAction): string[] {
  return [
    '只登记申请：不会执行刷新、暂停或恢复，也不会改变对象状态。',
    '申请登记不等于审批通过；审批通过也不等于执行完成，执行结果需要独立证据。',
    ...ACTION_RISK_NOTES[action],
  ];
}

export interface RequestPreview {
  action: DeclarativeRequestAction;
  actionLabel: string;
  downstreamText: string;
  nextRefreshText: string;
  costText: string;
  approvalText: string;
  riskNotes: string[];
  detail: string;
}

/** 确认对话框使用的提交前预览：只读取当前详情，不执行任何动作。 */
export function buildDeclarativeRequestPreview(
  detail: DeclarativeDetail,
  action: DeclarativeRequestAction,
): RequestPreview {
  const downstreamCount = detail.dependencies.downstreamCount;
  const masked = detail.dependencies.maskedDownstreamCount;
  const downstreamText = detail.dependencies.state !== 'collected'
    ? '下游依赖未采集：0 不代表没有下游'
    : `${downstreamCount} 个直接下游${masked ? ` · ${masked} 个权限受限` : ''}`;
  let nextRefreshText: string;
  if (action === 'pause') {
    nextRefreshText = '审批通过后取消当前下次刷新；审批通过前排程保持不变。';
  } else if (action === 'resume') {
    nextRefreshText = '审批通过后按 Target Lag 重新排定；首次刷新可能触发全量刷新。';
  } else {
    nextRefreshText = detail.schedule.nextRefreshAt
      ? `当前下次刷新：${formatDeclarativeTimestamp(detail.schedule.nextRefreshAt)}`
      : '当前没有下次刷新时间';
  }
  const costText = detail.costs.state !== 'collected'
    ? '未采集刷新成本，无法估算'
    : action === 'pause'
      ? '暂停不会产生新的刷新成本'
      : `${describeRefreshCost(detail.costs.averageEstimatedCost, detail.costs.currency)} · 按历史平均估算`;
  return {
    action,
    actionLabel: requestActionLabel(action),
    downstreamText,
    nextRefreshText,
    costText,
    approvalText: '需要人工审批 · 仅登记，不执行',
    riskNotes: declarativeRiskNotes(action),
    detail: `${detail.object.name} · ${declarativeTypeLabel(detail.object.type)} · ${detail.object.statusLabel}`,
  };
}

export interface RequestImpactDescription {
  downstreamText: string;
  nextRefreshText: string;
  costText: string;
  rowsText: string;
  durationText: string;
  note: string;
}

export function describeRequestImpact(impact?: DeclarativeRequestImpact | null): RequestImpactDescription {
  if (!impact) {
    return {
      downstreamText: '未采集',
      nextRefreshText: '未采集',
      costText: '未采集',
      rowsText: '未采集',
      durationText: '未采集',
      note: '没有申请影响证据。',
    };
  }
  const downstreamText = impact.impactEvaluated
    ? `${impact.downstreamCount} 个直接下游${impact.maskedDownstreamCount ? ` · ${impact.maskedDownstreamCount} 个权限受限` : ''}`
    : '影响未评估：0 不代表没有下游';
  const nextRefreshText = impact.nextRefreshAt
    ? `${formatDeclarativeTimestamp(impact.nextRefreshAt)} · ${impact.nextRefreshNote?.trim() || '未说明排程影响'}`
    : impact.nextRefreshNote?.trim() || '未排定下次刷新';
  const costText = impact.estimatedCost === null
    ? '未采集估算成本'
    : `${describeRefreshCost(impact.estimatedCost, 'USD')} · ${impact.costNote?.trim() || '估算口径未说明'}`;
  return {
    downstreamText,
    nextRefreshText,
    costText,
    rowsText: impact.estimatedRows === null ? '未采集' : formatRefreshRows(impact.estimatedRows),
    durationText: impact.estimatedDurationMs === null ? '未采集' : formatRefreshDuration(impact.estimatedDurationMs),
    note: impact.impactNote?.trim() || '影响范围基于演示数据；未执行任何动作。',
  };
}

export interface DeclarativeRequestDescription {
  title: string;
  stateText: string;
  executedText: string;
  approvalText: string;
  tone: DeclarativeTone;
  detail: string;
}

export function describeDeclarativeRequest(request?: DeclarativeRequest | null): DeclarativeRequestDescription {
  if (!request) {
    return {
      title: '未采集申请',
      stateText: '未采集',
      executedText: '未执行',
      approvalText: '审批要求未采集',
      tone: 'neutral',
      detail: '没有申请证据。',
    };
  }
  const executed = Boolean(request.executed);
  return {
    title: `${requestActionLabel(request.action)}申请已登记`,
    stateText: request.state === 'pending' ? 'state=pending · 待审批' : `state=${request.state}`,
    executedText: executed ? '已执行（异常：本接口不应执行）' : '未执行 · executed=false',
    approvalText: request.requiresApproval ? '需要人工审批' : '无需审批（异常：本接口固定需要审批）',
    tone: executed ? 'danger' : 'warning',
    detail: request.note?.trim() || '仅登记待审批申请，未执行任何动作。',
  };
}

/** 刷新历史摘要的展示文案。 */
export function describeRefreshSummary(summary?: DeclarativeRefreshSummary | null): string {
  if (!summary || summary.state !== 'collected') return '刷新历史未采集';
  return `${summary.runCount} 次刷新 · 成功 ${summary.succeededRuns} · 失败 ${summary.failedRuns} · 跳过 ${summary.skippedRuns}`;
}

/** 冻结与回填状态的进度文案（供表格单元格复用）。 */
export function describeBackfillProgress(backfill?: DeclarativeBackfill | null): string {
  return describeBackfill(backfill).progressText;
}

/** 调度文案：区分暂停、未采集与已排定。 */
export function describeSchedule(schedule?: DeclarativeDetail['schedule'] | null): string {
  if (!schedule) return '调度未采集';
  if (schedule.state !== 'collected') return `调度未采集：${schedule.reason?.trim() || '没有可用排程'}`;
  if (schedule.refreshInProgress) {
    return `刷新中 · 开始于 ${formatDeclarativeTimestamp(schedule.currentRefreshStartedAt)}`;
  }
  if (!schedule.nextRefreshAt) return '没有下次刷新时间';
  return `下次刷新 ${formatDeclarativeTimestamp(schedule.nextRefreshAt)}`;
}

export function isDeclarativeObjectType(value: unknown): value is DeclarativeObjectType {
  return isKnown(value, DECLARATIVE_TYPE_LABELS);
}

export function isDeclarativeStatus(value: unknown): value is DeclarativeStatus {
  return isKnown(value, DECLARATIVE_STATUS_LABELS);
}

export function isDeclarativeRefreshMode(value: unknown): value is DeclarativeRefreshMode {
  return isKnown(value, REFRESH_MODE_LABELS);
}

export function isDeclarativeRequestAction(value: unknown): value is DeclarativeRequestAction {
  return isKnown(value, REQUEST_ACTION_LABELS);
}

export function isDeclarativeRecord(value: unknown): value is Record<string, unknown> {
  return isRecord(value);
}

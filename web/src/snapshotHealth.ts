import type {
  AutoMaintenanceScope,
  ExpiringSnapshot,
  FileSizeBucket,
  MaintenanceCostEstimate,
  MaintenanceImpact,
  MaintenanceOperation,
  MaintenanceRequest,
  MaintenanceResult,
  MaintenanceSkip,
  MaintenanceSkipCategory,
  MaintenanceTrigger,
  PartitionFileStat,
  PartitionSkew,
  SnapshotDetail,
  SnapshotOperation,
  SnapshotRef,
  SnapshotRefType,
  SnapshotRetentionPolicy,
  TableFileStats,
  TableSnapshot,
  TimeTravelRange,
} from './types.ts';
import { formatRunBytes, formatRunDuration, formatRunTimestamp, formatRunTimeRelative } from './pipelineRuns.ts';
import type { RunTone } from './pipelineRuns.ts';

/**
 * 快照与维护页签的纯函数与文案（步骤 11）。
 *
 * 原则：
 *  - 缺失值、未知枚举与非法数值必须显式说明（未采集 / 未知操作 / 无法计算），
 *    不能回落到 0、健康或“已优化”；
 *  - 小文件比例、分区倾斜、统计信息过期都以服务端返回的阈值为准，前端不写死阈值；
 *  - 维护结果与跳过原因必须分开：succeeded / failed / skipped 的文案与语气不同，
 *    skipped 必须显示真实原因，不能用“已跳过”一笔带过；
 *  - 维护申请只登记、不执行：摘要必须明确 state=pending、executed=false。
 */

export type SnapshotTone = RunTone;

/** 快照列表默认条数与可选条数；与服务端 limit=1..50 的范围保持一致。 */
export const DEFAULT_SNAPSHOT_LIMIT = 10;
export const SNAPSHOT_LIMIT_OPTIONS = [10, 25, 50] as const;

function isFiniteNumber(value?: number | null): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

function isNonNegative(value?: number | null): value is number {
  return isFiniteNumber(value) && value >= 0;
}

function nonEmpty(value?: string | null): string {
  return typeof value === 'string' ? value.trim() : '';
}

/* ---------------------------------------------------------------------------
 * 数值与文件大小格式化
 * ------------------------------------------------------------------------- */

/** 字节：0 是真实值，缺失 / 负数显示未采集。 */
export function formatSnapshotBytes(bytes?: number | null): string {
  if (!isNonNegative(bytes)) return '未采集';
  return formatRunBytes(bytes);
}

/** 文件大小与字节使用同一口径；单独命名便于快照页语义化调用。 */
export function formatFileSize(bytes?: number | null): string {
  return formatSnapshotBytes(bytes);
}

/** 计数：0 是真实值，缺失显示未采集。 */
export function formatSnapshotCount(value?: number | null): string {
  if (!isNonNegative(value)) return '未采集';
  return Math.round(value).toLocaleString('zh-CN');
}

/** 比例：输入 0..1；缺失或非数字显示未采集，超出范围按“无法计算”。 */
export function formatRatioText(ratio?: number | null, digits = 1): string {
  if (!isFiniteNumber(ratio)) return '未采集';
  if (ratio < 0 || ratio > 1) return '无法计算';
  return `${(ratio * 100).toFixed(digits)}%`;
}

/** 时间旅行范围 / 快照提交时间：统一使用运行域的绝对时间格式。 */
export function formatSnapshotTimestamp(iso?: string | null, now?: Date): string {
  const formatted = formatRunTimestamp(iso);
  if (formatted === '未记录' || formatted === '时间无法解析') return formatted;
  if (!now) return formatted;
  return `${formatted}（${formatRunTimeRelative(iso, now)}）`;
}

/* ---------------------------------------------------------------------------
 * 快照操作与引用
 * ------------------------------------------------------------------------- */

export interface SnapshotOperationDescription {
  label: string;
  tone: SnapshotTone;
}

export function describeSnapshotOperation(operation?: SnapshotOperation | string | null): SnapshotOperationDescription {
  switch (nonEmpty(operation)) {
    case 'append':
      return { label: '追加（append）', tone: 'positive' };
    case 'overwrite':
      return { label: '覆盖（overwrite）', tone: 'warning' };
    case 'delete':
      return { label: '删除（delete）', tone: 'danger' };
    case 'replace':
      return { label: '替换（replace）', tone: 'info' };
    case 'expire':
      return { label: '过期清理（expire）', tone: 'warning' };
    default:
      return { label: '未知快照操作', tone: 'neutral' };
  }
}

export function describeSnapshotRefType(type?: SnapshotRefType | string | null): string {
  if (type === 'branch') return '分支';
  if (type === 'tag') return '标签';
  return '未知引用类型';
}

export function describeSnapshotRef(ref?: SnapshotRef | null): string {
  if (!ref) return '引用未采集';
  const name = nonEmpty(ref.name) || '未命名引用';
  return `${name} · ${describeSnapshotRefType(ref.type)} · 快照 ${nonEmpty(ref.snapshotId) || '未采集'}`;
}

/** 回滚点是否仍落在时间旅行范围内；未知时间不猜测。 */
export type SnapshotTravelState = 'in-range' | 'outside' | 'unknown';

export function snapshotTravelState(snapshot: Pick<TableSnapshot, 'committedAt'>, range?: TimeTravelRange | null): SnapshotTravelState {
  if (!range?.earliestAt || !snapshot.committedAt) return 'unknown';
  const committed = Date.parse(snapshot.committedAt);
  const earliest = Date.parse(range.earliestAt);
  if (Number.isNaN(committed) || Number.isNaN(earliest)) return 'unknown';
  return committed < earliest ? 'outside' : 'in-range';
}

/* ---------------------------------------------------------------------------
 * 保留策略、时间旅行与即将过期快照
 * ------------------------------------------------------------------------- */

export function describeRetentionPolicy(policy?: SnapshotRetentionPolicy | null): string {
  if (!policy) return '保留策略未采集';
  const parts: string[] = [];
  if (isNonNegative(policy.maxSnapshotCount) && policy.maxSnapshotCount > 0) parts.push(`最近 ${policy.maxSnapshotCount} 个快照`);
  if (isNonNegative(policy.maxSnapshotAgeDays) && policy.maxSnapshotAgeDays > 0) parts.push(`${policy.maxSnapshotAgeDays} 天`);
  if (parts.length === 0) return '保留策略未声明数量或天数';
  const minKeep = isNonNegative(policy.minSnapshotsToKeep) ? `，至少保留 ${policy.minSnapshotsToKeep} 个` : '';
  const warning = isNonNegative(policy.expiryWarningDays) ? `，提前 ${policy.expiryWarningDays} 天告警` : '';
  return `保留${parts.join(' / ')}${minKeep}${warning}`;
}

export interface TimeTravelDescription {
  available: boolean;
  tone: SnapshotTone;
  earliestText: string;
  latestText: string;
  rangeText: string;
  basisText: string;
  note: string;
}

export function describeTimeTravelRange(range?: TimeTravelRange | null): TimeTravelDescription {
  if (!range || (!range.earliestSnapshotId && !range.latestSnapshotId)) {
    return {
      available: false,
      tone: 'pending',
      earliestText: '最早可查询时间未采集',
      latestText: '最晚可查询时间未采集',
      rangeText: '时间旅行范围未采集',
      basisText: '未采集保留策略推导依据',
      note: '没有快照列表与保留策略时不能给出时间旅行窗口。',
    };
  }
  const earliestText = formatRunTimestamp(range.earliestAt);
  const latestText = formatRunTimestamp(range.latestAt);
  const available = Boolean(range.earliestAt && range.latestAt);
  return {
    available,
    tone: available ? 'info' : 'pending',
    earliestText,
    latestText,
    rangeText: available ? `${earliestText} → ${latestText}` : `最早 ${range.earliestSnapshotId || '未采集'} → 最晚 ${range.latestSnapshotId || '未采集'}`,
    basisText: nonEmpty(range.basis) || '推导依据未记录',
    note: nonEmpty(range.note) || '时间旅行范围由快照列表与保留策略推导。',
  };
}

export interface ExpiringSnapshotDescription {
  tone: SnapshotTone;
  headline: string;
  detail: string;
}

export function describeExpiringSnapshot(entry?: ExpiringSnapshot | null): ExpiringSnapshotDescription {
  if (!entry) {
    return { tone: 'neutral', headline: '即将过期快照未采集', detail: '没有快照保留窗口信息。' };
  }
  const id = nonEmpty(entry.snapshotId) || '未知快照';
  const days = entry.daysUntilExpiry;
  if (entry.trigger === 'retention-count' || days === null || days === undefined) {
    return {
      tone: 'warning',
      headline: `${id} · 下一次提交后可能超出保留数量`,
      detail: nonEmpty(entry.reason) || '未记录保留数量边界说明。',
    };
  }
  if (days <= 0) {
    return {
      tone: 'danger',
      headline: `${id} · 已超出保留天数`,
      detail: `${nonEmpty(entry.reason) || '仅在最少保留数量内继续可查询'}${entry.expiresAt ? ` · ${formatRunTimestamp(entry.expiresAt)}` : ''}`,
    };
  }
  return {
    tone: days <= 2 ? 'danger' : 'warning',
    headline: `${id} · ${days} 天后过期`,
    detail: `${nonEmpty(entry.reason) || '保留窗口即将到期'}${entry.expiresAt ? ` · ${formatRunTimestamp(entry.expiresAt)}` : ''}`,
  };
}

/* ---------------------------------------------------------------------------
 * 文件健康与分区倾斜
 * ------------------------------------------------------------------------- */

export interface FileHealthSummary {
  available: boolean;
  averageText: string;
  p50Text: string;
  p95Text: string;
  smallFileCountText: string;
  smallFileRatioText: string;
  ratioTone: SnapshotTone;
  ratioHint: string;
  thresholdText: string;
  quantileText: string;
}

export function summarizeFileHealth(stats?: TableFileStats | null): FileHealthSummary {
  if (!stats) {
    return {
      available: false,
      averageText: '平均文件大小未采集',
      p50Text: 'P50 未采集',
      p95Text: 'P95 未采集',
      smallFileCountText: '小文件数未采集',
      smallFileRatioText: '小文件比例未采集',
      ratioTone: 'pending',
      ratioHint: '没有文件大小采样，不能判断小文件问题。',
      thresholdText: '小文件阈值未采集',
      quantileText: 'P50 / P95 未采集',
    };
  }
  const threshold = stats.smallFileRatioWarnThreshold;
  const ratioAvailable = isFiniteNumber(stats.smallFileRatio) && stats.smallFileRatio >= 0 && stats.smallFileRatio <= 1;
  const exceeds = ratioAvailable && isFiniteNumber(threshold) && threshold > 0 && stats.smallFileRatio > threshold;
  return {
    available: true,
    averageText: formatFileSize(stats.averageFileBytes),
    p50Text: formatFileSize(stats.p50FileBytes),
    p95Text: formatFileSize(stats.p95FileBytes),
    smallFileCountText: `${formatSnapshotCount(stats.smallFileCount)} 个`,
    smallFileRatioText: ratioAvailable ? formatRatioText(stats.smallFileRatio) : '小文件比例未采集',
    ratioTone: ratioAvailable ? (exceeds ? 'danger' : 'positive') : 'pending',
    ratioHint: ratioAvailable
      ? exceeds
        ? `超过告警阈值 ${formatRatioText(threshold)}`
        : `低于告警阈值 ${formatRatioText(threshold)}`
      : '没有小文件比例，不能判断健康。',
    thresholdText: `${formatFileSize(stats.smallFileThresholdBytes)}（占比告警 ${formatRatioText(threshold)}）`,
    quantileText: `${formatFileSize(stats.p50FileBytes)} / ${formatFileSize(stats.p95FileBytes)}`,
  };
}

export interface FileSizeBucketRow {
  label: string;
  fileCount: number;
  fileCountText: string;
  bytesText: string;
  shareText: string;
  widthPercent: number;
}

/** 文件大小直方图的等价数据表；宽度基于文件数占比，便于 SVG/条形图与表格一致。 */
export function buildFileSizeBucketRows(buckets?: FileSizeBucket[] | null): FileSizeBucketRow[] {
  if (!buckets?.length) return [];
  const max = Math.max(...buckets.map((bucket) => (isNonNegative(bucket.fileCount) ? bucket.fileCount : 0)));
  return buckets.map((bucket) => {
    const fileCount = isNonNegative(bucket.fileCount) ? bucket.fileCount : 0;
    return {
      label: nonEmpty(bucket.label) || '未命名分桶',
      fileCount,
      fileCountText: `${formatSnapshotCount(fileCount)} 个`,
      bytesText: formatFileSize(bucket.bytes),
      shareText: max > 0 ? formatRatioText(fileCount / max) : '无法计算',
      widthPercent: max > 0 ? Math.max(2, (fileCount / max) * 100) : 0,
    };
  });
}

export interface PartitionSkewDescription {
  available: boolean;
  exceeded: boolean;
  tone: SnapshotTone;
  headline: string;
  measure: string;
  thresholdText: string;
}

export function describePartitionSkew(skew?: PartitionSkew | null): PartitionSkewDescription {
  if (!skew || !isFiniteNumber(skew.hottestShare)) {
    return {
      available: false,
      exceeded: false,
      tone: 'pending',
      headline: '分区倾斜未采集',
      measure: '没有分区文件分布，不能判断倾斜。',
      thresholdText: '倾斜阈值未采集',
    };
  }
  return {
    available: true,
    exceeded: skew.exceeded,
    tone: skew.exceeded ? 'danger' : 'positive',
    headline: skew.exceeded ? '分区倾斜已超过阈值' : '分区分布未超过阈值',
    measure: nonEmpty(skew.measure) || `最热分区占比 ${formatRatioText(skew.hottestShare)}`,
    thresholdText: skew.threshold
      ? `最热占比 ≤ ${formatRatioText(skew.threshold.hottestShareMax)}，P95/P50 ≤ ${skew.threshold.p95p50RatioMax.toFixed(2)}`
      : '倾斜阈值未采集',
  };
}

export function describeHottestPartition(hottest?: PartitionFileStat | null): string {
  if (!hottest) return '最热分区未采集';
  return `${nonEmpty(hottest.partition) || '未命名分区'} · ${formatSnapshotCount(hottest.fileCount)} 个文件 · ${formatFileSize(hottest.bytes)}`;
}

/* ---------------------------------------------------------------------------
 * 维护操作、结果与跳过原因
 * ------------------------------------------------------------------------- */

const MAINTENANCE_OPERATION_LABELS: Record<MaintenanceOperation, string> = {
  optimize: '优化（optimize）',
  compact: '小文件压缩（compact）',
  vacuum: '孤立文件清理（vacuum）',
  'expire-snapshots': '快照过期（expire-snapshots）',
  'rewrite-manifests': 'Manifest 重写（rewrite-manifests）',
  analyze: '统计信息重算（analyze）',
};

export function describeMaintenanceOperation(operation?: MaintenanceOperation | string | null): string {
  const key = nonEmpty(operation);
  return (MAINTENANCE_OPERATION_LABELS as Record<string, string>)[key] ?? `未知维护操作（${key || '空值'}）`;
}

export function describeMaintenanceTrigger(trigger?: MaintenanceTrigger | string | null): string {
  switch (nonEmpty(trigger)) {
    case 'automatic':
      return '自动';
    case 'manual':
      return '手动';
    case 'scheduled':
      return '计划';
    default:
      return '未知触发方式';
  }
}

export interface MaintenanceResultDescription {
  label: string;
  tone: SnapshotTone;
}

export function describeMaintenanceResult(result?: MaintenanceResult | string | null): MaintenanceResultDescription {
  switch (nonEmpty(result)) {
    case 'succeeded':
      return { label: '成功', tone: 'positive' };
    case 'failed':
      return { label: '失败', tone: 'danger' };
    case 'skipped':
      return { label: '已跳过', tone: 'warning' };
    default:
      return { label: '未知结果', tone: 'neutral' };
  }
}

const SKIP_CODE_LABELS: Record<string, string> = {
  'no-small-files': '无小文件达到阈值',
  'no-orphan-files': '未发现孤立文件',
  'no-expired-snapshots': '没有超出保留窗口的快照',
  'no-delete-files': '没有需要重写的 Delete 文件',
  'statistics-fresh': '统计信息仍在有效期',
  'retention-window': '保留窗口内快照不可删除',
  'auto-maintenance-disabled': '表未启用自动维护',
  'approval-required': '该操作需要人工审批',
  'write-in-progress': '正在写入的文件锁使维护窗口推迟',
  'queue-slot-unavailable': '维护队列窗口已排满',
  'not-applicable': '该操作不适用于当前表布局',
};

const SKIP_CATEGORY_LABELS: Record<MaintenanceSkipCategory, string> = {
  'condition-not-met': '未满足条件',
  'retention-window': '保留窗口',
  policy: '策略 / 审批',
  deferred: '运行时推迟',
  'not-applicable': '不适用',
};

export interface MaintenanceSkipDescription {
  label: string;
  categoryText: string;
  reason: string;
  tone: SnapshotTone;
}

export function describeMaintenanceSkip(skip?: MaintenanceSkip | null): MaintenanceSkipDescription {
  if (!skip) {
    return { label: '没有跳过原因', categoryText: '未分类', reason: '该记录不是跳过状态。', tone: 'neutral' };
  }
  const code = nonEmpty(skip.code);
  const category = nonEmpty(skip.category) as MaintenanceSkipCategory;
  const tone: SnapshotTone = category === 'retention-window' ? 'danger' : category === 'policy' || category === 'deferred' ? 'warning' : 'info';
  return {
    label: SKIP_CODE_LABELS[code] ?? `未知跳过编码（${code || '空值'}）`,
    categoryText: SKIP_CATEGORY_LABELS[category] ?? `未知分类（${category || '空值'}）`,
    reason: nonEmpty(skip.reason) || '跳过原因未记录',
    tone,
  };
}

export function describeAutoMaintenanceScope(scope?: AutoMaintenanceScope | string | null): string {
  switch (nonEmpty(scope)) {
    case 'table':
      return '表级策略';
    case 'namespace':
      return '命名空间策略';
    case 'catalog-default':
      return 'Catalog 默认策略';
    default:
      return '未知继承层级';
  }
}

export function describeMaintenanceCost(cost?: MaintenanceCostEstimate | null): string {
  if (!cost || !isFiniteNumber(cost.amount) || cost.amount < 0) return '成本未估算';
  const amount = `${cost.currency === 'CNY' ? '¥' : cost.currency === 'USD' ? '$' : `${cost.currency || ''} `}${cost.amount.toFixed(2)}`;
  const estimate = cost.isEstimate ? '估算' : '实际';
  return `≈ ${amount}（${estimate} · ${nonEmpty(cost.basis) || '口径未记录'}；成本域由${nonEmpty(cost.owner) || '步骤 14'}接管）`;
}

export function describeMaintenanceDuration(ms?: number | null): string {
  if (!isNonNegative(ms)) return '耗时未记录';
  return formatRunDuration(ms);
}

/* ---------------------------------------------------------------------------
 * 维护申请摘要
 * ------------------------------------------------------------------------- */

export interface MaintenanceImpactSummary {
  snapshotText: string;
  fileText: string;
  retentionText: string;
  reclaimedText: string;
  scannedText: string;
  timeTravelText: string;
  note: string;
}

export function summarizeMaintenanceRequestImpact(impact?: MaintenanceImpact | null): MaintenanceImpactSummary {
  if (!impact) {
    return {
      snapshotText: '受影响快照未采集',
      fileText: '受影响文件未采集',
      retentionText: '保留窗口未采集',
      reclaimedText: '预计释放量未采集',
      scannedText: '预计扫描量未采集',
      timeTravelText: '时间旅行影响未采集',
      note: '没有申请影响数据。',
    };
  }
  const snapshotCount = isNonNegative(impact.affectedSnapshotCount) ? impact.affectedSnapshotCount : 0;
  const listed = (impact.affectedSnapshots ?? []).filter(Boolean);
  const snapshotText = snapshotCount > 0
    ? `${formatSnapshotCount(snapshotCount)} 个${listed.length ? `（${listed.slice(0, 3).join('、')}${listed.length > 3 ? '…' : ''}）` : ''}`
    : '0 个（没有超出保留窗口的快照）';
  const fileParts: string[] = [];
  if (isNonNegative(impact.affectedFileCount) && impact.affectedFileCount > 0) fileParts.push(`${formatSnapshotCount(impact.affectedFileCount)} 个文件`);
  if (isNonNegative(impact.affectedOrphanFileCount) && impact.affectedOrphanFileCount > 0) fileParts.push(`${formatSnapshotCount(impact.affectedOrphanFileCount)} 个孤立文件`);
  if (isNonNegative(impact.affectedManifestCount) && impact.affectedManifestCount > 0) fileParts.push(`${formatSnapshotCount(impact.affectedManifestCount)} 个 Manifest`);
  const timeTravelBefore = impact.timeTravelEarliestBefore ? formatRunTimestamp(impact.timeTravelEarliestBefore) : '未采集';
  const timeTravelAfter = impact.timeTravelEarliestAfter ? formatRunTimestamp(impact.timeTravelEarliestAfter) : '未采集';
  return {
    snapshotText,
    fileText: fileParts.length ? fileParts.join(' · ') : '没有受影响文件',
    retentionText: nonEmpty(impact.retentionWindow) || '保留窗口未记录',
    reclaimedText: isNonNegative(impact.estimatedReclaimedBytes) ? formatFileSize(impact.estimatedReclaimedBytes) : '预计释放量未采集',
    scannedText: isNonNegative(impact.estimatedScannedBytes) ? formatFileSize(impact.estimatedScannedBytes) : '预计扫描量未采集',
    timeTravelText: impact.timeTravelEarliestBefore || impact.timeTravelEarliestAfter ? `${timeTravelBefore} → ${timeTravelAfter}` : '不改变时间旅行范围',
    note: nonEmpty(impact.note) || '估算口径未记录。',
  };
}

export interface MaintenanceRequestSummary {
  title: string;
  stateText: string;
  executedText: string;
  approvalText: string;
  tone: SnapshotTone;
}

/** 申请状态摘要：executed 必须显式展示，避免把“已登记”误读成“已执行”。 */
export function summarizeMaintenanceRequest(request?: MaintenanceRequest | null): MaintenanceRequestSummary {
  if (!request) {
    return {
      title: '维护申请未登记',
      stateText: 'state=未采集',
      executedText: 'executed=未采集',
      approvalText: '审批状态未采集',
      tone: 'pending',
    };
  }
  const executed = request.executed === true;
  const pending = request.state === 'pending' && !executed;
  return {
    title: `维护申请 ${nonEmpty(request.requestId) || '（未返回 ID）'}`,
    stateText: `state=${request.state || '未采集'}`,
    executedText: executed ? 'executed=true（已执行）' : 'executed=false（未执行）',
    approvalText: request.approval?.required ? `需要人工审批 · ${request.approval.state || 'pending'}` : '未要求审批',
    tone: executed ? 'danger' : pending ? 'warning' : 'neutral',
  };
}

/* ---------------------------------------------------------------------------
 * 区块可用性
 * ------------------------------------------------------------------------- */

export interface SnapshotAvailabilitySummary {
  physical: boolean;
  missingBlocks: string[];
  text: string;
  tone: SnapshotTone;
}

export function summarizeSnapshotAvailability(detail?: SnapshotDetail | null): SnapshotAvailabilitySummary {
  if (!detail) {
    return { physical: false, missingBlocks: [], text: '快照明细未采集', tone: 'pending' };
  }
  const blocks: Array<[string, boolean]> = [
    ['快照列表', detail.snapshots?.collected === true],
    ['分支与标签', detail.refs?.collected === true],
    ['保留与时间旅行', detail.retention?.collected === true],
    ['文件健康', detail.fileHealth?.collected === true],
    ['分区统计', detail.partitions?.collected === true],
    ['元数据状态', detail.metadata?.collected === true],
  ];
  const missingBlocks = blocks.filter(([, collected]) => !collected).map(([label]) => label);
  if (!detail.hasPhysicalLayout) {
    return { physical: false, missingBlocks, text: '视图资产 · 没有物理布局', tone: 'neutral' };
  }
  return {
    physical: true,
    missingBlocks,
    text: missingBlocks.length ? `${blocks.length - missingBlocks.length}/${blocks.length} 区块已采集` : '全部区块已采集',
    tone: missingBlocks.length ? 'warning' : 'positive',
  };
}

/** 表格行语气：超出时间旅行范围的快照必须显式标记，不能与可查询快照混在一起。 */
export function describeSnapshotRowState(snapshot: TableSnapshot, range?: TimeTravelRange | null): { text: string; tone: SnapshotTone } {
  if (snapshot.isCurrent) return { text: '当前快照', tone: 'positive' };
  const state = snapshotTravelState(snapshot, range);
  if (state === 'outside') return { text: '超出时间旅行范围', tone: 'warning' };
  if (state === 'in-range') return { text: '可时间旅行查询', tone: 'neutral' };
  return { text: '时间范围未知', tone: 'neutral' };
}

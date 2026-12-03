import type {
  AutoScaleEvent,
  AutoScaleState,
  CapacityBreakdown,
  CapacityFigure,
  CapacityRecommendation,
  CapacityRecommendationType,
  DataState,
  ObjectStorageStats,
  RecommendationBlock,
  ResourceCombination,
  ResourceKind,
  ResourceMetric,
  ResourceTimeline,
  ResourceTimelinePoint,
  SlotState,
  TimelinePerformancePoint,
  TimelineSource,
  TimelineSourceKind,
  WarehouseStatus,
  WarehouseSummary,
  WorkloadGroup,
  WorkloadPriority,
} from './types.ts';

/**
 * Warehouse 与容量页的纯函数：规格、队列、Slot 三值、Auto-scale 事件、资源组合告警、
 * 对象存储口径、容量三分、工作负载组、建议语气与时间线合并。
 *
 * 四条不可破坏的规则：
 *  1. Slot 必须同时给出已配置 / 已分配 / 实际利用 / 空闲四个原始值，百分比不能替代原始值；
 *  2. 配置容量、可用容量、已用容量永远分三行展示，不提供也不计算“总容量”；
 *  3. 建议一律按“仅建议、未执行”表述；已执行状态只可能是异常，不能当成正常结果；
 *  4. 演示数据（demo）永远不显示为实时；未知来源按“未标注”处理，不猜成 runtime。
 */

// ---------------------------------------------------------------------------
// 枚举标签
// ---------------------------------------------------------------------------

export const WAREHOUSE_STATUS_LABELS: Record<WarehouseStatus, string> = {
  running: '运行中',
  resizing: '扩缩容中',
  suspended: '已挂起',
  unavailable: '不可用',
};

export type WarehouseStatusTone = 'healthy' | 'warning' | 'danger' | 'neutral';

export function isWarehouseStatus(value: unknown): value is WarehouseStatus {
  return typeof value === 'string' && Object.prototype.hasOwnProperty.call(WAREHOUSE_STATUS_LABELS, value);
}

/** 未知状态必须显示为“未知状态”，不能默认成运行中。 */
export function warehouseStatusLabel(status: unknown): string {
  return isWarehouseStatus(status) ? WAREHOUSE_STATUS_LABELS[status] : '未知状态';
}

export function warehouseStatusTone(status: unknown): WarehouseStatusTone {
  switch (status) {
    case 'running':
      return 'healthy';
    case 'resizing':
      return 'warning';
    case 'unavailable':
      return 'danger';
    default:
      return 'neutral';
  }
}

export const AUTO_SCALE_DIRECTION_LABELS: Record<'scale-out' | 'scale-in', string> = {
  'scale-out': '扩容',
  'scale-in': '缩容',
};

export function autoScaleDirectionLabel(direction: unknown): string {
  return typeof direction === 'string' && Object.prototype.hasOwnProperty.call(AUTO_SCALE_DIRECTION_LABELS, direction)
    ? AUTO_SCALE_DIRECTION_LABELS[direction as 'scale-out' | 'scale-in']
    : '未知方向';
}

export const RESOURCE_KIND_LABELS: Record<ResourceKind, string> = {
  cpu: 'CPU',
  memory: '内存',
  disk: '磁盘',
  network: '网络',
  spill: 'Spill',
};

export function isResourceKind(value: unknown): value is ResourceKind {
  return typeof value === 'string' && Object.prototype.hasOwnProperty.call(RESOURCE_KIND_LABELS, value);
}

export function resourceKindLabel(kind: unknown): string {
  return isResourceKind(kind) ? RESOURCE_KIND_LABELS[kind] : '未知资源';
}

export const RESOURCE_SIGNAL_LABELS: Record<'normal' | 'elevated' | 'critical', string> = {
  normal: '正常',
  elevated: '偏高',
  critical: '临界',
};

export function resourceSignalLabel(signal: unknown): string {
  return typeof signal === 'string' && Object.prototype.hasOwnProperty.call(RESOURCE_SIGNAL_LABELS, signal)
    ? RESOURCE_SIGNAL_LABELS[signal as 'normal' | 'elevated' | 'critical']
    : '未知信号';
}

export const WORKLOAD_PRIORITY_LABELS: Record<WorkloadPriority, string> = {
  critical: '关键',
  high: '高',
  normal: '普通',
  low: '低',
};

export function workloadPriorityLabel(priority: unknown): string {
  return typeof priority === 'string' && Object.prototype.hasOwnProperty.call(WORKLOAD_PRIORITY_LABELS, priority)
    ? WORKLOAD_PRIORITY_LABELS[priority as WorkloadPriority]
    : '未知优先级';
}

export const RECOMMENDATION_TYPE_LABELS: Record<CapacityRecommendationType, string> = {
  'long-term-low-utilization': '长期低利用',
  'sustained-saturation': '持续饱和',
  'size-mismatch': '规格不匹配',
  'spill-pressure': 'Spill 压力',
};

export function isRecommendationType(value: unknown): value is CapacityRecommendationType {
  return typeof value === 'string' && Object.prototype.hasOwnProperty.call(RECOMMENDATION_TYPE_LABELS, value);
}

export function recommendationTypeLabel(type: unknown): string {
  return isRecommendationType(type) ? RECOMMENDATION_TYPE_LABELS[type] : '未知建议类型';
}

export const TIMELINE_SOURCE_LABELS: Record<TimelineSourceKind, string> = {
  demo: '演示数据',
  'session-sampling': '会话采样',
  'persistent-history': '持久历史',
};

export function isTimelineSourceKind(value: unknown): value is TimelineSourceKind {
  return typeof value === 'string' && Object.prototype.hasOwnProperty.call(TIMELINE_SOURCE_LABELS, value);
}

export function timelineSourceLabel(kind: unknown): string {
  return isTimelineSourceKind(kind) ? TIMELINE_SOURCE_LABELS[kind] : '未知来源';
}

export const TIMELINE_EVENT_LABELS: Record<string, string> = {
  'scale-out': '扩容',
  'scale-in': '缩容',
  resize: '规格调整',
  suspend: '挂起',
  resume: '恢复',
};

export function timelineEventLabel(kind: unknown): string {
  return typeof kind === 'string' && Object.prototype.hasOwnProperty.call(TIMELINE_EVENT_LABELS, kind)
    ? TIMELINE_EVENT_LABELS[kind]
    : '未知事件';
}

// ---------------------------------------------------------------------------
// 数值与时间格式化
// ---------------------------------------------------------------------------

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

function finiteOrNull(value: unknown): number | null {
  return isFiniteNumber(value) ? value : null;
}

const NUMBER_FORMATTER = new Intl.NumberFormat('zh-CN', { maximumFractionDigits: 2 });

/** 数值格式化：非有限值返回“未采集”，不显示 NaN / Infinity。 */
export function formatWarehouseNumber(value: unknown): string {
  return isFiniteNumber(value) ? NUMBER_FORMATTER.format(value) : '未采集';
}

/** 0..1 的比率转百分比；非有限值返回“未采集”。 */
export function formatWarehousePercent(ratio: unknown, digits = 1): string {
  if (!isFiniteNumber(ratio)) return '未采集';
  return `${(ratio * 100).toFixed(digits)}%`;
}

/** 毫秒时长文案；负值与非法值按未采集处理。 */
export function formatWarehouseDuration(ms: unknown): string {
  if (!isFiniteNumber(ms) || ms < 0) return '未采集';
  if (ms === 0) return '0 毫秒';
  if (ms < 1000) return `${Math.round(ms)} 毫秒`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)} 秒`;
  if (ms < 3_600_000) return `${(ms / 60_000).toFixed(1)} 分钟`;
  if (ms < 86_400_000) return `${(ms / 3_600_000).toFixed(1)} 小时`;
  return `${(ms / 86_400_000).toFixed(1)} 天`;
}

/** 绝对时间统一按 UTC 展示，避免把演示时间轴误读成本地实时观测。 */
export function formatWarehouseTimestamp(value?: string | null): string {
  if (!value) return '时间未标注';
  const timestamp = Date.parse(value);
  if (Number.isNaN(timestamp)) return '时间无法解析';
  const date = new Date(timestamp);
  const pad = (input: number) => String(input).padStart(2, '0');
  return `${date.getUTCFullYear()}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())} ${pad(date.getUTCHours())}:${pad(date.getUTCMinutes())} UTC`;
}

/** 容量数值文案，例如“1,024 GiB”；缺失时返回 null 由调用方决定“未采集 / 未声明”。 */
export function formatCapacityFigureValue(figure?: CapacityFigure | null): string | null {
  if (!figure || !isFiniteNumber(figure.value)) return null;
  const unit = figure.unit?.trim() ?? '';
  return `${NUMBER_FORMATTER.format(figure.value)}${unit ? ` ${unit}` : ''}`.trim();
}

// ---------------------------------------------------------------------------
// Warehouse 摘要
// ---------------------------------------------------------------------------

/** 规格文案：优先使用后端 sizeLabel，否则用 size / vCPU / 内存拼装。 */
export function describeWarehouseSpec(summary?: Pick<WarehouseSummary, 'size' | 'sizeLabel' | 'vcpuPerCluster' | 'memoryGiBPerCluster'> | null): string {
  if (!summary) return '规格未采集';
  const label = summary.sizeLabel?.trim();
  if (label) return label;
  const parts: string[] = [];
  if (summary.size?.trim()) parts.push(summary.size.trim());
  if (isFiniteNumber(summary.vcpuPerCluster) && summary.vcpuPerCluster > 0) parts.push(`${summary.vcpuPerCluster} vCPU`);
  if (isFiniteNumber(summary.memoryGiBPerCluster) && summary.memoryGiBPerCluster > 0) parts.push(`${summary.memoryGiBPerCluster} GiB`);
  return parts.length ? parts.join(' · ') : '规格未采集';
}

export interface QueueDescription {
  text: string;
  queueing: boolean;
  missing: boolean;
}

/** 运行 / 排队 / 最大并发 / 平均排队时长文案。零排队必须明确写“无排队”。 */
export function describeQueueConcurrency(summary?: Pick<WarehouseSummary, 'runningQueries' | 'queuedQueries' | 'maxConcurrency' | 'averageQueueMs'> | null): QueueDescription {
  if (!summary) return { text: '队列与并发未采集', queueing: false, missing: true };
  const running = finiteOrNull(summary.runningQueries);
  const queued = finiteOrNull(summary.queuedQueries);
  const max = finiteOrNull(summary.maxConcurrency);
  const queueMs = finiteOrNull(summary.averageQueueMs);
  if (running === null && queued === null && max === null && queueMs === null) {
    return { text: '队列与并发未采集', queueing: false, missing: true };
  }
  const queueing = queued !== null && queued > 0;
  const queueText = queued === null ? '排队未采集' : queueing ? `排队 ${queued} 个` : '无排队';
  const runningText = running === null ? '运行未采集' : `运行 ${running}`;
  const maxText = max === null ? '最大并发未采集' : `最大并发 ${max}`;
  const queueDuration = queued === 0 ? '0 毫秒' : formatWarehouseDuration(queueMs);
  return {
    text: `${queueText} · ${runningText} / ${maxText} · 平均排队 ${queueDuration}`,
    queueing,
    missing: false,
  };
}

/** 最近活动时间：必须同时说明演示时间轴口径，避免当成实时观测。 */
export function describeLastActivity(summary?: Pick<WarehouseSummary, 'lastActivityAt' | 'timeBasis'> | null): string {
  if (!summary?.lastActivityAt) return '最近活动未采集';
  const basis = summary.timeBasis?.trim() || '时间口径未标注';
  return `${formatWarehouseTimestamp(summary.lastActivityAt)} · ${basis}`;
}

// ---------------------------------------------------------------------------
// Slot 三值
// ---------------------------------------------------------------------------

export interface SlotDescription {
  missing: boolean;
  zeroConfigured: boolean;
  configured: number | null;
  allocated: number | null;
  utilized: number | null;
  idle: number | null;
  utilizationPercent: number | null;
  valuesText: string;
  utilizationText: string;
  consistencyText: string;
}

/** Slot 文案：四值 + 利用率。利用率只由 实际利用 / 已配置 得出，零配置时不可计算。 */
export function describeSlots(slots?: SlotState | null): SlotDescription {
  const missing: SlotDescription = {
    missing: true,
    zeroConfigured: false,
    configured: null,
    allocated: null,
    utilized: null,
    idle: null,
    utilizationPercent: null,
    valuesText: 'Slot 未采集',
    utilizationText: '利用率不可计算（未采集）',
    consistencyText: '未采集，不能推断已配置 / 已分配 / 实际利用。',
  };
  if (!slots || slots.state !== 'collected') return missing;
  const configured = finiteOrNull(slots.configured);
  const allocated = finiteOrNull(slots.allocated);
  const utilized = finiteOrNull(slots.utilized);
  const idle = finiteOrNull(slots.idle);
  const zeroConfigured = configured === 0;
  const declaredRatio = finiteOrNull(slots.utilization);
  const derivedRatio = declaredRatio !== null
    ? declaredRatio
    : configured !== null && configured > 0 && utilized !== null ? utilized / configured : null;
  const utilizationPercent = zeroConfigured || derivedRatio === null ? null : derivedRatio * 100;
  const valueText = (value: number | null) => (value === null ? '未采集' : formatWarehouseNumber(value));
  return {
    missing: false,
    zeroConfigured,
    configured,
    allocated,
    utilized,
    idle,
    utilizationPercent,
    valuesText: `已配置 ${valueText(configured)} · 已分配 ${valueText(allocated)} · 实际利用 ${valueText(utilized)} · 空闲 ${valueText(idle)}`,
    utilizationText: zeroConfigured
      ? '已配置 slot 为 0：利用率不可计算'
      : utilizationPercent === null
        ? '利用率未采集（实际利用 / 已配置）'
        : `利用率 ${utilizationPercent.toFixed(1)}%（实际利用 / 已配置）`,
    consistencyText: slots.consistencyNote?.trim() || '已配置 = 已分配 + 空闲；实际利用 ≤ 已分配。',
  };
}

// ---------------------------------------------------------------------------
// Auto-scale
// ---------------------------------------------------------------------------

export interface AutoScaleDescription {
  missing: boolean;
  text: string;
  inProgress: boolean;
  eventCount: number;
}

/** Auto-scale 当前 / 目标 / 范围文案。 */
export function describeAutoScale(state?: AutoScaleState | null): AutoScaleDescription {
  if (!state || state.state !== 'collected') {
    return { missing: true, text: 'Auto-scale 状态未采集', inProgress: false, eventCount: 0 };
  }
  const current = finiteOrNull(state.currentClusters);
  const target = finiteOrNull(state.targetClusters);
  const min = finiteOrNull(state.minClusters);
  const max = finiteOrNull(state.maxClusters);
  const eventCount = finiteOrNull(state.eventCount) ?? (Array.isArray(state.events) ? state.events.length : 0);
  const parts = [
    `当前 ${current === null ? '未采集' : `${current} 集群`}`,
    `目标 ${target === null ? '未采集' : `${target} 集群`}`,
    min === null || max === null ? '范围未采集' : `范围 ${min}–${max} 集群`,
    state.inProgress ? '正在扩缩容' : '稳定',
  ];
  if (eventCount > 0) parts.push(`最近事件 ${eventCount} 条`);
  return { missing: false, text: parts.join(' · '), inProgress: state.inProgress === true, eventCount };
}

export interface AutoScaleEventDescription {
  text: string;
  tone: 'out' | 'in' | 'neutral';
}

/** 单条扩缩容事件文案：方向、集群数变化、耗时、时间与原因。 */
export function describeAutoScaleEvent(event?: AutoScaleEvent | null): AutoScaleEventDescription {
  if (!event) return { text: '扩缩容事件缺失', tone: 'neutral' };
  const direction = autoScaleDirectionLabel(event.direction);
  const from = finiteOrNull(event.clustersFrom);
  const to = finiteOrNull(event.clustersTo);
  const clusterText = from === null || to === null ? '集群数未记录' : `${from} → ${to} 集群`;
  const duration = formatWarehouseDuration(event.durationMs);
  const reason = event.reason?.trim() || '未记录原因';
  return {
    text: `${direction} · ${clusterText} · 耗时 ${duration} · ${formatWarehouseTimestamp(event.at)} · ${reason}`,
    tone: event.direction === 'scale-out' ? 'out' : event.direction === 'scale-in' ? 'in' : 'neutral',
  };
}

// ---------------------------------------------------------------------------
// 资源联合分析
// ---------------------------------------------------------------------------

export interface ResourceMetricDescription {
  text: string;
  tone: 'critical' | 'warning' | 'healthy' | 'neutral';
  absoluteText: string;
}

const RESOURCE_SIGNAL_TONES: Record<'normal' | 'elevated' | 'critical', ResourceMetricDescription['tone']> = {
  normal: 'healthy',
  elevated: 'warning',
  critical: 'critical',
};

/** 单资源维度：利用率 + 绝对量 / 容量 + 信号。 */
export function describeResourceMetric(metric?: ResourceMetric | null): ResourceMetricDescription {
  if (!metric) return { text: '资源维度未采集', tone: 'neutral', absoluteText: '未采集' };
  const label = resourceKindLabel(metric.kind);
  const utilization = formatWarehousePercent(metric.utilization);
  const absolute = isFiniteNumber(metric.absoluteValue) && isFiniteNumber(metric.capacityValue)
    ? `${formatWarehouseNumber(metric.absoluteValue)} / ${formatWarehouseNumber(metric.capacityValue)} ${metric.absoluteUnit ?? ''}`.trim()
    : '绝对量未采集';
  const signal = resourceSignalLabel(metric.signal);
  const tone = typeof metric.signal === 'string' && Object.prototype.hasOwnProperty.call(RESOURCE_SIGNAL_TONES, metric.signal)
    ? RESOURCE_SIGNAL_TONES[metric.signal as 'normal' | 'elevated' | 'critical']
    : 'neutral';
  return { text: `${label} ${utilization} · ${absolute} · ${signal}`, tone, absoluteText: absolute };
}

export interface ResourceComboRule {
  id: string;
  label: string;
  metrics: ResourceKind[];
  thresholds: number[];
  severity: 'critical' | 'warning';
}

/** 成组阈值规则：只有全部维度同时达到阈值才构成组合结论。 */
export const RESOURCE_COMBO_RULES: readonly ResourceComboRule[] = [
  { id: 'cpu-spill', label: 'CPU 与 Spill 同时高', metrics: ['cpu', 'spill'], thresholds: [0.85, 0.2], severity: 'critical' },
  { id: 'memory-spill', label: '内存与 Spill 同时高', metrics: ['memory', 'spill'], thresholds: [0.85, 0.2], severity: 'critical' },
  { id: 'cpu-network', label: 'CPU 与网络同时高', metrics: ['cpu', 'network'], thresholds: [0.85, 0.75], severity: 'warning' },
  { id: 'disk-network', label: '磁盘与网络同时高', metrics: ['disk', 'network'], thresholds: [0.7, 0.7], severity: 'warning' },
];

export function resourceUtilizationOf(metrics: readonly ResourceMetric[] | null | undefined, kind: ResourceKind): number | null {
  if (!Array.isArray(metrics)) return null;
  const metric = metrics.find((item) => item?.kind === kind);
  return metric && isFiniteNumber(metric.utilization) ? metric.utilization : null;
}

/** 前端侧组合判定：后端 combinations 缺失时仍能标注组合结论。 */
export function evaluateResourceCombos(metrics: readonly ResourceMetric[] | null | undefined): ResourceCombination[] {
  return RESOURCE_COMBO_RULES.map((rule) => {
    const active = rule.metrics.every((kind, index) => {
      const utilization = resourceUtilizationOf(metrics, kind);
      return utilization !== null && utilization >= rule.thresholds[index];
    });
    return {
      id: rule.id,
      label: rule.label,
      active,
      severity: rule.severity,
      metrics: [...rule.metrics],
      detail: active ? '多个资源维度同时达到阈值：需要联合解释，不能只看单一利用率。' : '未同时达到阈值。',
    };
  });
}

export interface ResourceAlertSummary {
  missing: boolean;
  active: ResourceCombination[];
  flags: string[];
  tone: 'critical' | 'warning' | 'neutral';
  text: string;
}

/** 资源组合告警汇总：优先采用后端判定，缺失时按同一规则在前端重算。 */
export function summarizeResourceAlerts(usage?: { state?: DataState; metrics?: ResourceMetric[]; combinations?: ResourceCombination[]; flags?: string[] } | null): ResourceAlertSummary {
  if (!usage || usage.state !== 'collected') {
    return { missing: true, active: [], flags: [], tone: 'neutral', text: '资源联合分析未采集：不生成任何资源组合结论。' };
  }
  const metrics = Array.isArray(usage.metrics) ? usage.metrics : [];
  const combinations = Array.isArray(usage.combinations) && usage.combinations.length
    ? usage.combinations
    : evaluateResourceCombos(metrics);
  const active = combinations.filter((combination) => combination?.active === true);
  const flags = new Set<string>(Array.isArray(usage.flags) ? usage.flags.filter((flag): flag is string => typeof flag === 'string' && Boolean(flag.trim())) : []);
  for (const metric of metrics) {
    if (!isResourceKind(metric?.kind) || !isFiniteNumber(metric.utilization)) continue;
    if (metric.utilization >= (isFiniteNumber(metric.threshold) ? metric.threshold : 0.75)) flags.add(`${metric.kind}-high`);
  }
  for (const combination of active) {
    if (typeof combination.id === 'string') flags.add(combination.id);
  }
  const tone: ResourceAlertSummary['tone'] = active.some((combination) => combination.severity === 'critical')
    ? 'critical'
    : active.length
      ? 'warning'
      : 'neutral';
  const text = active.length
    ? `${active.length} 个资源组合告警：${active.map((combination) => combination.label || resourceComboLabel(combination.id)).join(' / ')}`
    : '没有资源组合告警：各维度未同时达到阈值。';
  return { missing: false, active, flags: [...flags].sort(), tone, text };
}

function resourceComboLabel(id: string): string {
  return RESOURCE_COMBO_RULES.find((rule) => rule.id === id)?.label ?? id;
}

// ---------------------------------------------------------------------------
// 对象存储
// ---------------------------------------------------------------------------

export interface ObjectStorageDescription {
  missing: boolean;
  requestText: string;
  errorText: string;
  throttleText: string;
  latencyText: string;
}

/** 对象存储口径：请求量、错误率、限流与读写延迟。窗口内没有请求时比率“不适用”。 */
export function describeObjectStorage(stats?: ObjectStorageStats | null): ObjectStorageDescription {
  if (!stats || stats.state !== 'collected') {
    return {
      missing: true,
      requestText: '对象存储请求未采集',
      errorText: '错误率未采集',
      throttleText: '限流未采集',
      latencyText: '读写延迟未采集',
    };
  }
  const requests = finiteOrNull(stats.requestCount);
  const rps = finiteOrNull(stats.requestsPerSecond);
  const errors = finiteOrNull(stats.errorCount);
  const throttled = finiteOrNull(stats.throttledCount);
  const errorRate = finiteOrNull(stats.errorRate);
  const throttleRate = finiteOrNull(stats.throttleRate);
  const requestText = requests === null
    ? '请求量未采集'
    : `${formatWarehouseNumber(requests)} 次请求${rps === null ? '' : ` · ${formatWarehouseNumber(rps)} req/s`}`;
  const hasRequests = requests !== null && requests > 0;
  const errorText = !hasRequests
    ? '错误率不适用（窗口内没有请求）'
    : errorRate === null
      ? '错误率未采集'
      : `错误率 ${formatWarehousePercent(errorRate, 3)}${errors === null ? '' : `（${formatWarehouseNumber(errors)} 次）`}`;
  const throttleText = !hasRequests
    ? '限流不适用（窗口内没有请求）'
    : throttleRate === null
      ? '限流未采集'
      : `限流 ${formatWarehouseNumber(throttled ?? 0)} 次（${formatWarehousePercent(throttleRate, 3)}）`;
  const latency = (p50: unknown, p95: unknown) => isFiniteNumber(p50) && isFiniteNumber(p95)
    ? `P50 ${formatWarehouseNumber(p50)} ms / P95 ${formatWarehouseNumber(p95)} ms`
    : '延迟未采集';
  return {
    missing: false,
    requestText,
    errorText,
    throttleText,
    latencyText: `读 ${latency(stats.readLatencyP50Ms, stats.readLatencyP95Ms)} · 写 ${latency(stats.writeLatencyP50Ms, stats.writeLatencyP95Ms)}`,
  };
}

// ---------------------------------------------------------------------------
// 容量三分
// ---------------------------------------------------------------------------

export interface CapacityRowDescription {
  key: 'configured' | 'used' | 'available';
  label: string;
  figure: CapacityFigure | null;
  text: string;
  missing: boolean;
}

/** 容量三分：永远返回三行，缺失行显示“未采集”，绝不合并成一个数字。 */
export function capacityBreakdownRows(capacity?: CapacityBreakdown | null): CapacityRowDescription[] {
  const build = (key: CapacityRowDescription['key'], label: string, figure: CapacityFigure | null | undefined, missingText: string): CapacityRowDescription => {
    const text = formatCapacityFigureValue(figure ?? null);
    return { key, label, figure: figure ?? null, text: text ?? missingText, missing: text === null };
  };
  return [
    build('configured', '配置容量', capacity?.configured, '未声明'),
    build('used', '已用容量', capacity?.used, '未采集'),
    build('available', '可用容量', capacity?.available, '未采集'),
  ];
}

export interface CapacitySummaryDescription {
  missing: boolean;
  rows: CapacityRowDescription[];
  text: string;
  separationNote: string;
}

export function summarizeCapacityBreakdown(capacity?: CapacityBreakdown | null): CapacitySummaryDescription {
  const rows = capacityBreakdownRows(capacity);
  const missing = !capacity || capacity.state !== 'collected';
  const text = missing
    ? '容量口径未采集'
    : rows.map((row) => `${row.label} ${row.text}`).join(' · ');
  return {
    missing,
    rows: missing ? rows.map((row) => ({ ...row, text: '未采集', missing: true })) : rows,
    text,
    separationNote: capacity?.separationNote?.trim()
      || '配置容量、可用容量、已用容量分别列示，禁止合并成一个“总容量”。',
  };
}

// ---------------------------------------------------------------------------
// 工作负载组
// ---------------------------------------------------------------------------

export interface WorkloadGroupDescription {
  text: string;
  usageText: string;
  concurrencyText: string;
  overQuota: boolean;
  tone: 'danger' | 'warning' | 'healthy' | 'neutral';
}

/** 工作负载组：优先级、配额、用量与超配额标记。用量 > 配额即超配额。 */
export function describeWorkloadGroup(group?: WorkloadGroup | null): WorkloadGroupDescription {
  if (!group) {
    return { text: '工作负载组未采集', usageText: '配额与用量未采集', concurrencyText: '并发未采集', overQuota: false, tone: 'neutral' };
  }
  const quota = finiteOrNull(group.quotaSlots);
  const used = finiteOrNull(group.usedSlots);
  const quotaConcurrency = finiteOrNull(group.quotaConcurrency);
  const usedConcurrency = finiteOrNull(group.usedConcurrency);
  const overQuota = group.overQuota === true || (quota !== null && used !== null && used > quota);
  const ratio = quota !== null && quota > 0 && used !== null ? used / quota : null;
  return {
    text: `${group.name?.trim() || '未命名工作负载组'} · ${workloadPriorityLabel(group.priority)}`,
    usageText: quota === null || used === null
      ? '配额与用量未采集'
      : quota === 0
        ? `用量 ${used} / 配额 0 个 slot${used > 0 ? '（超配额）' : ''}`
        : `用量 ${used} / 配额 ${quota} 个 slot（${(ratio! * 100).toFixed(1)}%）`,
    concurrencyText: quotaConcurrency === null || usedConcurrency === null
      ? '并发未采集'
      : `并发 ${usedConcurrency} / ${quotaConcurrency}`,
    overQuota,
    tone: overQuota ? 'danger' : ratio !== null && ratio >= 0.9 ? 'warning' : 'healthy',
  };
}

// ---------------------------------------------------------------------------
// 容量建议
// ---------------------------------------------------------------------------

export interface RecommendationDescription {
  typeLabel: string;
  tone: 'critical' | 'warning' | 'neutral';
  declaration: string;
  executedText: string;
  approvalText: string;
}

/** 建议必须写明“仅建议、未执行”；executed=true 视为异常状态。 */
export function describeRecommendation(recommendation?: CapacityRecommendation | null): RecommendationDescription {
  if (!recommendation) {
    return {
      typeLabel: '未知建议类型',
      tone: 'neutral',
      declaration: '仅建议：未执行任何变更。',
      executedText: '执行状态未采集',
      approvalText: '审批信息未采集',
    };
  }
  const executed = recommendation.executed === true;
  const approver = recommendation.approver?.trim();
  return {
    typeLabel: recommendationTypeLabel(recommendation.type),
    tone: executed ? 'critical' : recommendation.severity === 'critical' ? 'critical' : recommendation.severity === 'warning' ? 'warning' : 'neutral',
    declaration: recommendation.declaration?.trim() || '仅建议：未执行任何变更。',
    executedText: executed ? '已执行（异常：本页不应执行任何变更）' : '未执行 · 仅建议',
    approvalText: recommendation.requiresApproval
      ? `需要审批：${approver || '审批人未标注'}`
      : '无需审批（仅建议，不执行）',
  };
}

export interface RecommendationBlockDescription {
  missing: boolean;
  text: string;
  declaration: string;
  allUnexecuted: boolean;
}

export function describeRecommendationBlock(block?: RecommendationBlock | null): RecommendationBlockDescription {
  const declaration = block?.declaration?.trim() || '仅建议：未执行任何变更。';
  if (!block || block.state !== 'collected') {
    return { missing: true, text: '数据不足：未生成容量建议。', declaration, allUnexecuted: block?.noChangesExecuted !== false };
  }
  const items = Array.isArray(block.items) ? block.items : [];
  const executed = items.filter((item) => item.executed === true).length;
  const allUnexecuted = executed === 0 && block.noChangesExecuted !== false;
  return {
    missing: false,
    text: items.length === 0
      ? '当前没有需要处理的容量建议。'
      : `${items.length} 条建议 · 已执行 ${executed} 条`,
    declaration,
    allUnexecuted,
  };
}

// ---------------------------------------------------------------------------
// 时间线来源与合并
// ---------------------------------------------------------------------------

export interface TimelineSourceDescription {
  label: string;
  tone: 'demo' | 'runtime' | 'history' | 'unknown';
  isRealTime: boolean;
  coverageText: string;
  note: string;
}

/**
 * 时间线来源：demo 永远不是实时；会话采样必须给出覆盖窗口；
 * 持久历史必须给出粒度与保留期；未知来源不得推断成 runtime。
 */
export function describeTimelineSource(source?: TimelineSource | null): TimelineSourceDescription {
  if (!source) {
    return {
      label: '来源未标注',
      tone: 'unknown',
      isRealTime: false,
      coverageText: '覆盖窗口未标注',
      note: '未提供来源元数据，不能推断为实时或历史数据。',
    };
  }
  const kind = isTimelineSourceKind(source.kind) ? source.kind : null;
  const coverageStart = source.coverageStart ? formatWarehouseTimestamp(source.coverageStart) : null;
  const coverageEnd = source.coverageEnd ? formatWarehouseTimestamp(source.coverageEnd) : null;
  const coverageText = coverageStart && coverageEnd
    ? `覆盖 ${coverageStart} ~ ${coverageEnd}`
    : source.granularity?.trim() || source.retention?.trim()
      ? `粒度 ${source.granularity?.trim() || '未标注'} · 保留 ${source.retention?.trim() || '未标注'}`
      : '覆盖窗口未标注';
  switch (kind) {
    case 'demo':
      return {
        label: TIMELINE_SOURCE_LABELS.demo,
        tone: 'demo',
        isRealTime: false,
        coverageText,
        note: source.note?.trim() || '演示数据：不是 runtime 会话采样，也不是持久历史。',
      };
    case 'session-sampling':
      return {
        label: TIMELINE_SOURCE_LABELS['session-sampling'],
        tone: 'runtime',
        isRealTime: source.isRealTime === true,
        coverageText: coverageStart && coverageEnd ? coverageText : '会话采样覆盖窗口未标注',
        note: source.note?.trim() || '会话采样：只覆盖列出的窗口，不能外推为长期趋势。',
      };
    case 'persistent-history':
      return {
        label: TIMELINE_SOURCE_LABELS['persistent-history'],
        tone: 'history',
        isRealTime: source.isRealTime === true,
        coverageText: `粒度 ${source.granularity?.trim() || '未标注'} · 保留 ${source.retention?.trim() || '未标注'}`,
        note: source.note?.trim() || '持久历史：按粒度聚合，保留期之外不可查询。',
      };
    default:
      return {
        label: '未知来源',
        tone: 'unknown',
        isRealTime: false,
        coverageText,
        note: source.note?.trim() || '未知来源：不推断为实时，也不推断为历史。',
      };
  }
}

export interface TimelineRow {
  at: string;
  timestamp: string;
  kind: 'resource-event' | 'performance-sample';
  kindLabel: string;
  title: string;
  detail: string;
  sourceKind: TimelineSourceKind | 'unknown';
  sourceLabel: string;
  p95Text: string;
  queueText: string;
}

function timelineRowFromPoint(point: ResourceTimelinePoint): TimelineRow {
  const kind = point.kind === 'resource-event' ? 'resource-event' : 'performance-sample';
  return {
    at: point.at,
    timestamp: formatWarehouseTimestamp(point.at),
    kind,
    kindLabel: kind === 'resource-event' ? '资源变更' : '性能采样',
    title: point.title?.trim() || (kind === 'resource-event' ? '资源变更事件' : '性能采样点'),
    detail: point.detail?.trim() || '',
    sourceKind: isTimelineSourceKind(point.source) ? point.source : 'unknown',
    sourceLabel: point.sourceLabel?.trim() || timelineSourceLabel(point.source),
    p95Text: isFiniteNumber(point.p95LatencyMs) ? `${formatWarehouseNumber(point.p95LatencyMs)} ms` : '—',
    queueText: isFiniteNumber(point.averageQueueMs) ? `${formatWarehouseNumber(point.averageQueueMs)} ms` : '—',
  };
}

function timelineRowFromEvent(event: ResourceTimeline['events'][number]): TimelineRow {
  return {
    at: event.at,
    timestamp: formatWarehouseTimestamp(event.at),
    kind: 'resource-event',
    kindLabel: '资源变更',
    title: event.title?.trim() || `${timelineEventLabel(event.kind)}事件`,
    detail: event.detail?.trim() || '',
    sourceKind: isTimelineSourceKind(event.source) ? event.source : 'unknown',
    sourceLabel: event.sourceLabel?.trim() || timelineSourceLabel(event.source),
    p95Text: '—',
    queueText: '—',
  };
}

function timelineRowFromSample(sample: TimelinePerformancePoint): TimelineRow {
  return {
    at: sample.at,
    timestamp: formatWarehouseTimestamp(sample.at),
    kind: 'performance-sample',
    kindLabel: '性能采样',
    title: `P95 ${formatWarehouseNumber(sample.p95LatencyMs)} ms · 排队 ${formatWarehouseNumber(sample.averageQueueMs)} ms`,
    detail: `覆盖 ${formatWarehouseNumber(sample.sampleCount)} 个查询`,
    sourceKind: isTimelineSourceKind(sample.source) ? sample.source : 'unknown',
    sourceLabel: sample.sourceLabel?.trim() || timelineSourceLabel(sample.source),
    p95Text: `${formatWarehouseNumber(sample.p95LatencyMs)} ms`,
    queueText: `${formatWarehouseNumber(sample.averageQueueMs)} ms`,
  };
}

function timelineSortKey(row: TimelineRow): number {
  const parsed = Date.parse(row.at);
  return Number.isNaN(parsed) ? Number.POSITIVE_INFINITY : parsed;
}

/**
 * 时间线合并：优先使用后端 points；缺失时用 events + performance 在前端合并。
 * 升序排列；同一时刻先资源变更再性能采样；时间无法解析的行排在最后。
 */
export function mergeTimelineRows(timeline?: ResourceTimeline | null): TimelineRow[] {
  if (!timeline) return [];
  const rows: TimelineRow[] = [];
  if (Array.isArray(timeline.points) && timeline.points.length) {
    rows.push(...timeline.points.map(timelineRowFromPoint));
  } else {
    if (Array.isArray(timeline.events)) rows.push(...timeline.events.map(timelineRowFromEvent));
    if (Array.isArray(timeline.performance)) rows.push(...timeline.performance.map(timelineRowFromSample));
  }
  return rows.sort((left, right) => {
    const leftKey = timelineSortKey(left);
    const rightKey = timelineSortKey(right);
    if (leftKey !== rightKey) return leftKey - rightKey;
    if (left.kind !== right.kind) return left.kind === 'resource-event' ? -1 : 1;
    if (left.title !== right.title) return left.title < right.title ? -1 : 1;
    return left.sourceLabel < right.sourceLabel ? -1 : left.sourceLabel > right.sourceLabel ? 1 : 0;
  });
}

export interface TimelineDescription {
  missing: boolean;
  text: string;
  coverageText: string;
  performanceSource: TimelineSourceDescription;
  eventSource: TimelineSourceDescription;
  isRealTime: boolean;
}

export function describeTimeline(timeline?: ResourceTimeline | null): TimelineDescription {
  const performanceSource = describeTimelineSource(timeline?.performanceSource);
  const eventSource = describeTimelineSource(timeline?.eventSource);
  if (!timeline) {
    return {
      missing: true,
      text: '资源与性能时间线未采集',
      coverageText: '覆盖窗口未标注',
      performanceSource,
      eventSource,
      isRealTime: false,
    };
  }
  const timelinePoints = Array.isArray(timeline.points) ? timeline.points.length : 0;
  const eventCount = Array.isArray(timeline.events) ? timeline.events.length : 0;
  const sampleCount = Array.isArray(timeline.performance) ? timeline.performance.length : 0;
  return {
    missing: false,
    text: `${timeline.windowLabel?.trim() || '时间窗口未标注'} · ${timelinePoints} 行（资源变更 ${eventCount} · 性能采样 ${sampleCount}）`,
    coverageText: timeline.coverageNote?.trim() || performanceSource.coverageText,
    performanceSource,
    eventSource,
    isRealTime: timeline.isRealTime === true && performanceSource.tone === 'runtime',
  };
}

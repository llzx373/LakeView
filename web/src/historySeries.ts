import type {
  DataState,
  HistoryComparisonEntry,
  HistoryGranularity,
  HistoryPoint,
  HistorySeries,
  HistorySeriesStats,
} from './types';

/**
 * 步骤 10 · 持久历史页签的纯函数层。
 *
 * 这里只做“可测试的计算”：时间窗口、粒度可用性、缺口合并与断点分段、
 * 比较区间、变化率文案、时间戳格式化与 URL 参数编解码。
 * 任何请求、渲染与 DOM 操作都在组件层，便于 `node --test` 直接覆盖。
 */

// -----------------------------------------------------------------------------
// 常量：与 internal/control/history.go 严格镜像
// -----------------------------------------------------------------------------

export const HISTORY_GRANULARITIES: readonly HistoryGranularity[] = ['minute', 'hour', 'day'];

export const HISTORY_GRANULARITY_LABELS: Record<HistoryGranularity, string> = {
  minute: '分钟',
  hour: '小时',
  day: '天',
};

/** 一个粒度桶的毫秒数。 */
export const HISTORY_BUCKET_MS: Record<HistoryGranularity, number> = {
  minute: 60_000,
  hour: 3_600_000,
  day: 86_400_000,
};

/**
 * 保留期，必须与 Go 侧 HistoryMinuteRetention / HistoryHourRetention /
 * HistoryDayRetention 一致；接口返回的 retention 才是权威值，这里只用于
 * 在请求发出前禁用不可能有数据的粒度。
 */
export const HISTORY_RETENTION_MS: Record<HistoryGranularity, number> = {
  minute: 24 * 3_600_000,
  hour: 90 * 24 * 3_600_000,
  day: 400 * 24 * 3_600_000,
};

export const HISTORY_RETENTION_LABELS: Record<HistoryGranularity, string> = {
  minute: '24 小时',
  hour: '90 天',
  day: '400 天',
};

/** 原始采样间隔（既有 monitor-generator 的 2 秒）。 */
export const HISTORY_RAW_INTERVAL_SECONDS = 2;

/** 与 Go 侧 HistoryComparisonMinimumSamples 一致。 */
export const HISTORY_COMPARISON_MINIMUM_SAMPLES = 3;

// -----------------------------------------------------------------------------
// 时间窗口
// -----------------------------------------------------------------------------

export type HistoryWindowKey = '7d' | '30d' | '90d' | 'custom';

export const HISTORY_WINDOW_KEYS: readonly HistoryWindowKey[] = ['7d', '30d', '90d', 'custom'];

export const HISTORY_WINDOW_LABELS: Record<HistoryWindowKey, string> = {
  '7d': '7 天',
  '30d': '30 天',
  '90d': '90 天',
  custom: '自定义',
};

const HISTORY_WINDOW_DAYS: Record<'7d' | '30d' | '90d', number> = { '7d': 7, '30d': 30, '90d': 90 };

export interface HistoryWindow {
  key: HistoryWindowKey;
  /** RFC3339 起始时间。 */
  from: string;
  /** RFC3339 结束时间。 */
  to: string;
  label: string;
  /** 预设窗口的天数；自定义窗口为 null。 */
  days: number | null;
}

export interface HistoryWindowResolution {
  window: HistoryWindow;
  /** 非法输入的可读原因；组件必须展示而不是静默丢弃。 */
  issues: string[];
}

function parseInstant(value?: string | null): number | null {
  if (!value) return null;
  const trimmed = value.trim();
  if (!trimmed) return null;
  const parsed = Date.parse(trimmed);
  return Number.isNaN(parsed) ? null : parsed;
}

function toISOString(value: number): string {
  return new Date(value).toISOString();
}

/**
 * 解析窗口选择。预设窗口以 now 为终点倒推；自定义窗口必须是合法的 RFC3339
 * 且 from 早于 to。非法输入回退到 7 天并给出可读原因，绝不让页面崩溃。
 */
export function resolveHistoryWindow(
  key: HistoryWindowKey,
  options: { from?: string | null; to?: string | null; now?: Date } = {},
): HistoryWindowResolution {
  const issues: string[] = [];
  const now = options.now ?? new Date();
  const nowMs = now.getTime();
  if (!HISTORY_WINDOW_KEYS.includes(key)) {
    issues.push(`未知窗口 “${String(key)}”，已回退为 7 天`);
    key = '7d';
  }
  if (key === 'custom') {
    const fromMs = parseInstant(options.from);
    const toMs = parseInstant(options.to);
    if (fromMs === null || toMs === null) {
      issues.push('自定义窗口需要合法的起始与结束时间（RFC3339），已回退为 7 天');
      return { window: presetWindow('7d', nowMs), issues };
    }
    if (fromMs >= toMs) {
      issues.push('自定义窗口的起始时间必须早于结束时间，已回退为 7 天');
      return { window: presetWindow('7d', nowMs), issues };
    }
    return {
      window: { key: 'custom', from: toISOString(fromMs), to: toISOString(toMs), label: '自定义窗口', days: null },
      issues,
    };
  }
  return { window: presetWindow(key, nowMs), issues };
}

function presetWindow(key: '7d' | '30d' | '90d', nowMs: number): HistoryWindow {
  const days = HISTORY_WINDOW_DAYS[key];
  return {
    key,
    from: toISOString(nowMs - days * 24 * 3_600_000),
    to: toISOString(nowMs),
    label: `最近 ${days} 天`,
    days,
  };
}

/** 窗口的可读描述，用于页头与提示。 */
export function describeHistoryWindow(window: HistoryWindow): string {
  const fromMs = parseInstant(window.from);
  const toMs = parseInstant(window.to);
  if (fromMs === null || toMs === null) return `${window.label} · 时间范围无法解析`;
  return `${window.label} · ${formatHistoryTimestamp(window.from, 'minute')} → ${formatHistoryTimestamp(window.to, 'minute')}（UTC）`;
}

// -----------------------------------------------------------------------------
// 粒度可用性
// -----------------------------------------------------------------------------

export interface GranularityAvailability {
  granularity: HistoryGranularity;
  label: string;
  enabled: boolean;
  /** 被禁用时的可读原因；启用时为空。 */
  reason: string;
  retentionLabel: string;
}

/**
 * 判断每个粒度在当前窗口下是否可能返回数据。
 * 分钟级只保留 24 小时，因此 7/30/90 天窗口必须禁用分钟级并说明原因。
 */
export function granularityAvailability(window: HistoryWindow, now: Date = new Date()): GranularityAvailability[] {
  const durationMs = windowDurationMs(window);
  const nowMs = now.getTime();
  return HISTORY_GRANULARITIES.map((granularity) => {
    const retention = HISTORY_RETENTION_MS[granularity];
    const retentionLabel = `保留 ${HISTORY_RETENTION_LABELS[granularity]}`;
    if (durationMs === null || durationMs <= 0) {
      return { granularity, label: HISTORY_GRANULARITY_LABELS[granularity], enabled: false, reason: '窗口时间范围无效，无法判断粒度可用性', retentionLabel };
    }
    if (durationMs > retention) {
      return {
        granularity,
        label: HISTORY_GRANULARITY_LABELS[granularity],
        enabled: false,
        reason: `${HISTORY_GRANULARITY_LABELS[granularity]}级只${retentionLabel}，当前窗口约 ${formatDuration(durationMs)}：请改用更粗的粒度`,
        retentionLabel,
      };
    }
    const fromMs = parseInstant(window.from);
    if (fromMs !== null && fromMs < nowMs - retention) {
      return {
        granularity,
        label: HISTORY_GRANULARITY_LABELS[granularity],
        enabled: false,
        reason: `${HISTORY_GRANULARITY_LABELS[granularity]}级只${retentionLabel}，窗口起点已超出保留期：请改用更粗的粒度`,
        retentionLabel,
      };
    }
    return { granularity, label: HISTORY_GRANULARITY_LABELS[granularity], enabled: true, reason: '', retentionLabel };
  });
}

function windowDurationMs(window: HistoryWindow): number | null {
  const fromMs = parseInstant(window.from);
  const toMs = parseInstant(window.to);
  if (fromMs === null || toMs === null) return null;
  return toMs - fromMs;
}

/** 判断单个粒度是否可用。 */
export function isGranularityEnabled(window: HistoryWindow, granularity: HistoryGranularity, now: Date = new Date()): boolean {
  return granularityAvailability(window, now).find((entry) => entry.granularity === granularity)?.enabled ?? false;
}

/**
 * 返回最终生效的粒度：优先保留用户选择；若该粒度在当前窗口下不可用，
 * 则按“分钟 → 小时 → 天”的顺序退到最细的可用粒度（保留尽可能多的细节）。
 */
export function pickGranularity(window: HistoryWindow, preferred: HistoryGranularity, now: Date = new Date()): HistoryGranularity {
  const availability = granularityAvailability(window, now);
  if (availability.find((entry) => entry.granularity === preferred)?.enabled) return preferred;
  for (const candidate of ['minute', 'hour', 'day'] as const) {
    if (availability.find((entry) => entry.granularity === candidate)?.enabled) return candidate;
  }
  return preferred;
}

// -----------------------------------------------------------------------------
// 缺口合并与断点分段
// -----------------------------------------------------------------------------

export interface HistoryGapRange {
  from: string;
  to: string;
  reason: string;
  missingBuckets: number;
}

export interface HistoryBreakdown {
  /** 连续的数据点段；两段之间必须断开，不得连线。 */
  segments: HistoryPoint[][];
  /** 合并后的缺口区间（含显式缺口标记与相邻数据点之间的隐式空档）。 */
  gaps: HistoryGapRange[];
  /** 真实数据点数量（不含缺口标记）。 */
  points: number;
  /** 缺口标记数量。 */
  gapMarkers: number;
  /** 参与展示的时间桶总数（数据点 + 缺口标记）。 */
  buckets: number;
  /** 样本覆盖率（0–1）；无法计算时为 null。 */
  coverage: number | null;
  samples: number;
  expectedSamples: number;
}

function isValuePoint(point: HistoryPoint): boolean {
  return !point.gap && typeof point.value === 'number' && Number.isFinite(point.value);
}

/**
 * 把数据点拆成“可连线段”与“缺口区间”。
 *
 * 规则：
 *  - 缺口标记点（gap=true 或 value 为空）一定断开曲线，并按原因合并成区间；
 *  - 相邻数据点的时间差大于一个桶时，中间视为隐式缺口（例如写入失败没有标记）；
 *  - 空数组返回空分段，单点返回仅含一个点的段（不画线，由组件画点）。
 */
export function breakdownHistoryPoints(
  points: readonly HistoryPoint[] | null | undefined,
  granularity: HistoryGranularity,
): HistoryBreakdown {
  const bucketMs = HISTORY_BUCKET_MS[granularity] ?? HISTORY_BUCKET_MS.minute;
  const sorted = [...(points ?? [])]
    .filter((point) => parseInstant(point?.timestamp) !== null)
    .sort((left, right) => (parseInstant(left.timestamp) ?? 0) - (parseInstant(right.timestamp) ?? 0));
  const segments: HistoryPoint[][] = [];
  const gaps: HistoryGapRange[] = [];
  let current: HistoryPoint[] = [];
  let lastValueAt: number | null = null;
  let samples = 0;
  let expected = 0;

  const closeSegment = () => {
    if (current.length) {
      segments.push(current);
      current = [];
    }
  };
  const pushGap = (from: number, to: number, reason: string, missingBuckets: number) => {
    const previous = gaps[gaps.length - 1];
    if (previous && parseInstant(previous.to) === from && previous.reason === reason) {
      previous.to = toISOString(to);
      previous.missingBuckets += missingBuckets;
      return;
    }
    gaps.push({ from: toISOString(from), to: toISOString(to), reason, missingBuckets });
  };

  for (const point of sorted) {
    const at = parseInstant(point.timestamp);
    if (at === null) continue;
    if (!isValuePoint(point)) {
      closeSegment();
      pushGap(at, at + bucketMs, point.gapReason?.trim() || '该时间桶没有采集到样本', 1);
      lastValueAt = null;
      continue;
    }
    if (lastValueAt === null) {
      closeSegment();
    } else if (at - lastValueAt > bucketMs) {
      closeSegment();
      const missing = Math.max(1, Math.round((at - lastValueAt) / bucketMs) - 1);
      pushGap(lastValueAt + bucketMs, at, '相邻数据点之间存在未采集的时间桶', missing);
    } else if (at - lastValueAt < bucketMs) {
      // 时间桶重复或乱序：开启新段，避免画出回折线。
      closeSegment();
    }
    current.push(point);
    lastValueAt = at;
    samples += Number.isFinite(point.samples) ? point.samples : 0;
    expected += Number.isFinite(point.expectedSamples) ? point.expectedSamples : 0;
  }
  closeSegment();

  const valuePoints = sorted.filter(isValuePoint).length;
  return {
    segments,
    gaps,
    points: valuePoints,
    gapMarkers: sorted.length - valuePoints,
    buckets: sorted.length,
    coverage: expected > 0 ? Math.min(1, samples / expected) : null,
    samples,
    expectedSamples: expected,
  };
}

/** 统计摘要（用于页头与页签提示），空数据返回全 0 而不是 null。 */
export function summarizeHistory(stats: HistorySeriesStats | null | undefined): { points: number; gapMarkers: number; samples: number; coverage: number | null } {
  const points = Number.isFinite(stats?.points) ? Number(stats?.points) : 0;
  const gapMarkers = Number.isFinite(stats?.gapMarkers) ? Number(stats?.gapMarkers) : 0;
  const samples = Number.isFinite(stats?.samples) ? Number(stats?.samples) : 0;
  const coverage = typeof stats?.coverage === 'number' && Number.isFinite(stats.coverage) ? stats.coverage : null;
  return { points, gapMarkers, samples, coverage };
}

// -----------------------------------------------------------------------------
// 基线比较
// -----------------------------------------------------------------------------

export type HistoryComparisonKind = 'previous-equal-window' | 'previous-period' | 'same-period-shift';

export interface HistoryComparisonRange {
  kind: HistoryComparisonKind;
  label: string;
  /** 对比窗口（基线）的绝对范围。 */
  baselineFrom: string;
  baselineTo: string;
}

/**
 * 计算与后端一致的三类比较基线区间：
 *  - previous-equal-window：紧邻当前窗口之前的等长窗口；
 *  - previous-period：最近一个完整桶与其上一个桶；
 *  - same-period-shift：分钟级回看一日，小时/天级回看一周。
 */
export function comparisonRanges(from: string, to: string, granularity: HistoryGranularity): HistoryComparisonRange[] {
  const fromMs = parseInstant(from);
  const toMs = parseInstant(to);
  if (fromMs === null || toMs === null || toMs <= fromMs) return [];
  const bucketMs = HISTORY_BUCKET_MS[granularity] ?? HISTORY_BUCKET_MS.hour;
  const duration = toMs - fromMs;
  const lastComplete = Math.floor(toMs / bucketMs) * bucketMs - bucketMs;
  const shift = granularity === 'minute' ? 24 * 3_600_000 : 7 * 24 * 3_600_000;
  return [
    {
      kind: 'previous-equal-window',
      label: '前序等长窗口',
      baselineFrom: toISOString(fromMs - duration),
      baselineTo: toISOString(fromMs),
    },
    {
      kind: 'previous-period',
      label: '环比（上一周期）',
      baselineFrom: toISOString(lastComplete - bucketMs),
      baselineTo: toISOString(lastComplete),
    },
    {
      kind: 'same-period-shift',
      label: granularity === 'minute' ? '同比（上一日同时段）' : '同比（上一周同时段）',
      baselineFrom: toISOString(fromMs - shift),
      baselineTo: toISOString(toMs - shift),
    },
  ];
}

export type HistoryChangeTone = 'positive' | 'danger' | 'neutral' | 'warning' | 'pending';

export interface HistoryChangeDescription {
  state: HistoryComparisonEntry['state'];
  /** 短标签，例如 “+19.05%”、“样本不足”。 */
  label: string;
  /** 解释性说明。 */
  detail: string;
  tone: HistoryChangeTone;
  percent: number | null;
}

/**
 * 把比较结果翻译成可展示文案。
 * 样本不足时永远只说“样本不足”，不给出变化率（路线图 12.2）。
 */
export function describeHistoryComparison(entry: HistoryComparisonEntry | null | undefined, unit = ''): HistoryChangeDescription {
  if (!entry) {
    return { state: 'not-collected', label: '未采集', detail: '尚未拿到该基线比较的结果', tone: 'pending', percent: null };
  }
  const suffix = unit ? ` ${unit}` : '';
  switch (entry.state) {
    case 'sufficient': {
      const percent = typeof entry.change?.percent === 'number' && Number.isFinite(entry.change.percent) ? entry.change.percent : null;
      if (percent === null) {
        return { state: entry.state, label: '已计算', detail: '变化率不可用', tone: 'neutral', percent: null };
      }
      const direction = entry.change?.direction ?? 'flat';
      const tone: HistoryChangeTone = direction === 'up' ? 'danger' : direction === 'down' ? 'positive' : 'neutral';
      const currentMean = formatValue(entry.current.mean, suffix);
      const baselineMean = formatValue(entry.baseline.mean, suffix);
      return {
        state: entry.state,
        label: `${percent > 0 ? '+' : ''}${percent.toFixed(2)}%`,
        detail: `均值 ${currentMean}，对比窗口 ${baselineMean}（${entry.baseline.points} 个桶 / ${entry.baseline.samples} 个样本）`,
        tone,
        percent,
      };
    }
    case 'insufficient-samples':
      return {
        state: entry.state,
        label: '样本不足',
        detail: entry.reason?.trim() || `当前 ${entry.current.points} 个桶 / 对比窗口 ${entry.baseline.points} 个桶，达不到最小样本数 ${HISTORY_COMPARISON_MINIMUM_SAMPLES}`,
        tone: 'warning',
        percent: null,
      };
    case 'zero-baseline':
      return {
        state: entry.state,
        label: '基线为 0',
        detail: entry.reason?.trim() || '对比窗口均值为 0，无法计算变化率百分比',
        tone: 'pending',
        percent: null,
      };
    default:
      return {
        state: 'not-collected',
        label: '对比窗口无样本',
        detail: entry.reason?.trim() || '对比窗口没有任何可用样本',
        tone: 'pending',
        percent: null,
      };
  }
}

function formatValue(value: number | null | undefined, suffix: string): string {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '未采集';
  const digits = Math.abs(value) >= 100 ? 1 : 2;
  return `${value.toFixed(digits)}${suffix}`;
}

// -----------------------------------------------------------------------------
// 时间戳格式化（统一 UTC，避免同一份数据在不同时区显示不一致）
// -----------------------------------------------------------------------------

const pad = (value: number, length = 2) => String(value).padStart(length, '0');

/** 按粒度格式化时间戳；非法时间必须显式说明，不能伪装成 0 或“刚刚”。 */
export function formatHistoryTimestamp(value: string | null | undefined, granularity: HistoryGranularity): string {
  const parsed = parseInstant(value);
  if (parsed === null) return '时间无法解析';
  const date = new Date(parsed);
  const year = date.getUTCFullYear();
  const month = pad(date.getUTCMonth() + 1);
  const day = pad(date.getUTCDate());
  const hour = pad(date.getUTCHours());
  const minute = pad(date.getUTCMinutes());
  switch (granularity) {
    case 'day':
      return `${year}-${month}-${day}`;
    case 'hour':
      return `${month}-${day} ${hour}:00`;
    default:
      return `${month}-${day} ${hour}:${minute}`;
  }
}

/** 区间标签，例如 “12-01 00:00 → 12-03 12:00（UTC）”。 */
export function formatHistoryRangeLabel(from: string | null | undefined, to: string | null | undefined, granularity: HistoryGranularity): string {
  const left = formatHistoryTimestamp(from, granularity);
  const right = formatHistoryTimestamp(to, granularity);
  if (left === '时间无法解析' || right === '时间无法解析') return '时间范围无法解析';
  return `${left} → ${right}（UTC）`;
}

/** 把时长写成“3 天 / 90 天 / 2 小时”这类可读文本。 */
export function formatDuration(durationMs: number): string {
  if (!Number.isFinite(durationMs) || durationMs <= 0) return '0 分钟';
  const day = 24 * 3_600_000;
  if (durationMs >= day) {
    const days = durationMs / day;
    return Number.isInteger(days) ? `${days} 天` : `${days.toFixed(1)} 天`;
  }
  const hours = durationMs / 3_600_000;
  if (hours >= 1) return Number.isInteger(hours) ? `${hours} 小时` : `${hours.toFixed(1)} 小时`;
  const minutes = Math.max(1, Math.round(durationMs / 60_000));
  return `${minutes} 分钟`;
}

// -----------------------------------------------------------------------------
// URL 参数编解码
// -----------------------------------------------------------------------------

export const HISTORY_PARAM_PREFIX = 'h';

export const HISTORY_PARAM_KEYS = [
  'hmetric',
  'hgran',
  'hwindow',
  'hfrom',
  'hto',
  'hrun',
  'hquery',
  'hsnapshot',
  'hasset',
  'hpipeline',
] as const;

export interface HistoryCorrelationIds {
  runId?: string;
  queryId?: string;
  snapshotId?: string;
  assetId?: string;
  pipelineId?: string;
}

export interface HistoryUrlState {
  metric: string;
  granularity: HistoryGranularity;
  window: HistoryWindowKey;
  /** 仅 window=custom 时有效。 */
  from?: string;
  to?: string;
  correlation: HistoryCorrelationIds;
}

export const DEFAULT_HISTORY_URL_STATE: HistoryUrlState = {
  metric: 'throughput',
  granularity: 'hour',
  window: '7d',
  correlation: {},
};

/** 关联标识的顺序与后端 CorrelationQuery 一致。 */
export const HISTORY_CORRELATION_FIELDS: ReadonlyArray<{ key: keyof HistoryCorrelationIds; param: string; label: string; kind: string }> = [
  { key: 'runId', param: 'hrun', label: 'runId', kind: 'runId' },
  { key: 'queryId', param: 'hquery', label: 'queryId', kind: 'queryId' },
  { key: 'snapshotId', param: 'hsnapshot', label: 'snapshotId', kind: 'snapshotId' },
  { key: 'assetId', param: 'hasset', label: 'assetId', kind: 'assetId' },
  { key: 'pipelineId', param: 'hpipeline', label: 'pipelineId', kind: 'pipelineId' },
];

/** 把状态编码成查询串（不含 `?`），默认值不写入，输出顺序固定。 */
export function encodeHistoryParams(state: Partial<HistoryUrlState> | null | undefined): string {
  const params = new URLSearchParams();
  if (!state) return '';
  const metric = state.metric?.trim();
  if (metric && metric !== DEFAULT_HISTORY_URL_STATE.metric) params.set('hmetric', metric);
  if (state.granularity && state.granularity !== DEFAULT_HISTORY_URL_STATE.granularity) {
    params.set('hgran', state.granularity);
  }
  if (state.window && state.window !== DEFAULT_HISTORY_URL_STATE.window) params.set('hwindow', state.window);
  if (state.window === 'custom') {
    if (state.from?.trim()) params.set('hfrom', state.from.trim());
    if (state.to?.trim()) params.set('hto', state.to.trim());
  }
  for (const field of HISTORY_CORRELATION_FIELDS) {
    const value = state.correlation?.[field.key]?.trim();
    if (value) params.set(field.param, value);
  }
  return params.toString();
}

export interface HistoryDecodeResult {
  state: HistoryUrlState;
  issues: string[];
}

/**
 * 解析 URL 里的历史参数。非法值一律回退默认并记录 issue：
 * 未知粒度/窗口、自定义窗口缺少合法时间、未知的 h* 参数。
 */
export function decodeHistoryParams(raw?: string | null): HistoryDecodeResult {
  const state: HistoryUrlState = { ...DEFAULT_HISTORY_URL_STATE, correlation: {} };
  const issues: string[] = [];
  if (!raw?.trim()) return { state, issues };
  const params = new URLSearchParams(raw);
  for (const key of params.keys()) {
    if (key.startsWith(HISTORY_PARAM_PREFIX) && !(HISTORY_PARAM_KEYS as readonly string[]).includes(key)) {
      issues.push(`未知历史参数 “${key}” 已忽略`);
    }
  }
  const metric = params.get('hmetric')?.trim();
  if (metric) state.metric = metric;

  const granularity = params.get('hgran')?.trim();
  if (granularity) {
    if ((HISTORY_GRANULARITIES as readonly string[]).includes(granularity)) {
      state.granularity = granularity as HistoryGranularity;
    } else {
      issues.push(`hgran 必须是 ${HISTORY_GRANULARITIES.join('、')} 之一，收到 “${granularity}” 已回退为小时级`);
    }
  }

  const window = params.get('hwindow')?.trim();
  if (window) {
    if ((HISTORY_WINDOW_KEYS as readonly string[]).includes(window)) {
      state.window = window as HistoryWindowKey;
    } else {
      issues.push(`hwindow 必须是 ${HISTORY_WINDOW_KEYS.join('、')} 之一，收到 “${window}” 已回退为 7 天`);
    }
  }

  if (state.window === 'custom') {
    const from = params.get('hfrom')?.trim();
    const to = params.get('hto')?.trim();
    const fromMs = parseInstant(from);
    const toMs = parseInstant(to);
    if (fromMs === null || toMs === null || fromMs >= toMs) {
      issues.push('hfrom / hto 必须是合法且递增的 RFC3339 时间，自定义窗口已回退为 7 天');
      state.window = '7d';
    } else {
      state.from = toISOString(fromMs);
      state.to = toISOString(toMs);
    }
  }

  for (const field of HISTORY_CORRELATION_FIELDS) {
    const value = params.get(field.param)?.trim();
    if (!value) continue;
    if (value.length > 200) {
      issues.push(`${field.param} 超过 200 个字符已忽略`);
      continue;
    }
    state.correlation[field.key] = value;
  }
  return { state, issues };
}

/** 把历史页签状态写回 URL，同时保留 page / qtab 等其它参数。 */
export function withHistoryInUrl(currentUrl: string, state: HistoryUrlState): string {
  const url = new URL(currentUrl);
  for (const key of HISTORY_PARAM_KEYS) url.searchParams.delete(key);
  for (const [key, value] of new URLSearchParams(encodeHistoryParams(state))) {
    url.searchParams.set(key, value);
  }
  return url.toString();
}

/** 从 location.search 读取历史页签状态。 */
export function getHistoryFromSearch(search: string): HistoryDecodeResult {
  return decodeHistoryParams(search);
}

/** URL 里是否带了历史页签参数（用于页签恢复）。 */
export function hasHistoryParams(search: string): boolean {
  if (!search) return false;
  const params = new URLSearchParams(search);
  return HISTORY_PARAM_KEYS.some((key) => params.has(key));
}

/** 是否至少提供了一个关联标识。 */
export function hasCorrelationIds(correlation: HistoryCorrelationIds | null | undefined): boolean {
  if (!correlation) return false;
  return HISTORY_CORRELATION_FIELDS.some((field) => Boolean(correlation[field.key]?.trim()));
}

/** 关联标识的可读摘要，例如 “runId=run-x · assetId=orders”。 */
export function describeCorrelationIds(correlation: HistoryCorrelationIds | null | undefined): string {
  const parts = HISTORY_CORRELATION_FIELDS
    .map((field) => {
      const value = correlation?.[field.key]?.trim();
      return value ? `${field.label}=${value}` : '';
    })
    .filter(Boolean);
  return parts.length ? parts.join(' · ') : '未提供关联标识';
}

// -----------------------------------------------------------------------------
// 接口地址
// -----------------------------------------------------------------------------

export const HISTORY_METRICS_API_URL = '/api/v1/history/metrics';

/**
 * 指标目录接口不可用时的内置清单：只用于渲染选项，不代表已采集历史。
 * 必须与 internal/control/history.go 的 historyMetricDefinitions 保持一致。
 */
export const HISTORY_METRIC_FALLBACKS: ReadonlyArray<{ id: string; label: string; unit: string }> = [
  { id: 'throughput', label: '实时摄取吞吐', unit: 'K evt/s' },
  { id: 'latency', label: '端到端延迟 P95', unit: 'ms' },
  { id: 'storage', label: '湖仓数据总量', unit: 'PB' },
  { id: 'jobs', label: '活跃同步链路', unit: '条' },
];

export interface HistoryApiQuery {
  metric: string;
  granularity: HistoryGranularity;
  from: string;
  to: string;
}

/** 构造 GET /api/v1/history 的地址。 */
export function buildHistoryApiUrl(query: HistoryApiQuery): string {
  const params = new URLSearchParams();
  params.set('metric', query.metric);
  params.set('granularity', query.granularity);
  params.set('from', query.from);
  params.set('to', query.to);
  return `/api/v1/history?${params.toString()}`;
}

/** 构造 GET /api/v1/history/correlation 的地址；没有任何标识时返回 null。 */
export function buildHistoryCorrelationApiUrl(correlation: HistoryCorrelationIds | null | undefined): string | null {
  if (!hasCorrelationIds(correlation)) return null;
  const params = new URLSearchParams();
  for (const field of HISTORY_CORRELATION_FIELDS) {
    const value = correlation?.[field.key]?.trim();
    if (value) params.set(field.kind, value);
  }
  return `/api/v1/history/correlation?${params.toString()}`;
}

// -----------------------------------------------------------------------------
// 空状态
// -----------------------------------------------------------------------------

export interface HistoryEmptyState {
  state: DataState;
  title: string;
  hint: string;
}

/**
 * 三种空状态必须区分（路线图 12.4）：
 *  - not-collected：尚未积累历史，不能编造曲线；
 *  - empty：窗口在已积累范围内但没有采样点（采集中断）；
 *  - collection-failed：请求失败，不是“没有数据”。
 */
export function describeHistoryEmptyState(state: DataState | string | null | undefined, reason?: string): HistoryEmptyState {
  switch (state) {
    case 'not-collected':
      return {
        state: 'not-collected',
        title: '尚无历史 · 尚未积累',
        hint: reason?.trim() || '长期历史从控制面首次运行开始积累，启动前的样本不会被回填，也不使用插值或 0 占位',
      };
    case 'empty':
      return {
        state: 'empty',
        title: '该窗口无数据',
        hint: reason?.trim() || '该时间窗口位于已积累历史范围内，但没有采集到任何样本（采集中断）',
      };
    case 'collection-failed':
      return {
        state: 'collection-failed',
        title: '采集失败',
        hint: reason?.trim() || '请求失败或控制面不可达，本次结果不可用；这不代表没有历史',
      };
    case 'not-connected':
      return {
        state: 'not-connected',
        title: '未接入',
        hint: reason?.trim() || '控制面没有挂载长期历史存储',
      };
    case 'permission-denied':
      return {
        state: 'permission-denied',
        title: '权限受限',
        hint: reason?.trim() || '当前身份无权读取长期历史',
      };
    default:
      return {
        state: 'empty',
        title: '无可用数据',
        hint: reason?.trim() || '当前范围内没有可展示的历史数据',
      };
  }
}

/** 序列是否带有可绘制的真实数据点。 */
export function hasHistoryData(series: HistorySeries | null | undefined): boolean {
  if (!series) return false;
  return summarizeHistory(series.stats).points > 0;
}

/** 证据来源标签：演示种子必须显式标注“非真实历史”。 */
export function describeHistoryOrigin(series: HistorySeries | null | undefined): string {
  if (!series) return '未采集';
  if (series.demoSeed) return '演示种子 · 非真实历史';
  if (series.timestampSource === 'demo-seed') return '演示种子 · 非真实历史';
  if (series.evidence?.origin === 'simulation') return '模拟生成器采样 · 非实测';
  if (series.evidence?.origin === 'runtime') return '运行时采集';
  return '来源未标注';
}

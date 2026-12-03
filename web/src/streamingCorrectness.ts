import type {
  BackpressureLevel,
  BackpressureState,
  CheckpointHistory,
  CheckpointStatus,
  ConsumerLag,
  DeadLetterRecords,
  DuplicateWriteRisk,
  ExactlyOnceVerdict,
  ReplayImpact,
  ReplayRequest,
  RestoreDrill,
  RestoreDrillResult,
  SavepointState,
  SourceProgress,
  StateSizeTrend,
  StreamingBlock,
  StreamingCorrectness,
  StreamingOperationalState,
  StreamingSourcePositionType,
  WatermarkState,
} from './types';
import { formatRunBytes, formatRunDuration, formatRunRows, formatRunTimestamp } from './pipelineRuns.ts';
import type { RunTone } from './pipelineRuns.ts';

/**
 * 流处理正确性页签的纯函数与文案（步骤 08）。
 *
 * 原则：
 *  - 未知枚举、缺失值与非法数值一律显式说明（未采集 / 未知状态 / 不可计算），
 *    不回落到“健康”“已验证”或 0；
 *  - 配置意图与验证证据分开描述：exactly-once 的 configured-only 只能显示“仅配置”，
 *    绝不写成“已验证”（路线图 3.3）；
 *  - 状态大小趋势至少需要 3 个采样点才给方向结论，样本不足时只展示数据不结论；
 *  - paused 链路的区块必须显示“未采集 + 原因”，不能渲染成分区为空或零 lag。
 */

export type StreamingTone = RunTone;

function isFiniteNumber(value?: number | null): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

function isNonNegative(value?: number | null): value is number {
  return isFiniteNumber(value) && value >= 0;
}

/* ---------------------------------------------------------------------------
 * 数值、位点与时间格式化
 * ------------------------------------------------------------------------- */

/** 计数：0 是真实值；缺失、负数与非数字显示未采集。 */
export function formatLagCount(value?: number | null): string {
  if (!isNonNegative(value)) return '未采集';
  return value.toLocaleString('zh-CN');
}

/** offset 是单调递增的位点，缺失显示未采集，不做“0 即没有”的推断。 */
export function formatOffset(value?: number | null): string {
  if (!isNonNegative(value)) return '未采集';
  return `offset ${value.toLocaleString('zh-CN')}`;
}

/** 位点延迟：秒 → “2 秒”“31 分钟”“1 小时 2 分”“2 天 3 小时”；缺失显示未采集。 */
export function formatPositionDelay(seconds?: number | null): string {
  if (!isNonNegative(seconds)) return '未采集';
  const rounded = Math.round(seconds);
  if (rounded < 60) return `${rounded} 秒`;
  const minutes = Math.floor(rounded / 60);
  if (minutes < 60) return `${minutes} 分钟`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) {
    const remainder = minutes % 60;
    return remainder ? `${hours} 小时 ${remainder} 分` : `${hours} 小时`;
  }
  const days = Math.floor(hours / 24);
  const remainderHours = hours % 24;
  return remainderHours ? `${days} 天 ${remainderHours} 小时` : `${days} 天`;
}

/** 状态大小：复用运行域字节口径；缺失显示未采集。 */
export function formatStateSize(bytes?: number | null): string {
  const formatted = formatRunBytes(bytes);
  return formatted === '未采集' ? '未采集' : formatted;
}

export function describeLagTrend(trend?: string | null): { text: string; tone: StreamingTone } {
  switch ((trend ?? '').trim()) {
    case 'rising':
      return { text: '持续升高', tone: 'danger' };
    case 'stable':
      return { text: '稳定', tone: 'positive' };
    case 'falling':
      return { text: '回落中', tone: 'info' };
    default:
      return { text: '趋势未采集', tone: 'neutral' };
  }
}

export interface LagSummary {
  available: boolean;
  totalText: string;
  maxPartitionText: string;
  peakText: string;
  collectedText: string;
  trendText: string;
  tone: StreamingTone;
  note: string;
}

export function summarizeLag(lag?: ConsumerLag | null): LagSummary {
  if (!lag) {
    return {
      available: false,
      totalText: '总 lag 未采集',
      maxPartitionText: '最大 lag 分区未采集',
      peakText: '峰值 lag 时间未采集',
      collectedText: '采集时间未采集',
      trendText: '趋势未采集',
      tone: 'pending',
      note: '尚未获取分区 lag 明细；0 不代表没有积压。',
    };
  }
  const trend = describeLagTrend(lag.lagTrend);
  const total = isNonNegative(lag.totalLag) ? lag.totalLag : null;
  const maxPartition = isFiniteNumber(lag.maxLagPartitionId)
    ? `分区 ${lag.maxLagPartitionId}（${formatLagCount(lag.maxLag)} 条）`
    : '最大 lag 分区未采集';
  return {
    available: true,
    totalText: total === null ? '总 lag 未采集' : `${formatLagCount(total)} 条`,
    maxPartitionText: maxPartition,
    peakText: lag.peakLagAt ? formatRunTimestamp(lag.peakLagAt) : '峰值 lag 时间未记录',
    collectedText: lag.collectedAt ? formatRunTimestamp(lag.collectedAt) : '演示数据未记录采集时刻',
    trendText: trend.text,
    tone: total !== null && total === 0 ? 'positive' : trend.tone,
    note: lag.note?.trim() || '数据来源未标注。',
  };
}

/* ---------------------------------------------------------------------------
 * CDC 位点
 * ------------------------------------------------------------------------- */

export function describeSourceType(type?: StreamingSourcePositionType | string | null): string {
  switch (type) {
    case 'postgres-wal':
      return 'PostgreSQL WAL';
    case 'mysql-binlog':
      return 'MySQL Binlog';
    case 'kafka-offset':
      return 'Kafka Offset';
    default:
      return '未知来源类型';
  }
}

export interface SourceProgressSummary {
  available: boolean;
  typeText: string;
  currentText: string;
  consumedText: string;
  lagText: string;
  lagTone: StreamingTone;
  note: string;
}

export function summarizeSourceProgress(source?: SourceProgress | null): SourceProgressSummary {
  if (!source) {
    return {
      available: false,
      typeText: '来源类型未采集',
      currentText: '当前位置未采集',
      consumedText: '已消费位点未采集',
      lagText: '位点延迟未采集',
      lagTone: 'pending',
      note: '尚未获取 CDC 位点；0 秒不代表已追平。',
    };
  }
  const delay = isNonNegative(source.lagSeconds) ? source.lagSeconds : null;
  return {
    available: true,
    typeText: describeSourceType(source.sourceType),
    currentText: source.currentPosition?.trim() || '当前位置未采集',
    consumedText: source.consumedPosition?.trim() || '已消费位点未采集',
    lagText: delay === null ? '位点延迟未采集' : `位点延迟 ${formatPositionDelay(delay)}`,
    lagTone: delay === null ? 'pending' : delay <= 10 ? 'positive' : delay <= 300 ? 'warning' : 'danger',
    note: source.note?.trim() || source.positionSource?.trim() || '位点来源未标注。',
  };
}

/* ---------------------------------------------------------------------------
 * Watermark 与 late data
 * ------------------------------------------------------------------------- */

export interface WatermarkSummary {
  available: boolean;
  watermarkText: string;
  lagText: string;
  lateText: string;
  thresholdText: string;
  exceededText: string;
  configNote: string;
  tone: StreamingTone;
  note: string;
}

export function summarizeWatermark(state?: WatermarkState | null): WatermarkSummary {
  if (!state) {
    return {
      available: false,
      watermarkText: '当前 watermark 未采集',
      lagText: '事件时间延迟未采集',
      lateText: '乱序与 late data 未采集',
      thresholdText: '允许延迟配置未采集',
      exceededText: '超阈值时间未采集',
      configNote: '配置意图未知',
      tone: 'pending',
      note: '尚未获取 watermark；0 不代表没有迟到数据。',
    };
  }
  const threshold = isNonNegative(state.allowedLatenessSeconds) ? state.allowedLatenessSeconds : null;
  const lagSeconds = isNonNegative(state.eventTimeLagSeconds) ? state.eventTimeLagSeconds : null;
  const late = isNonNegative(state.lateRecords) ? state.lateRecords : null;
  return {
    available: true,
    watermarkText: state.currentWatermark ? formatRunTimestamp(state.currentWatermark) : '当前 watermark 未记录',
    lagText: lagSeconds === null ? '事件时间延迟未采集' : `事件时间延迟 ${formatPositionDelay(lagSeconds)}`,
    lateText: `乱序 ${formatLagCount(state.outOfOrderRecords)} 条 · late data ${formatLagCount(late)} 条`,
    thresholdText: threshold === null ? '允许延迟配置未采集' : `允许最大延迟 ${formatPositionDelay(threshold)}`,
    exceededText: state.lastThresholdExceededAt ? `最近超过阈值：${formatRunTimestamp(state.lastThresholdExceededAt)}` : '未记录超过阈值的事件',
    configNote: state.allowedLatenessSource?.trim() || '允许延迟来源未标注',
    // 是否超阈值只依据后端记录的超阈值事件，不用 watermark 延迟自行推断。
    tone: state.lastThresholdExceededAt ? 'danger' : late !== null && late > 0 ? 'warning' : 'positive',
    note: state.note?.trim() || state.observationWindow?.trim() || '观察窗口未标注。',
  };
}

/* ---------------------------------------------------------------------------
 * Checkpoint 历史与 state 趋势
 * ------------------------------------------------------------------------- */

export interface CheckpointStatusDescription {
  status: CheckpointStatus | null;
  label: string;
  tone: StreamingTone;
  hint: string;
}

const CHECKPOINT_STATUS_DESCRIPTIONS: Record<CheckpointStatus, CheckpointStatusDescription> = {
  completed: { status: 'completed', label: '已完成', tone: 'positive', hint: 'checkpoint 已完成，状态可用于恢复' },
  'in-progress': { status: 'in-progress', label: '进行中', tone: 'info', hint: 'checkpoint 尚未结束，不参与失败计数' },
  failed: { status: 'failed', label: '失败', tone: 'danger', hint: 'checkpoint 失败，需查看失败原因并确认恢复点' },
  timeout: { status: 'timeout', label: '超时', tone: 'danger', hint: 'checkpoint 超过配置的 timeout 阈值' },
  aborted: { status: 'aborted', label: '已放弃', tone: 'warning', hint: 'checkpoint 被作业重启或人工操作放弃' },
};

const UNKNOWN_CHECKPOINT_STATUS: CheckpointStatusDescription = {
  status: null,
  label: '未知 checkpoint 状态',
  tone: 'neutral',
  hint: '后端返回了前端未识别的 checkpoint 状态，按未知处理',
};

export function describeCheckpointStatus(status?: CheckpointStatus | string | null): CheckpointStatusDescription {
  if (!status) return UNKNOWN_CHECKPOINT_STATUS;
  return CHECKPOINT_STATUS_DESCRIPTIONS[status as CheckpointStatus] ?? UNKNOWN_CHECKPOINT_STATUS;
}

export interface StateSizeTrendDescription {
  available: boolean;
  chartable: boolean;
  samplesText: string;
  directionText: string;
  deltaText: string;
  growthText: string;
  note: string;
}

/**
 * 状态大小趋势结论：至少 3 个采样点才给出方向；只有 1-2 个点时仅展示数据。
 * 0 表示尚无采样，不是“大小为零”。
 */
export function describeStateSizeTrend(trend?: StateSizeTrend | null): StateSizeTrendDescription {
  if (!trend || !Array.isArray(trend.samples) || trend.samples.length === 0) {
    return {
      available: false,
      chartable: false,
      samplesText: '状态大小采样未采集',
      directionText: '趋势未采集',
      deltaText: '差值未采集',
      growthText: '增长比例未采集',
      note: '没有状态大小采样，无法判断是否膨胀。',
    };
  }
  const sizes = trend.samples
    .map((sample) => sample.sizeBytes)
    .filter((size): size is number => isNonNegative(size));
  const samplesText = `${sizes.length} 个采样点 · ${trend.window?.trim() || '窗口未标注'} · 采样间隔 ${isNonNegative(trend.sampleIntervalSeconds) ? formatPositionDelay(trend.sampleIntervalSeconds) : '未标注'}`;
  if (sizes.length < 3) {
    return {
      available: false,
      chartable: sizes.length >= 2,
      samplesText,
      directionText: '样本不足',
      deltaText: '差值未计算',
      growthText: '增长比例未计算',
      note: `样本不足（${sizes.length} / 至少 3 个采样点），不给趋势结论。`,
    };
  }
  const first = sizes[0];
  const last = sizes[sizes.length - 1];
  const delta = last - first;
  const directionText = delta > 0 ? '增长' : delta < 0 ? '下降' : '持平';
  const growthText = delta === 0
    ? '0.0%'
    : first === 0
      ? '基准为 0，无法计算比例'
      : `${delta > 0 ? '+' : ''}${(delta / first * 100).toFixed(1)}%`;
  return {
    available: true,
    chartable: true,
    samplesText,
    directionText,
    deltaText: `${formatStateSize(Math.abs(delta))}`,
    growthText,
    note: trend.note?.trim() || '趋势基于内置演示采样。',
  };
}

export interface CheckpointStreakDescription {
  text: string;
  tone: StreamingTone;
  detail: string;
}

export function describeCheckpointStreak(history?: CheckpointHistory | null): CheckpointStreakDescription {
  if (!history || !isNonNegative(history.consecutiveFailures)) {
    return { text: '连续失败未采集', tone: 'pending', detail: '没有 checkpoint 历史，无法判断连续失败次数' };
  }
  const count = history.consecutiveFailures;
  const breakdown = `失败 ${history.failedCount ?? 0} 次 · 超时 ${history.timeoutCount ?? 0} 次 · 放弃 ${history.abortedCount ?? 0} 次`;
  if (count === 0) {
    return { text: '最近无连续失败', tone: 'positive', detail: `${breakdown}（按已采集 checkpoint 历史统计）` };
  }
  return {
    text: `连续失败 ${count} 次`,
    tone: count >= 3 ? 'danger' : 'warning',
    detail: breakdown,
  };
}

/* ---------------------------------------------------------------------------
 * Savepoint 与恢复演练
 * ------------------------------------------------------------------------- */

export function describeRestoreDrill(drill?: RestoreDrill | null): { text: string; tone: StreamingTone; detail: string } {
  if (!drill) {
    return { text: '恢复演练未采集', tone: 'pending', detail: '没有恢复演练记录，不能假设恢复路径可用' };
  }
  const result: RestoreDrillResult = drill.result;
  const when = drill.drilledAt ? formatRunTimestamp(drill.drilledAt) : '时间未记录';
  const duration = isNonNegative(drill.durationMs) ? `耗时 ${formatRunDuration(drill.durationMs)}` : '耗时未记录';
  const detail = `${when} · ${duration} · 从 ${drill.restoredFrom || '恢复点未记录'} 恢复${drill.note ? ` · ${drill.note}` : ''}`;
  switch (result) {
    case 'succeeded':
      return { text: '恢复演练成功', tone: 'positive', detail };
    case 'failed':
      return { text: '恢复演练失败', tone: 'danger', detail };
    case 'not-run':
      return { text: '尚未执行恢复演练', tone: 'warning', detail };
    default:
      return { text: '未知恢复演练结果', tone: 'neutral', detail };
  }
}

export interface SavepointSummary {
  available: boolean;
  latestText: string;
  pointsText: string;
  drillText: string;
  drillTone: StreamingTone;
  drillDetail: string;
  estimateText: string;
  estimateNote: string;
  riskText: string;
  riskTone: StreamingTone;
}

export function summarizeSavepoints(state?: SavepointState | null): SavepointSummary {
  if (!state) {
    return {
      available: false,
      latestText: '最近 savepoint 未采集',
      pointsText: '可恢复点清单未采集',
      drillText: '恢复演练未采集',
      drillTone: 'pending',
      drillDetail: '没有可恢复点，无法规划恢复路径。',
      estimateText: '恢复影响未采集',
      estimateNote: '',
      riskText: '重复写入风险未知',
      riskTone: 'pending',
    };
  }
  const drill = describeRestoreDrill(state.lastDrill);
  const risk = describeDuplicateWriteRisk(state.recoveryEstimate?.duplicateWriteRisk);
  const points = Array.isArray(state.restorePoints) ? state.restorePoints : [];
  const latest = state.latestSavepoint ?? points[0] ?? null;
  const estimate = state.recoveryEstimate;
  const affected = Array.isArray(estimate?.affectedPartitions) ? estimate.affectedPartitions.length : 0;
  return {
    available: true,
    latestText: latest
      ? `${latest.savepointId} · ${latest.createdAt ? formatRunTimestamp(latest.createdAt) : '时间未记录'} · ${formatStateSize(latest.sizeBytes)}`
      : '最近 savepoint 未记录',
    pointsText: points.length ? `${points.length} 个可恢复点（${points.filter((point) => point.resumable).length} 个可恢复）` : '可恢复点清单为空',
    drillText: drill.text,
    drillTone: drill.tone,
    drillDetail: drill.detail,
    estimateText: estimate
      ? `${affected > 0 ? `影响 ${formatLagCount(affected)} 个分区` : '受影响分区未采集（0 不代表没有影响）'} · 预计 ${formatRunRows(estimate.estimatedRows)}`
      : '恢复影响未采集',
    estimateNote: estimate?.note?.trim() || '',
    riskText: risk.label,
    riskTone: risk.tone,
  };
}

/* ---------------------------------------------------------------------------
 * Backpressure 与 subtask 倾斜
 * ------------------------------------------------------------------------- */

const BACKPRESSURE_LEVEL_TEXT: Record<BackpressureLevel, { label: string; tone: StreamingTone }> = {
  ok: { label: '无反压', tone: 'positive' },
  low: { label: '轻度反压', tone: 'info' },
  high: { label: '明显反压', tone: 'warning' },
  critical: { label: '严重反压', tone: 'danger' },
};

export function describeBackpressureLevel(level?: BackpressureLevel | string | null): { label: string; tone: StreamingTone } {
  if (!level) return { label: '反压等级未知', tone: 'neutral' };
  return BACKPRESSURE_LEVEL_TEXT[level as BackpressureLevel] ?? { label: '未知反压等级', tone: 'neutral' };
}

/**
 * 倾斜比 = 最忙 busy 率 / 最闲 busy 率。
 * 0（或缺失）表示存在 0 负载 subtask 或没有采样，倾斜比不可计算，不能显示为“1 倍”。
 */
export function describeSkewRatio(ratio?: number | null): { text: string; tone: StreamingTone; available: boolean } {
  if (!isFiniteNumber(ratio) || ratio <= 0) {
    return { text: '倾斜比不可计算', tone: 'neutral', available: false };
  }
  if (ratio <= 1.25) return { text: `倾斜比 ${ratio.toFixed(2)} · 基本均衡`, tone: 'positive', available: true };
  if (ratio <= 1.5) return { text: `倾斜比 ${ratio.toFixed(2)} · 轻度倾斜`, tone: 'info', available: true };
  if (ratio <= 2) return { text: `倾斜比 ${ratio.toFixed(2)} · 明显倾斜`, tone: 'warning', available: true };
  return { text: `倾斜比 ${ratio.toFixed(2)} · 严重倾斜`, tone: 'danger', available: true };
}

export interface BackpressureSummary {
  available: boolean;
  levelText: string;
  tone: StreamingTone;
  busyText: string;
  idleText: string;
  busiestText: string;
  idlestText: string;
  skewText: string;
  skewTone: StreamingTone;
  note: string;
}

export function summarizeBackpressure(state?: BackpressureState | null): BackpressureSummary {
  if (!state) {
    return {
      available: false,
      levelText: '反压等级未采集',
      tone: 'pending',
      busyText: 'busy 占比未采集',
      idleText: 'idle 占比未采集',
      busiestText: '最忙 subtask 未采集',
      idlestText: '最闲 subtask 未采集',
      skewText: '倾斜比不可计算',
      skewTone: 'pending',
      note: '尚未获取 backpressure；0% 不代表没有反压。',
    };
  }
  const level = describeBackpressureLevel(state.level);
  const skew = describeSkewRatio(state.skewRatio);
  const percent = (value?: number | null) => (isNonNegative(value) && value <= 100 ? `${value.toFixed(1)}%` : '未采集');
  return {
    available: true,
    levelText: level.label,
    tone: level.tone,
    busyText: percent(state.busyPercent),
    idleText: percent(state.idlePercent),
    busiestText: isFiniteNumber(state.busiestSubtask) ? `subtask ${state.busiestSubtask}` : '最忙 subtask 未采集',
    idlestText: isFiniteNumber(state.idlestSubtask) ? `subtask ${state.idlestSubtask}` : '最闲 subtask 未采集',
    skewText: skew.text,
    skewTone: skew.tone,
    note: state.note?.trim() || '反压说明未标注。',
  };
}

/* ---------------------------------------------------------------------------
 * Exactly-once 覆盖矩阵
 * ------------------------------------------------------------------------- */

export interface ExactlyOnceVerdictDescription {
  verdict: ExactlyOnceVerdict | null;
  label: string;
  tone: StreamingTone;
  detail: string;
}

export function describeExactlyOnceVerdict(verdict?: ExactlyOnceVerdict | string | null): ExactlyOnceVerdictDescription {
  switch (verdict) {
    case 'verified':
      return {
        verdict: 'verified',
        label: '已验证',
        tone: 'positive',
        detail: '全部链路段都有验证证据（端到端），配置意图与验证结果一致。',
      };
    case 'partial':
      return {
        verdict: 'partial',
        label: '部分验证',
        tone: 'warning',
        detail: '至少一段有验证证据，但仍有链路段只记录了配置意图；不能整体称为已验证。',
      };
    case 'configured-only':
      return {
        verdict: 'configured-only',
        label: '仅配置',
        tone: 'danger',
        detail: '全部链路段只有配置意图，没有任何验证证据；配置不等于已验证语义（路线图 3.3）。',
      };
    case 'unverified':
      return {
        verdict: 'unverified',
        label: '未验证',
        tone: 'danger',
        detail: '存在缺少配置意图或验证证据的链路段；不能认为已具备 exactly-once 语义。',
      };
    default:
      return {
        verdict: null,
        label: '未知判定',
        tone: 'neutral',
        detail: '后端返回了前端未识别的判定，按未验证处理。',
      };
  }
}

/* ---------------------------------------------------------------------------
 * DLQ
 * ------------------------------------------------------------------------- */

export function describeDeadLetter(records?: DeadLetterRecords | null): {
  available: boolean;
  countText: string;
  schemaText: string;
  lastText: string;
  sampleNote: string;
} {
  if (!records) {
    return { available: false, countText: 'DLQ 计数未采集', schemaText: 'Schema 不兼容记录未采集', lastText: '最近记录时间未采集', sampleNote: '没有毒消息样例。' };
  }
  const samples = Array.isArray(records.samples) ? records.samples : [];
  return {
    available: true,
    countText: `${formatLagCount(records.recordCount)} 条`,
    schemaText: `Schema 不兼容 ${formatLagCount(records.schemaIncompatibleCount)} 条`,
    lastText: records.lastRecordAt ? formatRunTimestamp(records.lastRecordAt) : '最近记录时间未记录',
    sampleNote: samples.length ? `${samples.length} 条脱敏样例` : '当前窗口没有毒消息样例',
  };
}

/* ---------------------------------------------------------------------------
 * 重放影响与重放申请
 * ------------------------------------------------------------------------- */

const DUPLICATE_WRITE_RISK_TEXT: Record<DuplicateWriteRisk, { label: string; tone: StreamingTone }> = {
  low: { label: '重复写入风险低（已验证幂等）', tone: 'positive' },
  medium: { label: '重复写入风险中（部分链路段未验证）', tone: 'warning' },
  high: { label: '重复写入风险高（缺少验证证据）', tone: 'danger' },
  unknown: { label: '重复写入风险未知（证据未采集）', tone: 'pending' },
};

export function describeDuplicateWriteRisk(risk?: DuplicateWriteRisk | string | null): { label: string; tone: StreamingTone } {
  if (!risk) return { label: '重复写入风险未知', tone: 'neutral' };
  return DUPLICATE_WRITE_RISK_TEXT[risk as DuplicateWriteRisk] ?? { label: '未知重复写入风险', tone: 'neutral' };
}

export interface ReplayImpactSummary {
  available: boolean;
  targetText: string;
  partitionText: string;
  riskText: string;
  riskTone: StreamingTone;
  outputSnapshotText: string;
  downstreamText: string;
  rowsText: string;
  approvalText: string;
  executedText: string;
  note: string;
}

export function summarizeReplayImpact(impact?: ReplayImpact | null): ReplayImpactSummary {
  if (!impact) {
    return {
      available: false,
      targetText: '重放目标未采集',
      partitionText: '受影响分区未采集',
      riskText: '重复写入风险未采集',
      riskTone: 'pending',
      outputSnapshotText: '输出快照未采集',
      downstreamText: '下游影响未评估',
      rowsText: '预计处理行数未采集',
      approvalText: '审批要求未采集',
      executedText: '执行状态未采集',
      note: '尚未获取重放影响分析。',
    };
  }
  const risk = describeDuplicateWriteRisk(impact.duplicateWriteRisk);
  const partitions = Array.isArray(impact.affectedPartitions) ? impact.affectedPartitions : [];
  const count = isNonNegative(impact.affectedPartitionCount) ? impact.affectedPartitionCount : partitions.length;
  const preview = partitions.slice(0, 3).join('、');
  return {
    available: true,
    targetText: impact.target?.trim() || '重放目标未记录',
    partitionText: count > 0 ? `${count} 个分区${preview ? `：${preview}${count > 3 ? ' 等' : ''}` : ''}` : '受影响分区未采集（0 不代表没有影响）',
    riskText: risk.label,
    riskTone: risk.tone,
    outputSnapshotText: impact.outputSnapshot?.trim() || '输出快照未采集',
    downstreamText: impact.impactEvaluated ? `${formatLagCount(impact.downstreamAssetCount)} 个下游资产` : '下游影响未评估（0 不代表没有下游）',
    rowsText: isNonNegative(impact.estimatedRows) && impact.estimatedRows > 0
      ? `${formatRunRows(impact.estimatedRows)}（上界估算）`
      : '预计处理行数未采集（0 不代表没有数据）',
    approvalText: impact.requiresApproval ? '需要人工审批' : '未声明审批要求',
    executedText: impact.executed ? '已执行' : '未执行 · executed=false',
    note: impact.note?.trim() || '仅影响分析，未执行任何重放。',
  };
}

export interface ReplayRequestSummary {
  title: string;
  detail: string;
  stateText: string;
  executed: boolean;
  tone: StreamingTone;
}

export function describeReplayRequest(request?: ReplayRequest | null): ReplayRequestSummary {
  if (!request) {
    return { title: '尚未提交重放申请', detail: '确认后这里会显示登记结果', stateText: '', executed: false, tone: 'neutral' };
  }
  if (request.executed) {
    return {
      title: '申请被标记为已执行',
      detail: '本步骤不应出现已执行的重放申请，请核对控制面实现',
      stateText: 'executed=true',
      executed: true,
      tone: 'danger',
    };
  }
  return {
    title: '重放申请已登记 · 待审批',
    detail: request.note?.trim() || '当前未连接重放通道：仅登记待审批申请，未执行任何重放。',
    stateText: `state=${request.state} · executed=false · 需要审批`,
    executed: false,
    tone: 'warning',
  };
}

/* ---------------------------------------------------------------------------
 * 区块可用性与链路形态
 * ------------------------------------------------------------------------- */

export function isBlockAvailable<T>(block?: StreamingBlock<T> | null): boolean {
  return Boolean(block && block.collected && block.value !== null && block.value !== undefined);
}

export interface BlockAvailability {
  available: boolean;
  title: string;
  reason: string;
}

export function describeBlockAvailability<T>(block: StreamingBlock<T> | null | undefined, label: string): BlockAvailability {
  if (isBlockAvailable(block)) return { available: true, title: label, reason: '' };
  const reason = block?.reason?.trim();
  return {
    available: false,
    title: label,
    reason: reason || `${label} 未采集：控制面没有返回该区块的数据。`,
  };
}

const OPERATIONAL_STATE_TEXT: Record<StreamingOperationalState, { label: string; tone: StreamingTone }> = {
  healthy: { label: '健康', tone: 'positive' },
  'lag-rising': { label: '消费积压持续升高', tone: 'danger' },
  'watermark-delay': { label: '事件时间延迟与 late data', tone: 'warning' },
  backpressure: { label: '反压与 subtask 倾斜', tone: 'danger' },
  paused: { label: '链路已暂停', tone: 'neutral' },
};

export function describeOperationalState(state?: StreamingOperationalState | string | null): { label: string; tone: StreamingTone } {
  if (!state) return { label: '流处理形态未采集', tone: 'neutral' };
  return OPERATIONAL_STATE_TEXT[state as StreamingOperationalState] ?? { label: '未知流处理形态', tone: 'neutral' };
}

export interface StreamingAvailability {
  collectedCount: number;
  totalCount: number;
  paused: boolean;
  missingLabels: string[];
  text: string;
  tone: StreamingTone;
}

/**
 * 聚合区块可用性：8 个区块逐块判断 collected 且非空。
 * paused 链路会显式列出未采集区块，避免“空表看起来像 0 lag”。
 */
export function summarizeStreamingAvailability(correctness?: StreamingCorrectness | null): StreamingAvailability {
  if (!correctness) {
    return { collectedCount: 0, totalCount: 8, paused: false, missingLabels: [], text: '流处理区块未采集', tone: 'pending' };
  }
  const blocks: Array<[string, StreamingBlock<unknown>]> = [
    ['分区 lag', correctness.consumerLag],
    ['CDC 位点', correctness.sourceProgress],
    ['Watermark', correctness.watermark],
    ['Checkpoint 历史', correctness.checkpoints],
    ['Savepoint', correctness.savepoints],
    ['Backpressure', correctness.backpressure],
    ['Exactly-once 覆盖', correctness.exactlyOnce],
    ['DLQ', correctness.deadLetter],
  ];
  const missingLabels = blocks.filter(([, block]) => !isBlockAvailable(block)).map(([label]) => label);
  const collectedCount = blocks.length - missingLabels.length;
  const paused = correctness.operationalState === 'paused' || correctness.pipelineStatus === 'paused';
  return {
    collectedCount,
    totalCount: blocks.length,
    paused,
    missingLabels,
    text: missingLabels.length === 0
      ? `${blocks.length} 个区块全部已采集`
      : `${collectedCount} / ${blocks.length} 个区块已采集${paused ? '（链路已暂停）' : ''}`,
    tone: missingLabels.length === 0 ? 'positive' : paused ? 'neutral' : 'warning',
  };
}

/** 状态大小趋势的等价数据表行：图形不可用时仍然有完整数据。 */
export function buildStateSizeRows(trend?: StateSizeTrend | null): Array<{ index: number; sizeText: string; deltaText: string }> {
  const samples = Array.isArray(trend?.samples) ? trend.samples : [];
  return samples.map((sample, position) => {
    const previous = position > 0 ? samples[position - 1]?.sizeBytes : null;
    const delta = isNonNegative(sample.sizeBytes) && isNonNegative(previous) ? sample.sizeBytes - previous : null;
    return {
      index: isFiniteNumber(sample.sampleIndex) ? sample.sampleIndex : position + 1,
      sizeText: formatStateSize(sample.sizeBytes),
      deltaText: delta === null ? '—' : delta === 0 ? '持平' : `${delta > 0 ? '+' : '-'}${formatStateSize(Math.abs(delta))}`,
    };
  });
}

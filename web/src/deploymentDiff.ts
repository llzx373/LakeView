import type {
  ConfigCategory,
  ConfigChangeType,
  ConfigDiff,
  ConfigDiffItem,
  ConfigDrift,
  ConfigDriftItem,
  ConfigRiskLevel,
  DefinitionChangeKind,
  DefinitionDiff,
  DefinitionDiffLine,
  DeploymentEnvironment,
  DeploymentPhase,
  DeploymentPhaseRecord,
  DeploymentPhaseState,
  DeploymentRollbackRequest,
  DeploymentStatus,
  DriftState,
  PerformanceImpact,
  PerformanceVerdict,
  RollbackHistoryEntry,
  RollbackImpact,
  RollbackResult,
  RollbackState,
  RollbackTarget,
} from './types.ts';

/**
 * 部署版本页签的纯函数：三状态文案与语气、配置差异与风险、定义文本差异、
 * 性能对比文案、漂移三态、回滚可行性与影响范围摘要。
 *
 * 四条不可破坏的规则：
 *  1. 已应用不等于已验证：appliedNotVerified=true 时固定输出「已应用但未验证」，
 *     不允许出现「已验证」的肯定语气；
 *  2. 性能差异只是相关性观察：任何结论都要同时输出非因果声明；
 *  3. 未采集不是一致、不是 0：缺失值一律写「未采集」，未知枚举写「未知」；
 *  4. 回滚只登记申请：文案必须说明需要审批、仅登记、未执行。
 */

export type DeploymentTone = 'healthy' | 'warning' | 'danger' | 'neutral';

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

function isKnown<T extends string>(value: unknown, labels: Record<T, string>): value is T {
  return typeof value === 'string' && Object.prototype.hasOwnProperty.call(labels, value);
}

function trimmed(value?: string | null): string {
  return typeof value === 'string' ? value.trim() : '';
}

function pad(value: number): string {
  return String(value).padStart(2, '0');
}

// ---------------------------------------------------------------------------
// 枚举标签
// ---------------------------------------------------------------------------

export const DEPLOYMENT_ENVIRONMENT_LABELS: Record<DeploymentEnvironment, string> = {
  production: '生产',
  staging: '预发',
};

export function deploymentEnvironmentLabel(value: unknown): string {
  return isKnown(value, DEPLOYMENT_ENVIRONMENT_LABELS) ? DEPLOYMENT_ENVIRONMENT_LABELS[value] : '未知环境';
}

export const DEPLOYMENT_PHASE_LABELS: Record<DeploymentPhase, string> = {
  planned: '计划',
  applied: '已应用',
  verified: '已验证',
};

export function deploymentPhaseLabel(value: unknown): string {
  return isKnown(value, DEPLOYMENT_PHASE_LABELS) ? DEPLOYMENT_PHASE_LABELS[value] : '未知阶段';
}

export const DEPLOYMENT_PHASE_STATE_LABELS: Record<DeploymentPhaseState, string> = {
  completed: '已完成',
  pending: '未开始',
  'not-collected': '未采集',
};

export function deploymentPhaseStateLabel(value: unknown): string {
  return isKnown(value, DEPLOYMENT_PHASE_STATE_LABELS) ? DEPLOYMENT_PHASE_STATE_LABELS[value] : '未知状态';
}

export const CONFIG_CATEGORY_LABELS: Record<ConfigCategory, string> = {
  parallelism: '并行度',
  checkpoint: 'Checkpoint',
  source: '数据源连接',
  auth: '认证引用',
  sink: 'Sink 配置',
  resource: '资源配置',
};

export function configCategoryLabel(value: unknown): string {
  return isKnown(value, CONFIG_CATEGORY_LABELS) ? CONFIG_CATEGORY_LABELS[value] : '未知分类';
}

export const CONFIG_CHANGE_TYPE_LABELS: Record<ConfigChangeType, string> = {
  added: '新增',
  removed: '删除',
  modified: '修改',
};

export function configChangeTypeLabel(value: unknown): string {
  return isKnown(value, CONFIG_CHANGE_TYPE_LABELS) ? CONFIG_CHANGE_TYPE_LABELS[value] : '未知变更';
}

export function configChangeTypeTone(value: unknown): DeploymentTone {
  switch (value) {
    case 'added':
      return 'warning';
    case 'removed':
      return 'danger';
    case 'modified':
      return 'neutral';
    default:
      return 'neutral';
  }
}

export const CONFIG_RISK_LABELS: Record<ConfigRiskLevel, string> = {
  none: '无风险',
  low: '低风险',
  medium: '中风险',
  high: '高风险',
};

export function configRiskLabel(value: unknown): string {
  return isKnown(value, CONFIG_RISK_LABELS) ? CONFIG_RISK_LABELS[value] : '未知风险';
}

export function configRiskTone(value: unknown): DeploymentTone {
  switch (value) {
    case 'high':
      return 'danger';
    case 'medium':
      return 'warning';
    case 'low':
      return 'neutral';
    case 'none':
      return 'healthy';
    default:
      return 'neutral';
  }
}

export const DEFINITION_CHANGE_KIND_LABELS: Record<DefinitionChangeKind, string> = {
  added: '新增',
  removed: '删除',
  context: '未变更',
};

export function definitionChangeKindLabel(value: unknown): string {
  return isKnown(value, DEFINITION_CHANGE_KIND_LABELS) ? DEFINITION_CHANGE_KIND_LABELS[value] : '未知行';
}

export function definitionChangeKindTone(value: unknown): DeploymentTone {
  switch (value) {
    case 'added':
      return 'warning';
    case 'removed':
      return 'danger';
    case 'context':
      return 'neutral';
    default:
      return 'neutral';
  }
}

export const PERFORMANCE_VERDICT_LABELS: Record<PerformanceVerdict, string> = {
  associated: '关联（时间窗口观察）',
  'not-associated': '未观察到关联',
  'insufficient-samples': '样本不足',
};

export function performanceVerdictLabel(value: unknown): string {
  return isKnown(value, PERFORMANCE_VERDICT_LABELS) ? PERFORMANCE_VERDICT_LABELS[value] : '未知判定';
}

export function performanceVerdictTone(value: unknown): DeploymentTone {
  switch (value) {
    case 'associated':
      return 'warning';
    case 'not-associated':
      return 'healthy';
    case 'insufficient-samples':
      return 'neutral';
    default:
      return 'neutral';
  }
}

export const DRIFT_STATE_LABELS: Record<DriftState, string> = {
  matches: '一致',
  drifted: '已漂移',
  'not-collected': '未采集',
};

export function driftStateLabel(value: unknown): string {
  return isKnown(value, DRIFT_STATE_LABELS) ? DRIFT_STATE_LABELS[value] : '未知状态';
}

export function driftStateTone(value: unknown): DeploymentTone {
  switch (value) {
    case 'matches':
      return 'healthy';
    case 'drifted':
      return 'warning';
    case 'not-collected':
      return 'neutral';
    default:
      return 'neutral';
  }
}

export const ROLLBACK_RESULT_LABELS: Record<RollbackResult, string> = {
  succeeded: '回滚成功',
  failed: '回滚失败',
  'not-executed': '未执行',
};

export function rollbackResultLabel(value: unknown): string {
  return isKnown(value, ROLLBACK_RESULT_LABELS) ? ROLLBACK_RESULT_LABELS[value] : '未知结果';
}

export function rollbackResultTone(value: unknown): DeploymentTone {
  switch (value) {
    case 'succeeded':
      return 'healthy';
    case 'failed':
      return 'danger';
    case 'not-executed':
      return 'neutral';
    default:
      return 'neutral';
  }
}

// ---------------------------------------------------------------------------
// 格式化
// ---------------------------------------------------------------------------

export function formatDeploymentTimestamp(value?: string | null): string {
  if (!value) return '未采集';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '时间无法解析';
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

/** 指标值：缺失写未采集；0 是有效值。 */
export function formatDeploymentMetric(value?: number | null, unit?: string): string {
  if (!isFiniteNumber(value)) return '未采集';
  const formatted = Number.isInteger(value) ? value.toLocaleString('zh-CN') : value.toLocaleString('zh-CN', { maximumFractionDigits: 2 });
  return unit ? `${formatted} ${unit}` : formatted;
}

/** 变化百分比：缺失写未采集；正值带 +，负值使用 −。 */
export function formatDeploymentSignedPercent(value?: number | null): string {
  if (!isFiniteNumber(value)) return '未采集';
  const magnitude = Math.abs(value).toLocaleString('zh-CN', { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  if (value === 0) return '0.0%';
  return value > 0 ? `+${magnitude}%` : `−${magnitude}%`;
}

/** 变化百分点：缺失写未采集。 */
export function formatDeploymentSignedPoints(value?: number | null): string {
  if (!isFiniteNumber(value)) return '未采集';
  const magnitude = Math.abs(value).toLocaleString('zh-CN', { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  if (value === 0) return '0.0 个百分点';
  return value > 0 ? `+${magnitude} 个百分点` : `−${magnitude} 个百分点`;
}

// ---------------------------------------------------------------------------
// 三状态
// ---------------------------------------------------------------------------

export interface DeploymentPhaseDescription {
  label: string;
  stateLabel: string;
  tone: DeploymentTone;
  atText: string;
  byText: string;
  note: string;
  reached: boolean;
}

export function describeDeploymentPhase(record?: DeploymentPhaseRecord | null): DeploymentPhaseDescription {
  if (!record) {
    return { label: '未知阶段', stateLabel: '未采集', tone: 'neutral', atText: '未采集', byText: '未采集', note: '阶段记录未采集', reached: false };
  }
  const tone: DeploymentTone = record.state === 'completed' ? 'healthy' : record.state === 'not-collected' ? 'warning' : 'neutral';
  return {
    label: record.phaseLabel || deploymentPhaseLabel(record.phase),
    stateLabel: record.stateLabel || deploymentPhaseStateLabel(record.state),
    tone,
    atText: formatDeploymentTimestamp(record.at),
    byText: trimmed(record.by) || '未采集',
    note: trimmed(record.note) || '未声明说明',
    reached: record.state === 'completed',
  };
}

export interface DeploymentStatusDescription {
  stageLabel: string;
  tone: DeploymentTone;
  summary: string;
  note: string;
  appliedNotVerified: boolean;
  verifiedText: string;
  planned: DeploymentPhaseDescription;
  applied: DeploymentPhaseDescription;
  verified: DeploymentPhaseDescription;
}

/**
 * 三状态文案：appliedNotVerified 时固定写「已应用但未验证」，
 * 即使后端 summary 被改成肯定语气也不会被原样透传。
 */
export function describeDeploymentStatus(status?: DeploymentStatus | null): DeploymentStatusDescription {
  if (!status) {
    return {
      stageLabel: '状态未采集',
      tone: 'neutral',
      summary: '部署状态未采集',
      note: '没有三状态记录：不能判断计划、应用或验证是否完成。',
      appliedNotVerified: false,
      verifiedText: '未采集',
      planned: describeDeploymentPhase(null),
      applied: describeDeploymentPhase(null),
      verified: describeDeploymentPhase(null),
    };
  }
  const appliedNotVerified = Boolean(status.appliedNotVerified) || (status.applied?.state === 'completed' && status.verified?.state !== 'completed');
  const verifiedText = status.verified?.state === 'completed' ? '已验证' : status.verified?.state === 'not-collected' ? '验证证据未采集' : '尚未验证';
  let stageLabel: string;
  let tone: DeploymentTone;
  if (appliedNotVerified) {
    stageLabel = '已应用但未验证';
    tone = 'warning';
  } else if (status.stage === 'verified') {
    stageLabel = '已验证';
    tone = 'healthy';
  } else if (status.stage === 'applied') {
    // stage=applied 但没有 appliedNotVerified 说明记录不完整：仍按未验证处理。
    stageLabel = '已应用但未验证';
    tone = 'warning';
  } else if (status.stage === 'planned') {
    stageLabel = '计划中';
    tone = 'neutral';
  } else {
    stageLabel = '未知阶段';
    tone = 'neutral';
  }
  const declaredSummary = trimmed(status.summary);
  let summary = declaredSummary || stageLabel;
  if (appliedNotVerified && !summary.includes('已应用但未验证')) {
    summary = `已应用但未验证：${declaredSummary || '部署后验证证据未采集'}`;
  }
  if (!appliedNotVerified && status.stage === 'verified' && !summary.includes('已验证')) {
    summary = `已验证：${declaredSummary || '计划、已应用与验证证据均已登记'}`;
  }
  return {
    stageLabel,
    tone,
    summary,
    note: trimmed(status.note) || '未声明状态说明',
    appliedNotVerified,
    verifiedText,
    planned: describeDeploymentPhase(status.planned),
    applied: describeDeploymentPhase(status.applied),
    verified: describeDeploymentPhase(status.verified),
  };
}

// ---------------------------------------------------------------------------
// 配置差异
// ---------------------------------------------------------------------------

export interface ConfigDiffItemDescription {
  changeText: string;
  beforeText: string;
  afterText: string;
  riskText: string;
  secretText: string;
  tone: DeploymentTone;
  categoryLabel: string;
}

function configValueText(value?: string | null): string {
  const text = trimmed(value);
  return text || '—';
}

export function describeConfigDiffItem(item?: ConfigDiffItem | null): ConfigDiffItemDescription {
  if (!item) {
    return {
      changeText: '配置差异条目未采集',
      beforeText: '未采集',
      afterText: '未采集',
      riskText: '未采集',
      secretText: '',
      tone: 'neutral',
      categoryLabel: '未知分类',
    };
  }
  const before = configValueText(item.before);
  const after = configValueText(item.after);
  let changeText: string;
  switch (item.changeType) {
    case 'added':
      changeText = `新增 ${after}`;
      break;
    case 'removed':
      changeText = `删除 ${before}`;
      break;
    case 'modified':
      changeText = `${before} → ${after}`;
      break;
    default:
      changeText = `${before} → ${after}（未知变更类型）`;
  }
  const riskText = `${item.riskLabel || configRiskLabel(item.risk)}：${trimmed(item.riskNote) || '未声明风险说明'}`;
  const secretText = item.sensitive ? `密钥只以引用出现：${trimmed(item.secretReference) || '未标注引用名'}（不展示明文）` : '';
  return {
    changeText,
    beforeText: before,
    afterText: after,
    riskText,
    secretText,
    tone: configRiskTone(item.risk),
    categoryLabel: item.categoryLabel || configCategoryLabel(item.category),
  };
}

export interface ConfigDiffDescription {
  missing: boolean;
  isEmpty: boolean;
  summary: string;
  tone: DeploymentTone;
  changedText: string;
  riskText: string;
  secretNote: string;
  reason: string;
}

export function describeConfigDiff(diff?: ConfigDiff | null): ConfigDiffDescription {
  const secretNote = trimmed(diff?.secretHandlingNote) || '配置差异只允许出现密钥引用，不得出现明文密钥。';
  if (!diff || diff.state !== 'collected') {
    return {
      missing: true,
      isEmpty: true,
      summary: trimmed(diff?.reason) || '配置差异未采集',
      tone: 'neutral',
      changedText: '未采集',
      riskText: '未采集',
      secretNote,
      reason: trimmed(diff?.reason) || '配置差异未采集：没有可比较的前后配置。',
    };
  }
  if (!Array.isArray(diff.items) || diff.items.length === 0) {
    return {
      missing: false,
      isEmpty: true,
      summary: trimmed(diff.reason) || '该部署相对上一版本没有配置变化',
      tone: 'healthy',
      changedText: '0 项变化',
      riskText: '0 项风险',
      secretNote,
      reason: '',
    };
  }
  const from = trimmed(diff.fromVersion) || '上一版本';
  const to = trimmed(diff.toVersion) || '当前版本';
  return {
    missing: false,
    isEmpty: false,
    summary: `${from} → ${to}：${diff.changedCount} 项配置变化，其中 ${diff.riskCount} 项带风险标记（最高 ${diff.highestRiskLabel || configRiskLabel(diff.highestRisk)}）`,
    tone: configRiskTone(diff.highestRisk),
    changedText: `${diff.changedCount} 项变化`,
    riskText: `${diff.riskCount} 项风险 · 最高 ${diff.highestRiskLabel || configRiskLabel(diff.highestRisk)}`,
    secretNote,
    reason: '',
  };
}

// ---------------------------------------------------------------------------
// 定义差异
// ---------------------------------------------------------------------------

export function describeDefinitionDiffLine(line?: DefinitionDiffLine | null): string {
  if (!line) return '定义差异行未采集';
  const kind = line.kindLabel || definitionChangeKindLabel(line.kind);
  const summary = trimmed(line.summary);
  if (summary) return `${kind}：${summary}`;
  if (line.kind === 'added') return `新增：${line.after || '（空行）'}`;
  if (line.kind === 'removed') return `删除：${line.before || '（空行）'}`;
  return `未变更：${line.after || line.before || '（空行）'}`;
}

export interface DefinitionDiffDescription {
  missing: boolean;
  hasChanges: boolean;
  stateText: string;
  summary: string;
  changedText: string;
  tone: DeploymentTone;
  reason: string;
  note: string;
}

export function describeDefinitionDiff(diff?: DefinitionDiff | null): DefinitionDiffDescription {
  if (!diff || diff.state !== 'collected') {
    const reason = trimmed(diff?.reason) || '定义差异未采集：没有可比较的前后定义文本。';
    return { missing: true, hasChanges: false, stateText: '未采集', summary: reason, changedText: '未采集', tone: 'neutral', reason, note: trimmed(diff?.note) };
  }
  const hasChanges = diff.changedLines > 0;
  return {
    missing: false,
    hasChanges,
    stateText: '已比对',
    summary: trimmed(diff.summary) || (hasChanges ? `变更 ${diff.changedLines} 行` : '没有检测到定义文本差异'),
    changedText: hasChanges ? `变更 ${diff.changedLines} 行（新增 ${diff.addedLines} / 删除 ${diff.removedLines}）` : '0 行变化',
    tone: hasChanges ? 'warning' : 'healthy',
    reason: '',
    note: trimmed(diff.note),
  };
}

// ---------------------------------------------------------------------------
// 性能对比
// ---------------------------------------------------------------------------

export interface PerformanceMetricDescription {
  label: string;
  beforeText: string;
  afterText: string;
  changeText: string;
  tone: DeploymentTone;
}

function metricChangeTone(value: number | null | undefined, betterWhenNegative: boolean): DeploymentTone {
  if (!isFiniteNumber(value) || value === 0) return 'neutral';
  const worse = betterWhenNegative ? value > 0 : value < 0;
  return worse ? 'warning' : 'healthy';
}

export interface PerformanceImpactDescription {
  verdictLabel: string;
  tone: DeploymentTone;
  insufficient: boolean;
  p95: PerformanceMetricDescription;
  throughput: PerformanceMetricDescription;
  failureRate: PerformanceMetricDescription;
  sampleText: string;
  beforeWindowText: string;
  afterWindowText: string;
  associationNote: string;
  causalityNote: string;
  reason: string;
}

/** 固定声明：任何性能结论都必须带上这句，不允许省略。 */
export const PERFORMANCE_CAUSALITY_FALLBACK = '相关性观测，非因果证明：要建立因果关系需要变更对照、回放实验或分阶段灰度证据。';

function windowRangeText(window?: PerformanceImpact['before'] | null): string {
  if (!window || !window.from || !window.to) return '绝对时间范围未采集';
  return `${formatDeploymentTimestamp(window.from)} → ${formatDeploymentTimestamp(window.to)}（${window.durationMinutes} 分钟）`;
}

export function describePerformanceImpact(impact?: PerformanceImpact | null): PerformanceImpactDescription {
  const causalityNote = trimmed(impact?.causalityNote) || PERFORMANCE_CAUSALITY_FALLBACK;
  if (!impact) {
    return {
      verdictLabel: '未采集',
      tone: 'neutral',
      insufficient: true,
      p95: { label: 'P95 延迟', beforeText: '未采集', afterText: '未采集', changeText: '未采集', tone: 'neutral' },
      throughput: { label: '吞吐', beforeText: '未采集', afterText: '未采集', changeText: '未采集', tone: 'neutral' },
      failureRate: { label: '失败率', beforeText: '未采集', afterText: '未采集', changeText: '未采集', tone: 'neutral' },
      sampleText: '样本数未采集',
      beforeWindowText: '绝对时间范围未采集',
      afterWindowText: '绝对时间范围未采集',
      associationNote: '关联判定规则未采集',
      causalityNote,
      reason: '性能影响未采集：没有部署前后窗口。',
    };
  }
  const insufficient = impact.verdict === 'insufficient-samples' || impact.state !== 'collected';
  const before = impact.before;
  const after = impact.after;
  return {
    verdictLabel: impact.verdictLabel || performanceVerdictLabel(impact.verdict),
    tone: performanceVerdictTone(impact.verdict),
    insufficient,
    p95: {
      label: 'P95 延迟',
      beforeText: formatDeploymentMetric(before?.p95LatencyMs, 'ms'),
      afterText: formatDeploymentMetric(after?.p95LatencyMs, 'ms'),
      changeText: formatDeploymentSignedPercent(impact.p95ChangePercent),
      tone: metricChangeTone(impact.p95ChangePercent, true),
    },
    throughput: {
      label: '吞吐',
      beforeText: formatDeploymentMetric(before?.throughputPerSecond, 'evt/s'),
      afterText: formatDeploymentMetric(after?.throughputPerSecond, 'evt/s'),
      changeText: formatDeploymentSignedPercent(impact.throughputChangePercent),
      tone: metricChangeTone(impact.throughputChangePercent, false),
    },
    failureRate: {
      label: '失败率',
      beforeText: formatDeploymentMetric(before?.failureRatePercent, '%'),
      afterText: formatDeploymentMetric(after?.failureRatePercent, '%'),
      changeText: formatDeploymentSignedPoints(impact.failureRateChangePoints),
      tone: metricChangeTone(impact.failureRateChangePoints, true),
    },
    sampleText: `部署前 ${before?.sampleCount ?? 0} 个样本 · 部署后 ${after?.sampleCount ?? 0} 个样本（最低要求 ${impact.minSamplesPerWindow}）`,
    beforeWindowText: windowRangeText(before),
    afterWindowText: windowRangeText(after),
    associationNote: trimmed(impact.associationNote) || '关联判定规则未采集',
    causalityNote,
    reason: trimmed(impact.reason) || (insufficient ? '样本不足：不能把少量样本当作退化结论。' : ''),
  };
}

export interface DeploymentPerformanceWindowCheck {
  enoughSamples: boolean;
  sampleText: string;
}

/** 单个窗口的样本校验：供图表与表格说明「样本是否足够」。 */
export function checkPerformanceWindow(window: PerformanceImpact['before'] | null | undefined, minSamples?: number): DeploymentPerformanceWindowCheck {
  const required = isFiniteNumber(minSamples) ? minSamples : 12;
  const count = isFiniteNumber(window?.sampleCount) ? window.sampleCount : 0;
  return {
    enoughSamples: count >= required,
    sampleText: `${count} / ${required} 个样本`,
  };
}

// ---------------------------------------------------------------------------
// 配置漂移
// ---------------------------------------------------------------------------

export interface DriftItemDescription {
  stateLabel: string;
  tone: DeploymentTone;
  comparisonText: string;
  definedText: string;
  actualText: string;
  note: string;
  sourceText: string;
}

export function describeDriftItem(item?: ConfigDriftItem | null): DriftItemDescription {
  if (!item) {
    return {
      stateLabel: '未采集',
      tone: 'neutral',
      comparisonText: '漂移条目未采集',
      definedText: '未采集',
      actualText: '未采集',
      note: '未采集',
      sourceText: '未采集',
    };
  }
  const defined = trimmed(item.definedValue) || '未采集';
  const actual = trimmed(item.actualValue) || '未采集';
  let comparisonText: string;
  switch (item.state) {
    case 'matches':
      comparisonText = `定义值 ${defined} = 实际值 ${actual}`;
      break;
    case 'drifted':
      comparisonText = `定义值 ${defined} ≠ 实际值 ${actual}`;
      break;
    case 'not-collected':
      comparisonText = `实际值未采集（定义值 ${defined}）：不能判定为一致`;
      break;
    default:
      comparisonText = `状态未知：定义值 ${defined} / 实际值 ${actual}`;
  }
  return {
    stateLabel: item.stateLabel || driftStateLabel(item.state),
    tone: driftStateTone(item.state),
    comparisonText,
    definedText: defined,
    actualText: actual,
    note: trimmed(item.note) || '未声明说明',
    sourceText: trimmed(item.source) || '来源未标注',
  };
}

export interface ConfigDriftDescription {
  missing: boolean;
  summary: string;
  tone: DeploymentTone;
  countsText: string;
  sourceNote: string;
  note: string;
  drifted: boolean;
}

export function describeConfigDrift(drift?: ConfigDrift | null): ConfigDriftDescription {
  const sourceNote = trimmed(drift?.actualSourceNote) || '实际运行值来源未声明。';
  if (!drift || drift.state !== 'collected') {
    const summary = trimmed(drift?.reason) || '配置漂移未采集：没有实际运行值可对比。';
    return { missing: true, summary, tone: 'neutral', countsText: '未采集', sourceNote, note: summary, drifted: false };
  }
  const items = Array.isArray(drift.items) ? drift.items : [];
  if (items.length === 0) {
    return {
      missing: false,
      summary: '没有可对比的配置项：不能说明没有漂移',
      tone: 'neutral',
      countsText: '0 项',
      sourceNote,
      note: trimmed(drift.note) || '没有可对比的配置项。',
      drifted: false,
    };
  }
  return {
    missing: false,
    summary: trimmed(drift.summary) || `一致 ${drift.matchedCount} 项 · 漂移 ${drift.driftedCount} 项 · 未采集 ${drift.notCollectedCount} 项`,
    tone: drift.driftedCount > 0 ? 'warning' : drift.notCollectedCount > 0 ? 'neutral' : 'healthy',
    countsText: `一致 ${drift.matchedCount} 项 · 漂移 ${drift.driftedCount} 项 · 未采集 ${drift.notCollectedCount} 项`,
    sourceNote,
    note: trimmed(drift.note) || '未采集不等于一致：没有实际值就无法判断漂移。',
    drifted: drift.driftedCount > 0,
  };
}

// ---------------------------------------------------------------------------
// 回滚
// ---------------------------------------------------------------------------

export interface RollbackImpactDescription {
  missing: boolean;
  tone: DeploymentTone;
  summary: string;
  consumersText: string;
  reason: string;
}

export function describeRollbackImpact(impact?: RollbackImpact | null): RollbackImpactDescription {
  if (!impact || impact.state !== 'collected') {
    const reason = trimmed(impact?.reason) || '回滚影响范围未采集：无法从血缘推算下游资产数量。';
    return { missing: true, tone: 'neutral', summary: '影响范围未采集', consumersText: '未采集', reason };
  }
  const names = Array.isArray(impact.consumerNames) ? impact.consumerNames.filter((name) => trimmed(name)) : [];
  return {
    missing: false,
    tone: impact.maskedConsumerCount > 0 ? 'warning' : 'neutral',
    summary: `下游 ${impact.downstreamCount} 个消费者（可见 ${impact.visibleConsumerCount} · 权限遮罩 ${impact.maskedConsumerCount}），最远 ${impact.maxDistance} 跳`,
    consumersText: names.length ? names.join('、') : '没有可见消费者名称',
    reason: trimmed(impact.impactNote) || '影响范围复用血缘影响分析，多跳与非表消费者需单独复核。',
  };
}

export interface RollbackTargetDescription {
  versionText: string;
  eligibleText: string;
  tone: DeploymentTone;
  reason: string;
  deployedAtText: string;
  digestText: string;
}

export function describeRollbackTarget(target?: RollbackTarget | null): RollbackTargetDescription {
  if (!target) {
    return { versionText: '未采集', eligibleText: '未采集', tone: 'neutral', reason: '回滚目标未采集', deployedAtText: '未采集', digestText: '未采集' };
  }
  return {
    versionText: `${trimmed(target.version) || '未知版本'}（${trimmed(target.deploymentId) || '未标注部署'}）`,
    eligibleText: target.eligible ? '可回滚（需审批）' : '不可回滚',
    tone: target.eligible ? 'warning' : 'neutral',
    reason: trimmed(target.reason) || (target.eligible ? '该版本已完成验证且摘要可解析。' : '未说明不可回滚原因'),
    deployedAtText: formatDeploymentTimestamp(target.deployedAt),
    digestText: trimmed(target.artifactDigest) || '摘要未采集',
  };
}

export interface RollbackHistoryDescription {
  text: string;
  tone: DeploymentTone;
  timeText: string;
  failureReason: string;
  note: string;
}

export function describeRollbackHistoryEntry(entry?: RollbackHistoryEntry | null): RollbackHistoryDescription {
  if (!entry) {
    return { text: '回滚记录未采集', tone: 'neutral', timeText: '未采集', failureReason: '', note: '未采集' };
  }
  return {
    text: `${entry.resultLabel || rollbackResultLabel(entry.result)}：${trimmed(entry.fromVersion) || '未采集'} → ${trimmed(entry.toVersion) || '未采集'}`,
    tone: rollbackResultTone(entry.result),
    timeText: formatDeploymentTimestamp(entry.completedAt ?? entry.requestedAt),
    failureReason: trimmed(entry.failureReason),
    note: trimmed(entry.note) || '未声明说明',
  };
}

export interface RollbackStateDescription {
  missing: boolean;
  rollbackableText: string;
  tone: DeploymentTone;
  reason: string;
  targetText: string;
  approvalText: string;
  executionBoundary: string;
  lastRollbackText: string;
  lastRollbackTone: DeploymentTone;
  impact: RollbackImpactDescription;
  note: string;
  canRequest: boolean;
}

/** 固定执行边界：回滚只登记申请，绝不执行。 */
export const ROLLBACK_EXECUTION_FALLBACK = '回滚属于高风险操作：只登记待审批申请，绝不执行回滚、不切换 Artifact、不回退配置。';

export function describeRollbackState(rollback?: RollbackState | null): RollbackStateDescription {
  const impact = describeRollbackImpact(rollback?.impact);
  const executionBoundary = trimmed(rollback?.executionBoundary) || ROLLBACK_EXECUTION_FALLBACK;
  if (!rollback || rollback.state !== 'collected') {
    const reason = trimmed(rollback?.reason) || '回滚证据未采集。';
    return {
      missing: true,
      rollbackableText: '回滚证据未采集',
      tone: 'neutral',
      reason,
      targetText: '未采集',
      approvalText: rollback?.requiresApproval === false ? '未要求审批（异常）' : '需要人工审批 · 仅登记，不执行',
      executionBoundary,
      lastRollbackText: '未采集',
      lastRollbackTone: 'neutral',
      impact,
      note: reason,
      canRequest: false,
    };
  }
  const canRequest = Boolean(rollback.rollbackable && rollback.recommendedTarget?.eligible);
  const target = rollback.recommendedTarget ?? rollback.targets?.find((candidate) => candidate.eligible) ?? null;
  const last = describeRollbackHistoryEntry(rollback.lastRollback ?? null);
  const hasHistory = Array.isArray(rollback.history) && rollback.history.length > 0;
  const lastRollbackText = rollback.lastRollback
    ? last.text
    : hasHistory
      ? '最近回滚未标注（存在历史但缺少最近记录）'
      : '没有回滚记录（未执行）';
  return {
    missing: false,
    rollbackableText: canRequest ? '可回滚（需人工审批）' : '不可回滚',
    tone: canRequest ? 'warning' : 'neutral',
    reason: trimmed(rollback.rollbackableReason) || (canRequest ? '存在已完成的验证目标。' : '没有可用回滚目标，原因未声明。'),
    targetText: target ? describeRollbackTarget(target).versionText : '没有可用回滚目标',
    approvalText: rollback.requiresApproval ? '需要人工审批 · 仅登记，不执行' : '未要求审批（异常，回滚必须审批）',
    executionBoundary,
    lastRollbackText,
    lastRollbackTone: last.tone,
    impact,
    note: trimmed(rollback.note) || '回滚申请只登记不执行。',
    canRequest,
  };
}

export interface RollbackRequestDescription {
  title: string;
  tone: DeploymentTone;
  stateText: string;
  approvalText: string;
  executedText: string;
  targetText: string;
  impactText: string;
  reason: string;
  note: string;
}

export function describeRollbackRequest(request?: DeploymentRollbackRequest | null): RollbackRequestDescription {
  if (!request) {
    return {
      title: '回滚申请未采集',
      tone: 'neutral',
      stateText: '未采集',
      approvalText: '未采集',
      executedText: '未采集',
      targetText: '未采集',
      impactText: '未采集',
      reason: '',
      note: '回滚申请未采集。',
    };
  }
  return {
    title: `回滚申请 ${trimmed(request.requestId) || '未标注 ID'}`,
    tone: 'warning',
    stateText: request.state === 'pending' ? '待审批（pending）' : '未知状态',
    approvalText: request.requiresApproval ? '需要人工审批' : '未要求审批（异常）',
    executedText: request.executed ? '已执行（异常：本页只登记申请）' : '未执行（executed=false）',
    targetText: `${trimmed(request.currentVersion) || '未采集'} → ${trimmed(request.targetVersion) || '未采集'}（${trimmed(request.targetDeploymentId) || '未标注部署'}）`,
    impactText: describeRollbackImpact(request.impact).summary,
    reason: trimmed(request.reason),
    note: trimmed(request.note) || '只登记待审批申请，未执行任何回滚动作。',
  };
}

// ---------------------------------------------------------------------------
// 选择与汇总
// ---------------------------------------------------------------------------

/** 默认选中列表中第一条已应用（或已验证）的部署；没有已应用部署时回落到第一条。 */
export function resolveDefaultDeploymentId(items: readonly { id: string; status?: DeploymentStatus | null }[]): string | null {
  if (!items.length) return null;
  const applied = items.find((item) => item.status?.applied?.state === 'completed');
  return applied?.id ?? items[0].id;
}

/** 默认选中列表中的第一条部署；当前选中项不在列表时回落到第一条。 */
export function resolveDeploymentSelection(items: readonly { id: string }[], selectedId?: string | null): string | null {
  if (!items.length) return null;
  const wanted = trimmed(selectedId);
  return items.some((item) => item.id === wanted) ? wanted : items[0].id;
}

/** 回滚入口是否可用：必须可回滚且找到可用的推荐目标。 */
export function canRequestRollback(rollback?: RollbackState | null): boolean {
  if (!rollback || rollback.state !== 'collected' || !rollback.rollbackable) return false;
  if (rollback.requiresApproval !== true) return false;
  return Boolean(rollback.recommendedTarget?.eligible);
}

/** 影响范围摘要：用于确认对话框顶部的一行文字。 */
export function summarizeRollbackImpact(impact?: RollbackImpact | null): string {
  const described = describeRollbackImpact(impact);
  if (described.missing) return described.summary;
  const names = impact && Array.isArray(impact.consumerNames) ? impact.consumerNames.filter((name) => trimmed(name)) : [];
  return names.length ? `${described.summary}：${names.join('、')}` : described.summary;
}

/** 判断运行值是否只是密钥引用（与后端一致），用于展示时的二次保护。 */
export function looksLikeSecretReference(value?: string | null): boolean {
  const lower = trimmed(value).toLowerCase();
  return lower.startsWith('ref://') || lower.startsWith('vault://') || lower.startsWith('secretref://');
}

/** 三状态徽章集合：计划 / 已应用 / 已验证各自一个，便于表格逐列渲染。 */
export function describeDeploymentPhaseBadges(status?: DeploymentStatus | null): Array<{ phase: DeploymentPhase; label: string; stateLabel: string; tone: DeploymentTone; reached: boolean }> {
  const described = describeDeploymentStatus(status);
  return [
    { phase: 'planned', label: described.planned.label, stateLabel: described.planned.stateLabel, tone: described.planned.tone, reached: described.planned.reached },
    { phase: 'applied', label: described.applied.label, stateLabel: described.applied.stateLabel, tone: described.applied.tone, reached: described.applied.reached },
    { phase: 'verified', label: described.verified.label, stateLabel: described.verified.stateLabel, tone: described.verified.tone, reached: described.verified.reached },
  ];
}

/** 判断后端返回的明细是否是可渲染的部署对象（防御性检查）。 */
export function isDeploymentDetailLike(value: unknown): value is { deployment: { id: string } } {
  return isRecord(value) && isRecord(value.deployment) && typeof value.deployment.id === 'string';
}

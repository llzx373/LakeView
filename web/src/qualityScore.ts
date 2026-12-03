import type {
  Asset,
  QualityAckStatus,
  QualityAssetSummary,
  QualityBaselineState,
  QualityComparison,
  QualityCoverage,
  QualityDimension,
  QualityDimensionCoverage,
  QualityDrift,
  QualityDriftState,
  QualityFollowUpStatus,
  QualityIncidentSeverity,
  QualityIncidentStatus,
  QualityResultStatus,
  QualityRuleScope,
  QualityScore,
  QualityScoreState,
  QualityThreshold,
  QualityTimelineStage,
  QualityTrend,
} from './types';
import type { StatusTone } from './assetProfile.ts';
import { MISSING_ASSET_VALUE } from './assetViews.ts';

/**
 * 质量页签的展示纯函数（步骤 06）。
 *
 * 原则：
 * - 没有规则就没有分数：not-collected 状态只显示“未采集”；
 * - 有规则但全部未运行：显示“未运行”，不能当成通过或 0 分；
 * - 样本不足：显示“样本不足”，不给漂移结论；
 * - 未知枚举一律回落到保守状态，不猜测通过或健康；
 * - 事故只做展示与证据，后续行动始终标注“未执行”。
 */

export const QUALITY_DIMENSION_ORDER: readonly QualityDimension[] = [
  'completeness',
  'uniqueness',
  'not-null',
  'validity',
  'consistency',
  'timeliness',
];

export interface QualityEnumDescription {
  key: string;
  label: string;
  tone: StatusTone;
  detail: string;
  fallback?: boolean;
}

/* ---------------------------------------------------------------------------
 * 数值与比例
 * ------------------------------------------------------------------------- */

function trimZeros(value: string): string {
  return value.includes('.') ? value.replace(/0+$/, '').replace(/\.$/, '') : value;
}

function formatPercentValue(percent: number): string {
  const magnitude = Math.abs(percent);
  const digits = magnitude >= 1 ? 2 : magnitude >= 0.01 ? 3 : 4;
  return trimZeros(percent.toFixed(digits));
}

/** 质量分展示为一位小数；空值与非法值显示“未采集”，不显示 0。 */
export function formatQualityScoreValue(value?: number | null): string {
  if (typeof value !== 'number' || !Number.isFinite(value)) return MISSING_ASSET_VALUE;
  return value.toFixed(1);
}

/** 通过率格式化为百分比；空值表示该窗口未运行。 */
export function formatQualityRate(value?: number | null): string {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '未运行';
  return `${formatPercentValue(value)}%`;
}

/** 实际值/期望值展示：比例类单位换算为百分比，其余保留单位文本。 */
export function formatQualityValue(value?: number | null, unit?: string | null): string {
  if (typeof value !== 'number' || !Number.isFinite(value)) return MISSING_ASSET_VALUE;
  const trimmedUnit = unit?.trim() ?? '';
  if (trimmedUnit === '比例') return `${formatPercentValue(value * 100)}%`;
  const number = value.toLocaleString('zh-CN', { maximumFractionDigits: 4 });
  return trimmedUnit ? `${number} ${trimmedUnit}` : number;
}

/** 失败行数与失败比例：比例缺失时只说明失败行数，不把缺失显示成 0%。 */
export function formatFailureRatio(failedRows?: number | null, ratio?: number | null): string {
  const rows = typeof failedRows === 'number' && Number.isFinite(failedRows)
    ? `${failedRows.toLocaleString('zh-CN')} 行`
    : '失败行数未采集';
  if (typeof ratio !== 'number' || !Number.isFinite(ratio) || ratio < 0) {
    return `${rows} · 失败比例未采集`;
  }
  return `${rows} · ${formatPercentValue(ratio * 100)}%`;
}

function formatThresholdBound(value: number, unit: string): string {
  return unit === '比例' ? `${formatPercentValue(value * 100)}%` : `${value}`;
}

function formatThresholdNumber(value: number, unit: string): string {
  if (unit === '比例') return `${formatPercentValue(value * 100)}%`;
  return unit ? `${value} ${unit}` : `${value}`;
}

/** 阈值文本优先采用服务端给出的 display；缺失时由比较方式与数值回退拼装。 */
export function formatQualityThreshold(threshold?: QualityThreshold | null): string {
  if (!threshold) return '阈值未采集';
  const display = threshold.display?.trim();
  if (display) return display;
  const comparison = describeQualityComparison(threshold.comparison);
  if (comparison.fallback) return '阈值未采集';
  const unit = threshold.unit?.trim() ?? '';
  if (threshold.comparison === 'between') {
    if (typeof threshold.lower !== 'number' || typeof threshold.upper !== 'number') return '阈值未采集';
    const suffix = unit && unit !== '比例' ? ` ${unit}` : '';
    return `between ${formatThresholdBound(threshold.lower, unit)} 和 ${formatThresholdBound(threshold.upper, unit)}${suffix}`;
  }
  if (typeof threshold.value !== 'number' || !Number.isFinite(threshold.value)) return '阈值未采集';
  return `${comparison.label} ${formatThresholdNumber(threshold.value, unit)}`;
}

/* ---------------------------------------------------------------------------
 * 状态枚举
 * ------------------------------------------------------------------------- */

const SCORE_STATES: Record<QualityScoreState, QualityEnumDescription & { hasScore: boolean }> = {
  calculated: {
    key: 'calculated',
    label: '已计算',
    tone: 'positive',
    detail: '由规则结果加权推导，标记为估算值，不代表完整质量结论',
    hasScore: true,
  },
  'not-collected': {
    key: 'not-collected',
    label: '未采集',
    tone: 'neutral',
    detail: '该资产没有任何质量规则；没有规则就没有质量分',
    hasScore: false,
  },
  'not-run': {
    key: 'not-run',
    label: '未运行',
    tone: 'pending',
    detail: '已有规则但全部未执行；未运行不等于通过',
    hasScore: false,
  },
};

export interface QualityScoreStateDescription extends QualityEnumDescription {
  state: QualityScoreState;
  hasScore: boolean;
}

/** 质量分状态标签与语气；空值与未知值回落到“未采集”。 */
export function describeQualityScoreState(state?: string | null): QualityScoreStateDescription {
  const normalized = state?.trim();
  if (!normalized) {
    return { ...SCORE_STATES['not-collected'], state: 'not-collected', hasScore: false, fallback: true };
  }
  const known = SCORE_STATES[normalized as QualityScoreState];
  if (known) return { ...known, state: normalized as QualityScoreState };
  return {
    key: 'unknown',
    label: '未采集',
    tone: 'neutral',
    detail: `质量分状态 ${normalized} 不在受支持枚举内，按未采集处理`,
    state: 'not-collected',
    hasScore: false,
    fallback: true,
  };
}

export interface QualityScoreDisplay {
  state: QualityScoreState;
  label: string;
  hasScore: boolean;
  detail: string;
  tone: StatusTone;
}

/**
 * 质量分展示：只有 calculated 且 value 是有限数字时才显示分数。
 * 无规则 / 全部未运行 / 分数缺失都只显示状态文案。
 */
export function describeQualityScore(score?: QualityScore | null): QualityScoreDisplay {
  if (!score) {
    return { state: 'not-collected', label: MISSING_ASSET_VALUE, hasScore: false, detail: '质量分尚未采集', tone: 'neutral' };
  }
  const state = describeQualityScoreState(score.scoreState);
  if (!state.hasScore) {
    return { state: state.state, label: state.label, hasScore: false, detail: state.detail, tone: state.tone };
  }
  if (typeof score.value !== 'number' || !Number.isFinite(score.value)) {
    return { state: 'not-collected', label: MISSING_ASSET_VALUE, hasScore: false, detail: '规则已计算但接口没有返回分数', tone: 'neutral' };
  }
  const partial = score.partial ? '；仍有规则未运行，分数只覆盖已执行规则' : '';
  return {
    state: 'calculated',
    label: formatQualityScoreValue(score.value),
    hasScore: true,
    detail: `由 ${score.evaluatedRuleCount} 条已执行规则加权推导${partial}`,
    tone: 'positive',
  };
}

/** 资产列表的质量摘要展示：无规则时明确写“无规则”，不显示数字。 */
export interface QualitySummaryDisplay {
  state: QualityScoreState;
  label: string;
  hasScore: boolean;
  ruleText: string;
  failedText: string;
  tone: StatusTone;
}

export function describeQualitySummary(summary?: QualityAssetSummary | null): QualitySummaryDisplay {
  if (!summary) {
    return { state: 'not-collected', label: MISSING_ASSET_VALUE, hasScore: false, ruleText: MISSING_ASSET_VALUE, failedText: '', tone: 'neutral' };
  }
  if (!summary.evidence?.origin || summary.evidence.origin === 'unknown') {
    return { state: 'not-collected', label: MISSING_ASSET_VALUE, hasScore: false, ruleText: MISSING_ASSET_VALUE, failedText: '', tone: 'neutral' };
  }
  const state = describeQualityScoreState(summary.scoreState);
  const ruleCount = Number.isFinite(summary.ruleCount) ? Math.max(0, summary.ruleCount) : 0;
  const ruleText = ruleCount > 0 ? `${ruleCount} 条规则` : '无规则';
  const failed = Number.isFinite(summary.failedRuleCount) ? Math.max(0, summary.failedRuleCount) : 0;
  const warning = Number.isFinite(summary.warningRuleCount) ? Math.max(0, summary.warningRuleCount) : 0;
  const open = Number.isFinite(summary.openIncidentCount) ? Math.max(0, summary.openIncidentCount) : 0;
  const failedText = [
    failed > 0 ? `${failed} 条失败` : '',
    warning > 0 ? `${warning} 条警告` : '',
    open > 0 ? `${open} 个未处理事故` : '',
  ].filter(Boolean).join(' · ');
  if (state.state === 'calculated' && typeof summary.score === 'number' && Number.isFinite(summary.score)) {
    return { state: 'calculated', label: formatQualityScoreValue(summary.score), hasScore: true, ruleText, failedText, tone: 'positive' };
  }
  if (state.state === 'calculated') {
    return { state: 'not-collected', label: MISSING_ASSET_VALUE, hasScore: false, ruleText, failedText, tone: 'neutral' };
  }
  if (state.state === 'not-run' && ruleCount > 0) {
    return { state: 'not-run', label: '未运行', hasScore: false, ruleText, failedText, tone: 'pending' };
  }
  if (ruleCount === 0) {
    return { state: 'not-collected', label: '无规则', hasScore: false, ruleText, failedText, tone: 'neutral' };
  }
  return { state: state.state, label: state.label, hasScore: false, ruleText, failedText, tone: state.tone };
}

const RESULT_STATUSES: Record<QualityResultStatus, QualityEnumDescription> = {
  pass: { key: 'pass', label: '通过', tone: 'positive', detail: '实际值满足阈值' },
  fail: { key: 'fail', label: '失败', tone: 'danger', detail: '实际值未满足阈值，需要调查与处理' },
  warn: { key: 'warn', label: '警告', tone: 'warning', detail: '接近或轻微超出阈值，需要关注' },
  'not-run': { key: 'not-run', label: '未运行', tone: 'pending', detail: '规则未执行，不能视为通过' },
};

/** 结果状态文案与语气；未知值按未运行处理。 */
export function describeQualityResultStatus(status?: string | null): QualityEnumDescription {
  const normalized = status?.trim();
  if (!normalized) {
    return { ...RESULT_STATUSES['not-run'], fallback: true };
  }
  const known = RESULT_STATUSES[normalized as QualityResultStatus];
  if (known) return { ...known };
  return {
    key: 'unknown',
    label: '未运行',
    tone: 'pending',
    detail: `结果状态 ${normalized} 不在受支持枚举内，按未运行处理`,
    fallback: true,
  };
}

const COMPARISONS: Record<QualityComparison, string> = {
  gte: '>=',
  lte: '<=',
  eq: '==',
  between: 'between',
  anomaly: '异常检测',
};

/** 比较方式的中文/符号标签；未知值回落为“阈值未采集”。 */
export function describeQualityComparison(comparison?: string | null): { key: string; label: string; fallback: boolean } {
  const normalized = comparison?.trim();
  if (!normalized) return { key: 'not-collected', label: '阈值未采集', fallback: true };
  const known = COMPARISONS[normalized as QualityComparison];
  if (known) return { key: normalized, label: known, fallback: false };
  return { key: 'unknown', label: '阈值未采集', fallback: true };
}

const DIMENSIONS: Record<QualityDimension, string> = {
  completeness: '完整性',
  uniqueness: '唯一性',
  'not-null': '非空',
  validity: '有效性',
  consistency: '一致性',
  timeliness: '及时性',
};

/** 六个质量维度的中文标签；未知维度明确写“未知维度”。 */
export function describeQualityDimension(dimension?: string | null): { key: string; label: string; fallback: boolean } {
  const normalized = dimension?.trim();
  if (!normalized) return { key: 'unknown', label: '未知维度', fallback: true };
  const known = DIMENSIONS[normalized as QualityDimension];
  if (known) return { key: normalized, label: known, fallback: false };
  return { key: 'unknown', label: '未知维度', fallback: true };
}

/* ---------------------------------------------------------------------------
 * 规则范围与六维度矩阵
 * ------------------------------------------------------------------------- */

/** 检查范围展示；description 缺失时按 kind、字段、分区与过滤条件回退拼装。 */
export function describeQualityRuleScope(scope?: QualityRuleScope | null): string {
  if (!scope) return '范围未采集';
  const description = scope.description?.trim();
  if (description) return description;
  const columns = Array.isArray(scope.columns) ? scope.columns.filter((column) => column?.trim()) : [];
  switch (scope.kind) {
    case 'table':
      return '整表';
    case 'column':
      return columns.length ? `字段：${columns.join('、')}` : '字段范围（字段未采集）';
    case 'partition': {
      const partition = scope.partition?.trim();
      if (!partition) return '分区范围（分区条件未采集）';
      return columns.length ? `分区 ${partition} · 字段：${columns.join('、')}` : `分区 ${partition}`;
    }
    case 'subset': {
      const filter = scope.filter?.trim();
      return filter ? `过滤子集：${filter}` : '过滤子集（过滤条件未采集）';
    }
    default:
      return '范围未采集';
  }
}

export interface QualityDimensionRow {
  dimension: QualityDimension;
  label: string;
  ruleCount: number;
  enabledRuleCount: number;
  covered: boolean;
  missing: boolean;
  note: string;
}

/** 始终返回六个维度：服务端缺失的维度会显式标记为“缺失”，不会从矩阵中消失。 */
export function buildQualityDimensionMatrix(dimensions?: QualityDimensionCoverage[] | null): QualityDimensionRow[] {
  const list = Array.isArray(dimensions) ? dimensions : [];
  return QUALITY_DIMENSION_ORDER.map((dimension) => {
    const match = list.find((entry) => entry?.dimension === dimension);
    const description = describeQualityDimension(dimension);
    if (!match) {
      return {
        dimension,
        label: description.label,
        ruleCount: 0,
        enabledRuleCount: 0,
        covered: false,
        missing: true,
        note: '缺失：没有任何该维度的质量规则',
      };
    }
    const ruleCount = Number.isFinite(match.ruleCount) ? Math.max(0, match.ruleCount) : 0;
    const enabledRuleCount = Number.isFinite(match.enabledRuleCount) ? Math.max(0, match.enabledRuleCount) : 0;
    return {
      dimension,
      label: description.label,
      ruleCount,
      enabledRuleCount,
      covered: match.covered === true || ruleCount > 0,
      missing: !(match.covered === true || ruleCount > 0),
      note: match.note?.trim() || (ruleCount > 0 ? `${ruleCount} 条规则` : '缺失：没有任何该维度的质量规则'),
    };
  });
}

/* ---------------------------------------------------------------------------
 * 趋势、基线、漂移
 * ------------------------------------------------------------------------- */

/** 趋势窗口标签：必须同时呈现窗口与采样间隔口径。 */
export function describeQualityTrendWindow(trend?: QualityTrend | null): string {
  if (!trend) return '趋势窗口未采集';
  const window = trend.window?.trim();
  if (!window) return '趋势窗口未采集';
  const interval = trend.sampleInterval?.trim();
  return interval ? `${window} · 采样间隔 ${interval}` : `${window} · 采样间隔未采集`;
}

export interface QualityTrendAvailability {
  state: QualityBaselineState | 'not-run';
  label: string;
  tone: StatusTone;
  canChart: boolean;
  note: string;
}

/**
 * 趋势可用性：
 * - 基线充足且至少有 2 个通过率点时才能画图；
 * - 样本不足时只显示“样本不足”，不绘制虚假曲线；
 * - 没有规则或没有窗口时显示“未采集”。
 */
export function describeQualityTrendAvailability(trend?: QualityTrend | null): QualityTrendAvailability {
  if (!trend || !Array.isArray(trend.points) || trend.points.length === 0) {
    // 有规则但从未执行时，趋势不是“没采集”，而是“未运行”；不能用空折线冒充。
    if (trend?.baselineState === 'insufficient-samples') {
      return {
        state: 'not-run',
        label: '未运行',
        tone: 'pending',
        canChart: false,
        note: trend.note?.trim() || '规则尚未执行，没有可用窗口。',
      };
    }
    return {
      state: 'not-collected',
      label: '未采集',
      tone: 'neutral',
      canChart: false,
      note: trend?.note?.trim() || '没有可用的规则结果窗口',
    };
  }
  const min = Number.isFinite(trend.minSamples) ? trend.minSamples : 0;
  const available = Number.isFinite(trend.availableSamples) ? trend.availableSamples : 0;
  const insufficient = trend.baselineState === 'insufficient-samples' || (min > 0 && available > 0 && available < min);
  if (insufficient) {
    return {
      state: 'insufficient-samples',
      label: '样本不足',
      tone: 'warning',
      canChart: false,
      note: trend.note?.trim() || `可用窗口 ${available} 个，少于基线所需的 ${min} 个；不做漂移结论。`,
    };
  }
  if (trend.baselineState === 'not-collected') {
    return {
      state: 'not-collected',
      label: '未采集',
      tone: 'neutral',
      canChart: false,
      note: trend.note?.trim() || '基线未采集',
    };
  }
  return {
    state: trend.baselineState,
    label: '已采集',
    tone: 'positive',
    canChart: trend.points.filter((point) => typeof point.passRate === 'number' && Number.isFinite(point.passRate)).length >= 2,
    note: trend.note?.trim() || '',
  };
}

/** 样本不足判定：空趋势、显式 insufficient-samples 或可用样本少于最低要求都为 true。 */
export function isQualityTrendInsufficient(trend?: QualityTrend | null): boolean {
  if (!trend) return true;
  if (trend.baselineState === 'insufficient-samples') return true;
  const min = Number.isFinite(trend.minSamples) ? trend.minSamples : 0;
  if (min <= 0) return false;
  const available = Number.isFinite(trend.availableSamples) ? trend.availableSamples : 0;
  if (available > 0 && available < min) return true;
  const rates = (Array.isArray(trend.points) ? trend.points : []).filter((point) => typeof point.passRate === 'number' && Number.isFinite(point.passRate));
  return rates.length > 0 && rates.length < min;
}

const DRIFT_STATES: Record<QualityDriftState, QualityEnumDescription & { conclusion: string }> = {
  stable: { key: 'stable', label: '稳定', tone: 'positive', detail: '当前窗口通过率与历史基线接近', conclusion: '未发现明显偏离，但仍需结合规则与实际值判断' },
  deviation: { key: 'deviation', label: '存在偏差', tone: 'warning', detail: '当前窗口通过率偏离历史基线', conclusion: '偏差达到演示阈值，需要复核规则与上游变更' },
  'insufficient-samples': { key: 'insufficient-samples', label: '样本不足', tone: 'warning', detail: '可用窗口少于基线要求', conclusion: '样本不足，不做漂移结论' },
  'not-evaluated': { key: 'not-evaluated', label: '未评估', tone: 'neutral', detail: '没有已执行窗口或规则', conclusion: '没有可用结果，无法评估漂移' },
};

export interface QualityDriftDisplay extends QualityEnumDescription {
  conclusion: string;
}

/** 漂移状态：insufficient-samples 必须显示“样本不足”，不能显示确定结论。 */
export function describeQualityDrift(drift?: QualityDrift | null): QualityDriftDisplay {
  if (!drift) {
    return { ...DRIFT_STATES['not-evaluated'], fallback: true };
  }
  const known = DRIFT_STATES[drift.state];
  if (known) return { ...known };
  return {
    key: 'unknown',
    label: '未评估',
    tone: 'neutral',
    detail: `漂移状态 ${String(drift.state)} 不在受支持枚举内，按未评估处理`,
    conclusion: '无法识别漂移状态，不做结论',
    fallback: true,
  };
}

/* ---------------------------------------------------------------------------
 * 覆盖率
 * ------------------------------------------------------------------------- */

/** 全局覆盖率文案：同时说明覆盖率、失败规则与未处理事故，避免只展示平均分。 */
export function describeQualityCoverage(coverage?: QualityCoverage | null): string {
  if (!coverage) return '质量覆盖：未采集';
  const total = Number.isFinite(coverage.coreTableTotal) ? Math.max(0, coverage.coreTableTotal) : 0;
  if (total === 0) return '质量覆盖：核心表未采集';
  const withRules = Number.isFinite(coverage.tablesWithRules) ? Math.max(0, coverage.tablesWithRules) : 0;
  const ratio = typeof coverage.ruleCoverageRatio === 'number' && Number.isFinite(coverage.ruleCoverageRatio)
    ? coverage.ruleCoverageRatio
    : withRules / total;
  const failed = Number.isFinite(coverage.failedRuleCount) ? coverage.failedRuleCount : 0;
  const open = Number.isFinite(coverage.openIncidentCount) ? coverage.openIncidentCount : 0;
  const products = Number.isFinite(coverage.affectedProductCount) ? coverage.affectedProductCount : 0;
  return `质量规则覆盖：${withRules} / ${total} 张核心表（${formatPercentValue(ratio * 100)}%）· ${failed} 条失败规则 · ${open} 个未处理事故 · ${products} 个受影响数据产品`;
}

export interface AssetQualityAggregate {
  total: number;
  withRules: number;
  withoutRules: number;
  ratio: number | null;
  failedRules: number;
  warningRules: number;
  openIncidents: number;
  collected: boolean;
  text: string;
  note: string;
}

/**
 * 资产目录页的质量汇总：用“规则覆盖率 + 失败规则数 + 未处理事故数”替代
 * 无法解释的平均质量分。没有任何质量摘要时明确返回未采集。
 */
export function summarizeAssetQuality(assets?: Array<Pick<Asset, 'quality'> & { id?: string }> | null): AssetQualityAggregate {
  const list = Array.isArray(assets) ? assets : [];
  // evidence 缺失或 origin=unknown 表示旧版 payload 没有质量摘要，
  // 不能把“未知”当成“确认没有规则”。
  const known = list.filter((asset) => asset.quality
    && Boolean(asset.quality.evidence?.origin)
    && asset.quality.evidence?.origin !== 'unknown'
    && describeQualityScoreState(asset.quality.scoreState).fallback !== true);
  if (!list.length || known.length === 0) {
    return {
      total: list.length,
      withRules: 0,
      withoutRules: 0,
      ratio: null,
      failedRules: 0,
      warningRules: 0,
      openIncidents: 0,
      collected: false,
      text: '质量规则覆盖：未采集',
      note: '目录资产没有可用的质量摘要，无法计算覆盖率',
    };
  }
  const total = list.length;
  let withRules = 0;
  let failedRules = 0;
  let warningRules = 0;
  let openIncidents = 0;
  for (const asset of list) {
    const ruleCount = Number.isFinite(asset.quality?.ruleCount) ? Math.max(0, asset.quality.ruleCount) : 0;
    if (ruleCount > 0) withRules++;
    failedRules += Number.isFinite(asset.quality?.failedRuleCount) ? Math.max(0, asset.quality.failedRuleCount) : 0;
    warningRules += Number.isFinite(asset.quality?.warningRuleCount) ? Math.max(0, asset.quality.warningRuleCount) : 0;
    openIncidents += Number.isFinite(asset.quality?.openIncidentCount) ? Math.max(0, asset.quality.openIncidentCount) : 0;
  }
  const ratio = total > 0 ? withRules / total : null;
  return {
    total,
    withRules,
    withoutRules: total - withRules,
    ratio,
    failedRules,
    warningRules,
    openIncidents,
    collected: true,
    text: `质量规则覆盖：${withRules} / ${total} 张核心表（${formatPercentValue((ratio ?? 0) * 100)}%）`,
    note: `口径：有质量规则的表数 ÷ 核心表总数 · ${failedRules} 条失败规则 · ${openIncidents} 个未处理质量事故`,
  };
}

/* ---------------------------------------------------------------------------
 * 事故与后续行动
 * ------------------------------------------------------------------------- */

const SEVERITIES: Record<QualityIncidentSeverity, QualityEnumDescription> = {
  critical: { key: 'critical', label: '严重', tone: 'danger', detail: '阻断核心数据产品，需要立即处理' },
  high: { key: 'high', label: '高', tone: 'danger', detail: '影响核心口径或下游结算' },
  medium: { key: 'medium', label: '中', tone: 'warning', detail: '需要 Owner 在约定窗口内处理' },
  low: { key: 'low', label: '低', tone: 'neutral', detail: '记录在案，按常规节奏处理' },
};

export function describeIncidentSeverity(severity?: string | null): QualityEnumDescription {
  const normalized = severity?.trim();
  if (!normalized) return { key: 'unknown', label: '未采集', tone: 'neutral', detail: '事故等级未采集', fallback: true };
  const known = SEVERITIES[normalized as QualityIncidentSeverity];
  if (known) return { ...known };
  return { key: 'unknown', label: '等级未识别', tone: 'neutral', detail: `事故等级 ${normalized} 不在受支持枚举内`, fallback: true };
}

const INCIDENT_STATUSES: Record<QualityIncidentStatus, QualityEnumDescription> = {
  open: { key: 'open', label: '待处理', tone: 'warning', detail: '已发现，尚未 Ack' },
  acknowledged: { key: 'acknowledged', label: '已确认', tone: 'info', detail: 'Owner 已 Ack，等待处理' },
  mitigating: { key: 'mitigating', label: '处理中', tone: 'warning', detail: '正在处理，尚未恢复' },
  resolved: { key: 'resolved', label: '已解决', tone: 'positive', detail: '已恢复并关闭' },
};

export function describeIncidentStatus(status?: string | null): QualityEnumDescription {
  const normalized = status?.trim();
  if (!normalized) return { ...INCIDENT_STATUSES.open, fallback: true };
  const known = INCIDENT_STATUSES[normalized as QualityIncidentStatus];
  if (known) return { ...known };
  return { key: 'unknown', label: '状态未识别', tone: 'neutral', detail: `事故状态 ${normalized} 不在受支持枚举内`, fallback: true };
}

const ACK_STATUSES: Record<QualityAckStatus, QualityEnumDescription> = {
  pending: { key: 'pending', label: '未 Ack', tone: 'warning', detail: 'Owner 尚未确认事故' },
  acknowledged: { key: 'acknowledged', label: '已 Ack', tone: 'positive', detail: 'Owner 已确认事故' },
};

export function describeAckStatus(status?: string | null): QualityEnumDescription {
  const normalized = status?.trim();
  if (!normalized) return { ...ACK_STATUSES.pending, fallback: true };
  const known = ACK_STATUSES[normalized as QualityAckStatus];
  if (known) return { ...known };
  return { key: 'unknown', label: 'Ack 未识别', tone: 'neutral', detail: `Ack 状态 ${normalized} 不在受支持枚举内`, fallback: true };
}

const TIMELINE_STAGES: Record<QualityTimelineStage, string> = {
  detected: '发现',
  acknowledged: 'Ack',
  mitigating: '处理中',
  recovered: '恢复',
};

export function describeIncidentStage(stage?: string | null): string {
  const normalized = stage?.trim();
  if (!normalized) return '未知阶段';
  return TIMELINE_STAGES[normalized as QualityTimelineStage] ?? '未知阶段';
}

const FOLLOW_UP_STATUSES: Record<QualityFollowUpStatus, QualityEnumDescription> = {
  open: { key: 'open', label: '待处理', tone: 'warning', detail: '后续行动尚未完成' },
  done: { key: 'done', label: '已完成', tone: 'positive', detail: '后续行动已登记完成' },
};

export function describeQualityFollowUp(status?: string | null): QualityEnumDescription {
  const normalized = status?.trim();
  if (!normalized) return { ...FOLLOW_UP_STATUSES.open, fallback: true };
  const known = FOLLOW_UP_STATUSES[normalized as QualityFollowUpStatus];
  if (known) return { ...known };
  return { key: 'unknown', label: '状态未识别', tone: 'neutral', detail: `后续行动状态 ${normalized} 不在受支持枚举内`, fallback: true };
}

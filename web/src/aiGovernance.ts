import type {
  AIAssetKind,
  AIAssetStatus,
  AICallMetrics,
  AIConfigChange,
  AIConfigChangeItem,
  AICostEstimate,
  AIEvidenceConfidence,
  AIExecutionTrace,
  AIGovernanceFlag,
  AIPolicyCoverage,
  AIRiskLevel,
  AISampleState,
  AISensitiveExposure,
  AITokenUsage,
  AITraceNode,
  AITraceNodeKind,
  AITraceNodeStatus,
  AIAssetSummary,
  AssetAIConsumer,
  AssetAIContext,
  AIChainEdge,
  AIChainNode,
  SensitiveColumnExposure,
} from './types';
import type { DataState } from './types';
import type { RunTone } from './pipelineRuns.ts';

/**
 * 步骤 22 · AI 资产治理的前端纯函数与文案（路线图 5.1.7、7.2、8）。
 *
 * 原则：
 *  - 证据先于结论：策略未采集（not-collected）不得显示成「已覆盖」或「低风险」；
 *  - 未采集不等于 0：调用量、Token、错误率、成本缺失时显示「未采集」，
 *    样本不足（insufficient-samples）显示「样本不足」，只有已采集的 0 才是 0；
 *  - 低置信度自动分类只作为建议，界面必须显式标注；
 *  - Token 与成本是估算：必须同时说明「估算 · 非账单 · 数据延迟」；
 *  - 执行 Trace 是字段匹配关联，绝不是分布式 Trace：不得渲染 traceId 概念；
 *  - 未知枚举一律显式降级为「未知」，不回落到安全或健康文案。
 */

export type AIGovernanceTone = RunTone;

function normalized(value?: string | null): string {
  return typeof value === 'string' ? value.trim() : '';
}

function finiteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

function formatInteger(value: number): string {
  return new Intl.NumberFormat('zh-CN').format(Math.trunc(value));
}

/* ---------------------------------------------------------------------------
 * 枚举文案
 * ------------------------------------------------------------------------- */

export interface AIKindDescription {
  kind: AIAssetKind | null;
  label: string;
  tone: AIGovernanceTone;
  hint: string;
}

const KIND_DESCRIPTIONS: Record<AIAssetKind, { label: string; tone: AIGovernanceTone; hint: string }> = {
  model: { label: '模型', tone: 'info', hint: '模型与模型版本：需要关注版本、训练数据依赖与调用成本。' },
  agent: { label: 'Agent', tone: 'info', hint: 'Agent：需要关注使用的语义视图、可调用工具与敏感数据暴露。' },
  tool: { label: '工具', tone: 'neutral', hint: '工具：需要显式声明是否访问敏感数据。' },
  'vector-index': { label: '向量索引', tone: 'neutral', hint: '向量索引是派生的物化产物：血缘图按 feature 节点登记。' },
  'feature-table': { label: '特征表', tone: 'neutral', hint: '特征表是模型与 Agent 的中间产物：血缘图按 feature 节点登记。' },
  function: { label: '函数', tone: 'neutral', hint: '函数（UDF）按模型服务侧节点登记。' },
  endpoint: { label: '服务端点', tone: 'warning', hint: '服务端点是模型 / Agent 的对外服务面：弃用后仍需确认调用方已迁移。' },
};

/** AI 资产类型文案；未知类型显式降级。 */
export function describeAIAssetKind(kind?: AIAssetKind | string | null): AIKindDescription {
  const value = normalized(kind) as AIAssetKind;
  const known = Object.prototype.hasOwnProperty.call(KIND_DESCRIPTIONS, value) ? KIND_DESCRIPTIONS[value] : null;
  if (!known) {
    return { kind: null, label: '未知资产类型', tone: 'pending', hint: 'AI 资产类型未采集或无法识别，不能按模型或 Agent 推断治理要求。' };
  }
  return { kind: value, label: known.label, tone: known.tone, hint: known.hint };
}

export interface AIStatusDescription {
  status: AIAssetStatus | null;
  label: string;
  tone: AIGovernanceTone;
  hint: string;
}

const STATUS_DESCRIPTIONS: Record<AIAssetStatus, { label: string; tone: AIGovernanceTone; hint: string }> = {
  active: { label: '使用中', tone: 'positive', hint: '资产在使用中：仍会产生调用与敏感暴露，需要持续治理。' },
  deprecated: { label: '已弃用', tone: 'warning', hint: '已弃用不等于已下线：仍需确认调用方是否完成迁移。' },
  'pending-review': { label: '待复核', tone: 'info', hint: '正在复核：结论仅作参考，不应作为对外口径。' },
  'not-configured': { label: '未配置', tone: 'pending', hint: '尚未完成治理配置：不能按已纳管资产对待。' },
};

/** AI 资产状态文案；未知状态显式降级。 */
export function describeAIAssetStatus(status?: AIAssetStatus | string | null): AIStatusDescription {
  const value = normalized(status) as AIAssetStatus;
  const known = Object.prototype.hasOwnProperty.call(STATUS_DESCRIPTIONS, value) ? STATUS_DESCRIPTIONS[value] : null;
  if (!known) {
    return { status: null, label: '未知状态', tone: 'pending', hint: '资产状态未采集或无法识别，不能假设它仍在使用中或已下线。' };
  }
  return { status: value, label: known.label, tone: known.tone, hint: known.hint };
}

export interface PolicyCoverageDescription {
  coverage: AIPolicyCoverage | null;
  label: string;
  tone: AIGovernanceTone;
  hint: string;
  safeLooking: boolean;
}

const COVERAGE_DESCRIPTIONS: Record<AIPolicyCoverage, { label: string; tone: AIGovernanceTone; hint: string }> = {
  covered: { label: '已覆盖', tone: 'positive', hint: '行过滤、列脱敏、标签策略与投影限制均已强制生效。' },
  partial: { label: '部分覆盖', tone: 'warning', hint: '仅部分策略已强制：存在已声明未生效或未配置的策略族。' },
  uncovered: { label: '未覆盖', tone: 'danger', hint: '没有任何行过滤或列脱敏策略：敏感列会以原值返回。' },
  'not-collected': { label: '策略未采集', tone: 'pending', hint: '未采集：无法确认行 / 列策略是否覆盖敏感列，不能视为已安全。' },
};

/** 策略覆盖四态文案；not-collected 明确写「不能视为已安全」。 */
export function describePolicyCoverage(coverage?: AIPolicyCoverage | string | null): PolicyCoverageDescription {
  const value = normalized(coverage) as AIPolicyCoverage;
  const known = Object.prototype.hasOwnProperty.call(COVERAGE_DESCRIPTIONS, value) ? COVERAGE_DESCRIPTIONS[value] : null;
  if (!known) {
    return {
      coverage: null,
      label: '覆盖状态未知',
      tone: 'pending',
      hint: '策略覆盖状态未采集或无法识别，不能视为已安全。',
      safeLooking: false,
    };
  }
  return {
    coverage: value,
    label: known.label,
    tone: known.tone,
    hint: known.hint,
    safeLooking: value === 'covered',
  };
}

export interface ExposureRiskDescription {
  level: AIRiskLevel | null;
  label: string;
  tone: AIGovernanceTone;
  hint: string;
  attention: boolean;
}

const RISK_DESCRIPTIONS: Record<AIRiskLevel, { label: string; tone: AIGovernanceTone; hint: string }> = {
  low: { label: '低风险', tone: 'positive', hint: '敏感列已被策略覆盖，或已确认没有敏感列。' },
  medium: { label: '中风险', tone: 'warning', hint: '存在敏感列但策略只部分覆盖，或分类本身仍需复核。' },
  high: { label: '高风险（建议）', tone: 'danger', hint: '只有低置信度分类且没有策略覆盖：按高风险建议处理，需人工复核分类。' },
  critical: { label: '严重风险', tone: 'danger', hint: '存在高置信度敏感列且没有任何行 / 列策略覆盖。' },
  undetermined: { label: '无法判定', tone: 'pending', hint: '证据不足（策略或分类未采集）：不能视为已安全。' },
};

/** 敏感暴露风险等级文案；undetermined 必须显式说明「不能视为已安全」。 */
export function describeExposureRisk(level?: AIRiskLevel | string | null): ExposureRiskDescription {
  const value = normalized(level) as AIRiskLevel;
  const known = Object.prototype.hasOwnProperty.call(RISK_DESCRIPTIONS, value) ? RISK_DESCRIPTIONS[value] : null;
  if (!known) {
    return { level: null, label: '风险等级未知', tone: 'pending', hint: '风险等级未采集或无法识别，不能视为已安全。', attention: true };
  }
  return {
    level: value,
    label: known.label,
    tone: known.tone,
    hint: known.hint,
    attention: value === 'high' || value === 'critical' || value === 'undetermined',
  };
}

const SENSITIVE_TAG_LABELS: Record<string, string> = {
  pii: '个人信息（PII）',
  financial: '财务敏感',
  contact: '联系方式',
  secret: '密钥 / 凭据',
};

const CLASSIFICATION_SOURCE_LABELS: Record<string, string> = {
  manual: '人工确认',
  'automated-scanner': '自动扫描',
  'inherited-from-lineage': '血缘继承',
};

export interface SensitiveColumnDescription {
  column: string;
  tagLabel: string;
  sourceLabel: string;
  confidenceText: string;
  lowConfidence: boolean;
  text: string;
}

/** 敏感列分类文案：低置信度必须标注为「建议」。 */
export function describeSensitiveColumn(column?: SensitiveColumnExposure | null): SensitiveColumnDescription {
  const name = normalized(column?.column) || '列名未采集';
  const tag = normalized(column?.tag);
  const source = normalized(column?.source);
  const tagLabel = SENSITIVE_TAG_LABELS[tag] ?? (tag ? `未知标签 ${tag}` : '标签未采集');
  const sourceLabel = CLASSIFICATION_SOURCE_LABELS[source] ?? (source ? `未知来源 ${source}` : '来源未采集');
  const confidence = finiteNumber(column?.confidence) ? column.confidence : null;
  const lowConfidence = column?.lowConfidence === true;
  const confidenceText = confidence === null ? '置信度未采集' : `置信度 ${(confidence * 100).toFixed(0)}%`;
  const suggestion = lowConfidence ? ' · 低置信度建议，需人工复核' : '';
  return {
    column: name,
    tagLabel,
    sourceLabel,
    confidenceText,
    lowConfidence,
    text: `${name} · ${tagLabel} · ${sourceLabel} · ${confidenceText}${suggestion}`,
  };
}

/* ---------------------------------------------------------------------------
 * 调用、Token 与成本
 * ------------------------------------------------------------------------- */

export interface CallSampleDescription {
  state: AISampleState | null;
  label: string;
  tone: AIGovernanceTone;
  hint: string;
  insufficient: boolean;
}

const SAMPLE_DESCRIPTIONS: Record<AISampleState, { label: string; tone: AIGovernanceTone; hint: string }> = {
  sufficient: { label: '样本充足', tone: 'positive', hint: '调用样本达到最小样本量，给出错误率与成本估算。' },
  'insufficient-samples': {
    label: '样本不足',
    tone: 'warning',
    hint: '调用样本少于最小样本量：不给出错误率与成本估算，避免用小样本编造稳定性结论。',
  },
  'not-collected': { label: '样本未采集', tone: 'pending', hint: '调用计量未接入：不能据此判断调用量、错误率或成本。' },
};

/** 调用样本状态文案。 */
export function describeCallSample(state?: AISampleState | string | null): CallSampleDescription {
  const value = normalized(state) as AISampleState;
  const known = Object.prototype.hasOwnProperty.call(SAMPLE_DESCRIPTIONS, value) ? SAMPLE_DESCRIPTIONS[value] : null;
  if (!known) {
    return {
      state: null,
      label: '样本状态未知',
      tone: 'pending',
      hint: '样本状态未知：不给出错误率与成本结论。',
      insufficient: true,
    };
  }
  return { state: value, label: known.label, tone: known.tone, hint: known.hint, insufficient: value !== 'sufficient' };
}

/** 调用量格式化：null 是未采集；已采集的 0 显示 0 次。 */
export function formatAICallCount(value?: number | null, sampleState?: AISampleState | string | null): string {
  if (!finiteNumber(value)) return '未采集';
  const count = `${formatInteger(value)} 次`;
  const described = describeCallSample(sampleState);
  if (value === 0 && described.state !== 'sufficient') return '0 次（样本不足）';
  return count;
}

export interface TokenUsageDescription {
  available: boolean;
  inputText: string;
  outputText: string;
  totalText: string;
  consistent: boolean;
  text: string;
}

/** Token 文案：分项与合计必须一致，否则显式提示不一致而不是照抄合计。 */
export function formatTokenUsage(tokens?: AITokenUsage | null): TokenUsageDescription {
  if (!tokens || !finiteNumber(tokens.inputTokens) || !finiteNumber(tokens.outputTokens) || !finiteNumber(tokens.totalTokens)) {
    return {
      available: false,
      inputText: '输入未采集',
      outputText: '输出未采集',
      totalText: '合计未采集',
      consistent: false,
      text: 'Token 未采集',
    };
  }
  const consistent = tokens.totalTokens === tokens.inputTokens + tokens.outputTokens;
  const inputText = `${formatInteger(tokens.inputTokens)} 输入`;
  const outputText = `${formatInteger(tokens.outputTokens)} 输出`;
  if (!consistent) {
    return {
      available: true,
      inputText,
      outputText,
      totalText: `合计 ${formatInteger(tokens.totalTokens)}（与分项不一致）`,
      consistent,
      text: `${inputText} · ${outputText} · 合计与分项不一致，需回查计量口径`,
    };
  }
  return {
    available: true,
    inputText,
    outputText,
    totalText: `${formatInteger(tokens.totalTokens)} 合计`,
    consistent,
    text: `${inputText} · ${outputText} · ${formatInteger(tokens.totalTokens)} 合计（估算口径）`,
  };
}

/** 延迟文案：样本不足时给出分位数但标注仅供参考。 */
export function formatAILatency(
  p50?: number | null,
  p95?: number | null,
  sampleState?: AISampleState | string | null,
): string {
  const described = describeCallSample(sampleState);
  if (!finiteNumber(p50) && !finiteNumber(p95)) return '延迟未采集';
  const parts: string[] = [];
  if (finiteNumber(p50)) parts.push(`P50 ${Math.round(p50)} ms`);
  if (finiteNumber(p95)) parts.push(`P95 ${Math.round(p95)} ms`);
  const text = parts.join(' · ');
  return described.state === 'sufficient' ? text : `${text}（${described.label}，仅供参考）`;
}

/** 错误率文案：样本不足或未采集时必须显示未采集，而不是 0%。 */
export function formatAIErrorRate(rate?: number | null, sampleState?: AISampleState | string | null): string {
  const described = describeCallSample(sampleState);
  if (described.insufficient || !finiteNumber(rate)) {
    return described.state === 'insufficient-samples' ? '样本不足，未给出错误率' : '错误率未采集';
  }
  return `${(rate * 100).toFixed(2)}%`;
}

export interface CostDescription {
  available: boolean;
  amountText: string;
  text: string;
  insufficient: boolean;
  estimateNote: string;
  delayText: string;
  nonBillingText: string;
}

/** 成本估算文案：必须同时说明「估算 · 非账单 · 数据延迟」。 */
export function describeAICost(cost?: AICostEstimate | null, sampleState?: AISampleState | string | null): CostDescription {
  const described = describeCallSample(sampleState);
  const estimateNote = '估算成本，不是账单';
  if (!cost) {
    return {
      available: false,
      amountText: described.state === 'insufficient-samples' ? '样本不足，未给出成本' : '成本未采集',
      text: described.state === 'insufficient-samples'
        ? '样本不足：不给出成本估算，避免用小样本编造成本结论。'
        : '成本未采集：不能据此认为没有调用成本。',
      insufficient: described.insufficient,
      estimateNote,
      delayText: '数据延迟未采集',
      nonBillingText: estimateNote,
    };
  }
  if (!finiteNumber(cost.amountCny)) {
    return {
      available: false,
      amountText: '成本未采集',
      text: '成本金额未采集：不能据此认为没有调用成本。',
      insufficient: described.insufficient,
      estimateNote,
      delayText: '数据延迟未采集',
      nonBillingText: estimateNote,
    };
  }
  const amountText = `${new Intl.NumberFormat('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(cost.amountCny)} ${normalized(cost.currency) || 'CNY'}`;
  const delayText = finiteNumber(cost.delayHours) && cost.delayHours > 0
    ? `数据延迟约 ${Math.round(cost.delayHours)} 小时`
    : '数据延迟未采集';
  const nonBillingText = cost.isBill === true ? '标记为账单口径（与估算口径不一致，需复核）' : '非账单口径';
  return {
    available: true,
    amountText,
    text: `${amountText} · ${nonBillingText} · ${delayText} · ${normalized(cost.pricingBasis) || '单价依据未采集'}`,
    insufficient: described.insufficient,
    estimateNote: cost.isEstimate ? estimateNote : '未标记为估算（需复核口径）',
    delayText,
    nonBillingText,
  };
}

/** 调用与成本整块摘要，供详情卡直接渲染。 */
export interface CallSummaryDescription {
  available: boolean;
  sample: CallSampleDescription;
  windowText: string;
  callCountText: string;
  tokenText: string;
  tokenConsistent: boolean;
  latencyText: string;
  errorRateText: string;
  cost: CostDescription;
  note: string;
  reasons: string[];
}

export function summarizeCallMetrics(calls?: AICallMetrics | null): CallSummaryDescription {
  if (!calls) {
    return {
      available: false,
      sample: describeCallSample(null),
      windowText: '窗口未采集',
      callCountText: '未采集',
      tokenText: 'Token 未采集',
      tokenConsistent: false,
      latencyText: '延迟未采集',
      errorRateText: '错误率未采集',
      cost: describeAICost(null, null),
      note: '调用与成本未采集：不能据此判断调用量、Token 或成本。',
      reasons: [],
    };
  }
  const sample = describeCallSample(calls.sampleState);
  const tokens = formatTokenUsage(calls.tokens);
  const reasons = [calls.reason, calls.note].map((item) => normalized(item)).filter(Boolean);
  return {
    available: calls.state === 'collected',
    sample,
    windowText: normalized(calls.window) || '窗口未采集',
    callCountText: formatAICallCount(calls.callCount, calls.sampleState),
    tokenText: tokens.text,
    tokenConsistent: tokens.consistent,
    latencyText: formatAILatency(calls.latencyP50Ms, calls.latencyP95Ms, calls.sampleState),
    errorRateText: formatAIErrorRate(calls.errorRate, calls.sampleState),
    cost: describeAICost(calls.cost, calls.sampleState),
    note: normalized(calls.note),
    reasons,
  };
}

/* ---------------------------------------------------------------------------
 * 敏感暴露摘要
 * ------------------------------------------------------------------------- */

export interface SensitiveExposureSummary {
  available: boolean;
  accessesSensitive: boolean;
  accessText: string;
  columnsText: string;
  columns: SensitiveColumnDescription[];
  lowConfidenceCount: number;
  lowConfidenceText: string;
  coverage: PolicyCoverageDescription;
  risk: ExposureRiskDescription;
  accessCountText: string;
  reasons: string[];
  note: string;
  safeLooking: boolean;
}

/** 敏感暴露摘要：未采集时绝不能给出「安全」结论。 */
export function summarizeSensitiveExposure(exposure?: AISensitiveExposure | null): SensitiveExposureSummary {
  const coverage = describePolicyCoverage(exposure?.policyCoverage);
  const risk = describeExposureRisk(exposure?.riskLevel);
  const columns = Array.isArray(exposure?.columns)
    ? exposure.columns.map((column) => describeSensitiveColumn(column))
    : [];
  const reasons = Array.isArray(exposure?.riskReasons)
    ? exposure.riskReasons.map((reason) => normalized(reason)).filter(Boolean)
    : [];
  if (!exposure) {
    return {
      available: false,
      accessesSensitive: false,
      accessText: '敏感分类未采集：无法判断是否访问敏感数据',
      columnsText: '未采集',
      columns,
      lowConfidenceCount: 0,
      lowConfidenceText: '低置信度分类未采集',
      coverage,
      risk,
      accessCountText: '敏感访问次数未采集',
      reasons,
      note: '敏感暴露未采集：不能视为已安全。',
      safeLooking: false,
    };
  }
  const scanMissing = exposure.scanState !== 'collected' && exposure.scanState !== 'empty';
  const accessText = scanMissing
    ? '敏感分类未采集：无法判断是否访问敏感数据'
    : exposure.accessesSensitive
      ? '访问敏感数据：已识别的敏感列见下表'
      : '未发现敏感列（分类已采集）';
  const columnsText = columns.length > 0 ? columns.map((column) => column.column).join('、') : scanMissing ? '未采集' : '无敏感列';
  const lowConfidenceCount = finiteNumber(exposure.lowConfidenceCount) ? exposure.lowConfidenceCount : 0;
  const lowConfidenceText = lowConfidenceCount > 0
    ? `${lowConfidenceCount} 列仅有低置信度分类，仅作建议`
    : '无低置信度分类';
  const accessCountText = finiteNumber(exposure.sensitiveAccessCount7d)
    ? `${formatInteger(exposure.sensitiveAccessCount7d)} 次（${normalized(exposure.accessWindow) || '窗口未采集'}）`
    : '敏感访问次数未采集';
  const safeLooking = !scanMissing
    && exposure.policyCoverage === 'covered'
    && (exposure.riskLevel === 'low' || exposure.riskLevel === 'medium')
    && lowConfidenceCount === 0;
  return {
    available: true,
    accessesSensitive: exposure.accessesSensitive,
    accessText,
    columnsText,
    columns,
    lowConfidenceCount,
    lowConfidenceText,
    coverage,
    risk,
    accessCountText,
    reasons,
    note: normalized(exposure.note),
    safeLooking,
  };
}

/* ---------------------------------------------------------------------------
 * 配置变更
 * ------------------------------------------------------------------------- */

export interface ConfigChangeSummary {
  id: string;
  changedAtText: string;
  changedBy: string;
  changed: AIConfigChangeItem[];
  unchanged: AIConfigChangeItem[];
  changedText: string;
  text: string;
  itemLines: string[];
}

/** 时间文案：空值显示未采集，无法解析时原样说明。 */
export function formatAITimestamp(iso?: string | null): string {
  const value = normalized(iso);
  if (!value) return '未采集';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '时间无法解析';
  const pad = (part: number) => String(part).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/** 配置变更差异摘要：区分真实变更与未变更项，未变更不占变更数。 */
export function summarizeAIConfigChange(change?: AIConfigChange | null): ConfigChangeSummary {
  if (!change) {
    return {
      id: '未采集',
      changedAtText: '未采集',
      changedBy: '操作人未登记',
      changed: [],
      unchanged: [],
      changedText: '未采集配置变更',
      text: '配置变更未采集：不能假设配置从未变化。',
      itemLines: [],
    };
  }
  const items = Array.isArray(change.items) ? change.items : [];
  const changed: AIConfigChangeItem[] = [];
  const unchanged: AIConfigChangeItem[] = [];
  for (const item of items) {
    const before = normalized(item.before);
    const after = normalized(item.after);
    // 前后值是最可信的来源：只有两者都为空（例如提示内容被脱敏）时才采信 changed 标记。
    const isChanged = before === '' && after === '' ? item.changed === true : before !== after;
    (isChanged ? changed : unchanged).push(item);
  }
  const itemLines = changed.map((item) => {
    const label = normalized(item.label) || normalized(item.kind) || '未命名变更项';
    return `${label}：${normalized(item.before) || '（空）'} → ${normalized(item.after) || '（空）'}`;
  });
  const base = normalized(change.summary);
  const text = base || (changed.length === 0
    ? `未发生配置变更：${unchanged.length} 项配置与上一版本一致。`
    : `变更 ${changed.length} 项：${itemLines.join('；')}${unchanged.length > 0 ? `；未变更 ${unchanged.length} 项。` : ''}`);
  return {
    id: normalized(change.id) || '未命名变更',
    changedAtText: formatAITimestamp(change.changedAt),
    changedBy: normalized(change.changedBy) || '操作人未登记',
    changed,
    unchanged,
    changedText: changed.length === 0 ? '未发生配置变更' : `变更 ${changed.length} 项`,
    text,
    itemLines,
  };
}

/* ---------------------------------------------------------------------------
 * 执行 Trace（字段匹配，不是分布式 Trace）
 * ------------------------------------------------------------------------- */

export interface TraceNodeKindDescription {
  kind: AITraceNodeKind | null;
  label: string;
  tone: AIGovernanceTone;
}

const TRACE_KIND_DESCRIPTIONS: Record<AITraceNodeKind, { label: string; tone: AIGovernanceTone }> = {
  'tool-call': { label: '工具调用', tone: 'info' },
  'data-read': { label: '数据读取', tone: 'neutral' },
  'model-call': { label: '模型调用', tone: 'info' },
  return: { label: '返回', tone: 'positive' },
};

/** 执行节点类型文案；未知类型显式降级。 */
export function describeTraceNodeKind(kind?: AITraceNodeKind | string | null): TraceNodeKindDescription {
  const value = normalized(kind) as AITraceNodeKind;
  const known = Object.prototype.hasOwnProperty.call(TRACE_KIND_DESCRIPTIONS, value) ? TRACE_KIND_DESCRIPTIONS[value] : null;
  if (!known) return { kind: null, label: '未知节点类型', tone: 'pending' };
  return { kind: value, label: known.label, tone: known.tone };
}

const TRACE_STATUS_DESCRIPTIONS: Record<AITraceNodeStatus, { label: string; tone: AIGovernanceTone }> = {
  ok: { label: '成功', tone: 'positive' },
  error: { label: '失败', tone: 'danger' },
  skipped: { label: '跳过', tone: 'pending' },
};

/** 执行节点状态文案；未知状态不得回落到「成功」。 */
export function describeTraceNodeStatus(status?: AITraceNodeStatus | string | null): { label: string; tone: AIGovernanceTone } {
  const value = normalized(status) as AITraceNodeStatus;
  const known = Object.prototype.hasOwnProperty.call(TRACE_STATUS_DESCRIPTIONS, value) ? TRACE_STATUS_DESCRIPTIONS[value] : null;
  return known ?? { label: '未知状态', tone: 'pending' };
}

/** 关联置信度文案（confirmed / temporal），与后端 IncidentEvidenceConfidence 一致。 */
export function describeEvidenceConfidence(confidence?: AIEvidenceConfidence | string | null): { label: string; tone: AIGovernanceTone; hint: string } {
  switch (normalized(confidence)) {
    case 'confirmed':
      return { label: '字段匹配可核对', tone: 'info', hint: '节点按字段相等命中，可核对；字段相等不代表因果传播。' };
    case 'temporal':
      return { label: '仅同时段', tone: 'warning', hint: '只有时间窗口重合，没有任何字段级关联证据。' };
    default:
      return { label: '关联置信度未知', tone: 'pending', hint: '无法判断节点与请求的关联方式。' };
  }
}

export interface TraceStateDescription {
  traceState: string;
  label: string;
  distributed: boolean;
  known: boolean;
  explanation: string;
}

/** 执行 Trace 关联语义；恒为字段匹配，绝不渲染成分布式 Trace。 */
export function describeTraceState(traceState?: string | null, distributed?: boolean | null): TraceStateDescription {
  const value = normalized(traceState);
  const known = value === 'field-match';
  return {
    traceState: value || 'field-match',
    label: known ? '字段匹配关联 · 非分布式 Trace' : '字段匹配关联（关联状态未采集）',
    distributed: distributed === true,
    known,
    explanation: '本控制面没有接入分布式追踪：节点按字段相等关联，不产生 traceId，也不代表同一次请求的因果传播路径。',
  };
}

/** 执行节点排序：按开始时间升序，开始时间相同按 ID 稳定排序（不修改入参）。 */
export function sortTraceNodes(nodes?: AITraceNode[] | null): AITraceNode[] {
  const list = Array.isArray(nodes) ? [...nodes] : [];
  return list.sort((left, right) => {
    const leftTime = Date.parse(normalized(left?.startedAt));
    const rightTime = Date.parse(normalized(right?.startedAt));
    const leftValid = Number.isFinite(leftTime);
    const rightValid = Number.isFinite(rightTime);
    if (leftValid && rightValid && leftTime !== rightTime) return leftTime - rightTime;
    if (leftValid !== rightValid) return leftValid ? -1 : 1;
    return normalized(left?.id).localeCompare(normalized(right?.id), 'zh-CN');
  });
}

/** 节点时长文案；时间缺失或无法解析时显示未采集。 */
export function formatTraceDuration(node?: AITraceNode | null): string {
  const start = Date.parse(normalized(node?.startedAt));
  const end = Date.parse(normalized(node?.endedAt));
  if (!Number.isFinite(start) || !Number.isFinite(end)) return '时长未采集';
  if (end < start) return '时长异常（结束早于开始）';
  const duration = end - start;
  return duration >= 1000 ? `${(duration / 1000).toFixed(2)} s` : `${Math.round(duration)} ms`;
}

export interface TraceSummary {
  available: boolean;
  state: DataState;
  traceState: TraceStateDescription;
  nodes: AITraceNode[];
  statusText: string;
  errorCount: number;
  text: string;
  note: string;
  reason: string;
}

/** 执行 Trace 摘要：排序节点、统计失败数，并固定披露「非分布式」。 */
export function summarizeAITrace(trace?: AIExecutionTrace | null): TraceSummary {
  const nodes = sortTraceNodes(trace?.nodes);
  const errorCount = nodes.filter((node) => normalized(node?.status) === 'error').length;
  const traceState = describeTraceState(trace?.traceState, trace?.distributedTrace);
  if (!trace || trace.state !== 'collected') {
    return {
      available: false,
      state: trace?.state ?? 'not-collected',
      traceState,
      nodes,
      statusText: '执行 Trace 未采集',
      errorCount,
      text: '执行 Trace 未采集：不能据此判断调用链路与失败节点。',
      note: normalized(trace?.note),
      reason: normalized(trace?.reason),
    };
  }
  return {
    available: true,
    state: 'collected',
    traceState,
    nodes,
    statusText: `${nodes.length} 个节点${errorCount > 0 ? ` · ${errorCount} 个失败` : ''}`,
    errorCount,
    text: `${nodes.length} 个执行节点（字段匹配关联，非分布式 Trace）${errorCount > 0 ? `，其中 ${errorCount} 个失败` : ''}。`,
    note: normalized(trace.note),
    reason: '',
  };
}

/* ---------------------------------------------------------------------------
 * 端到端链路分组
 * ------------------------------------------------------------------------- */

export type ChainStageKey = 'data' | 'derived' | 'serving';

export interface ChainStage {
  key: ChainStageKey;
  label: string;
  hint: string;
  nodes: AIChainNode[];
}

export interface ChainGrouping {
  available: boolean;
  stages: ChainStage[];
  nodeCount: number;
  edgeCount: number;
  lineageEdgeCount: number;
  declaredEdgeCount: number;
  servingEdgeCount: number;
  hasFeature: boolean;
  hasVectorIndex: boolean;
  hasEndpoint: boolean;
  ungrouped: AIChainNode[];
  text: string;
}

const DERIVED_KINDS = new Set(['feature', 'model', 'agent']);

/** 把端到端链路按「数据 → 特征 / 模型 / 索引 → 服务端点」分组。 */
export function groupEndToEndChain(nodes?: AIChainNode[] | null, edges?: AIChainEdge[] | null): ChainGrouping {
  const nodeList = Array.isArray(nodes) ? nodes : [];
  const edgeList = Array.isArray(edges) ? edges : [];
  const data: AIChainNode[] = [];
  const derived: AIChainNode[] = [];
  const serving: AIChainNode[] = [];
  const ungrouped: AIChainNode[] = [];
  let hasFeature = false;
  let hasVectorIndex = false;
  let hasEndpoint = false;
  for (const node of nodeList) {
    if (node?.assetKind === 'vector-index') hasVectorIndex = true;
    if (node?.kind === 'feature') hasFeature = true;
    if (node?.assetKind === 'endpoint') hasEndpoint = true;
    if (node?.assetKind === 'endpoint') {
      serving.push(node);
    } else if (DERIVED_KINDS.has(normalized(node?.kind))) {
      derived.push(node);
    } else if (normalized(node?.kind) === 'table' || normalized(node?.kind) === 'view' ||
      normalized(node?.kind) === 'materialized-view' || normalized(node?.kind) === 'dynamic-table') {
      data.push(node);
    } else {
      ungrouped.push(node);
    }
  }
  const lineageEdgeCount = edgeList.filter((edge) => normalized(edge?.source) === 'lineage').length;
  const declaredEdgeCount = edgeList.filter((edge) => normalized(edge?.source) === 'declared-dependency').length;
  const servingEdgeCount = edgeList.filter((edge) => normalized(edge?.source) === 'serving-endpoint').length;
  const stages: ChainStage[] = [
    { key: 'data', label: '数据', hint: '湖仓资产与血缘节点：字段级血缘边直接取自演示血缘图。', nodes: data },
    { key: 'derived', label: '特征 / 模型 / Agent', hint: '特征表、向量索引、模型与 Agent：含已声明依赖与血缘边。', nodes: derived },
    { key: 'serving', label: '服务端点', hint: '模型与 Agent 的对外服务面：弃用后仍需确认调用方已迁移。', nodes: serving },
  ];
  return {
    available: nodeList.length > 0 && edgeList.length > 0,
    stages,
    nodeCount: nodeList.length,
    edgeCount: edgeList.length,
    lineageEdgeCount,
    declaredEdgeCount,
    servingEdgeCount,
    hasFeature,
    hasVectorIndex,
    hasEndpoint,
    ungrouped,
    text: nodeList.length === 0
      ? '端到端链路未采集'
      : `${nodeList.length} 个节点 · ${edgeList.length} 条边（血缘 ${lineageEdgeCount} · 声明依赖 ${declaredEdgeCount} · 服务关系 ${servingEdgeCount}）`,
  };
}

/* ---------------------------------------------------------------------------
 * 汇总与页签提示
 * ------------------------------------------------------------------------- */

export interface AIAssetCollectionSummary {
  available: boolean;
  total: number;
  kindCounts: Partial<Record<AIAssetKind, number>>;
  attentionCount: number;
  deprecatedCount: number;
  lowConfidenceCount: number;
  insufficientSampleCount: number;
  sensitiveCount: number;
  notCollectedPolicyCount: number;
  text: string;
}

/** AI 资产注册表汇总：风险与证据不足优先出现在文案里。 */
export function summarizeAIAssets(items?: AIAssetSummary[] | null): AIAssetCollectionSummary {
  const list = Array.isArray(items) ? items.filter(Boolean) : [];
  const kindCounts: Partial<Record<AIAssetKind, number>> = {};
  let attentionCount = 0;
  let deprecatedCount = 0;
  let lowConfidenceCount = 0;
  let insufficientSampleCount = 0;
  let sensitiveCount = 0;
  let notCollectedPolicyCount = 0;
  for (const item of list) {
    const kind = normalized(item.kind) as AIAssetKind;
    if (kind) kindCounts[kind] = (kindCounts[kind] ?? 0) + 1;
    if (describeExposureRisk(item.exposureRisk).attention) attentionCount += 1;
    if (item.status === 'deprecated') deprecatedCount += 1;
    if (item.lowConfidenceCount > 0) lowConfidenceCount += 1;
    if (item.callSampleState === 'insufficient-samples') insufficientSampleCount += 1;
    if (item.sensitiveColumnCount > 0) sensitiveCount += 1;
    if (item.policyCoverage === 'not-collected') notCollectedPolicyCount += 1;
  }
  if (list.length === 0) {
    return {
      available: false,
      total: 0,
      kindCounts,
      attentionCount,
      deprecatedCount,
      lowConfidenceCount,
      insufficientSampleCount,
      sensitiveCount,
      notCollectedPolicyCount,
      text: 'AI 资产未采集：不能据此认为没有模型、Agent 或敏感暴露。',
    };
  }
  return {
    available: true,
    total: list.length,
    kindCounts,
    attentionCount,
    deprecatedCount,
    lowConfidenceCount,
    insufficientSampleCount,
    sensitiveCount,
    notCollectedPolicyCount,
    text: `共 ${list.length} 个 AI 资产 · 模型 ${kindCounts.model ?? 0} · Agent ${kindCounts.agent ?? 0}`
      + ` · 需优先处理 ${attentionCount} · 已弃用 ${deprecatedCount}`
      + ` · 低置信度 ${lowConfidenceCount} · 样本不足 ${insufficientSampleCount}`
      + ` · 策略未采集 ${notCollectedPolicyCount}`,
  };
}

export interface AssetAIHint {
  available: boolean;
  consumerCount: number;
  attentionCount: number;
  maxRiskLabel: string;
  text: string;
}

/** 资产 AI 页签提示：风险优先于数量，未采集不显示成 0。 */
export function describeAssetAIContext(context?: AssetAIContext | null): AssetAIHint {
  if (!context || !Array.isArray(context.consumers) || context.consumers.length === 0) {
    return { available: false, consumerCount: 0, attentionCount: 0, maxRiskLabel: '风险未采集', text: '没有被已登记的 AI 资产消费' };
  }
  const risk = describeExposureRisk(context.exposure?.maxRisk);
  const attention = finiteNumber(context.exposure?.attentionCount)
    ? context.exposure.attentionCount
    : context.consumers.filter((consumer) => describeExposureRisk(consumer.exposureRisk).attention).length;
  return {
    available: true,
    consumerCount: context.consumers.length,
    attentionCount: attention,
    maxRiskLabel: risk.label,
    text: `${context.consumers.length} 个 AI 资产消费 · 最高风险 ${risk.label}`,
  };
}

/** 消费者风险与覆盖计数文案；用于资产 AI 页签的暴露摘要卡。 */
export function summarizeAssetConsumers(context?: AssetAIContext | null): {
  available: boolean;
  consumerCount: number;
  sensitiveConsumerCount: number;
  attentionCount: number;
  riskText: string;
  coverageText: string;
  tokenText: string;
} {
  if (!context) {
    return {
      available: false,
      consumerCount: 0,
      sensitiveConsumerCount: 0,
      attentionCount: 0,
      riskText: '风险聚合未采集',
      coverageText: '策略覆盖未采集',
      tokenText: 'Token 未采集',
    };
  }
  const riskCounts = Array.isArray(context.exposure?.riskCounts) ? context.exposure.riskCounts : [];
  const coverageCounts = Array.isArray(context.exposure?.coverageCounts) ? context.exposure.coverageCounts : [];
  const riskText = riskCounts
    .filter((item) => item.count > 0)
    .map((item) => `${describeExposureRisk(item.level).label} ${item.count}`)
    .join(' · ') || '风险聚合未采集';
  const coverageText = coverageCounts
    .filter((item) => item.count > 0)
    .map((item) => `${describePolicyCoverage(item.coverage).label} ${item.count}`)
    .join(' · ') || '策略覆盖未采集';
  const totalTokens = context.exposure?.totalTokens;
  return {
    available: context.consumers.length > 0,
    consumerCount: context.consumers.length,
    sensitiveConsumerCount: finiteNumber(context.exposure?.sensitiveConsumerCount) ? context.exposure.sensitiveConsumerCount : 0,
    attentionCount: finiteNumber(context.exposure?.attentionCount) ? context.exposure.attentionCount : 0,
    riskText,
    coverageText,
    tokenText: finiteNumber(totalTokens) ? `${formatInteger(totalTokens)} Token（估算口径）` : 'Token 未采集',
  };
}

/** 治理标记文案；未知标记显式降级。 */
export function describeGovernanceFlag(flag?: AIGovernanceFlag | string | null): { label: string; tone: AIGovernanceTone; hint: string } {
  switch (normalized(flag)) {
    case 'deprecated-still-called':
      return { label: '弃用仍调用', tone: 'warning', hint: '已弃用但调用量大于 0：迁移完成前不能直接下线。' };
    case 'policy-not-collected':
      return { label: '策略未采集', tone: 'pending', hint: '无法确认行 / 列策略是否覆盖敏感列，不能视为已安全。' };
    case 'low-confidence-only':
      return { label: '仅低置信度', tone: 'danger', hint: '只有低置信度分类且没有策略：按高风险建议处理。' };
    case 'insufficient-samples':
      return { label: '样本不足', tone: 'warning', hint: '调用样本不足：不给出错误率与成本估算。' };
    case 'sensitive-exposure':
      return { label: '敏感暴露', tone: 'warning', hint: '访问了敏感列或无法判定：需要核对行列策略。' };
    case 'not-configured':
      return { label: '未配置', tone: 'pending', hint: '尚未完成治理配置，不能按已纳管资产对待。' };
    default:
      return { label: '未知治理标记', tone: 'pending', hint: '治理标记未采集或无法识别。' };
  }
}

/** 消费者清单按风险排序：需优先处理的排在前面，便于键盘浏览时先看到风险。 */
export function sortConsumersByRisk(consumers?: AssetAIConsumer[] | null): AssetAIConsumer[] {
  const list = Array.isArray(consumers) ? [...consumers] : [];
  const weight = (level?: AIRiskLevel | string | null) => {
    switch (normalized(level)) {
      case 'critical': return 5;
      case 'high': return 4;
      case 'undetermined': return 3;
      case 'medium': return 2;
      case 'low': return 1;
      default: return 3;
    }
  };
  return list.sort((left, right) => {
    const delta = weight(right?.exposureRisk) - weight(left?.exposureRisk);
    if (delta !== 0) return delta;
    return normalized(left?.name).localeCompare(normalized(right?.name), 'zh-CN');
  });
}

import type {
  AssetSemantics,
  EntityCardinality,
  MetricAggregation,
  MetricCertification,
  MetricConsumer,
  MetricConflict,
  MetricDefinitionSummary,
  MetricFanOut,
  MetricTimeBasis,
  MetricTimeSemantics,
  MetricUnit,
  SemanticAssetRole,
  SemanticConsumerKind,
  SemanticEntity,
  SemanticEntityKind,
  VerifiedQuestion,
} from './types';
import type { DataState } from './types';
import type { RunTone } from './pipelineRuns.ts';

/**
 * 步骤 21 · 语义层、指标层与认证指标（路线图 5.1.7、7.1）的前端纯函数与文案。
 *
 * 原则：
 *  - 未知枚举、缺失值与空字符串一律显式说明，绝不回落到「已认证」「已求和」或「无风险」；
 *  - 认证状态是定义而不是验证结果：certified 不能写成「已验证指标」；
 *  - 未采集不等于 0：没有验证样本时显示「未采集」，只有已采集的空集合才显示 0；
 *  - fan-out 风险必须同时给出处理方式；没有风险标记时也要说明为何不会被放大；
 *  - 口径冲突必须给出采纳口径与理由，未决时明确说明「口径未唯一」。
 */

export type SemanticTone = RunTone;

/** 认证状态的语义边界，所有认证相关文案都必须带上它。 */
export const CERTIFICATION_BOUNDARY_NOTE = '认证状态是定义，不是验证结果：certified 只说明指标定义经过业务与数据 Owner 评审。';

function normalized(value?: string | null): string {
  return typeof value === 'string' ? value.trim() : '';
}

function finiteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

function clampDecimals(decimals?: number | null): number {
  if (!finiteNumber(decimals)) return 2;
  return Math.min(6, Math.max(0, Math.trunc(decimals)));
}

/* ---------------------------------------------------------------------------
 * 认证状态
 * ------------------------------------------------------------------------- */

export interface CertificationDescription {
  status: MetricCertification | null;
  label: string;
  tone: SemanticTone;
  hint: string;
  definitionNote: string;
}

const CERTIFICATION_DESCRIPTIONS: Record<MetricCertification, { label: string; tone: SemanticTone; hint: string }> = {
  certified: {
    label: '已认证',
    tone: 'positive',
    hint: '定义已通过评审；数值是否可信仍要看验证样本，认证状态本身不是验证结果。',
  },
  draft: {
    label: '草稿',
    tone: 'pending',
    hint: '定义仍在完善，未通过评审；不得进入经营考核或对外汇报。',
  },
  deprecated: {
    label: '已弃用',
    tone: 'warning',
    hint: '定义已弃用，消费者应迁移到替代口径；弃用不等于已下线，看板可能仍在展示。',
  },
  'pending-review': {
    label: '待复核',
    tone: 'info',
    hint: '定义正在评审，评审期间不得作为对外口径，也不得与历史报表直接对比。',
  },
};

/** 认证状态文案与语气；未知值显式降级为「认证状态未知」。 */
export function describeCertification(status?: MetricCertification | string | null): CertificationDescription {
  const value = normalized(status) as MetricCertification;
  const known = Object.prototype.hasOwnProperty.call(CERTIFICATION_DESCRIPTIONS, value)
    ? CERTIFICATION_DESCRIPTIONS[value]
    : null;
  if (!known) {
    return {
      status: null,
      label: '认证状态未知',
      tone: 'neutral',
      hint: '认证状态未采集或无法识别，不能当作已认证，也不能当作未评审。',
      definitionNote: CERTIFICATION_BOUNDARY_NOTE,
    };
  }
  return { status: value, label: known.label, tone: known.tone, hint: known.hint, definitionNote: CERTIFICATION_BOUNDARY_NOTE };
}

/* ---------------------------------------------------------------------------
 * 聚合方式与单位格式
 * ------------------------------------------------------------------------- */

export interface AggregationDescription {
  aggregation: MetricAggregation | null;
  label: string;
  tone: SemanticTone;
  hint: string;
}

const AGGREGATION_DESCRIPTIONS: Record<MetricAggregation, { label: string; tone: SemanticTone; hint: string }> = {
  sum: { label: '求和', tone: 'info', hint: '对度量值求和；连接明细时必须先去重，否则会被 fan-out 放大。' },
  count: { label: '计数', tone: 'info', hint: '对行数计数；必须明确是哪一层粒度（订单 / 支付 / 明细行）的行数。' },
  'distinct-count': { label: '去重计数', tone: 'positive', hint: '对实体主键去重后计数，天然抵抗一对多放大。' },
  avg: { label: '平均', tone: 'info', hint: '均值口径必须同时披露颗粒度与加权方式。' },
  ratio: { label: '比率', tone: 'neutral', hint: '分子与分母必须分别声明去重规则与时间语义。' },
  custom: { label: '自定义', tone: 'warning', hint: '自定义公式不遵循通用聚合规则，必须逐项核对分子分母。' },
};

/** 聚合方式文案；未知值不得猜测为求和或计数。 */
export function describeAggregation(aggregation?: MetricAggregation | string | null): AggregationDescription {
  const value = normalized(aggregation) as MetricAggregation;
  const known = Object.prototype.hasOwnProperty.call(AGGREGATION_DESCRIPTIONS, value)
    ? AGGREGATION_DESCRIPTIONS[value]
    : null;
  if (!known) {
    return {
      aggregation: null,
      label: '未知聚合方式',
      tone: 'pending',
      hint: '聚合方式未采集或无法识别，不能按求和或计数推断口径。',
    };
  }
  return { aggregation: value, label: known.label, tone: known.tone, hint: known.hint };
}

export interface UnitDescription {
  available: boolean;
  displayUnit: string;
  rawUnit: string;
  decimalsText: string;
  formatText: string;
  text: string;
}

/** 单位与展示格式文案：单位缺失时显示「单位未声明」，不默认补 %。 */
export function describeMetricUnit(unit?: MetricUnit | null): UnitDescription {
  const displayUnit = normalized(unit?.displayUnit);
  const rawUnit = normalized(unit?.unit);
  if (!displayUnit && !rawUnit) {
    return {
      available: false,
      displayUnit: '',
      rawUnit: '',
      decimalsText: '小数位未声明',
      formatText: '格式未声明',
      text: '单位未声明',
    };
  }
  const decimals = clampDecimals(unit?.decimals);
  const format = normalized(unit?.format) || '未声明';
  const label = displayUnit || rawUnit;
  return {
    available: true,
    displayUnit: label,
    rawUnit,
    decimalsText: `${decimals} 位小数`,
    formatText: format,
    text: `${label} · ${decimals} 位小数 · 格式 ${format}`,
  };
}

/** 数值格式化：null / 非数值是未采集，0 是已采集的零值。 */
export function formatMetricNumber(value?: number | null, decimals?: number | null): string {
  if (!finiteNumber(value)) return '未采集';
  const digits = clampDecimals(decimals);
  return new Intl.NumberFormat('zh-CN', { minimumFractionDigits: digits, maximumFractionDigits: digits }).format(value);
}

/** 带单位的数值；没有单位时只返回数值并标注单位未声明。 */
export function formatMetricValue(value?: number | null, unit?: MetricUnit | null): string {
  const described = describeMetricUnit(unit);
  const formatted = formatMetricNumber(value, unit?.decimals);
  if (formatted === '未采集') return formatted;
  return described.available ? `${formatted} ${described.displayUnit}` : `${formatted}（单位未声明）`;
}

/** 时间戳文案：空值显示未采集，无法解析时原样说明。 */
export function formatSemanticTimestamp(iso?: string | null): string {
  const value = normalized(iso);
  if (!value) return '未采集';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '时间无法解析';
  const pad = (part: number) => String(part).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/* ---------------------------------------------------------------------------
 * 时间语义
 * ------------------------------------------------------------------------- */

export interface TimeSemanticsDescription {
  available: boolean;
  basis: MetricTimeBasis | null;
  basisLabel: string;
  basisTone: SemanticTone;
  eventTimeText: string;
  timezoneText: string;
  periodText: string;
  lateDataText: string;
  note: string;
  text: string;
}

const TIME_BASIS_DESCRIPTIONS: Record<MetricTimeBasis, { label: string; tone: SemanticTone }> = {
  'event-time': { label: '事件时间', tone: 'info' },
  'processing-time': { label: '处理时间', tone: 'warning' },
};

/** 只取时间基线文案，供注册表等只需要「事件时间 / 处理时间」的场合使用。 */
export function describeTimeBasis(basis?: MetricTimeBasis | string | null): { label: string; tone: SemanticTone; known: boolean } {
  const value = normalized(basis) as MetricTimeBasis;
  const known = Object.prototype.hasOwnProperty.call(TIME_BASIS_DESCRIPTIONS, value) ? TIME_BASIS_DESCRIPTIONS[value] : null;
  if (!known) return { label: '未知时间语义', tone: 'pending', known: false };
  return { label: known.label, tone: known.tone, known: true };
}

/** 时间语义文案：事件时间必须给出字段，处理时间不得冒充事件时间。 */
export function describeTimeSemantics(semantics?: MetricTimeSemantics | null): TimeSemanticsDescription {
  if (!semantics) {
    return {
      available: false,
      basis: null,
      basisLabel: '时间语义未采集',
      basisTone: 'pending',
      eventTimeText: '事件时间字段未采集',
      timezoneText: '时区未采集',
      periodText: '期间定义未采集',
      lateDataText: '迟到数据策略未采集',
      note: '没有时间语义就无法判断窗口边界与迟到数据归属，不能与其它指标直接比较。',
      text: '时间语义未采集',
    };
  }
  const basis = normalized(semantics.basis) as MetricTimeBasis;
  const known = Object.prototype.hasOwnProperty.call(TIME_BASIS_DESCRIPTIONS, basis) ? TIME_BASIS_DESCRIPTIONS[basis] : null;
  const basisLabel = known?.label ?? '未知时间语义';
  const basisTone: SemanticTone = known?.tone ?? 'pending';
  const eventTimeField = normalized(semantics.eventTimeField);
  const eventTimeText = basis === 'event-time'
    ? (eventTimeField || '事件时间字段未声明')
    : basis === 'processing-time'
      ? '处理时间口径：不使用业务事件时间字段'
      : eventTimeField || '事件时间字段未采集';
  const timezoneText = normalized(semantics.timezone) || '时区未声明';
  const periodText = normalized(semantics.period) || '期间定义未声明';
  const lateDataText = normalized(semantics.lateDataPolicy) || '迟到数据策略未声明';
  const note = normalized(semantics.note) || '未说明选择该时间语义的理由。';
  return {
    available: true,
    basis: known ? basis : null,
    basisLabel,
    basisTone,
    eventTimeText,
    timezoneText,
    periodText,
    lateDataText,
    note,
    text: `${basisLabel} · ${timezoneText} · ${periodText}`,
  };
}

/* ---------------------------------------------------------------------------
 * 同义词与 fan-out
 * ------------------------------------------------------------------------- */

export interface SynonymDescription {
  items: string[];
  hasSynonyms: boolean;
  text: string;
}

/** 同义词展示：空值时说明「未登记」，不编造同义词。 */
export function formatSynonyms(synonyms?: string[] | null): SynonymDescription {
  const items = Array.isArray(synonyms)
    ? synonyms.map((item) => normalized(item)).filter((item) => item.length > 0)
    : [];
  if (items.length === 0) return { items, hasSynonyms: false, text: '未登记同义词' };
  return { items, hasSynonyms: true, text: items.join('、') };
}

export interface FanOutDescription {
  available: boolean;
  risky: boolean;
  tone: SemanticTone;
  label: string;
  sourceText: string;
  handlingText: string;
  text: string;
}

/** fan-out 风险判定文案：有风险必须给出来源与处理方式，无风险也必须解释原因。 */
export function describeFanOut(fanOut?: MetricFanOut | null): FanOutDescription {
  const handling = normalized(fanOut?.handling);
  if (!fanOut) {
    return {
      available: false,
      risky: false,
      tone: 'pending',
      label: 'fan-out 风险未采集',
      sourceText: '放大来源未采集',
      handlingText: '处理方式未采集',
      text: 'fan-out 风险未采集：不能假设不会放大行数。',
    };
  }
  const source = normalized(fanOut.source);
  if (fanOut.risk) {
    return {
      available: true,
      risky: true,
      tone: 'warning',
      label: '存在 fan-out 风险',
      sourceText: source || '未声明放大来源',
      handlingText: handling || '未给出处理方式',
      text: `存在 fan-out 风险${source ? `：${source}` : ''}${handling ? `；处理：${handling}` : '；未给出处理方式'}`,
    };
  }
  return {
    available: true,
    risky: false,
    tone: 'positive',
    label: '未标记 fan-out 风险',
    sourceText: source,
    handlingText: handling || '未说明为何不会被放大',
    text: `未标记 fan-out 风险${handling ? `：${handling}` : '：未说明为何不会被放大'}`,
  };
}

export function describeCardinality(cardinality?: EntityCardinality | string | null): {
  label: string;
  tone: SemanticTone;
  requiresDedup: boolean;
  hint: string;
} {
  switch (normalized(cardinality)) {
    case 'one-to-one':
      return { label: '一对一', tone: 'neutral', requiresDedup: false, hint: '一对一关系不会放大行数。' };
    case 'many-to-one':
      return { label: '多对一', tone: 'info', requiresDedup: false, hint: '多对一连接不会放大左侧行数，但聚合右侧维度仍需去重。' };
    case 'one-to-many':
      return { label: '一对多', tone: 'warning', requiresDedup: true, hint: '一对多关系在对「一」侧聚合时会放大行数，必须先去重。' };
    case 'many-to-many':
      return { label: '多对多', tone: 'danger', requiresDedup: true, hint: '多对多关系必须给出防重复计数规则，否则计数与求和都会被放大。' };
    default:
      return { label: '未知基数', tone: 'pending', requiresDedup: false, hint: '关系基数未采集，不能假设不会放大行数。' };
  }
}

/* ---------------------------------------------------------------------------
 * 消费者分组
 * ------------------------------------------------------------------------- */

export interface MetricConsumerGroup {
  kind: SemanticConsumerKind | 'unknown';
  label: string;
  tone: SemanticTone;
  items: MetricConsumer[];
  count: number;
}

export interface ConsumerGroupsDescription {
  groups: MetricConsumerGroup[];
  total: number;
  unknownCount: number;
  empty: boolean;
  text: string;
}

const CONSUMER_GROUP_DESCRIPTIONS: Array<{ kind: SemanticConsumerKind; label: string; tone: SemanticTone }> = [
  { kind: 'dashboard', label: '仪表盘', tone: 'info' },
  { kind: 'bi', label: 'BI 工具', tone: 'neutral' },
  { kind: 'alert', label: '告警', tone: 'warning' },
  { kind: 'agent', label: 'Agent', tone: 'info' },
];

/** 把消费者按仪表盘 / BI / 告警 / Agent 分组；未知类型单独成组，不混入任一已知类型。 */
export function groupMetricConsumers(consumers?: MetricConsumer[] | null): ConsumerGroupsDescription {
  const list = Array.isArray(consumers) ? consumers : [];
  const groups: MetricConsumerGroup[] = CONSUMER_GROUP_DESCRIPTIONS.map((group) => ({
    ...group,
    items: list.filter((consumer) => normalized(consumer?.kind) === group.kind),
    count: list.filter((consumer) => normalized(consumer?.kind) === group.kind).length,
  }));
  const knownKinds = new Set<string>(CONSUMER_GROUP_DESCRIPTIONS.map((group) => group.kind));
  const unknown = list.filter((consumer) => !knownKinds.has(normalized(consumer?.kind)));
  if (unknown.length > 0) {
    groups.push({ kind: 'unknown', label: '未知消费者类型', tone: 'pending', items: unknown, count: unknown.length });
  }
  const total = list.length;
  return {
    groups,
    total,
    unknownCount: unknown.length,
    empty: total === 0,
    text: total === 0
      ? '未登记消费者：这不等于没有消费方，仍需检查看板与报表侧。'
      : `${total} 个消费者：${groups.filter((group) => group.count > 0).map((group) => `${group.label} ${group.count}`).join(' · ')}`,
  };
}

/* ---------------------------------------------------------------------------
 * 认证覆盖统计与冲突摘要
 * ------------------------------------------------------------------------- */

export interface CertificationCoverage {
  available: boolean;
  total: number;
  counts: Record<MetricCertification, number>;
  unknownCount: number;
  fanOutRiskCount: number;
  missingVerifiedSampleCount: number;
  conflictMetricCount: number;
  grainNotUniqueCount: number;
  text: string;
}

const EMPTY_CERTIFICATION_COUNTS = (): Record<MetricCertification, number> => ({
  certified: 0,
  draft: 0,
  deprecated: 0,
  'pending-review': 0,
});

/** 认证覆盖统计：fan-out 风险数与缺验证样本数基于同一份摘要，避免两套口径。 */
export function summarizeCertificationCoverage(items?: MetricDefinitionSummary[] | null): CertificationCoverage {
  const list = Array.isArray(items) ? items : [];
  const counts = EMPTY_CERTIFICATION_COUNTS();
  let unknownCount = 0;
  let fanOutRiskCount = 0;
  let missingVerifiedSampleCount = 0;
  let conflictMetricCount = 0;
  let grainNotUniqueCount = 0;
  for (const item of list) {
    const status = normalized(item?.certification) as MetricCertification;
    if (Object.prototype.hasOwnProperty.call(counts, status)) {
      counts[status] += 1;
    } else {
      unknownCount += 1;
    }
    if (item?.fanOutRisk) fanOutRiskCount += 1;
    if (item?.hasVerifiedSamples !== true) missingVerifiedSampleCount += 1;
    if (finiteNumber(item?.conflictCount) && item.conflictCount > 0) conflictMetricCount += 1;
    if (item?.grainUnique === false) grainNotUniqueCount += 1;
  }
  if (list.length === 0) {
    return {
      available: false,
      total: 0,
      counts,
      unknownCount,
      fanOutRiskCount,
      missingVerifiedSampleCount,
      conflictMetricCount,
      grainNotUniqueCount,
      text: '指标注册表未采集：不能据此认为没有未认证指标或没有 fan-out 风险。',
    };
  }
  return {
    available: true,
    total: list.length,
    counts,
    unknownCount,
    fanOutRiskCount,
    missingVerifiedSampleCount,
    conflictMetricCount,
    grainNotUniqueCount,
    text: `共 ${list.length} 个指标 · 已认证 ${counts.certified} · 草稿 ${counts.draft} · 已弃用 ${counts.deprecated} · 待复核 ${counts['pending-review']}`
      + (unknownCount > 0 ? ` · 未知状态 ${unknownCount}` : '')
      + ` · fan-out 风险 ${fanOutRiskCount} · 缺验证样本 ${missingVerifiedSampleCount}`,
  };
}

export interface ConflictSummaryItem {
  id: string;
  label: string;
  decisionText: string;
  rationaleText: string;
  decidedText: string;
  alternatives: string[];
}

export interface ConflictSummary {
  available: boolean;
  count: number;
  unique: boolean;
  tone: SemanticTone;
  text: string;
  items: ConflictSummaryItem[];
}

/** 冲突口径摘要：回答「口径是否唯一」，未决时明确说明未唯一。 */
export function summarizeConflicts(
  conflicts?: MetricConflict[] | null,
  grainUnique?: boolean,
  grainNote?: string | null,
): ConflictSummary {
  const list = Array.isArray(conflicts) ? conflicts.filter((conflict) => Boolean(conflict)) : [];
  const unique = grainUnique !== false;
  const items: ConflictSummaryItem[] = list.map((conflict) => ({
    id: normalized(conflict.id) || 'conflict-unknown',
    label: normalized(conflict.label) || '未命名口径冲突',
    decisionText: normalized(conflict.decision) || '采纳口径未登记',
    rationaleText: normalized(conflict.rationale) || '采纳理由未登记',
    decidedText: normalized(conflict.decidedBy)
      ? `${normalized(conflict.decidedBy)} · ${formatSemanticTimestamp(conflict.decidedAt)}`
      : `决策人未登记 · ${formatSemanticTimestamp(conflict.decidedAt)}`,
    alternatives: Array.isArray(conflict.alternatives) ? conflict.alternatives.map((item) => normalized(item)).filter(Boolean) : [],
  }));
  if (list.length === 0) {
    return {
      available: true,
      count: 0,
      unique,
      tone: unique ? 'positive' : 'warning',
      text: unique
        ? '口径唯一：未登记历史口径冲突。'
        : `口径未唯一：${normalized(grainNote) || '未登记未决原因'}。`,
      items,
    };
  }
  return {
    available: true,
    count: list.length,
    unique,
    tone: unique ? 'info' : 'warning',
    text: `登记 ${list.length} 条历史口径冲突${unique ? '，已给出采纳口径与理由' : '，但口径仍未统一'}。`
      + (normalized(grainNote) ? ` ${normalized(grainNote)}` : ''),
    items,
  };
}

/* ---------------------------------------------------------------------------
 * 验证样本、实体与资产角色
 * ------------------------------------------------------------------------- */

export interface VerificationDescription {
  state: DataState;
  hasSamples: boolean;
  count: number;
  label: string;
  tone: SemanticTone;
  text: string;
}

/** 验证样本状态：没有样本时是「未采集」，不是「0 条已验证」。 */
export function describeVerification(
  questions?: VerifiedQuestion[] | null,
  state?: DataState | null,
  note?: string | null,
): VerificationDescription {
  const count = Array.isArray(questions) ? questions.filter((question) => normalized(question?.sql) && normalized(question?.question)).length : 0;
  const declared = state ?? (count > 0 ? 'collected' : 'not-collected');
  if (declared === 'not-collected' || declared === 'not-connected' || declared === 'permission-denied' || declared === 'collection-failed') {
    return {
      state: declared,
      hasSamples: false,
      count,
      label: '验证样本未采集',
      tone: 'pending',
      text: normalized(note) || '未采集：没有登记任何已验证的自然语言问题与 SQL。',
    };
  }
  if (count === 0) {
    return {
      state: 'empty',
      hasSamples: false,
      count: 0,
      label: '验证样本为空',
      tone: 'pending',
      text: normalized(note) || '已采集：该指标没有已验证的自然语言问题。',
    };
  }
  return {
    state: declared,
    hasSamples: true,
    count,
    label: `${count} 条已验证问题`,
    tone: 'positive',
    text: `${count} 条已验证的自然语言问题与 SQL 样本，均带验证人与验证时间。`,
  };
}

/** 已验证问题条目文案。 */
export interface VerifiedQuestionDescription {
  question: string;
  sql: string;
  verifiedText: string;
  note: string;
}

export function describeVerifiedQuestion(question?: VerifiedQuestion | null): VerifiedQuestionDescription {
  return {
    question: normalized(question?.question) || '问题未登记',
    sql: normalized(question?.sql) || '未采集 SQL',
    verifiedText: normalized(question?.verifiedBy)
      ? `${normalized(question?.verifiedBy)} · ${formatSemanticTimestamp(question?.verifiedAt)}`
      : `验证人未登记 · ${formatSemanticTimestamp(question?.verifiedAt)}`,
    note: normalized(question?.note),
  };
}

export function describeEntityKind(kind?: SemanticEntityKind | string | null): { label: string; tone: SemanticTone } {
  switch (normalized(kind)) {
    case 'fact':
      return { label: '事实实体', tone: 'info' };
    case 'dimension':
      return { label: '维度实体', tone: 'neutral' };
    default:
      return { label: '未知实体类别', tone: 'pending' };
  }
}

export function describeEntity(entity?: SemanticEntity | null): {
  titleText: string;
  assetText: string;
  primaryKeyText: string;
  grainText: string;
  dimensionsText: string;
  ownerText: string;
} {
  const primaryKey = Array.isArray(entity?.primaryKey) ? entity.primaryKey.filter(Boolean) : [];
  const dimensions = Array.isArray(entity?.dimensions) ? entity.dimensions.filter(Boolean) : [];
  return {
    titleText: normalized(entity?.displayName) || normalized(entity?.name) || '实体未命名',
    assetText: normalized(entity?.assetName)
      ? `${normalized(entity?.assetName)}${normalized(entity?.assetId) ? ` · ${normalized(entity?.assetId)}` : ''}`
      : '物理资产未登记',
    primaryKeyText: primaryKey.length > 0 ? primaryKey.join(' + ') : '主键未登记',
    grainText: normalized(entity?.grain) || '粒度未登记',
    dimensionsText: dimensions.length > 0 ? dimensions.join('、') : '未登记维度',
    ownerText: normalized(entity?.owner) || 'Owner 未登记',
  };
}

export interface AssetRoleDescription {
  role: SemanticAssetRole | null;
  label: string;
  tone: SemanticTone;
  hint: string;
}

/** 资产在语义层中的角色文案。 */
export function describeAssetRole(role?: SemanticAssetRole | string | null): AssetRoleDescription {
  switch (normalized(role)) {
    case 'fact':
      return { role: 'fact', label: '事实表', tone: 'info', hint: '语义层的核心事实实体，多数指标以其主键为粒度。' };
    case 'dimension':
      return { role: 'dimension', label: '维度表', tone: 'neutral', hint: '提供实体属性与标签，被事实指标引用。' };
    case 'bridge':
      return { role: 'bridge', label: 'Bridge 表', tone: 'warning', hint: '同时承载事实与维度，本身是 fan-out 的常见来源。' };
    default:
      return { role: null, label: '角色未采集', tone: 'pending', hint: '该资产在语义层中的角色未采集。' };
  }
}

/* ---------------------------------------------------------------------------
 * 注册表筛选与资产语义摘要
 * ------------------------------------------------------------------------- */

export type CertificationFilter = 'all' | MetricCertification;

/** 按认证状态筛选指标注册表；未知筛选值回落到全部，不隐藏数据。 */
export function filterMetricsByCertification(
  items?: MetricDefinitionSummary[] | null,
  filter?: CertificationFilter | string | null,
): MetricDefinitionSummary[] {
  const list = Array.isArray(items) ? items : [];
  const value = normalized(filter);
  if (!value || value === 'all') return [...list];
  return list.filter((item) => normalized(item?.certification) === value);
}

export interface AssetSemanticsSummary {
  available: boolean;
  entityCount: number;
  metricCount: number;
  relationshipCount: number;
  certifiedCount: number;
  fanOutCount: number;
  roleLabel: string;
  text: string;
}

/** 资产语义摘要：用于页签提示与区块标题，未采集时不返回 0 个指标。 */
export function summarizeAssetSemantics(semantics?: AssetSemantics | null): AssetSemanticsSummary {
  if (!semantics) {
    return {
      available: false,
      entityCount: 0,
      metricCount: 0,
      relationshipCount: 0,
      certifiedCount: 0,
      fanOutCount: 0,
      roleLabel: '角色未采集',
      text: '语义定义未采集',
    };
  }
  const entities = Array.isArray(semantics.entities) ? semantics.entities : [];
  const metrics = Array.isArray(semantics.metrics) ? semantics.metrics : [];
  const relationships = Array.isArray(semantics.relationships) ? semantics.relationships : [];
  const certified = metrics.filter((metric) => metric.certification === 'certified').length;
  const fanOut = metrics.filter((metric) => metric.fanOutRisk === true).length;
  return {
    available: true,
    entityCount: entities.length,
    metricCount: metrics.length,
    relationshipCount: relationships.length,
    certifiedCount: certified,
    fanOutCount: fanOut,
    roleLabel: describeAssetRole(semantics.role).label,
    text: `${describeAssetRole(semantics.role).label} · ${entities.length} 个实体 · ${metrics.length} 个指标 · ${relationships.length} 条关系`,
  };
}

/** 认证筛选项的展示文案；未识别的筛选值显式降级。 */
export const CERTIFICATION_FILTER_LABELS: Record<string, string> = {
  certified: '已认证',
  draft: '草稿',
  deprecated: '已弃用',
  'pending-review': '待复核',
};

/** 指标注册表筛选结果摘要文案：用于筛选控件旁的实时状态。 */
export function describeCertificationFilter(filter?: CertificationFilter | string | null): string {
  const value = normalized(filter);
  if (!value || value === 'all') return '全部认证状态';
  return CERTIFICATION_FILTER_LABELS[value] ?? '未知认证状态';
}

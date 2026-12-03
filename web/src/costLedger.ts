import type {
  Budget,
  BudgetStatus,
  CostAnomaly,
  CostAnomalyContributor,
  CostBasisFilter,
  CostBasisKind,
  CostCategory,
  CostGroup,
  CostGroupBy,
  CostSummary,
  CostWindow,
  UnitMetric,
} from './types.ts';

/**
 * 成本页的纯函数：金额格式化、占比、口径文案、预算进度、单位成本与异常变化率。
 *
 * 三条不可破坏的规则：
 *  1. 不同口径（actual-billing / estimate / forecast）永远分别计算与展示，绝不求和；
 *  2. 成本不是实时遥测：任何文案都必须保留延迟与来源提示；
 *  3. 分母为 0 时返回 null / not-applicable，而不是 0 或 Infinity。
 */

export const COST_BASIS_ORDER: readonly CostBasisKind[] = ['actual-billing', 'estimate', 'forecast'];

export const COST_BASIS_LABELS: Record<CostBasisKind, string> = {
  'actual-billing': '实际账单',
  estimate: '估算成本',
  forecast: '预测成本',
};

export const COST_BASIS_FILTER_LABELS: Record<CostBasisFilter, string> = {
  all: '全部口径',
  'actual-billing': '实际账单',
  estimate: '估算成本',
  forecast: '预测成本',
};

export const COST_GROUP_BY_LABELS: Record<CostGroupBy, string> = {
  category: '成本类别',
  project: '项目',
  environment: '环境',
  domain: '数据域',
  owner: 'Owner',
  pipeline: 'Pipeline',
  asset: '表 / 资产',
};

export const COST_CATEGORY_LABELS: Record<CostCategory, string> = {
  'stream-compute': '流计算',
  'batch-compute': '批处理',
  'sql-warehouse': 'SQL Warehouse',
  serverless: 'Serverless',
  storage: '存储',
  'time-travel': '时间旅行',
  'reclaimable-storage': '可清理存储',
  metadata: '元数据',
  'network-egress': '网络出口',
  maintenance: '自动维护',
  'quality-checks': '质量检查',
  monitoring: '监控自身开销',
  'model-inference': '模型调用',
};

export const COST_WINDOW_LABELS: Record<CostWindow, string> = {
  '24h': '最近 24 小时',
  '7d': '最近 7 天',
  '30d': '最近 30 天',
};

const CURRENCY_SYMBOLS: Record<string, string> = {
  CNY: '¥',
  USD: '$',
  EUR: '€',
  JPY: '¥',
  GBP: '£',
};

const AMOUNT_FORMATTER = new Intl.NumberFormat('zh-CN', {
  useGrouping: true,
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
});

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

export function isCostBasisKind(value: unknown): value is CostBasisKind {
  return typeof value === 'string' && (COST_BASIS_ORDER as readonly string[]).includes(value);
}

export function isCostBasisFilter(value: unknown): value is CostBasisFilter {
  return value === 'all' || isCostBasisKind(value);
}

export function isCostGroupBy(value: unknown): value is CostGroupBy {
  return typeof value === 'string' && Object.prototype.hasOwnProperty.call(COST_GROUP_BY_LABELS, value);
}

export function isCostWindow(value: unknown): value is CostWindow {
  return typeof value === 'string' && Object.prototype.hasOwnProperty.call(COST_WINDOW_LABELS, value);
}

export function isCostCategory(value: unknown): value is CostCategory {
  return typeof value === 'string' && Object.prototype.hasOwnProperty.call(COST_CATEGORY_LABELS, value);
}

/** 未知口径必须显示为“未知成本口径”，不能默认成估算或账单。 */
export function costBasisLabel(basis: unknown): string {
  return isCostBasisKind(basis) ? COST_BASIS_LABELS[basis] : '未知成本口径';
}

export function costBasisFilterLabel(filter: unknown): string {
  return isCostBasisFilter(filter) ? COST_BASIS_FILTER_LABELS[filter] : '未知口径过滤';
}

export function costGroupByLabel(groupBy: unknown): string {
  return isCostGroupBy(groupBy) ? COST_GROUP_BY_LABELS[groupBy] : '未知归集维度';
}

export function costCategoryLabel(category: unknown): string {
  return isCostCategory(category) ? COST_CATEGORY_LABELS[category] : '未知成本类别';
}

export function costWindowLabel(window: unknown): string {
  return isCostWindow(window) ? COST_WINDOW_LABELS[window] : '未知时间窗口';
}

/** 口径说明：与后端 CostBasisDescription 保持一致。 */
export function costBasisNote(basis: unknown): string {
  switch (basis) {
    case 'actual-billing':
      return '账单口径演示数据，不是真实账单；最长延迟 72 小时。';
    case 'estimate':
      return '按用量与单价估算，随元数据刷新滞后；不是账单。';
    case 'forecast':
      return '按最近趋势线性外推；是预测值，不是观测值，也不是账单。';
    default:
      return '口径未声明：不能与其他口径相加或比较。';
  }
}

/** 口径切换控件的辅助说明。 */
export function describeBasisFilter(filter: unknown): string {
  switch (filter) {
    case 'all':
      return '三种口径分别列示，禁止相加；混合视图会显示组成与警示。';
    case 'actual-billing':
      return '只看实际账单口径（最长 72 小时延迟），不与估算或预测相加。';
    case 'estimate':
      return '只看估算口径（非账单），用于观察当前趋势。';
    case 'forecast':
      return '只看预测口径（非观测值），用于周期末与超支判断。';
    default:
      return '口径未知：不展示任何跨口径结论。';
  }
}

export function describeCostDelay(hours: unknown, source?: string | null): string {
  const suffix = source?.trim() ? ` · 来源 ${source.trim()}` : '';
  if (!isFiniteNumber(hours) || hours <= 0) {
    return `数据延迟未声明 · 成本不是实时遥测${suffix}`;
  }
  return `数据延迟最长 ${Math.round(hours)} 小时 · 成本不是实时遥测${suffix}`;
}

/** 金额格式化：0、负数与未知币种都必须稳定；非法值返回破折号。 */
export function formatCostAmount(amount: unknown, currency = 'CNY'): string {
  if (!isFiniteNumber(amount)) return '—';
  const code = typeof currency === 'string' && currency.trim() ? currency.trim().toUpperCase() : 'CNY';
  const symbol = CURRENCY_SYMBOLS[code];
  const body = AMOUNT_FORMATTER.format(Math.abs(amount));
  const value = symbol ? `${symbol}${body}` : `${code} ${body}`;
  return amount < 0 ? `-${value}` : value;
}

/** 差额格式化：正数带 + 号，负数带 - 号，0 不带符号。 */
export function formatCostDelta(amount: unknown, currency = 'CNY'): string {
  if (!isFiniteNumber(amount)) return '—';
  if (amount === 0) return formatCostAmount(0, currency);
  const formatted = formatCostAmount(Math.abs(amount), currency);
  return amount > 0 ? `+${formatted}` : `-${formatted}`;
}

/** 百分比格式化：null / 非有限值返回破折号，绝不显示 NaN 或 Infinity。 */
export function formatCostPercent(value: unknown, digits = 1): string {
  if (!isFiniteNumber(value)) return '—';
  const safeDigits = Number.isInteger(digits) && digits >= 0 ? digits : 1;
  return `${value.toFixed(safeDigits)}%`;
}

/** 普通数值格式化：分母等计数使用；小数保留至多两位，不丢精度。 */
export function formatCostNumber(value: unknown, digits = 0): string {
  if (!isFiniteNumber(value)) return '—';
  if (digits <= 0) {
    return new Intl.NumberFormat('zh-CN', {
      useGrouping: true,
      maximumFractionDigits: 2,
    }).format(value);
  }
  return new Intl.NumberFormat('zh-CN', {
    useGrouping: true,
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  }).format(value);
}

/** 占比：分母为 0 / 非有限值时返回 null，由调用方显示“不适用”。 */
export function sharePercent(part: unknown, total: unknown): number | null {
  if (!isFiniteNumber(part) || !isFiniteNumber(total) || total <= 0) return null;
  return Math.round((part / total) * 1000) / 10;
}

/** 读取分组在某一口径下的金额；该口径不存在时返回 null（不借用其他口径）。 */
export function costGroupAmount(group: Pick<CostGroup, 'amounts'>, basis: unknown): number | null {
  if (!isCostBasisKind(basis) || !Array.isArray(group.amounts)) return null;
  const slice = group.amounts.find((item) => item.basis === basis);
  return slice && isFiniteNumber(slice.amount) ? slice.amount : null;
}

/** “全部”口径排序时使用估算口径；绝不使用跨口径合计。 */
export function preferredCostBasis(filter: CostBasisFilter): CostBasisKind {
  return filter === 'all' ? 'estimate' : filter;
}

function sortableCostAmount(group: Pick<CostGroup, 'amounts'>, filter: CostBasisFilter): number | null {
  const preferred = costGroupAmount(group, preferredCostBasis(filter));
  if (preferred !== null) return preferred;
  for (const fallback of COST_BASIS_ORDER) {
    const amount = costGroupAmount(group, fallback);
    if (amount !== null) return amount;
  }
  return null;
}

/**
 * 按单一口径排序分组，返回新数组。filter=all 时按估算口径排序；
 * 缺失该口径时依次回退到实际账单 / 预测，但仍不使用合计。
 */
export function sortCostGroups(groups: readonly CostGroup[], filter: CostBasisFilter, direction: 'asc' | 'desc' = 'desc'): CostGroup[] {
  const sign = direction === 'asc' ? 1 : -1;
  return [...groups].sort((left, right) => {
    const leftAmount = sortableCostAmount(left, filter);
    const rightAmount = sortableCostAmount(right, filter);
    if (leftAmount === null && rightAmount === null) return left.key.localeCompare(right.key);
    if (leftAmount === null) return 1;
    if (rightAmount === null) return -1;
    if (leftAmount !== rightAmount) return (leftAmount - rightAmount) * sign;
    return left.key.localeCompare(right.key);
  });
}

export interface CostGroupShare {
  key: string;
  label: string;
  amount: number;
  share: number | null;
}

/** 计算某一口径下各分组的占比；分母为 0 时每一项 share 均为 null。 */
export function computeCostShares(groups: readonly CostGroup[], basis: CostBasisKind): CostGroupShare[] {
  const amounts = groups.map((group) => ({ key: group.key, label: group.label, amount: costGroupAmount(group, basis) ?? 0 }));
  const total = amounts.reduce((sum, item) => sum + (item.amount > 0 ? item.amount : 0), 0);
  return amounts.map((item) => ({ ...item, share: sharePercent(item.amount, total) }));
}

/** 混合口径警示与组成说明；非混合视图返回 null。 */
export function describeMixedBasis(summary: Pick<CostSummary, 'mixedBasis' | 'mixedBasisNote' | 'totals' | 'currency'>): { warning: string; composition: string } | null {
  if (!summary.mixedBasis) return null;
  const slices = Array.isArray(summary.totals) ? summary.totals : [];
  const composition = slices.length
    ? slices
        .map((slice) => `${costBasisLabel(slice.basis)} ${formatCostAmount(slice.amount, slice.currency ?? summary.currency)}（${formatCostNumber(slice.recordCount)} 条记录）`)
        .join(' · ')
    : '当前视图没有可列示的口径组成。';
  return {
    warning: '混合口径：估算、实际账单与预测分别列示，禁止相加。',
    composition: summary.mixedBasisNote?.trim() || composition,
  };
}

export type BudgetTone = 'healthy' | 'warning' | 'danger' | 'unknown';

export function budgetStatusTone(status: unknown): BudgetTone {
  switch (status) {
    case 'healthy':
      return 'healthy';
    case 'near-limit':
      return 'warning';
    case 'over-budget':
      return 'danger';
    default:
      return 'unknown';
  }
}

export function budgetStatusLabel(status: unknown): string {
  switch (status) {
    case 'healthy':
      return '健康';
    case 'near-limit':
      return '接近超支';
    case 'over-budget':
      return '已超支';
    default:
      return '状态未声明';
  }
}

export interface BudgetProgressDescription {
  actual: string;
  estimate: string;
  note: string;
  tone: BudgetTone;
}

/**
 * 预算进度：实际账单与估算分别描述，永远不合并。
 * 两种口径是同一预算周期的不同视图；实际账单因 72 小时延迟通常低于估算。
 */
export function describeBudgetProgress(budget: Pick<Budget, 'consumedActual' | 'consumedEstimate' | 'progressActual' | 'progressEstimate' | 'limitAmount' | 'currency' | 'status'>): BudgetProgressDescription {
  const actual = `${formatCostAmount(budget.consumedActual, budget.currency)} / ${formatCostAmount(budget.limitAmount, budget.currency)}（${formatCostPercent(budget.progressActual)}）`;
  const estimate = `${formatCostAmount(budget.consumedEstimate, budget.currency)} / ${formatCostAmount(budget.limitAmount, budget.currency)}（${formatCostPercent(budget.progressEstimate)}）`;
  return {
    actual,
    estimate,
    note: '实际账单与估算是同一周期的两种口径，不可相加；账单最长延迟 72 小时。',
    tone: budgetStatusTone(budget.status),
  };
}

export interface BudgetForecastDescription {
  text: string;
  overageAt: string | null;
  detail: string;
}

function formatLocalDateTime(value: unknown): string | null {
  if (typeof value !== 'string' || !value.trim()) return null;
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return null;
  const pad = (part: number) => String(part).padStart(2, '0');
  return `${parsed.getFullYear()}-${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())} ${pad(parsed.getHours())}:${pad(parsed.getMinutes())}`;
}

/** 预测周期末金额与预测超支时间；预测缺失时明确写“未采集”。 */
export function describeBudgetForecast(budget: Pick<Budget, 'forecastPeriodEndAmount' | 'forecastProgress' | 'forecastOverageAt' | 'forecastOverageNote' | 'forecastMethod' | 'currency'>): BudgetForecastDescription {
  const amount = formatCostAmount(budget.forecastPeriodEndAmount, budget.currency);
  const progress = formatCostPercent(budget.forecastProgress);
  const overageAt = formatLocalDateTime(budget.forecastOverageAt);
  if (overageAt) {
    return {
      text: `预测周期末 ${amount}（${progress}）`,
      overageAt,
      detail: budget.forecastOverageNote?.trim() || `按线性外推预计 ${overageAt} 超过限额；规则外推，不是机器学习。`,
    };
  }
  return {
    text: `预测周期末 ${amount}（${progress}）`,
    overageAt: null,
    detail: budget.forecastOverageNote?.trim() || '预测周期末未超支。',
  };
}

/** 预测超支文案；没有超支时间时返回预测说明。 */
export function describeBudgetOverage(budget: Pick<Budget, 'forecastOverageAt' | 'forecastOverageNote'>, now: Date = new Date()): string {
  const at = formatLocalDateTime(budget.forecastOverageAt);
  if (!at) return budget.forecastOverageNote?.trim() || '预测周期末未超支。';
  const parsed = new Date(budget.forecastOverageAt as string);
  const days = Number.isNaN(parsed.getTime()) ? null : Math.round((parsed.getTime() - now.getTime()) / (24 * 60 * 60 * 1000));
  if (days === null) return `预计 ${at} 超过限额。`;
  if (days < 0) return `预测超支时间 ${at} 已过去 ${Math.abs(days)} 天。`;
  if (days === 0) return `预计 ${at}（今天）超过限额。`;
  return `预计 ${at}（约 ${days} 天后）超过限额。`;
}

export interface UnitMetricDescription {
  value: string;
  state: 'ok' | 'not-applicable' | 'unknown';
  detail: string;
  tone: 'neutral' | 'warning';
}

/**
 * 单位成本文案：分母为 0 时返回“不适用”，绝不显示 0、NaN 或 Infinity。
 * 分子只允许一种口径，并在文案中写明。
 */
export function describeUnitMetric(metric: Pick<UnitMetric, 'label' | 'value' | 'state' | 'denominator' | 'denominatorUnit' | 'numeratorAmount' | 'numeratorBasisLabel' | 'currency' | 'reason' | 'window'>): UnitMetricDescription {
  const state = metric.state === 'ok' || metric.state === 'not-applicable' ? metric.state : 'unknown';
  if (state !== 'ok' || !isFiniteNumber(metric.value) || !isFiniteNumber(metric.denominator) || metric.denominator <= 0) {
    return {
      value: '不适用',
      state: 'not-applicable',
      detail: metric.reason?.trim() || '分母为 0：无法计算单位成本，返回 not-applicable。',
      tone: 'warning',
    };
  }
  const numerator = `${formatCostAmount(metric.numeratorAmount, metric.currency)}（${metric.numeratorBasisLabel?.trim() || costBasisLabel(undefined)}）`;
  const denominator = `${formatCostNumber(metric.denominator)} ${metric.denominatorUnit}`.trim();
  return {
    value: formatCostAmount(metric.value, metric.currency),
    state: 'ok',
    detail: `分子 ${numerator} ÷ 分母 ${denominator} · 窗口 ${metric.window}`,
    tone: 'neutral',
  };
}

/** 异常环比文案；changeRate 为 null（样本不足）时不下确定结论。 */
export function describeAnomalyChange(anomaly: Pick<CostAnomaly, 'changeRate' | 'currentAmount' | 'baselineAmount' | 'currency' | 'sampleSufficient'>): string {
  if (anomaly.changeRate === null || !isFiniteNumber(anomaly.changeRate)) {
    return anomaly.sampleSufficient ? '环比无法计算（基线为 0）' : '样本不足 · 无法计算环比';
  }
  return `环比 ${anomaly.changeRate > 0 ? '+' : ''}${formatCostPercent(anomaly.changeRate)}（当前 ${formatCostAmount(anomaly.currentAmount, anomaly.currency)} / 基线 ${formatCostAmount(anomaly.baselineAmount, anomaly.currency)}）`;
}

/** 贡献者按增额降序排列，返回新数组。 */
export function sortAnomalyContributors(contributors: readonly CostAnomalyContributor[]): CostAnomalyContributor[] {
  return [...contributors].sort((left, right) => {
    if (left.delta !== right.delta) return right.delta - left.delta;
    return left.key.localeCompare(right.key);
  });
}

/** 贡献者文案：金额 + 占正向增额的百分比。 */
export function describeAnomalyContributor(contributor: Pick<CostAnomalyContributor, 'label' | 'delta' | 'share' | 'currency'>): string {
  const share = sharePercent(contributor.share, 100);
  const shareText = share === null ? '占比不适用' : `${formatCostPercent(contributor.share)}`;
  return `${contributor.label?.trim() || '未归集'} ${formatCostDelta(contributor.delta, contributor.currency)}（${shareText}）`;
}

/** 异常判定方式文案：必须明确“规则判定，非机器学习”。 */
export function describeAnomalyMethod(anomaly: Pick<CostAnomaly, 'isMachineLearning' | 'method' | 'thresholdPercent' | 'minimumSample'>): string {
  if (anomaly.isMachineLearning) return '声称使用机器学习：当前实现不提供该判定方式。';
  const method = anomaly.method?.trim();
  return method || `规则 / 阈值判定（环比阈值 ${formatCostPercent(anomaly.thresholdPercent)} + 最少 ${anomaly.minimumSample} 天样本），不是机器学习。`;
}

/** 预算作用域文案。 */
export function describeBudgetScope(budget: Pick<Budget, 'scope' | 'scopeValue' | 'scopeLabel'>): string {
  const label = budget.scopeLabel?.trim() || (() => {
    switch (budget.scope) {
      case 'global':
        return '全局';
      case 'project':
        return '项目';
      case 'environment':
        return '环境';
      case 'domain':
        return '数据域';
      case 'owner':
        return 'Owner';
      case 'pipeline':
        return 'Pipeline';
      default:
        return '未知作用域';
    }
  })();
  return budget.scope === 'global' ? label : `${label} · ${budget.scopeValue?.trim() || '未声明'}`;
}

/** 预算状态语气。 */
export function isBudgetStatus(value: unknown): value is BudgetStatus {
  return value === 'healthy' || value === 'near-limit' || value === 'over-budget';
}

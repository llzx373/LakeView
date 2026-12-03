import assert from 'node:assert/strict';
import test from 'node:test';
import {
  budgetStatusLabel,
  budgetStatusTone,
  computeCostShares,
  costBasisFilterLabel,
  costBasisLabel,
  costBasisNote,
  costCategoryLabel,
  costGroupAmount,
  costGroupByLabel,
  costWindowLabel,
  describeAnomalyChange,
  describeAnomalyContributor,
  describeAnomalyMethod,
  describeBasisFilter,
  describeBudgetForecast,
  describeBudgetOverage,
  describeBudgetProgress,
  describeBudgetScope,
  describeCostDelay,
  describeMixedBasis,
  describeUnitMetric,
  formatCostAmount,
  formatCostDelta,
  formatCostNumber,
  formatCostPercent,
  isCostBasisKind,
  isCostGroupBy,
  isCostWindow,
  preferredCostBasis,
  sharePercent,
  sortAnomalyContributors,
  sortCostGroups,
} from './costLedger.ts';
import type { BudgetStatus, CostAnomalyContributor, CostBasisSlice, CostGroup, UnitMetric } from './types.ts';

function slice(basis: CostBasisSlice['basis'], amount: number, recordCount = 1): CostBasisSlice {
  return {
    basis,
    basisLabel: costBasisLabel(basis),
    amount,
    currency: 'CNY',
    recordCount,
    isEstimate: true,
    billingStatus: `${basis}-not-bill`,
    dataDelayHours: basis === 'actual-billing' ? 72 : 4,
  };
}

function group(key: string, amounts: CostBasisSlice[]): CostGroup {
  return {
    key,
    label: key,
    dimension: 'category',
    amounts,
    recordCount: amounts.reduce((sum, item) => sum + item.recordCount, 0),
    currency: 'CNY',
    dataDelayHours: 72,
    detail: [],
    detailTruncated: false,
  };
}

// ---------------------------------------------------------------------------
// 金额与币种
// ---------------------------------------------------------------------------

test('金额格式化覆盖 0、大数值、负数与未知币种', () => {
  assert.equal(formatCostAmount(0), '¥0.00');
  assert.equal(formatCostAmount(1234567.891), '¥1,234,567.89');
  assert.equal(formatCostAmount(-1234.5), '-¥1,234.50');
  assert.equal(formatCostAmount(12.3, 'USD'), '$12.30');
  assert.equal(formatCostAmount(12.3, 'XYZ'), 'XYZ 12.30');
  assert.equal(formatCostAmount(null), '—');
  assert.equal(formatCostAmount(undefined), '—');
  assert.equal(formatCostAmount(Number.NaN), '—');
  assert.equal(formatCostAmount(Number.POSITIVE_INFINITY), '—');
});

test('差额格式化保留正负号，0 不带符号', () => {
  assert.equal(formatCostDelta(1234.5), '+¥1,234.50');
  assert.equal(formatCostDelta(-1234.5), '-¥1,234.50');
  assert.equal(formatCostDelta(0), '¥0.00');
  assert.equal(formatCostDelta(Number.NaN), '—');
});

test('百分比与普通数值不会出现 NaN 或 Infinity', () => {
  assert.equal(formatCostPercent(93.21), '93.2%');
  assert.equal(formatCostPercent(0), '0.0%');
  assert.equal(formatCostPercent(-12.345), '-12.3%');
  assert.equal(formatCostPercent(null), '—');
  assert.equal(formatCostPercent(Number.POSITIVE_INFINITY), '—');
  assert.equal(formatCostNumber(1234567), '1,234,567');
  assert.equal(formatCostNumber(null), '—');
});

test('占比在分母为 0 时返回 null', () => {
  assert.equal(sharePercent(25, 100), 25);
  assert.equal(sharePercent(1, 3), 33.3);
  assert.equal(sharePercent(0, 0), null);
  assert.equal(sharePercent(5, 0), null);
  assert.equal(sharePercent(5, -1), null);
  assert.equal(sharePercent(Number.NaN, 100), null);
});

// ---------------------------------------------------------------------------
// 分组排序与占比
// ---------------------------------------------------------------------------

test('分组金额只读取单一口径，缺失时返回 null', () => {
  const item = group('a', [slice('estimate', 100), slice('actual-billing', 900)]);
  assert.equal(costGroupAmount(item, 'estimate'), 100);
  assert.equal(costGroupAmount(item, 'actual-billing'), 900);
  assert.equal(costGroupAmount(item, 'forecast'), null);
  assert.equal(costGroupAmount(item, 'blended'), null);
});

test('“全部”口径按估算排序而不是跨口径合计', () => {
  const cheapEstimate = group('a', [slice('estimate', 100), slice('actual-billing', 1000)]);
  const expensiveEstimate = group('b', [slice('estimate', 900), slice('actual-billing', 10)]);
  const sorted = sortCostGroups([cheapEstimate, expensiveEstimate], 'all');
  assert.deepEqual(sorted.map((item) => item.key), ['b', 'a']);
  const ascending = sortCostGroups([cheapEstimate, expensiveEstimate], 'all', 'asc');
  assert.deepEqual(ascending.map((item) => item.key), ['a', 'b']);
  assert.equal(preferredCostBasis('all'), 'estimate');
  assert.equal(preferredCostBasis('forecast'), 'forecast');
});

test('排序在缺失首选口径时按固定口径回退，不借用合计', () => {
  const actualOnly = group('actual-only', [slice('actual-billing', 50)]);
  const estimateOnly = group('estimate-only', [slice('estimate', 10)]);
  const forecastOnly = group('forecast-only', [slice('forecast', 500)]);
  const sorted = sortCostGroups([actualOnly, estimateOnly, forecastOnly], 'estimate');
  assert.deepEqual(sorted.map((item) => item.key), ['forecast-only', 'actual-only', 'estimate-only']);
  assert.deepEqual(sortCostGroups([], 'estimate'), []);
});

test('分组占比在总额为 0 时全部返回 null', () => {
  const shares = computeCostShares([group('a', [slice('estimate', 0)]), group('b', [slice('actual-billing', 100)])], 'estimate');
  assert.equal(shares.length, 2);
  assert.ok(shares.every((item) => item.share === null));
  const normal = computeCostShares([group('a', [slice('estimate', 25)]), group('b', [slice('estimate', 75)])], 'estimate');
  assert.deepEqual(normal.map((item) => item.share), [25, 75]);
});

// ---------------------------------------------------------------------------
// 口径文案与混算警示
// ---------------------------------------------------------------------------

test('未知枚举回退为明确的未知文案', () => {
  assert.equal(costBasisLabel('blended'), '未知成本口径');
  assert.equal(costBasisLabel(null), '未知成本口径');
  assert.equal(costBasisFilterLabel('everything'), '未知口径过滤');
  assert.equal(costGroupByLabel('warehouse'), '未知归集维度');
  assert.equal(costCategoryLabel('gpu'), '未知成本类别');
  assert.equal(costWindowLabel('1h'), '未知时间窗口');
  assert.equal(isCostBasisKind('estimate'), true);
  assert.equal(isCostBasisKind('all'), false);
  assert.equal(isCostGroupBy('asset'), true);
  assert.equal(isCostWindow('30d'), true);
  assert.equal(isCostWindow('90d'), false);
});

test('口径切换文案保留分离与延迟说明', () => {
  assert.match(describeBasisFilter('all'), /禁止相加/);
  assert.match(describeBasisFilter('actual-billing'), /72 小时/);
  assert.match(describeBasisFilter('estimate'), /不是账单|非账单/);
  assert.match(describeBasisFilter('forecast'), /非观测值/);
  assert.match(describeBasisFilter('blended'), /口径未知/);
  assert.match(costBasisNote('actual-billing'), /不是真实账单/);
  assert.match(costBasisNote('forecast'), /线性外推/);
  assert.match(costBasisNote('blended'), /口径未声明/);
});

test('混合口径警示包含组成与禁止相加；非混合返回 null', () => {
  const mixed = describeMixedBasis({
    mixedBasis: true,
    mixedBasisNote: '混合口径：估算成本 ¥100.00；实际账单 ¥80.00。三种口径分别列示，禁止相加。',
    totals: [slice('estimate', 100), slice('actual-billing', 80), slice('forecast', 120)],
    currency: 'CNY',
  });
  assert.ok(mixed);
  assert.match(mixed.warning, /禁止相加/);
  assert.match(mixed.composition, /估算成本/);
  assert.equal(describeMixedBasis({ mixedBasis: false, mixedBasisNote: '', totals: [], currency: 'CNY' }), null);
  const fallback = describeMixedBasis({
    mixedBasis: true,
    mixedBasisNote: '',
    totals: [{ ...slice('estimate', 10), basis: 'blended' as CostBasisSlice['basis'] }],
    currency: 'CNY',
  });
  assert.ok(fallback);
  assert.match(fallback.composition, /未知成本口径/);
});

test('延迟披露在缺失或非法小时数时不伪装实时', () => {
  assert.match(describeCostDelay(72), /最长 72 小时/);
  assert.match(describeCostDelay(72, '内置成本演示数据'), /来源 内置成本演示数据/);
  assert.match(describeCostDelay(0), /延迟未声明/);
  assert.match(describeCostDelay(null), /延迟未声明/);
});

// ---------------------------------------------------------------------------
// 预算文案
// ---------------------------------------------------------------------------

const baseBudget = {
  consumedActual: 800,
  consumedEstimate: 930,
  progressActual: 80,
  progressEstimate: 93,
  limitAmount: 1000,
  currency: 'CNY',
  status: 'near-limit' as BudgetStatus,
};

test('预算进度分别描述实际与估算，不合并', () => {
  const progress = describeBudgetProgress(baseBudget);
  assert.match(progress.actual, /¥800\.00/);
  assert.match(progress.actual, /80\.0%/);
  assert.match(progress.estimate, /¥930\.00/);
  assert.match(progress.estimate, /93\.0%/);
  assert.match(progress.note, /不可相加/);
  assert.equal(progress.tone, 'warning');
  assert.equal(describeBudgetProgress({ ...baseBudget, status: 'over-budget' }).tone, 'danger');
  assert.equal(describeBudgetProgress({ ...baseBudget, status: 'healthy' }).tone, 'healthy');
});

test('预测文案在超支与不超支之间给出明确差异', () => {
  const over = describeBudgetForecast({
    forecastPeriodEndAmount: 1180,
    forecastProgress: 118,
    forecastOverageAt: '2026-12-25T08:00:00Z',
    forecastOverageNote: '',
    forecastMethod: '线性外推',
    currency: 'CNY',
  });
  assert.match(over.text, /¥1,180\.00/);
  assert.ok(over.overageAt);
  assert.match(over.detail, /2026-12-25/);
  const healthy = describeBudgetForecast({
    forecastPeriodEndAmount: 500,
    forecastProgress: 50,
    forecastOverageAt: null,
    forecastOverageNote: '预测周期末未超支。',
    forecastMethod: '线性外推',
    currency: 'CNY',
  });
  assert.equal(healthy.overageAt, null);
  assert.match(healthy.detail, /未超支/);
  assert.match(describeBudgetOverage({ forecastOverageAt: null, forecastOverageNote: '' }), /未超支/);
  assert.match(describeBudgetOverage({ forecastOverageAt: '2026-12-25T08:00:00Z', forecastOverageNote: '' }, new Date('2026-12-20T00:00:00Z')), /天后/);
});

test('预算状态与作用域在未知枚举下仍有可读文案', () => {
  assert.equal(budgetStatusTone('over-budget'), 'danger');
  assert.equal(budgetStatusTone('unknown'), 'unknown');
  assert.equal(budgetStatusLabel('near-limit'), '接近超支');
  assert.equal(budgetStatusLabel('unknown'), '状态未声明');
  assert.match(describeBudgetScope({ scope: 'project', scopeValue: 'growth', scopeLabel: '项目' }), /项目 · growth/);
  assert.match(describeBudgetScope({ scope: 'global', scopeValue: '', scopeLabel: '全局' }), /^全局$/);
});

// ---------------------------------------------------------------------------
// 单位经济性
// ---------------------------------------------------------------------------

const baseMetric = {
  label: '每百万事件成本',
  value: 12.5,
  state: 'ok' as UnitMetric['state'],
  denominator: 2_000_000,
  denominatorUnit: '事件',
  numeratorAmount: 25,
  numeratorBasisLabel: '估算成本',
  currency: 'CNY',
  reason: '',
  window: '最近 7 天',
};

test('单位成本在分母为 0 时返回 not-applicable 文案', () => {
  const notApplicable = describeUnitMetric({
    ...baseMetric,
    value: null,
    state: 'not-applicable',
    denominator: 0,
    reason: '分母为 0：无法计算单位成本，返回 not-applicable，不返回 0 或无穷大。',
  });
  assert.equal(notApplicable.value, '不适用');
  assert.equal(notApplicable.state, 'not-applicable');
  assert.match(notApplicable.detail, /分母为 0/);
  assert.equal(notApplicable.tone, 'warning');
  const unknown = describeUnitMetric({ ...baseMetric, state: 'mystery' as UnitMetric['state'], value: null, denominator: 0 });
  assert.equal(unknown.state, 'not-applicable');
});

test('有效单位成本同时给出分子口径与分母数值', () => {
  const description = describeUnitMetric(baseMetric);
  assert.equal(description.value, '¥12.50');
  assert.equal(description.state, 'ok');
  assert.match(description.detail, /估算成本/);
  assert.match(description.detail, /2,000,000 事件/);
});

// ---------------------------------------------------------------------------
// 异常变化率与贡献者
// ---------------------------------------------------------------------------

test('异常环比在样本不足时不下确定结论', () => {
  const insufficient = describeAnomalyChange({ changeRate: null, currentAmount: 100, baselineAmount: 0, currency: 'CNY', sampleSufficient: false });
  assert.match(insufficient, /样本不足/);
  assert.doesNotMatch(insufficient, /环比 \+/);
  const zeroBaseline = describeAnomalyChange({ changeRate: null, currentAmount: 100, baselineAmount: 0, currency: 'CNY', sampleSufficient: true });
  assert.match(zeroBaseline, /基线为 0/);
  const rising = describeAnomalyChange({ changeRate: 32.66, currentAmount: 1326.6, baselineAmount: 1000, currency: 'CNY', sampleSufficient: true });
  assert.match(rising, /\+32\.7%/);
  assert.match(rising, /¥1,326\.60/);
});

test('贡献者按增额降序，占比与金额文案完整', () => {
  const contributors: CostAnomalyContributor[] = [
    { dimension: 'pipeline', key: 'pl-orders', label: '订单链路', currentAmount: 300, baselineAmount: 200, delta: 100, share: 20, currency: 'CNY' },
    { dimension: 'pipeline', key: 'pl-events', label: '事件链路', currentAmount: 700, baselineAmount: 300, delta: 400, share: 80, currency: 'CNY' },
  ];
  const sorted = sortAnomalyContributors(contributors);
  assert.deepEqual(sorted.map((item) => item.key), ['pl-events', 'pl-orders']);
  assert.match(describeAnomalyContributor(sorted[0]), /事件链路/);
  assert.match(describeAnomalyContributor(sorted[0]), /\+¥400\.00/);
  assert.match(describeAnomalyContributor(sorted[0]), /80\.0%/);
});

test('异常判定文案明确是规则而非机器学习', () => {
  const text = describeAnomalyMethod({ isMachineLearning: false, method: '', thresholdPercent: 25, minimumSample: 7 });
  assert.match(text, /不是机器学习/);
  assert.match(text, /25\.0%/);
  assert.match(describeAnomalyMethod({ isMachineLearning: true, method: 'isolation forest', thresholdPercent: 25, minimumSample: 7 }), /不提供该判定方式/);
});

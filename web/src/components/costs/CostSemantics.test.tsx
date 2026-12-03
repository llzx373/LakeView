import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type {
  Budget,
  CostAnomaly,
  CostBasisSlice,
  CostRecord,
  CostSummary,
  EvidenceMeta,
  UnitEconomics,
  UnitMetric,
} from '../../types.ts';

let server: ViteDevServer;
before(async () => {
  server = await createServer({ root: fileURLToPath(new URL('../../..', import.meta.url)), appType: 'custom', logLevel: 'silent', server: { middlewareMode: true } });
});
after(async () => { await server.close(); });

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置成本演示数据',
  window: '成本语义测试 · 最近 30 天',
  unit: 'CNY',
  isEstimate: true,
  retention: '最近 90 天（演示数据）',
};

function slice(basis: CostBasisSlice['basis'], amount: number): CostBasisSlice {
  return {
    basis,
    basisLabel: basis === 'actual-billing' ? '实际账单' : basis === 'estimate' ? '估算成本' : '预测成本',
    amount,
    currency: 'CNY',
    recordCount: 2,
    isEstimate: true,
    billingStatus: `${basis}-not-bill`,
    dataDelayHours: basis === 'actual-billing' ? 72 : 24,
  };
}

const record: CostRecord = {
  id: 'cost-storage-001',
  category: 'storage',
  categoryLabel: '存储',
  attribution: { project: 'lakeview-core', environment: 'prod', domain: '交易数据域', owner: '张伟', pipelineId: 'pl-orders', assetId: 'orders', warehouse: 'rustfs' },
  from: '2026-12-01T00:00:00Z',
  to: '2026-12-02T00:00:00Z',
  windowLabel: '2026-12-01 00:00 ~ 2026-12-02 00:00',
  amount: 730,
  currency: 'CNY',
  basis: 'estimate',
  basisLabel: '估算成本',
  billingStatus: 'estimate-not-bill',
  isEstimate: true,
  dataDelayHours: 24,
  delayNote: '成本不是实时遥测：最大延迟 24 小时。',
  source: '内置成本演示数据',
  note: '演示成本记录：不是真实账单。',
  evidence,
};

const summary: CostSummary = {
  groupBy: 'category',
  groupByLabel: '成本类别',
  basisFilter: 'all',
  basisFilterLabel: '全部口径（分别列示）',
  from: '2026-11-03T00:00:00Z',
  to: '2027-01-02T00:00:00Z',
  windowLabel: '2026-11-03 00:00 ~ 2027-01-02 00:00',
  currency: 'CNY',
  groups: [
    {
      key: 'storage', label: '存储', dimension: 'category',
      amounts: [slice('actual-billing', 880), slice('estimate', 920), slice('forecast', 1080)],
      recordCount: 3, currency: 'CNY', dataDelayHours: 72, detail: [record], detailTruncated: false,
    },
    {
      key: 'stream-compute', label: '流计算', dimension: 'category',
      amounts: [slice('actual-billing', 400), slice('estimate', 460), slice('forecast', 520)],
      recordCount: 2, currency: 'CNY', dataDelayHours: 72, detail: [], detailTruncated: false,
    },
  ],
  totals: [slice('actual-billing', 1280), slice('estimate', 1380), slice('forecast', 1600)],
  mixedBasis: true,
  mixedBasisNote: '混合口径：实际账单 ¥1,280.00；估算成本 ¥1,380.00；预测成本 ¥1,600.00。三种口径分别列示，禁止相加。',
  recordCount: 5,
  dataDelayHours: 72,
  delayNote: '成本不是实时遥测：当前窗口纳入记录的最大延迟为 72 小时；实际账单口径最长 72 小时。',
  isRealTime: false,
  telemetryNote: '成本不是实时遥测：实际账单口径最长延迟 72 小时。',
  source: '内置成本演示数据',
  note: '三种口径分别列示，禁止相加。',
  evidence,
};

const budget: Budget = {
  id: 'budget-finance-owner',
  name: '财务数据域 Owner · 成本硬限制',
  scope: 'owner',
  scopeValue: '陈静',
  scopeLabel: 'Owner',
  limitAmount: 52678,
  currency: 'CNY',
  period: 'rolling-30d',
  periodLabel: '滚动 30 天（截至当前）',
  periodStart: '2026-11-03T00:00:00Z',
  periodEnd: '2026-12-03T00:00:00Z',
  consumedActual: 58000,
  consumedEstimate: 62160,
  progressActual: 110.1,
  progressEstimate: 118,
  forecastBasis: 'forecast',
  forecastBasisLabel: '预测成本',
  forecastPeriodStart: '2026-12-03T00:00:00Z',
  forecastPeriodEnd: '2027-01-02T00:00:00Z',
  forecastPeriodEndAmount: 74637,
  forecastProgress: 141.7,
  forecastOverageAt: '2026-12-24T08:00:00Z',
  forecastOverageNote: '按预测口径线性外推，预计 2026-12-24 超过限额。',
  forecastMethod: '线性外推：不是机器学习，也不是账单。',
  status: 'over-budget',
  statusLabel: '已超支',
  statusReason: '估算口径已消耗 118.0%，实际账单口径已消耗 110.1%。',
  alertThreshold: 80,
  hardLimit: true,
  quotaEnforced: true,
  dataDelayHours: 72,
  delayNote: '实际账单口径最长延迟 72 小时；不能把实际与估算相加。',
  note: '已超支。',
  evidence,
};

const metrics: UnitMetric[] = [
  {
    id: 'per-million-events', label: '每百万事件成本', numeratorAmount: 5200, numeratorBasis: 'estimate', numeratorBasisLabel: '估算成本',
    numeratorCategories: ['stream-compute', 'batch-compute'], numeratorCategoryLabels: ['流计算', '批处理'], currency: 'CNY',
    denominator: 2.4, denominatorUnit: '百万事件', denominatorLabel: '窗口内成功运行处理的输入事件数', denominatorSource: '步骤 07 运行历史',
    value: 2166.6667, state: 'ok', reason: '', window: '最近 7 天', note: '估算口径', dataDelayHours: 6, evidence,
  },
  {
    id: 'per-consumer', label: '每个消费者成本', numeratorAmount: 7600, numeratorBasis: 'estimate', numeratorBasisLabel: '估算成本',
    numeratorCategories: ['sql-warehouse', 'serverless'], numeratorCategoryLabels: ['SQL Warehouse', 'Serverless'], currency: 'CNY',
    denominator: 0, denominatorUnit: '个消费者', denominatorLabel: '可归集的消费者数量', denominatorSource: '未按消费者归集归因',
    value: null, state: 'not-applicable', reason: '分母为 0：无法计算单位成本，返回 not-applicable，不返回 0 或无穷大。',
    window: '最近 7 天', note: '估算口径', dataDelayHours: 4, evidence,
  },
];

const unitEconomics: UnitEconomics = {
  window: '7d', windowLabel: '最近 7 天', from: '2026-11-26T00:00:00Z', to: '2026-12-03T00:00:00Z', currency: 'CNY',
  numeratorBasis: 'estimate', numeratorBasisLabel: '估算成本', metrics,
  dataDelayHours: 6, delayNote: '成本不是实时遥测：最大延迟 6 小时。', isRealTime: false,
  telemetryNote: '成本不是实时遥测。', source: '内置成本演示数据', note: '单位经济性只使用估算口径作为分子。', evidence,
};

const anomaly: CostAnomaly = {
  id: 'cost-anomaly-stream-compute-7d', category: 'stream-compute', categoryLabel: '流计算', scope: '全部分组',
  window: '7d', windowLabel: '最近 7 天', from: '2026-11-26T00:00:00Z', to: '2026-12-03T00:00:00Z',
  baselineFrom: '2026-11-19T00:00:00Z', baselineTo: '2026-11-26T00:00:00Z',
  basis: 'estimate', basisLabel: '估算成本', currentAmount: 12124, baselineAmount: 9135, delta: 2989, changeRate: 32.72, currency: 'CNY',
  rule: '阈值规则：当前窗口估算成本相对前一同长窗口上升 ≥ 25%，且绝对增额 ≥ ¥500.00。', ruleType: 'relative-change-threshold',
  thresholdPercent: 25, minimumDelta: 500, isMachineLearning: false, method: '规则 / 阈值判定，不是机器学习。',
  contributors: [
    { dimension: 'pipeline', key: 'pl-events', label: '用户行为流式同步', currentAmount: 7259, baselineAmount: 4270, delta: 2989, share: 92.7, currency: 'CNY' },
  ],
  contributorCount: 1, sampleSize: 7, minimumSample: 7, sampleSufficient: true,
  conclusion: '按阈值规则判定为成本上升异常。', dataDelayHours: 2, delayNote: '成本不是实时遥测：最大延迟 2 小时。',
  note: '窗口最近 7 天对比前一同长窗口；规则判定，不是机器学习。', evidence,
};

const insufficient: CostAnomaly = {
  ...anomaly,
  id: 'cost-anomaly-model-inference-7d', category: 'model-inference', categoryLabel: '模型调用',
  currentAmount: 1020, baselineAmount: 0, delta: 1020, changeRate: null,
  contributors: [], contributorCount: 0, sampleSize: 4, minimumSample: 7, sampleSufficient: false,
  conclusion: '样本不足：当前窗口仅有 4 天样本，低于最少 7 天；不生成确定异常结论，仅保留观察值。',
};

test('口径总览显示混合口径警示与组成说明', async () => {
  const { CostBasisTotals } = await server.ssrLoadModule('/src/components/costs/CostPanels.tsx');
  const html = renderToStaticMarkup(createElement(CostBasisTotals, { summary, filter: 'all' }));
  assert.match(html, /aria-label="成本口径总览"/);
  assert.match(html, /role="alert"/);
  assert.match(html, /禁止相加/);
  assert.match(html, /实际账单/);
  assert.match(html, /估算成本/);
  assert.match(html, /预测成本/);
  assert.match(html, /¥1,280\.00/);
  assert.match(html, /证据来源/);
});

test('成本类别分解提供图形等价数据表与按口径合计', async () => {
  const { CostBreakdownPanel } = await server.ssrLoadModule('/src/components/costs/CostPanels.tsx');
  const html = renderToStaticMarkup(createElement(CostBreakdownPanel, { summary, filter: 'all', state: 'collected' }));
  assert.match(html, /aria-label="成本类别分解数据表（图形等价数据表）"/);
  assert.match(html, /<thead>/);
  assert.match(html, /<tfoot>/);
  assert.match(html, /合计（按口径分别列示）/);
  assert.match(html, /禁止跨口径相加/);
  assert.match(html, /存储/);
  assert.match(html, /¥920\.00/);
});

test('维度归集提供键盘可达切换、排序与下钻明细表', async () => {
  const { CostDimensionPanel } = await server.ssrLoadModule('/src/components/costs/CostPanels.tsx');
  const html = renderToStaticMarkup(createElement(CostDimensionPanel, {
    summary, filter: 'all', state: 'collected', groupBy: 'category',
    onGroupByChange: () => {}, sortDirection: 'desc', onToggleSort: () => {}, expandedKey: 'storage', onToggleGroup: () => {},
  }));
  assert.match(html, /role="group" aria-label="成本归集维度"/);
  assert.match(html, /aria-pressed="true"/);
  assert.match(html, /aria-expanded="true"/);
  assert.match(html, /存储 · 明细/);
  assert.match(html, /aria-label="存储 原始成本记录表"/);
  assert.match(html, /fact_orders|orders/);
});

test('预算卡分别展示实际与估算消耗、预测超支与硬限制', async () => {
  const { BudgetPanel } = await server.ssrLoadModule('/src/components/costs/CostPanels.tsx');
  const html = renderToStaticMarkup(createElement(BudgetPanel, { items: [budget], state: 'collected', evidence, filter: 'all' }));
  assert.match(html, /实际账单已消耗/);
  assert.match(html, /估算已消耗/);
  assert.match(html, /不可相加/);
  assert.match(html, /硬限制/);
  assert.match(html, /已开启/);
  assert.match(html, /配额强制/);
  assert.match(html, /role="progressbar"/);
  assert.match(html, /已超支/);
  assert.match(html, /2026-12-24/);
  assert.match(html, /线性外推/);
  assert.match(html, /预算证据/);
});

test('单位经济性卡显示 not-applicable 与分子分母口径', async () => {
  const { UnitEconomicsPanel } = await server.ssrLoadModule('/src/components/costs/CostPanels.tsx');
  const html = renderToStaticMarkup(createElement(UnitEconomicsPanel, {
    economics: unitEconomics, state: 'collected', window: '7d', onWindowChange: () => {}, filter: 'all',
  }));
  assert.match(html, /不适用/);
  assert.match(html, /NOT-APPLICABLE/);
  assert.match(html, /分母为 0/);
  assert.match(html, /每百万事件成本/);
  assert.match(html, /分子/);
  assert.match(html, /估算成本/);
  assert.match(html, /2,4|2\.4/);
  assert.match(html, /单位成本证据/);
});

test('成本异常卡明确规则判定、非机器学习与样本不足', async () => {
  const { CostAnomalyPanel } = await server.ssrLoadModule('/src/components/costs/CostPanels.tsx');
  const html = renderToStaticMarkup(createElement(CostAnomalyPanel, {
    items: [anomaly, insufficient], state: 'collected', window: '7d', onWindowChange: () => {}, filter: 'all',
  }));
  assert.match(html, /规则判定 · 非机器学习/);
  assert.match(html, /样本不足/);
  assert.match(html, /不生成确定异常结论/);
  assert.match(html, /aria-label="流计算 成本异常贡献者"/);
  assert.match(html, /用户行为流式同步/);
  assert.match(html, /92\.7%/);
  assert.match(html, /成本不是实时遥测/);
});

test('未采集状态使用 DataStatePanel 而不是零值', async () => {
  const { BudgetPanel } = await server.ssrLoadModule('/src/components/costs/CostPanels.tsx');
  const html = renderToStaticMarkup(createElement(BudgetPanel, { items: null, state: 'not-collected', reason: '预算演示数据尚未采集', filter: 'estimate' }));
  assert.match(html, /aria-label="成本预算：未采集"/);
  assert.match(html, /预算演示数据尚未采集/);
  assert.doesNotMatch(html, /¥0\.00/);
});

import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { createElement } from 'react';
import type { ReactElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer, type ViteDevServer } from 'vite';
import type {
  AssetSemantics as AssetSemanticsModel,
  EvidenceMeta,
  MetricDefinitionDetail,
  MetricDefinitionSummary,
} from '../../types.ts';

let server: ViteDevServer;
let AssetSemanticsView: (props: Record<string, unknown>) => ReactElement;

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('../../..', import.meta.url)),
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true },
  });
  const module = await server.ssrLoadModule('/src/components/asset/AssetSemantics.tsx');
  AssetSemanticsView = module.AssetSemantics;
});

after(async () => {
  await server.close();
});

const evidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置语义演示数据',
  window: '组件语义测试',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

function summary(overrides: Partial<MetricDefinitionSummary> = {}): MetricDefinitionSummary {
  return {
    id: 'metric-net-revenue',
    name: 'net_revenue',
    displayName: '净收入',
    certification: 'certified',
    owner: '财务数据域 · 沈嘉',
    version: 'v4',
    aggregation: 'sum',
    unit: '万元',
    timeBasis: 'event-time',
    dependencyAssetIds: ['payment', 'orders'],
    dependencyAssetNames: ['payment_wide', 'fact_orders'],
    consumerCount: 3,
    consumerKinds: ['dashboard', 'bi', 'alert'],
    fanOutRisk: true,
    verifiedQuestionCount: 1,
    hasVerifiedSamples: true,
    conflictCount: 1,
    grainUnique: true,
    evidence,
    ...overrides,
  };
}

function registry(): MetricDefinitionSummary[] {
  return [
    summary(),
    summary({
      id: 'metric-payment-success-rate',
      name: 'payment_success_rate',
      displayName: '支付成功率',
      certification: 'pending-review',
      owner: '财务数据域 · 沈嘉',
      version: 'v1',
      aggregation: 'ratio',
      unit: '%',
      fanOutRisk: false,
      verifiedQuestionCount: 0,
      hasVerifiedSamples: false,
      conflictCount: 0,
      grainUnique: false,
    }),
    summary({
      id: 'metric-inventory-turnover',
      name: 'inventory_turnover',
      displayName: '库存周转天数',
      certification: 'draft',
      owner: '供应链域 · 周航',
      version: 'v1',
      aggregation: 'ratio',
      unit: '天',
      timeBasis: 'processing-time',
      fanOutRisk: true,
      verifiedQuestionCount: 1,
      hasVerifiedSamples: true,
      conflictCount: 0,
    }),
    summary({
      id: 'metric-refund-rate',
      name: 'refund_rate',
      displayName: '退款率',
      certification: 'deprecated',
      owner: '财务数据域 · 沈嘉',
      version: 'v5',
      aggregation: 'ratio',
      unit: '%',
      fanOutRisk: true,
      verifiedQuestionCount: 1,
      hasVerifiedSamples: true,
      conflictCount: 1,
    }),
  ];
}

function semanticsModel(): AssetSemanticsModel {
  return {
    assetId: 'payment',
    assetName: 'payment_wide',
    namespace: 'lakeview.dws',
    role: 'fact',
    roleNote: '支付事实表：金额类指标的来源，也是订单金额与退款率的主要 fan-out 来源。',
    entities: [
      {
        id: 'entity-payment',
        name: '支付',
        displayName: '支付清算单',
        description: '一次支付清算记录；同一订单可有多笔支付（重试、分次支付、退款）。',
        kind: 'fact',
        assetId: 'payment',
        assetName: 'payment_wide',
        primaryKey: ['payment_id'],
        grain: '一行一笔支付清算记录（payment_id 唯一）',
        dimensions: ['settled_at 清算时间', 'channel 支付渠道'],
        owner: '财务数据域 · 沈嘉',
        evidence,
      },
    ],
    metrics: [summary(), summary({ id: 'metric-payment-success-rate', displayName: '支付成功率', certification: 'pending-review', hasVerifiedSamples: false, verifiedQuestionCount: 0 })],
    relationships: [
      {
        id: 'rel-order-payment',
        name: '订单支付明细',
        leftEntityId: 'entity-order',
        leftEntityName: '订单',
        rightEntityId: 'entity-payment',
        rightEntityName: '支付',
        joinPath: 'payment_wide.order_id = fact_orders.order_id',
        cardinality: 'one-to-many',
        dedupRule: '先按 payment_id 聚合到订单级，再按 order_id 计数。',
        fanOutRisk: true,
        fanOutNote: '一单多次支付会放大行数。',
        owner: '财务数据域 · 沈嘉',
        evidence,
      },
    ],
    note: '演示语义层：实体、关系与指标均为内置演示编排。',
    evidence,
  };
}

function metricDetail(overrides: Partial<MetricDefinitionDetail> = {}): MetricDefinitionDetail {
  return {
    id: 'metric-net-revenue',
    name: 'net_revenue',
    displayName: '净收入',
    description: '统计期内已清算支付金额扣除退款后的净额。',
    synonyms: ['收入', '营收'],
    aggregation: 'sum',
    formula: "SUM(payment_wide.amount WHERE channel <> 'refund') − SUM(payment_wide.amount WHERE channel = 'refund')",
    filters: ['payment_wide.currency = \'CNY\'', '排除 channel = \'test\' 的联调测试单'],
    timeSemantics: {
      basis: 'event-time',
      eventTimeField: 'payment_wide.settled_at',
      timezone: 'Asia/Shanghai',
      period: '自然月，左闭右开',
      lateDataPolicy: '允许 3 天迟到数据',
      note: '选择清算时间而不是下单时间。',
    },
    unit: { unit: 'CNY', displayUnit: '万元', decimals: 2, format: '#,##0.00' },
    version: 'v4',
    owner: '财务数据域 · 沈嘉',
    certification: 'certified',
    certificationNote: '2026-11-20 联合评审通过；认证只说明定义已评审。',
    changeLog: [
      { version: 'v3', changedAt: '2026-10-15T09:00:00Z', changedBy: '沈嘉', summary: '扣除退款，口径改为净收入。' },
      { version: 'v4', changedAt: '2026-11-20T09:00:00Z', changedBy: '陈然', summary: '补充迟到数据重算与去重说明。' },
    ],
    dependencies: [
      { entityId: 'entity-payment', entityName: '支付', assetId: 'payment', assetName: 'payment_wide', fields: ['payment_id', 'amount', 'channel', 'settled_at'] },
      { entityId: 'entity-order', entityName: '订单', assetId: 'orders', assetName: 'fact_orders', fields: ['order_id'] },
    ],
    relationships: [
      {
        relationshipId: 'rel-order-payment',
        name: '订单支付明细',
        cardinality: 'one-to-many',
        dedupRule: '先按 payment_id 聚合到订单级，再按 order_id 计数。',
        fanOutRisk: true,
      },
    ],
    fanOut: {
      risk: true,
      source: 'rel-order-payment（订单 1 : N 支付）',
      handling: '净收入按 payment_id 去重后求和，不经过订单明细展开。',
      note: '一对多与多对多关系在连接明细后聚合时必须先去重。',
    },
    consumers: [
      { kind: 'dashboard', id: 'dash-orders-daily', name: 'orders_daily 经营分析看板', purpose: '经营日报首屏', note: '', evidence },
      { kind: 'bi', id: 'rpt-finance-settlement', name: '财务清结算日报', purpose: '财务日结对账', note: '', evidence },
      { kind: 'alert', id: 'alert-revenue-drop', name: '营收同比下滑告警', purpose: '同比下滑告警', note: '', evidence },
      { kind: 'agent', id: 'agent-growth-copilot', name: 'growth_copilot_agent', purpose: '自然语言问数', note: 'Agent 治理属于步骤 22。', evidence },
    ],
    verifiedQuestions: [
      {
        id: 'vq-revenue-month',
        question: '上个月净收入是多少？',
        sql: 'SELECT SUM(amount) FROM payment_wide WHERE channel <> \'refund\';',
        verifiedBy: '沈嘉',
        verifiedAt: '2026-11-21T09:00:00Z',
        note: '与月结账单核对，差异 0.3%。',
      },
    ],
    verificationState: 'collected',
    verificationNote: '只有同时登记问题、SQL、验证人与验证时间才算已验证。',
    conflicts: [
      {
        id: 'conflict-revenue-refund',
        label: '含退款总额 vs 净收入',
        description: '历史口径把退款仍计入收入。',
        alternatives: ['含退款总额', '净收入'],
        decision: '净收入（扣退款）',
        rationale: '与财务月结口径一致。',
        decidedBy: '财务数据域 · 沈嘉',
        decidedAt: '2026-10-15T09:00:00Z',
      },
    ],
    grainUnique: true,
    grainNote: '当前只保留一个采纳口径。',
    note: '演示指标：定义与消费者均为内置语义演示数据。',
    evidence,
    ...overrides,
  };
}

function render(overrides: Record<string, unknown> = {}): string {
  return renderToStaticMarkup(createElement(AssetSemanticsView, {
    assetId: 'payment',
    assetName: 'payment_wide',
    semantics: semanticsModel(),
    state: 'collected',
    reason: '',
    evidence,
    metricId: 'metric-net-revenue',
    onSelectMetric: () => {},
    metric: metricDetail(),
    metricState: 'collected',
    metricReason: '',
    metricEvidence: evidence,
    onRetryMetric: () => {},
    registry: registry(),
    registryState: 'collected',
    registryReason: '',
    registryEvidence: evidence,
    onRetry: () => {},
    ...overrides,
  }));
}

test('语义页签覆盖角色、实体、关系、指标清单与指标详情，并保留等价表格语义', () => {
  const html = render();
  assert.match(html, /aria-label="payment_wide 语义定义"/);
  for (const heading of ['语义层中的角色', '业务实体', '实体关系与防重复计数', '相关指标', '指标详情', '全量指标注册表']) {
    assert.match(html, new RegExp(`<h3>${heading}</h3>`), `${heading} 区块必须存在`);
  }
  // 角色与实体卡。
  assert.match(html, /事实表/);
  assert.match(html, /支付事实表/);
  assert.match(html, /支付清算单/);
  assert.match(html, /payment_wide · payment/);
  assert.match(html, /payment_id/);
  assert.match(html, /一行一笔支付清算记录/);
  assert.match(html, /财务数据域 · 沈嘉/);
  // 关系表：Join 条件、基数、防重复规则与 fan-out。
  assert.match(html, /payment_wide.order_id = fact_orders.order_id/);
  assert.match(html, /一对多/);
  assert.match(html, /先按 payment_id 聚合到订单级/);
  assert.match(html, /存在 fan-out 风险/);
  assert.match(html, /一单多次支付会放大行数/);
  // 指标清单。
  assert.match(html, /净收入/);
  assert.match(html, /已认证/);
  assert.match(html, /万元/);
  // 每个数据表都要有 caption 与 scope。
  assert.ok((html.match(/<caption>/g) ?? []).length >= 5, '每个数据表都必须有 caption');
  assert.ok((html.match(/scope="col"/g) ?? []).length >= 20, '表头必须带 scope=col');
  assert.ok((html.match(/scope="row"/g) ?? []).length >= 8, '行首单元格必须带 scope=row');
});

test('指标详情展示公式、时间语义、依赖、变更记录、消费者与口径冲突', () => {
  const html = render();
  // 公式与 SQL 块可聚焦。
  assert.match(html, /<pre tabindex="0"/);
  assert.match(html, /aria-label="指标公式"/);
  assert.match(html, /SUM\(payment_wide.amount WHERE channel &lt;&gt; &#x27;refund&#x27;\)/);
  // 过滤条件、单位与格式。
  assert.match(html, /排除 channel = &#x27;test&#x27; 的联调测试单/);
  assert.match(html, /万元/);
  assert.match(html, /2 位小数/);
  assert.match(html, /#,##0.00/);
  // 时间语义。
  assert.match(html, /事件时间/);
  assert.match(html, /payment_wide.settled_at/);
  assert.match(html, /Asia\/Shanghai/);
  assert.match(html, /允许 3 天迟到数据/);
  // 依赖与关系基数。
  assert.match(html, /依赖实体/);
  assert.match(html, /payment_id, amount, channel, settled_at/);
  assert.match(html, /依赖关系/);
  // fan-out 处理方式。
  assert.match(html, /处理方式/);
  assert.match(html, /净收入按 payment_id 去重后求和/);
  // 变更记录。
  assert.match(html, /扣除退款，口径改为净收入/);
  assert.match(html, /陈然/);
  // 消费者四类分组。
  for (const label of ['仪表盘', 'BI 工具', '告警', 'Agent']) {
    assert.match(html, new RegExp(`>${label}<`), `消费者分组 ${label} 必须出现`);
  }
  assert.match(html, /orders_daily 经营分析看板/);
  assert.match(html, /财务清结算日报/);
  assert.match(html, /营收同比下滑告警/);
  assert.match(html, /growth_copilot_agent/);
  assert.match(html, /Agent 只登记指标消费者标识与类型/);
  // 已验证问题与 SQL。
  assert.match(html, /上个月净收入是多少/);
  assert.match(html, /验证人与时间：沈嘉/);
  assert.match(html, /SELECT SUM\(amount\) FROM payment_wide/);
  // 口径是否唯一与冲突。
  assert.match(html, /口径是否唯一/);
  assert.match(html, /含退款总额 vs 净收入/);
  assert.match(html, /采纳口径：净收入（扣退款）/);
  assert.match(html, /采纳理由：与财务月结口径一致/);
  // 认证是定义不是验证：不得出现「已验证指标 / 已认证指标」的夸大文案。
  assert.doesNotMatch(html, /已验证指标/);
  assert.doesNotMatch(html, /已认证指标/);
  assert.match(html, /认证是定义，不是验证结果/);
  // 每块证据。
  assert.ok((html.match(/evidence-badge/g) ?? []).length >= 8, '每个区块都必须展示证据徽标');
  assert.ok((html.match(/evidence-detail/g) ?? []).length >= 5, '每个区块都必须可展开证据详情');
});

test('没有验证样本的指标显示未采集，而不是 0 条已验证', () => {
  const html = render({
    metricId: 'metric-payment-success-rate',
    metric: metricDetail({
      id: 'metric-payment-success-rate',
      name: 'payment_success_rate',
      displayName: '支付成功率',
      certification: 'pending-review',
      aggregation: 'ratio',
      unit: { unit: '%', displayUnit: '%', decimals: 2, format: '0.00%' },
      verifiedQuestions: [],
      verificationState: 'not-collected',
      verificationNote: '未采集：支付渠道对账数据未接入。',
      conflicts: [],
      grainUnique: false,
      grainNote: '口径未唯一：成功判定依赖尚未接入的渠道回调标记。',
    }),
  });
  assert.match(html, /data-state-panel/);
  assert.match(html, /未采集/);
  assert.match(html, /支付渠道对账数据未接入/);
  assert.doesNotMatch(html, /0 条已验证问题/);
  assert.match(html, /口径未统一/);
  assert.match(html, /口径未唯一：成功判定依赖尚未接入的渠道回调标记/);
});

test('全量注册表展示认证覆盖、fan-out 与缺验证样本，并可按认证状态筛选', () => {
  const html = render();
  assert.match(html, /按认证状态筛选/);
  assert.match(html, /<select id="asset-semantics-payment-certification-filter">/);
  assert.match(html, /全部认证状态/);
  assert.match(html, /显示 4 \/ 4 个指标/);
  // 认证覆盖：certified 3 条（净收入、库存周转、退款率的 fixture 中仅净收入是 certified）。
  assert.match(html, /缺验证样本/);
  assert.match(html, /fan-out 风险/);
  assert.match(html, /登记口径冲突/);
  assert.match(html, /4 个指标 · 已认证 1/);
  // 未采集验证样本的指标在表内明确标注。
  assert.match(html, /未采集验证样本/);
});

test('语义未采集时只显示数据状态，不伪造实体或指标', () => {
  const html = render({
    semantics: null,
    state: 'not-collected',
    reason: '该资产尚未纳入内置演示语义模型',
    metricId: null,
    metric: null,
    metricState: 'not-collected',
    metricReason: '尚未选择指标',
    registry: null,
    registryState: 'not-connected',
    registryReason: '指标注册表未采集',
  });
  assert.match(html, /data-state-panel/);
  assert.match(html, /该资产尚未纳入内置演示语义模型/);
  assert.doesNotMatch(html, /<h3>业务实体<\/h3>/);
  assert.doesNotMatch(html, /0 个指标/);
});

test('未选择指标时详情区显示尚未选择，而不是空公式', () => {
  const html = render({ metricId: null, metric: null, metricState: 'not-collected', metricReason: '尚未选择指标' });
  assert.match(html, /尚未选择指标/);
  assert.doesNotMatch(html, /未采集公式/);
});

import assert from 'node:assert/strict';
import test from 'node:test';
import {
  alignSampleColumns,
  describeCertification,
  describeLifecycle,
  describeTableType,
  formatProfileDate,
  summarizeConsumers,
  summarizeTags,
} from './assetProfile.ts';
import type { AssetDeprecation, AssetField, AssetProfile, AssetSample, DataProduct, EvidenceMeta } from './types.ts';

const demoEvidence: EvidenceMeta = {
  origin: 'demo',
  observedAt: null,
  source: '内置演示目录',
  window: '资产画像 · 测试窗口',
  isEstimate: true,
  retention: '仅在演示环境有效',
};

const field = (name: string, type: string, nullable = true): AssetField => ({ name, type, nullable });

const sample = (columns: string[], rows: string[][], overrides: Partial<AssetSample> = {}): AssetSample => ({
  columns,
  rows,
  truncated: false,
  note: '',
  evidence: demoEvidence,
  ...overrides,
});

function product(overrides: Partial<DataProduct> = {}): DataProduct {
  return {
    id: 'dp-trade-orders',
    businessName: '交易订单全集',
    businessDescription: '订单主数据',
    domain: '交易',
    subdomain: '订单与履约',
    owner: '李明',
    steward: '王雪',
    technicalContact: '订单链路值班组',
    certification: 'certified',
    businessTags: ['订单'],
    governanceTags: ['核心资产'],
    project: 'lakeview-trade',
    environment: 'production',
    costCenter: 'CC-1042',
    service: '交易订单实时入湖',
    consumers: ['经营分析看板'],
    serviceLevel: 'SLA 99.9%',
    complianceLevel: '内部受控',
    retention: '7 年',
    deprecatedAt: null,
    replacementAssetId: '',
    evidence: demoEvidence,
    ...overrides,
  };
}

function profile(deprecation: Partial<AssetDeprecation> = {}, certification = 'certified'): AssetProfile {
  return {
    assetId: 'orders',
    tableType: 'managed',
    businessDescription: '订单主数据',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-12-03T00:00:00Z',
    lastChangedBy: '李明',
    changeReason: '新增 warehouse_id',
    retention: '7 年',
    complianceLevel: '内部受控',
    deprecation: { deprecatedAt: null, replacementAssetId: '', reason: '', evidence: demoEvidence, ...deprecation },
    usageNotes: '按 event_time 分区裁剪',
    queryExample: { title: '统计订单', sql: 'SELECT 1', evidence: demoEvidence },
    fieldGuide: { summary: '5 个字段', fieldCount: 5, detailTab: 'schema', evidence: demoEvidence },
    sample: sample(['order_id'], [['10004711']]),
    productId: 'dp-trade-orders',
    dataProduct: product({ certification }),
    evidence: demoEvidence,
  };
}

test('认证状态给出中文标签与语气，空值和未知枚举回落未采集', () => {
  assert.deepEqual(describeCertification('certified'), { key: 'certified', label: '已认证', tone: 'positive', detail: '通过认证，可作为生产数据产品使用' });
  assert.equal(describeCertification('draft').label, '草稿');
  assert.equal(describeCertification('pending-review').label, '待复核');
  assert.equal(describeCertification('deprecated').label, '已弃用');
  assert.equal(describeCertification('retired').label, '已废弃');
  assert.equal(describeCertification('retired').tone, 'danger');

  const missing = describeCertification(undefined);
  assert.equal(missing.key, 'not-collected');
  assert.equal(missing.label, '未采集');
  assert.equal(missing.tone, 'neutral');
  assert.equal(describeCertification('   ').label, '未采集');

  const unknown = describeCertification('experimental');
  assert.equal(unknown.key, 'unknown');
  assert.equal(unknown.label, '状态未识别');
  assert.match(unknown.detail, /experimental/);
});

test('表类型给出中文标签与语气，覆盖路线图六种取值', () => {
  assert.deepEqual(
    ['managed', 'external', 'external-catalog', 'view', 'materialized-view', 'dynamic-table'].map((value) => describeTableType(value).label),
    ['托管表', '外部表', '外部目录表', '视图', '物化视图', '动态表'],
  );
  assert.equal(describeTableType('external-catalog').tone, 'info');
  const missing = describeTableType(null);
  assert.equal(missing.key, 'not-collected');
  assert.equal(missing.label, '未采集');
  const unknown = describeTableType('iceberg-format');
  assert.equal(unknown.key, 'unknown');
  assert.equal(unknown.label, '类型未识别');
  assert.match(unknown.detail, /iceberg-format/);
});

test('生命周期由认证与弃用登记共同推导，不伪造结论', () => {
  assert.equal(describeLifecycle(null).label, '未采集');

  const certified = describeLifecycle(profile());
  assert.equal(certified.label, '已认证 · 生产可用');
  assert.equal(certified.tone, 'positive');

  const deprecated = describeLifecycle(profile({ deprecatedAt: '2026-11-03T00:00:00Z', replacementAssetId: 'customer_360_v2' }, 'deprecated'));
  assert.equal(deprecated.label, '已弃用 · 迁移期');
  assert.equal(deprecated.tone, 'warning');
  assert.match(deprecated.detail, /2026-11-03/);
  assert.match(deprecated.detail, /customer_360_v2/);

  const certifiedButDeprecated = describeLifecycle(profile({ deprecatedAt: '2026-11-03T00:00:00Z' }));
  assert.equal(certifiedButDeprecated.label, '已认证 · 已登记弃用');
  assert.equal(certifiedButDeprecated.tone, 'warning');

  assert.equal(describeLifecycle(profile({}, 'draft')).label, '草稿 · 尚未认证');
  assert.equal(describeLifecycle(profile({}, 'pending-review')).label, '待复核 · 认证未闭环');
  assert.equal(describeLifecycle(profile({}, 'retired')).label, '已废弃 · 停止访问');
  assert.equal(describeLifecycle(profile({}, 'experimental')).label, '状态未识别');
});

test('画像日期按本地时区格式化，缺失与无法解析分开说明', () => {
  assert.equal(formatProfileDate(undefined), '未采集');
  assert.equal(formatProfileDate(''), '未采集');
  assert.equal(formatProfileDate('   '), '未采集');
  assert.equal(formatProfileDate('not-a-date'), '时间无法解析');
  assert.equal(formatProfileDate(new Date(2026, 11, 3, 12, 30).toISOString()), '2026-12-03 12:30');
});

test('消费者与标签摘要剔除空白值，空集合明确显示未采集', () => {
  assert.deepEqual(summarizeConsumers(null), { count: 0, items: [], text: '未采集', empty: true });
  assert.deepEqual(summarizeConsumers(['  ', '']), { count: 0, items: [], text: '未采集', empty: true });
  assert.deepEqual(summarizeConsumers([' 经营看板 ', '', '风控特征']), {
    count: 2,
    items: ['经营看板', '风控特征'],
    text: '共 2 个消费者：经营看板、风控特征',
    empty: false,
  });
  assert.deepEqual(summarizeTags(undefined), { count: 0, items: [], empty: true });
  assert.deepEqual(summarizeTags([' 核心资产 ', '']), { count: 1, items: ['核心资产'], empty: false });
});

test('样本表列与 Schema 对齐时保留类型与行值', () => {
  const model = alignSampleColumns(
    sample(['order_id', 'event_time'], [['10004711', '2026-12-03 14:58:02']], { truncated: true, note: '手工样本' }),
    [field('order_id', 'LONG', false), field('event_time', 'TIMESTAMPTZ', false)],
  );
  assert.equal(model.state, 'collected');
  assert.equal(model.aligned, true);
  assert.equal(model.truncated, true);
  assert.deepEqual(model.columns, [
    { name: 'order_id', type: 'LONG', matched: true },
    { name: 'event_time', type: 'TIMESTAMPTZ', matched: true },
  ]);
  assert.deepEqual(model.rows, [['10004711', '2026-12-03 14:58:02']]);
  assert.match(model.notice, /手工样本/);
});

test('样本列与 Schema 不一致时降级展示并写明差异', () => {
  const model = alignSampleColumns(
    sample(['order_id', 'unknown_col'], [['10004711', 'x']]),
    [field('order_id', 'LONG'), field('missing_col', 'STRING')],
  );
  assert.equal(model.aligned, false);
  assert.deepEqual(model.columns.map((column) => column.matched), [true, false]);
  assert.equal(model.columns[1].type, '类型未采集');
  assert.match(model.notice, /Schema 未定义的列：unknown_col/);
  assert.match(model.notice, /字段不在样本里：missing_col/);

  const reordered = alignSampleColumns(
    sample(['event_time', 'order_id'], [['t', '1']]),
    [field('order_id', 'LONG'), field('event_time', 'TIMESTAMPTZ')],
  );
  assert.equal(reordered.aligned, false);
  assert.match(reordered.notice, /样本列顺序与 Schema 字段顺序不同/);
});

test('Schema 未采集时按样本原始列展示，并标记无法对齐', () => {
  const model = alignSampleColumns(sample(['order_id'], [['10004711']]), []);
  assert.equal(model.state, 'collected');
  assert.equal(model.aligned, false);
  assert.deepEqual(model.columns, [{ name: 'order_id', type: '类型未采集', matched: false }]);
  assert.match(model.notice, /资产 Schema 尚未采集/);
});

test('样本行缺值与缺失样本不会被伪造成数据', () => {
  const model = alignSampleColumns(sample(['a', 'b'], [['1'], []]), [field('a', 'LONG'), field('b', 'STRING')]);
  assert.deepEqual(model.rows, [['1', '未采集'], ['未采集', '未采集']]);
  const noRows = alignSampleColumns(sample(['a'], []), [field('a', 'LONG')]);
  assert.match(noRows.notice, /样本未包含数据行/);

  const missing = alignSampleColumns(undefined, [field('a', 'LONG')]);
  assert.equal(missing.state, 'not-collected');
  assert.deepEqual(missing.columns, []);
  assert.deepEqual(missing.rows, []);
  assert.equal(missing.aligned, false);
  assert.match(missing.notice, /数据样本尚未采集/);
});
